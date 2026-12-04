// soar-service — the SOAR desktop background service (Phase 0 vertical slice).
//
// Boot: logger → SQLite (%ProgramData%\SOAR\SOAR.db, WAL) → session manager
// → control pipe (\\.\pipe\soar-control, framed JSON HTTP tunnel) →
// loopback-only ingest listener (127.0.0.1:8080).
//
// Subcommands: run (default) · debug (foreground + debug logs).
// install|uninstall arrive with Phase 6.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"soar/service/internal/api"
	"soar/service/internal/control"
	"soar/service/internal/ingest"
	"soar/service/internal/session"
	"soar/service/internal/status"
	"soar/service/internal/store"
)

const (
	version    = "0.1.0-phase0"
	defaultLog = slog.LevelInfo
)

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
	default:
		fmt.Fprintf(os.Stderr, "soar-service: unknown command %q (run|debug)\n", cmd)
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

	// --- Session (auto-session, no login screen) ---------------------------
	sessions, err := session.New(store.NewKV(db))
	if err != nil {
		log.Error("session manager", "err", err)
		return 1
	}
	log.Info("auto-session ready", "admin", sessions.Admin().Name, "role", sessions.Admin().Role)

	// --- Status ------------------------------------------------------------
	startedAt := time.Now()
	pipeName := control.DefaultPipeName
	if p := os.Getenv("SOAR_PIPE_NAME"); p != "" {
		pipeName = p // test/e2e override; production keeps the default
	}
	ingestPort := ingest.DefaultPort
	if p := os.Getenv("SOAR_INGEST_PORT"); p != "" {
		if _, err := fmt.Sscanf(p, "%d", &ingestPort); err != nil {
			log.Warn("bad SOAR_INGEST_PORT, using default", "value", p)
			ingestPort = ingest.DefaultPort
		}
	}
	statusJSON := func() []byte {
		return status.Snapshot("SOAR", version, dbPath, dataDir, pipeName, fmt.Sprintf("127.0.0.1:%d", ingestPort), startedAt, true)
	}

	// --- Control pipe (UI transport; never TCP) ----------------------------
	slice := api.Handler(api.Deps{
		Session:    sessions,
		StatusJSON: statusJSON,
		Log:        log,
	})
	bridge := &control.Bridge{Handler: slice, IssueToken: sessions.Mint}

	pipeLn, err := control.ListenPipe(pipeName)
	if err != nil {
		log.Error("control pipe", "err", err)
		return 1
	}
	pipeSrv := control.NewServer(pipeLn, bridge, log)
	pipeSrv.Go(ctx)
	log.Info("control pipe ready", "pipe", pipeName)

	// --- Ingest listener (loopback only) ------------------------------------
	ingLn, err := ingest.NewListener(ingestPort, ingest.Handler(func() any {
		return json.RawMessage(statusJSON())
	}), log)
	if err != nil {
		log.Error("ingest listener", "err", err)
		_ = pipeSrv.Close()
		return 1
	}
	ingCtx, ingCancel := context.WithCancel(ctx)
	defer ingCancel()
	ingLn.Go(ingCtx)

	// --- Wait ---------------------------------------------------------------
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

func newLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}
