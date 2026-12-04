//go:build windows

// Package e2e boots the full service stack (Phase 0 slice) in a temp data
// dir and drives it exactly like the Tauri shell does: framed calls over
// the real named pipe. The gate also asserts the no-TCP rule: the control
// surface is a named pipe, and the ingest listener is loopback-bound.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"soar/service/internal/control"
)

type harness struct {
	cmd      *exec.Cmd
	dataDir  string
	pipeName string
	ingest   string // http://127.0.0.1:<port>
}

// start boots the service binary with SOAR_DATA_DIR pointed at a temp dir
// and an ephemeral ingest port.
func start(t *testing.T) *harness {
	t.Helper()

	bin := buildService(t)
	dataDir := t.TempDir()
	pipe := fmt.Sprintf(`\\.\pipe\soar-e2e-%d`, os.Getpid())

	// Port 0 would be nicest, but the service reads SOAR_INGEST_PORT as an
	// int; pick a random high port and verify by dialing.
	port := freePort(t)

	cmd := exec.Command(bin, "debug")
	cmd.Env = append(os.Environ(),
		"SOAR_DATA_DIR="+dataDir,
		"SOAR_INGEST_PORT="+port,
		"SOAR_PIPE_NAME="+pipe,
	)
	var logs syncBuffer
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start service: %v", err)
	}
	h := &harness{cmd: cmd, dataDir: dataDir, pipeName: pipe, ingest: "http://127.0.0.1:" + port}
	t.Cleanup(h.stop)

	// Wait for the pipe (fresh probes, no caching — quality rule).
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = conn.Close()
			return h
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	t.Fatalf("service pipe never became available; service log:\n%s", logs.String())
	return nil
}

// syncBuffer collects subprocess output for failure diagnostics.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (h *harness) stop() {
	if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
	}
}

func buildService(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "soar-service.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/soar-service")
	cmd.Dir = ".."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build soar-service: %v\n%s", err, out)
	}
	return bin
}

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}

// dialBusy opens the pipe with ERROR_PIPE_BUSY retry — mirrors the Tauri client.
func dialBusy(t *testing.T, name string) *os.File {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := os.OpenFile(name, os.O_RDWR, 0)
		if err == nil {
			return conn
		}
		if !strings.Contains(err.Error(), "busy") && !strings.Contains(err.Error(), "231") {
			t.Fatalf("dial %s: %v", name, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial %s: still busy after 5s: %v", name, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// pipeCall performs one framed call over the real control pipe.
func pipeCall(t *testing.T, pipe, method, path, body string) (int, string) {
	t.Helper()
	conn := dialBusy(t, pipe)
	defer conn.Close()

	frame := map[string]any{"id": 1, "method": method, "path": path}
	if body != "" {
		frame["body"] = body
		frame["headers"] = map[string]string{"Content-Type": "application/json"}
	}
	raw, _ := json.Marshal(frame)
	if err := control.WriteFrame(conn, raw); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	resp, err := control.ReadFrame(conn, control.MaxFrameSize)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	var m struct {
		ID     uint64 `json:"id"`
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("decode response: %v\nraw: %s", err, resp)
	}
	return m.Status, m.Body
}

func TestPhase0VerticalSlice(t *testing.T) {
	h := start(t)

	// 1. Health over the pipe.
	status, body := pipeCall(t, h.pipeName, "GET", "/api/v1/health", "")
	if status != 200 || !strings.Contains(body, `"ok"`) {
		t.Fatalf("health over pipe: %d %s", status, body)
	}

	// 2. Auto-session: /auth/me must work with the injected token only —
	// the caller sends NO Authorization header.
	status, body = pipeCall(t, h.pipeName, "GET", "/api/v1/auth/me", "")
	if status != 200 {
		t.Fatalf("auth/me over pipe: %d %s", status, body)
	}
	var me map[string]string
	if err := json.Unmarshal([]byte(body), &me); err != nil {
		t.Fatalf("auth/me body: %v", err)
	}
	if me["role"] != "admin" || me["name"] != "Administrator" {
		t.Fatalf("auth/me = %v", me)
	}

	// 3. Service status payload.
	status, body = pipeCall(t, h.pipeName, "GET", "/api/v1/service/status", "")
	if status != 200 {
		t.Fatalf("service status over pipe: %d %s", status, body)
	}
	var svc struct {
		Name       string `json:"name"`
		Ready      bool   `json:"ready"`
		PipeName   string `json:"pipeName"`
		IngestAddr string `json:"ingestAddr"`
	}
	if err := json.Unmarshal([]byte(body), &svc); err != nil {
		t.Fatalf("status body: %v", err)
	}
	if !svc.Ready || svc.Name != "SOAR" {
		t.Fatalf("status = %+v", svc)
	}

	// 4. Database exists at the expected location.
	if _, err := os.Stat(filepath.Join(h.dataDir, "SOAR.db")); err != nil {
		t.Fatalf("SOAR.db missing: %v", err)
	}
}

func TestIngestListenerIsLoopbackOnly(t *testing.T) {
	h := start(t)

	// The status payload advertises the ingest address.
	_, body := pipeCall(t, h.pipeName, "GET", "/api/v1/service/status", "")
	var svc struct {
		IngestAddr string `json:"ingestAddr"`
	}
	if err := json.Unmarshal([]byte(body), &svc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(svc.IngestAddr, "127.0.0.1:") {
		t.Fatalf("ingest addr is not loopback: %q", svc.IngestAddr)
	}

	// Reachable on loopback…
	resp, err := http.Get("http://" + svc.IngestAddr + "/api/v1/health")
	if err != nil {
		t.Fatalf("loopback health: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	// …and the bind is 127.0.0.1, never 0.0.0.0 (netstat check: inspect
	// the LOCAL ADDRESS column only — the remote column is 0.0.0.0:0 for
	// every listening socket).
	out, err := exec.Command("cmd", "/c", "netstat", "-ano", "-p", "tcp").CombinedOutput()
	if err != nil {
		t.Skipf("netstat unavailable: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[3] != "LISTENING" {
			continue
		}
		local := fields[1]
		host, port, err := net.SplitHostPort(local)
		if err != nil || port != listenPort(svc.IngestAddr) {
			continue
		}
		ip := net.ParseIP(host)
		if ip != nil && !ip.IsLoopback() {
			t.Fatalf("non-loopback bind detected: %s", strings.TrimSpace(line))
		}
	}
}

func listenPort(addr string) string {
	_, port, _ := net.SplitHostPort(addr)
	return port
}
