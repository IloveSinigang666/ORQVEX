//go:build windows

// Desktop Phase 3 gate: EDR detection -> SOAR alert -> containment playbook
// -> EDR action proposed. Drives the full chain over the loopback ingest
// listener with the bare X-Aegis-Signature scheme, then inspects the
// execution's edr.isolate_host node output. Fixture-mode connectors return
// a proposal (status pending_approval) — the same shape the live EDR
// answers with once a service token is configured.
package gate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGate3EDRDetectionToContainmentProposal(t *testing.T) {
	h := startService(t)

	// 1. Aegis EDR posts a critical detection (bare signature scheme).
	payload := `{"kind":"detections","data":[{"sev":"critical","hostname":"LAB-PC-01","rule":{"name":"Lateral movement detected","level":15},"event":{"category":"intrusion"},"mitre":"T1021","ts":"2026-12-05T10:00:00Z","evidence":{"src_ip":"198.51.100.23","file_hash":"1111222233334444555566667777888811112222333344445555666677778888"}}]}`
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
	var ing struct {
		AlertID     string `json:"alertId"`
		Deduplicated bool  `json:"deduplicated"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ing); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 202 || ing.Deduplicated {
		t.Fatalf("ingest: %d %v", resp.StatusCode, ing)
	}

	// 2. The containment playbook must run to completion via fanout.
	var execs struct {
		Items []execution `json:"items"`
	}
	var containment execution
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) && containment.ID == "" {
		if s := h.call(t, "GET", "/api/v1/executions?limit=50", "", &execs); s == 200 {
			for _, e := range execs.Items {
				if e.Trigger == "alert" && e.PlaybookName == "EDR Containment - Aegis Bridge" {
					containment = e
					break
				}
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	if containment.ID == "" {
		t.Fatalf("containment playbook never ran")
	}
	containment = waitTerminal(t, h, containment.ID)
	if containment.Status != "completed" {
		t.Fatalf("containment status = %s", containment.Status)
	}

	// 3. The edr.isolate_host node (key `edr`) must have proposed the action:
	// succeeded, with a pending_approval proposal in its output (fixture and
	// live shapes agree — the EDR keeps its approve-first policy).
	proposed := false
	for _, n := range containment.NodeRuns {
		if n.NodeKey == "edr" && n.Status == "succeeded" {
			out := strings.ToLower(string(n.Output))
			if strings.Contains(out, "pending_approval") || strings.Contains(out, "proposed") {
				proposed = true
			} else {
				t.Fatalf("edr node succeeded but output lacks a proposal: %s", n.Output)
			}
		}
	}
	if !proposed {
		t.Fatalf("edr proposal node did not succeed (nodeRuns: %+v)", containment.NodeRuns)
	}

	// 4. Verify the proposal payload through the connector directly: run the
	// aegis-edr connector test endpoint (fixture mode) — confirms the
	// integration is wired and healthy on the desktop.
	var testRes struct {
		Status string `json:"status"`
	}
	if s := h.call(t, "POST", "/api/v1/integrations/aegis-edr/test", "{}", &testRes); s != 200 {
		t.Fatalf("connector test: %d", s)
	}
	if testRes.Status != "healthy" {
		t.Fatalf("aegis-edr connector health = %s (want healthy in fixture mode)", testRes.Status)
	}
}
