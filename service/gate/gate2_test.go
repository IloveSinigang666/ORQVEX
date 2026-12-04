//go:build windows

// Desktop Phase 2 gate: the engine runs on the in-process queue (no Redis).
// Mirrors backend/gate-test-phase2.ps1 against the desktop service over the
// control pipe, plus the process-kill recovery and cron scenarios.
package gate

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// kvSecret reads the ingest HMAC secret from the service's kv table.
func kvSecret(t *testing.T, dataDir string) string {
	t.Helper()
	dbPath := filepath.Join(dataDir, "SOAR.db")
	if fi, statErr := os.Stat(dbPath); statErr != nil {
		entries, _ := os.ReadDir(dataDir)
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("kv source DB missing: %v (dir has: %s)", statErr, strings.Join(names, ", "))
	} else if fi.Size() == 0 {
		t.Fatalf("kv source DB is empty")
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT value FROM kv WHERE key = 'ingest_secret'`).Scan(&v); err != nil {
		t.Fatalf("kv ingest_secret: %v", err)
	}
	return v
}

type harness struct {
	cmd      *exec.Cmd
	dataDir  string
	pipe     string
	ingest   string
	bin      string
	logs     *logBuffer
}

func startService(t *testing.T) *harness {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "soar-service-gate.exe")
	build := exec.Command("go", "build", "-o", bin, "./cmd/soar-service")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build service: %v\n%s", err, out)
	}
	h := &harness{bin: bin, logs: &logBuffer{}}
	h.dataDir = t.TempDir()
	h.pipe = fmt.Sprintf(`\\.\pipe\soar-gate-%d`, os.Getpid())
	h.ingest = "http://127.0.0.1:" + freePort(t)
	h.boot(t)
	t.Cleanup(h.stop)
	return h
}

func (h *harness) boot(t *testing.T) {
	t.Helper()
	port := strings.TrimPrefix(h.ingest, "http://127.0.0.1:")
	h.cmd = exec.Command(h.bin, "debug")
	h.cmd.Env = append(os.Environ(),
		"SOAR_DATA_DIR="+h.dataDir,
		"SOAR_PIPE_NAME="+h.pipe,
		"SOAR_INGEST_PORT="+port,
	)
	h.cmd.Stdout = h.logs
	h.cmd.Stderr = h.logs
	h.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := h.cmd.Start(); err != nil {
		t.Fatalf("start service: %v", err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := os.OpenFile(h.pipe, os.O_RDWR, 0); err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	h.stop()
	t.Fatalf("service pipe never came up; log:\n%s", h.logs.String())
}

func (h *harness) stop() {
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
		h.cmd = nil
	}
}

func (h *harness) kill() {
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
		h.cmd = nil
	}
}

type logBuffer struct {
	mu  bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) { return b.mu.Write(p) }
func (b *logBuffer) String() string              { return b.mu.String() }

// call performs one framed pipe call and decodes the JSON body into out.
func (h *harness) call(t *testing.T, method, path, body string, out any) int {
	t.Helper()
	conn := dialPipe(t, h.pipe)
	defer conn.Close()
	frame := map[string]any{"id": 1, "method": method, "path": path}
	if body != "" {
		frame["body"] = body
		frame["headers"] = map[string]string{"Content-Type": "application/json"}
	}
	raw, _ := json.Marshal(frame)
	if err := writeFrame(conn, raw); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	respRaw, err := readFrame(conn)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	var resp struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(respRaw, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out != nil && len(resp.Body) > 0 {
		if err := json.Unmarshal([]byte(resp.Body), out); err != nil {
			t.Fatalf("decode %s body: %v (raw: %.200s)", path, err, resp.Body)
		}
	}
	return resp.Status
}

func dialPipe(t *testing.T, name string) *os.File {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := os.OpenFile(name, os.O_RDWR, 0)
		if err == nil {
			return conn
		}
		if !strings.Contains(err.Error(), "busy") && !strings.Contains(err.Error(), "231") {
			t.Fatalf("dial %s: %v", name, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial %s: busy for 10s", name)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func writeFrame(f *os.File, payload []byte) error {
	var head [4]byte
	n := uint32(len(payload))
	head[0], head[1], head[2], head[3] = byte(n), byte(n>>8), byte(n>>16), byte(n>>24)
	if _, err := f.Write(head[:]); err != nil {
		return err
	}
	_, err := f.Write(payload)
	return err
}

func readFrame(f *os.File) ([]byte, error) {
	var head [4]byte
	if _, err := readFull(f, head[:]); err != nil {
		return nil, err
	}
	n := uint32(head[0]) | uint32(head[1])<<8 | uint32(head[2])<<16 | uint32(head[3])<<24
	buf := make([]byte, n)
	_, err := readFull(f, buf)
	return buf, err
}

func readFull(f *os.File, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := f.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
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

// ---- gate scenarios ----

type playbookSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Enable bool   `json:"enabled"`
}

type nodeRun struct {
	NodeKey string          `json:"nodeKey"`
	Status  string          `json:"status"`
	Attempt int             `json:"attempt"`
	Error   string          `json:"error"`
	Output  json.RawMessage `json:"output"`
}

type execution struct {
	ID           string    `json:"id"`
	Status       string    `json:"status"`
	Trigger      string    `json:"trigger"`
	DurationMs   int       `json:"durationMs"`
	NodeRuns     []nodeRun `json:"nodeRuns"`
	PlaybookID   string    `json:"playbookId"`
	PlaybookName string    `json:"playbookName"`
}

func findPlaybook(t *testing.T, h *harness, name string) playbookSummary {
	t.Helper()
	var env struct {
		Items []playbookSummary `json:"items"`
	}
	if s := h.call(t, "GET", "/api/v1/playbooks", "", &env); s != 200 {
		t.Fatalf("list playbooks: %d", s)
	}
	for _, pb := range env.Items {
		if pb.Name == name {
			return pb
		}
	}
	t.Fatalf("playbook %q not seeded", name)
	return playbookSummary{}
}

func runPlaybook(t *testing.T, h *harness, id string) execution {
	t.Helper()
	return runPlaybookWithBody(t, h, id, "{}")
}

func runPlaybookWithBody(t *testing.T, h *harness, id, body string) execution {
	t.Helper()
	var run struct {
		ExecutionID string `json:"executionId"`
	}
	if s := h.call(t, "POST", "/api/v1/playbooks/"+id+"/run", body, &run); s != 200 && s != 201 && s != 202 {
		t.Fatalf("run playbook: %d", s)
	}
	return waitTerminal(t, h, run.ExecutionID)
}

func waitTerminal(t *testing.T, h *harness, execID string) execution {
	t.Helper()
	// 150s covers the kill-recovery path: the killed run's 45s lease must
	// lapse before the 30s sweep requeues it.
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		var e execution
		if s := h.call(t, "GET", "/api/v1/executions/"+execID, "", &e); s == 200 {
			switch e.Status {
			case "completed", "failed", "cancelled", "timed_out":
				return e
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatalf("execution %s did not reach a terminal state in 90s", execID)
	return execution{}
}

func TestGate2EngineWithoutRedis(t *testing.T) {
	h := startService(t)

	// --- 1. Parallel + conditional (seeded triage playbook) ---------------
	triage := findPlaybook(t, h, "Critical SIEM Alert Triage")
	// The triage graph reads the alert from run input (lab gate parity).
	var alertsEnv struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if s := h.call(t, "GET", "/api/v1/alerts?limit=1", "", &alertsEnv); s != 200 || len(alertsEnv.Items) == 0 {
		t.Fatalf("no seeded alert to run triage against (status %d)", s)
	}
	e1 := runPlaybookWithBody(t, h, triage.ID, fmt.Sprintf(`{"alertId":%q}`, alertsEnv.Items[0].ID))
	if e1.Status != "completed" {
		t.Fatalf("triage status = %s (nodeRuns: %+v)", e1.Status, e1.NodeRuns)
	}
	parallelOK := 0
	skipped := 0
	for _, n := range e1.NodeRuns {
		if (n.NodeKey == "extract" || n.NodeKey == "sev") && n.Status == "succeeded" {
			parallelOK++
		}
		if n.Status == "skipped" {
			skipped++
		}
	}
	if parallelOK != 2 || skipped == 0 {
		t.Fatalf("parallel=%d (want 2), skipped=%d (want >0)", parallelOK, skipped)
	}

	// --- 2. Retry policy: exactly 3 attempts ------------------------------
	retryPb := findPlaybook(t, h, "Retry Policy Demo")
	e2 := runPlaybook(t, h, retryPb.ID)
	maxAttempt := 0
	for _, n := range e2.NodeRuns {
		if n.Attempt > maxAttempt {
			maxAttempt = n.Attempt
		}
	}
	if e2.Status != "failed" || maxAttempt != 3 {
		t.Fatalf("retry: status=%s maxAttempt=%d (want failed/3)", e2.Status, maxAttempt)
	}

	// --- 3. Cancellation ----------------------------------------------------
	recovery := findPlaybook(t, h, "Worker Recovery Drill")
	var run3 struct {
		ExecutionID string `json:"executionId"`
	}
	h.call(t, "POST", "/api/v1/playbooks/"+recovery.ID+"/run", "{}", &run3)
	time.Sleep(1200 * time.Millisecond) // let it enter the delay node
	if s := h.call(t, "POST", "/api/v1/executions/"+run3.ExecutionID+"/cancel", "{}", nil); s != 200 {
		t.Fatalf("cancel: %d", s)
	}
	e3 := waitTerminal(t, h, run3.ExecutionID)
	if e3.Status != "cancelled" {
		t.Fatalf("cancel: status = %s", e3.Status)
	}

	// --- 4. Kill mid-run -> restart -> lease recovery -----------------------
	var run4 struct {
		ExecutionID string `json:"executionId"`
	}
	h.call(t, "POST", "/api/v1/playbooks/"+recovery.ID+"/run", "{}", &run4)
	time.Sleep(1500 * time.Millisecond) // mid-delay node
	h.kill()
	h.boot(t)

	// Lease sweep requeues within ~30s; wait for terminal state.
	e4 := waitTerminal(t, h, run4.ExecutionID)
	if e4.Status != "completed" {
		t.Fatalf("recovery: status = %s (nodeRuns: %+v)", e4.Status, e4.NodeRuns)
	}
	seen := map[string]int{}
	for _, n := range e4.NodeRuns {
		if n.Status == "succeeded" {
			seen[n.NodeKey]++
		}
	}
	for key, count := range seen {
		if count > 1 {
			t.Fatalf("duplicate side effect: node %q succeeded %d times", key, count)
		}
	}
	interrupted := 0
	for _, n := range e4.NodeRuns {
		if n.Attempt > 1 {
			interrupted++
		}
	}
	if interrupted == 0 {
		t.Fatalf("recovery drill should resume at attempt+1 for the interrupted node")
	}

	// --- 5. Cron fires on schedule -----------------------------------------
	var job struct {
		ID string `json:"id"`
	}
	cronBody := fmt.Sprintf(`{"name":"gate2-cron-%d","playbookId":"%s","cron":"* * * * *"}`, time.Now().UnixNano(), triage.ID)
	if s := h.call(t, "POST", "/api/v1/jobs", cronBody, &job); s != 200 && s != 201 {
		t.Fatalf("create job: %d", s)
	}
	cronFired := false
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) && !cronFired {
		var execs struct {
			Items []execution `json:"items"`
		}
		if s := h.call(t, "GET", "/api/v1/executions?limit=50", "", &execs); s == 200 {
			for _, e := range execs.Items {
				if e.Trigger == "schedule" {
					cronFired = true
					break
				}
			}
		}
		time.Sleep(2 * time.Second)
	}
	if !cronFired {
		t.Fatalf("scheduled job never fired within 3 minutes")
	}
}

func TestGate2AlertFanoutCompletes(t *testing.T) {
	h := startService(t)

	// Ingest a critical detection through the loopback listener; the seeded
	// containment playbook must run to completion via the in-process queue.
	payload := `{"kind":"detections","data":[{"sev":"critical","hostname":"GATE-WS","rule":{"name":"C2 beacon detected","level":15},"event":{"category":"intrusion"},"ts":"2026-12-04T12:00:00Z"}]}`
	mac := hmac.New(sha256.New, []byte(kvSecret(t, h.dataDir)))
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest("POST", h.ingest+"/api/v1/ingest/webhook/demo", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Aegis-Signature", sig)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatalf("ingest: %d", resp.StatusCode)
	}

	// The fanout execution must reach a terminal state (queued -> running ->
	// completed) with the in-process queue driving it.
	var execs struct {
		Items []execution `json:"items"`
	}
	deadline := time.Now().Add(90 * time.Second)
	lastStatus := "(none)"
	for time.Now().Before(deadline) {
		if s := h.call(t, "GET", "/api/v1/executions?limit=50", "", &execs); s == 200 {
			for _, e := range execs.Items {
				if e.Trigger == "alert" {
					lastStatus = e.Status
					switch e.Status {
					case "completed":
						return
					case "failed", "cancelled", "timed_out":
						t.Fatalf("fanout execution ended %s: %+v", e.Status, e)
					}
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("alert-triggered execution never reached a terminal state in 90s (last status: %s)", lastStatus)
}
