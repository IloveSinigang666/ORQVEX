// SOAR server — Phase 2 modular monolith entrypoint.
//
// Boot sequence: config → logger → Postgres pool + migrations → services →
// seed → workers (Redis Streams consumer, recovery sweep, scheduler) → HTTP.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"soar/backend/internal/alerts"
	"soar/backend/internal/api"
	"soar/backend/internal/audit"
	"soar/backend/internal/auth"
	"soar/backend/internal/config"
	"soar/backend/internal/db"
	"soar/backend/internal/engine"
	"soar/backend/internal/incidents"
	"soar/backend/internal/integrations"
	"soar/backend/internal/logging"
	"soar/backend/internal/nodes"
	"soar/backend/internal/notify"
	"soar/backend/internal/playbooks"
	"soar/backend/internal/seed"
)

func main() {
	cfg := config.Load()
	log := logging.New(cfg.Environment)
	cfg.WarnGenerated(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	log.Info("database ready")

	// Services
	authSvc := auth.New(cfg.JWTSecret, pool)
	perms := auth.NewPermissions(pool, log)
	auditStore := audit.New(pool)
	alertsSvc := alerts.NewService(pool, cfg.DedupWindow)
	incSvc := incidents.NewService(pool)

	// Integration framework + connectors (Phase 4)
	fw := integrations.NewFramework(pool, log)
	integrations.RegisterAll(fw)
	intSvc := integrations.NewService(pool, fw)

	// Node registry with capability adapters.
	registry := nodes.NewRegistry(&nodes.Deps{
		Pool:       pool,
		Incidents:  seed.NodeIncidents{Svc: incSvc},
		Alerts:     &alertGetter{alertsSvc},
		Audit:      seed.NodeAudit{Svc: auditStore},
		Connectors: seed.NodeConnectors{FW: fw},
	})

	// Engine + workers
	eng := engine.NewEngine(pool, registry, auditStore, log, 6)
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	if err := rdb.Ping(ctx).Err(); err != nil {
	log.Warn("redis unavailable — executions will queue in DB until it returns", "err", err)
	}
	worker := engine.NewWorker(eng, rdb, log)
	eng.SetEnqueuer(func(ctx context.Context, execID uuid.UUID) error {
		return worker.Enqueue(ctx, execID)
	})

	pbSvc := playbooks.NewService(pool, registry)
	notifySvc := notify.NewService(pool, log)
	server := api.NewServer(cfg, log, pool, authSvc, perms, auditStore, alertsSvc, incSvc, pbSvc, registry, eng, worker, intSvc, fw, notifySvc)

	// Integration config rows (idempotent).
	if err := intSvc.SeedRows(ctx); err != nil {
		log.Error("seed integrations", "err", err)
		os.Exit(1)
	}

	// Seed (idempotent) - needs the registry for playbook graphs.
	res, err := seed.Run(ctx, pool, log, struct {
		AdminEmail, AdminPassword, IngestSecret string
	}{cfg.AdminEmail, cfg.AdminPassword, cfg.IngestSecret}, registry)
	if err != nil {
		log.Error("seed", "err", err)
		os.Exit(1)
	}
	fmt.Printf("\n=== SOAR credentials (dev) ===\n")
	fmt.Printf("admin login:   %s / %s\n", res.AdminEmail, res.AdminPassword)
	fmt.Printf("analyst login: maya.chen@company.com / soar-analyst-demo\n")
	fmt.Printf("webhook source: %s  HMAC secret: %s\n", res.WebhookSource, res.WebhookSecret)
	fmt.Printf("==============================\n\n")

	// Start workers (consumer group + recovery sweep + scheduler).
	worker.Start(ctx)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Info("listening", "addr", cfg.Addr, "env", cfg.Environment)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}

// alertGetter adapts alerts.Service to nodes.AlertService.
type alertGetter struct{ svc *alerts.Service }

func (a *alertGetter) GetMap(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	dto, err := a.svc.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	b, err := jsonMarshal(dto)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := jsonUnmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
