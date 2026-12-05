// soar-service — the SOAR desktop background service.
//
// Boot: logger → SQLite (%ProgramData%\SOAR\SOAR.db, WAL) → session manager
// → SQLite stores + REAL API router (promoted from the lab backend, locked
// rule 7: same router, same middleware) → control pipe (\\.\pipe\soar-control,
// framed JSON HTTP tunnel with per-request JWT) → loopback-only ingest
// listener (127.0.0.1:8080, full router incl. webhook ingestion).
//
// Subcommands: run (default) · debug (foreground + debug logs).
// install|uninstall arrive with Phase 6.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"soar/backend/alerts"
	"soar/backend/api"
	"soar/backend/auth"
	"soar/backend/config"
	"soar/backend/engine"
	"soar/backend/incidents"
	"soar/backend/integrations"
	"soar/backend/nodes"
	"soar/backend/notify"
	"soar/backend/playbooks"
	"soar/backend/seed"

	"soar/service/internal/control"
	"soar/service/internal/ingest"
	"soar/service/internal/session"
	"soar/service/internal/status"
	"soar/service/internal/store"
	"soar/service/internal/store/sqlite"
	"soar/service/internal/svc"
	"soar/service/internal/vault"
)

const version = "0.1.0-phase1"

func main() {
	cmd := "run"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "run":
		os.Exit(run(slog.LevelInfo))
	case "debug":
		os.Exit(run(slog.LevelDebug))
	case "install":
		// Register the per-user auto-start task (logon trigger + recovery)
		// and start it. Data is kept on uninstall.
		if err := svc.Install(); err != nil {
			fmt.Fprintf(os.Stderr, "soar-service install: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("installed: SOAR service registered (auto-start at logon, restart on failure)")
	case "uninstall":
		if err := svc.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "soar-service uninstall: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("uninstalled: task removed; data kept at %ProgramData%\\SOAR")
	case "start":
		if err := svc.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "soar-service start: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("task started")
	default:
		fmt.Fprintf(os.Stderr, "soar-service: unknown command %q (run|debug|install|uninstall|start)\n", cmd)
		os.Exit(2)
	}
}

func run(logLevel slog.Level) int {
	log := newLogger(logLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("SOAR service starting", "version", version)

	// --- Database ---------------------------------------------------------
	dbPath, err := store.DBPath()
	if err != nil {
		log.Error("data dir", "err", err)
		return 1
	}
	db, err := store.Open(dbPath)
	if err != nil {
		log.Error("database", "err", err)
		return 1
	}
	defer db.Close()
	if err := store.Migrate(db, log); err != nil {
		log.Error("migrations", "err", err)
		return 1
	}
	dataDir, _ := store.DataDir()
	log.Info("database ready", "path", dbPath)

	// --- Credential vault: DPAPI-protected masterkey (locked rule 6) -------
	integrations.SetKeyProvider(vault.NewDPAPIProvider(dataDir))
	if _, err := integrations.MasterKey(); err != nil {
		log.Error("vault masterkey", "err", err)
		return 1
	}
	log.Info("vault ready (DPAPI current-user protected)", "dir", dataDir)

	// --- Session manager (auto-session; secret + admin id persist in kv) ---
	kv := store.NewKV(db)
	sessions, err := session.New(kv)
	if err != nil {
		log.Error("session manager", "err", err)
		return 1
	}

	// --- Desktop config -----------------------------------------------------
	cfg := desktopConfig(sessions.Secret(), kv)
	log.Info("desktop config ready", "environment", cfg.Environment)

	// --- SQLite stores + services (mirrors lab wiring, SQLite impls) --------
	authStore := sqlite.NewAuthStore(db)
	authSvc := auth.New(cfg.JWTSecret, authStore)
	perms := auth.NewPermissions(authStore, log)
	auditStore := sqlite.NewAuditStore(db)
	alertsSvc := alerts.NewService(sqlite.NewAlertStore(db), cfg.DedupWindow)
	incSvc := incidents.NewService(sqlite.NewIncidentStore(db))

	cfgStore := sqlite.NewIntegrationStore(db)
	vaultStore := sqlite.NewIntegrationStore(db)
	fw := integrations.NewFramework(cfgStore, vaultStore, log)
	integrations.RegisterAll(fw)
	intSvc := integrations.NewService(cfgStore, fw)

	registry := nodes.NewRegistry(&nodes.Deps{
		Notifications: sqlite.NewNotificationsStore(db),
		SimActions:    sqlite.NewSimActionsStore(db),
		Incidents:     seed.NodeIncidents{Svc: incSvc},
		Alerts:        &alertGetter{alertsSvc},
		Audit:         seed.NodeAudit{Svc: auditStore},
		Connectors:    seed.NodeConnectors{FW: fw},
	})

	eng := engine.NewEngine(sqlite.NewEngineStore(db), registry, auditStore, log, 6)
	// In-process queue (locked rule: no Redis on the desktop). Resume on
	// restart: queued executions are re-dispatched on boot; lease recovery
	// handles anything that was mid-run when the process died.
	worker := engine.NewWorker(eng, engine.NewMemoryQueue(), log)
	eng.SetEnqueuer(func(ctx context.Context, execID uuid.UUID) error {
		return worker.Enqueue(ctx, execID)
	})

	pbSvc := playbooks.NewService(sqlite.NewPlaybookStore(db), registry)
	notifySvc := notify.NewService(sqlite.NewNotifyStore(db), log)
	queries := sqlite.NewQueries(db)
	server := api.NewServer(cfg, log, queries, authSvc, perms, auditStore, alertsSvc, incSvc, pbSvc, registry, eng, worker, intSvc, fw, notifySvc)

	// --- Idempotent bootstrap (integration rows + roles/admin/demo data) ----
	if err := intSvc.SeedRows(ctx); err != nil {
		log.Error("seed integrations", "err", err)
		return 1
	}
	ingestSecret, err := kv.GetOrCreate("ingest_secret", func() (string, error) {
		return "whsec-" + randHex(32), nil
	})
	if err != nil {
		log.Error("ingest secret", "err", err)
		return 1
	}
	// Sample data is OFF by default on the desktop: a native install starts
	// clean. The Settings toggle flips the kv preference and re-runs reset.
	sampleData, _, _ := kv.Get("sample_data")
	wantSample := sampleData == "on"
	ingestSource, err := kv.GetOrCreate("ingest_source", func() (string, error) {
		return "edr", nil // the primary ingest source for the Aegis EDR
	})
	if err != nil {
		log.Error("ingest source name", "err", err)
		return 1
	}
	res, err := seed.Run(ctx, queries, log, seed.Config{
		AdminEmail: cfg.AdminEmail, AdminPassword: cfg.AdminPassword, IngestSecret: ingestSecret,
		SampleData:       wantSample,
		IngestSourceName: ingestSource,
	}, registry)
	if err != nil {
		log.Error("seed", "err", err)
		return 1
	}
	// Align the auto-session identity with the seeded admin row so claims
	// match DB rows (assignees, RBAC joins).
	if cred, err := authStore.SelectUserForLogin(ctx, res.AdminEmail); err == nil {
		sessions.SetAdmin(session.Identity{ID: cred.ID.String(), Name: cred.Name, Role: cred.Role})
		log.Info("auto-session bound to seeded admin", "admin", cred.Name)
	} else {
		log.Warn("seeded admin lookup failed; keeping generated identity", "err", err)
	}
	log.Info("seed ready", "webhook_source", res.WebhookSource)

	// --- Workers (in-process queue; no Redis) --------------------------------
	worker.Start(ctx)
	worker.RequeueQueued(ctx) // resume-on-restart: re-dispatch queued runs

	// --- Root handler: real router + unauthenticated service status ---------
	pipeName := control.DefaultPipeName
	if p := os.Getenv("SOAR_PIPE_NAME"); p != "" {
		pipeName = p // test/e2e override
	}
	ingestPort := ingest.DefaultPort
	if p := os.Getenv("SOAR_INGEST_PORT"); p != "" {
		if _, err := fmt.Sscanf(p, "%d", &ingestPort); err != nil {
			log.Warn("bad SOAR_INGEST_PORT, using default", "value", p)
			ingestPort = ingest.DefaultPort
		}
	}
	startedAt := time.Now()
	statusJSON := func() []byte {
		return status.Snapshot("SOAR", version, dbPath, dataDir, pipeName,
			fmt.Sprintf("127.0.0.1:%d", ingestPort), startedAt, true)
	}
	root := http.NewServeMux()
	root.HandleFunc("GET /api/v1/service/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(statusJSON())
	})
	root.Handle("/", server.Handler())

	// --- Control pipe (UI transport; never TCP) ------------------------------
	bridge := &control.Bridge{Handler: root, IssueToken: sessions.Mint}
	pipeLn, err := control.ListenPipe(pipeName)
	if err != nil {
		log.Error("control pipe", "err", err)
		return 1
	}
	pipeSrv := control.NewServer(pipeLn, bridge, log)
	pipeSrv.Go(ctx)
	log.Info("control pipe ready", "pipe", pipeName)

	// --- Ingest listener (loopback only; full router incl. webhooks) --------
	ingLn, err := ingest.NewListener(ingestPort, root, log)
	if err != nil {
		log.Error("ingest listener", "err", err)
		_ = pipeSrv.Close()
		return 1
	}
	ingCtx, ingCancel := context.WithCancel(ctx)
	defer ingCancel()
	ingLn.Go(ingCtx)

	// --- Wait ----------------------------------------------------------------
	<-ctx.Done()
	log.Info("shutting down")

	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ingLn.Stop(shCtx); err != nil {
		log.Warn("ingest shutdown", "err", err)
	}
	if err := pipeSrv.Close(); err != nil {
		log.Warn("pipe close", "err", err)
	}
	log.Info("stopped")
	return 0
}

// desktopConfig builds the lab Config with desktop values (no env file, no
// CORS — the UI rides the pipe).
func desktopConfig(jwtSecret string, kv *store.KV) config.Config {
	return config.Config{
		Addr:           "127.0.0.1:8080", // unused by listeners; documentation only
		Environment:    "desktop",
		DatabaseURL:    "", // SQLite owns storage
		RedisAddr:      "127.0.0.1:6379",
		JWTSecret:      jwtSecret,
		AdminEmail:     "admin@company.com",
		AdminPassword:  "", // desktop seed keeps the lab default generation
		IngestSecret:   "", // read from kv by the caller
		DedupWindow:    15 * time.Minute,
		CORSOrigins:    nil,
	}
}

func newLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

// alertGetter adapts alerts.Service to nodes.AlertService (same as lab).
type alertGetter struct{ svc *alerts.Service }

func (a *alertGetter) GetMap(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	dto, err := a.svc.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(dto)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// randHex returns n random bytes hex-encoded (ingest secret generation).
func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
