//go:build windows

// Phase 1b gate: the REAL lab router runs over the pipe on SQLite. Drives
// live routes exactly like the UI does, then pushes a signed webhook through
// the loopback listener and follows it through dedupe to playbook fanout.
package e2e

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// kvValue reads a key from the service's kv table (WAL allows a concurrent
// read-only connection while the service runs).
func kvValue(t *testing.T, dataDir, key string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "SOAR.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&v); err != nil {
		t.Fatalf("kv %s: %v", key, err)
	}
	return v
}

func getJSON(t *testing.T, pipe, path string) (int, string) {
	t.Helper()
	return pipeCall(t, pipe, "GET", path, "")
}

func TestPhase1RealRouterOverPipe(t *testing.T) {
	h := start(t)

	// --- Live routes through the real chi-less router on SQLite ---
	status, body := getJSON(t, h.pipeName, "/api/v1/alerts?limit=10")
	if status != 200 {
		t.Fatalf("alerts: %d %s", status, body)
	}
	var alerts struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(body), &alerts); err != nil || len(alerts.Items) == 0 {
		t.Fatalf("alerts body: %v (raw: %.200s)", err, body)
	}

	status, body = getJSON(t, h.pipeName, "/api/v1/playbooks")
	if status != 200 {
		t.Fatalf("playbooks: %d %s", status, body)
	}
	var playbookEnvelope map[string]any
	if err := json.Unmarshal([]byte(body), &playbookEnvelope); err != nil || len(playbookEnvelope) == 0 {
		t.Fatalf("playbooks body: %v", err)
	}

	status, body = getJSON(t, h.pipeName, "/api/v1/incidents?limit=10")
	if status != 200 {
		t.Fatalf("incidents: %d %s", status, body)
	}

	status, body = getJSON(t, h.pipeName, "/api/v1/audit?limit=5")
	if status != 200 {
		t.Fatalf("audit: %d %s", status, body)
	}

	status, body = getJSON(t, h.pipeName, "/api/v1/audit/verify")
	if status != 200 || !strings.Contains(body, `"valid":true`) {
		t.Fatalf("audit verify: %d %s", status, body)
	}

	status, body = getJSON(t, h.pipeName, "/api/v1/integrations")
	if status != 200 {
		t.Fatalf("integrations: %d %s", status, body)
	}
}

func TestPhase1WebhookIngestDedupeFanout(t *testing.T) {
	h := start(t)
	secret := kvValue(t, h.dataDir, "ingest_secret")

	payload := []byte(`{
		"kind": "detections",
		"at": "2026-12-04T12:00:00Z",
		"data": [{
			"sev": "critical",
			"hostname": "WS-01",
			"rule": {"name": "Ransomware behavior blocked", "level": 15},
			"event": {"category": "malware"},
			"ts": "2026-12-04T11:59:59Z",
			"evidence": {"file_hash": "aaaabbbbccccddddeeeeffff00001111aaaabbbbccccddddeeeeffff00001111", "src_ip": "203.0.113.7"}
		}]
	}`)

	// Bare X-Aegis-Signature scheme (the EDR's format).
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))

	client := &http.Client{Timeout: 5 * time.Second}
	post := func() (int, string) {
		req, err := http.NewRequest(http.MethodPost, h.ingest+"/api/v1/ingest/webhook/demo", strings.NewReader(string(payload)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Aegis-Signature", sig)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("ingest post: %v", err)
		}
		defer resp.Body.Close()
		buf := make([]byte, 4096)
		n, _ := resp.Body.Read(buf)
		return resp.StatusCode, string(buf[:n])
	}

	status, body := post()
	if status != http.StatusAccepted {
		t.Fatalf("signed ingest: %d %s", status, body)
	}
	if strings.Contains(body, `"deduplicated":true`) {
		t.Fatalf("first ingest must not dedupe: %s", body)
	}

	// Replay → deduped.
	status, body = post()
	if status != http.StatusAccepted || !strings.Contains(body, `"deduplicated":true`) {
		t.Fatalf("replay should dedupe: %d %s", status, body)
	}

	// Bad signature → rejected.
	req, _ := http.NewRequest(http.MethodPost, h.ingest+"/api/v1/ingest/webhook/demo", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Aegis-Signature", "deadbeef")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("bad signature: want 401, got %d", resp.StatusCode)
	}

	// Fanout: the critical detection must have matched the seeded EDR
	// containment playbook and created an alert-triggered execution.
	deadline := time.Now().Add(10 * time.Second)
	found := false
	for time.Now().Before(deadline) && !found {
		status, body = getJSON(t, h.pipeName, "/api/v1/executions?limit=50")
		if status == 200 && strings.Contains(body, `"trigger":"alert"`) {
			found = true
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !found {
		t.Fatalf("no alert-triggered execution appeared; executions: %s", body)
	}
}
