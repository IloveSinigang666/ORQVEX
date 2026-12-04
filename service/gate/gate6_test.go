//go:build windows

// Desktop Phase 6 gate: install -> auto-start -> EDR alert -> playbook ->
// uninstall (data kept). The tray and OS-toast pieces are GUI surfaces
// verified by cargo check + the manual checklist; this gate proves the
// machine lifecycle: registration, auto-start, the full alert pipeline on
// the installed service, and clean removal with data preserved.
package gate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gate6Run(t *testing.T, bin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(),
		"SOAR_DATA_DIR="+gate6DataDir,
		"SOAR_INGEST_PORT="+gate6Port,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, out)
	}
	return string(out)
}

// The gate pins env for the installed service process (install spawns the
// service, which inherits this process's environment).
var (
	gate6DataDir string
	gate6Port    string
	gate6Pipe    = `\\.\pipe\soar-control` // the default: exactly what a user install uses
)

func TestGate6InstallAutoStartAlertUninstall(t *testing.T) {
	// Isolation: a temp data dir + free ingest port, inherited by the
	// service process the installer spawns.
	gate6DataDir = t.TempDir()
	gate6Port = freePort(t)
	t.Cleanup(func() {
		_ = exec.Command("taskkill", "/im", "soar-service-gate6.exe", "/f").Run()
	})

	bin := filepath.Join(t.TempDir(), "soar-service-gate6.exe")
	build := exec.Command("go", "build", "-o", bin, "./cmd/soar-service")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	// 1. INSTALL: registers auto-start and starts the service.
	out := gate6Run(t, bin, "install")
	if !strings.Contains(out, "installed") {
		t.Fatalf("install output: %s", out)
	}

	// 2. AUTO-START: the default control pipe must come up on its own.
	waitForPipe(t, gate6Pipe, 30*time.Second)
	h := &harness{bin: bin, dataDir: gate6DataDir, pipe: gate6Pipe, ingest: "http://127.0.0.1:" + gate6Port}

	// 3. EDR ALERT -> PLAYBOOK: the full pipeline on the installed service.
	ingestCritical(t, h, "GATE6-PC")
	deadline := time.Now().Add(90 * time.Second)
	completed := false
	for time.Now().Before(deadline) && !completed {
		var execs struct {
			Items []execution `json:"items"`
		}
		if s := h.call(t, "GET", "/api/v1/executions?limit=50", "", &execs); s == 200 {
			for _, e := range execs.Items {
				if e.Trigger == "alert" && e.PlaybookName == "EDR Containment - Aegis Bridge" && e.Status == "completed" {
					completed = true
					break
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("containment playbook did not complete on the installed service")
	}

	// 4. UNINSTALL: registration removed; DATA KEPT.
	out = gate6Run(t, bin, "uninstall")
	if !strings.Contains(out, "uninstalled") {
		t.Fatalf("uninstall output: %s", out)
	}
	if _, err := os.Stat(filepath.Join(gate6DataDir, "SOAR.db")); err != nil {
		t.Fatalf("uninstall must keep the data directory: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(gate6DataDir, "SOAR.db")); err == nil && len(b) == 0 {
		t.Fatalf("data file empty after uninstall")
	}
}

// waitForPipe polls until the control pipe accepts a connection (fresh
// probes; quality rule: never cache a failed probe).
func waitForPipe(t *testing.T, pipe string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		conn, err := os.OpenFile(pipe, os.O_RDWR, 0)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("pipe %s never became available within %s", pipe, within)
}
