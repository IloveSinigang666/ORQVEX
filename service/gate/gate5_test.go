//go:build windows

// Desktop Phase 5 gate: REAL connector side effects + approval flow.
//
//  1. A credential is stored through the API — the secret is AES-256-GCM
//     encrypted under the DPAPI-protected masterkey (never at rest in the
//     plaintext, never in the DB unencrypted).
//  2. The aegis-edr connector is switched to LIVE mode against a local
//     fake-EDR HTTP server; its TestConnection and the containment
//     playbook's isolate_host produce REAL HTTP calls that carry the
//     DPAPI-decrypted bearer — proving the vault decrypt path end to end.
//  3. An approval-gated playbook pauses at waiting_approval, the decision
//     API resumes it to completion, and the rejection path cancels.
package gate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeEDR struct {
	mu        sync.Mutex
	bearers   []string // Authorization headers received on /api/endpoints
	responses []map[string]any
}

func (f *fakeEDR) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/endpoints", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.bearers = append(f.bearers, r.Header.Get("Authorization"))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{
				"id":       "ep-1",
				"hostname": "LAB-PC-01",
				"status":   "healthy",
			}},
		})
	})
	mux.HandleFunc("POST /api/responses", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.responses = append(f.responses, body)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseId": "resp-1", "status": "pending_approval", "kind": body["kind"],
		})
	})
	return mux
}

func TestGate5RealActionsAndApproval(t *testing.T) {
	h := startService(t)

	// Local fake EDR — the connector's real outbound HTTP lands here.
	edr := &fakeEDR{}
	edrSrv := &http.Server{Handler: edr.handler(), Addr: "127.0.0.1:0"}
	ln := listen(t, edrSrv)
	go func() { _ = edrSrv.Serve(ln) }()
	t.Cleanup(func() { _ = edrSrv.Close() })
	baseURL := "http://" + ln.Addr().String()

	// --- 1. Store a credential (DPAPI-encrypted at rest) -------------------
	var cred struct {
		ID     string `json:"id"`
		Masked string `json:"masked"`
	}
	credBody := `{"name":"gate5-edr-token","type":"token","secret":"gate5-service-token-abcdef"}`
	if s := h.call(t, "POST", "/api/v1/credentials", credBody, &cred); s != 200 && s != 201 {
		t.Fatalf("create credential: %d", s)
	}
	if cred.Masked == "" || strings.Contains(cred.Masked, "gate5-service-token-abcdef") {
		t.Fatalf("credential must be masked, got %q", cred.Masked)
	}

	// --- 2. Live mode: aegis-edr -> fake EDR, credential wired --------------
	cfgBody := fmt.Sprintf(`{"mode":"live","enabled":true,"baseUrl":%q,"credentialId":%q}`, baseURL, cred.ID)
	if s := h.call(t, "PATCH", "/api/v1/integrations/aegis-edr", cfgBody, nil); s != 200 {
		t.Fatalf("configure integration: %d", s)
	}

	// TestConnection performs a REAL live call (GET /api/endpoints with the
	// DPAPI-decrypted bearer). The fake EDR records the Authorization header.
	var testRes struct {
		Status string `json:"status"`
	}
	if s := h.call(t, "POST", "/api/v1/integrations/aegis-edr/test", "{}", &testRes); s != 200 {
		t.Fatalf("connector test: %d", s)
	}
	if testRes.Status != "healthy" {
		t.Fatalf("live connector health = %s", testRes.Status)
	}
	edr.mu.Lock()
	gotBearer := len(edr.bearers) > 0 && edr.bearers[0] == "Bearer gate5-service-token-abcdef"
	edr.mu.Unlock()
	if !gotBearer {
		t.Fatalf("live call did not carry the DPAPI-decrypted credential (seen: %v)", edr.bearers)
	}

	// --- 3. Real side effect: containment playbook isolate_host ------------
	ingestCritical(t, h, "LAB-PC-01")
	var containment execution
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) && containment.ID == "" {
		var execs struct {
			Items []execution `json:"items"`
		}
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
		var detail struct {
			NodeRuns []nodeRun `json:"nodeRuns"`
		}
		h.call(t, "GET", "/api/v1/executions/"+containment.ID, "", &detail)
		for _, n := range detail.NodeRuns {
			if n.Error != "" {
				t.Logf("node %s failed: %s", n.NodeKey, n.Error)
			}
		}
		t.Fatalf("containment status = %s", containment.Status)
	}
	edr.mu.Lock()
	isolated := len(edr.responses) > 0 && edr.responses[0]["kind"] == "isolate"
	edr.mu.Unlock()
	if !isolated {
		t.Fatalf("no real isolate_host side effect reached the EDR (responses: %v)", edr.responses)
	}

	// --- 4. Approval flow: pause -> decide -> resume ------------------------
	approvalPb := findPlaybook(t, h, "Endpoint Isolation - Approval Required")
	var run struct {
		ExecutionID string `json:"executionId"`
	}
	if s := h.call(t, "POST", "/api/v1/playbooks/"+approvalPb.ID+"/run", "{}", &run); s != 200 && s != 202 {
		t.Fatalf("run approval playbook: %d", s)
	}

	// Wait for the parked run + the pending approval. NOTE: the seeder may
	// have its own demo approval — match on OUR execution id.
	var approvals struct {
		Items []struct {
			ID          string `json:"id"`
			State       string `json:"state"`
			Action      string `json:"action"`
			ExecutionID string `json:"executionId"`
		} `json:"items"`
	}
	approvalID := ""
	deadline = time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) && approvalID == "" {
		if s := h.call(t, "GET", "/api/v1/approvals?state=pending", "", &approvals); s == 200 {
			for _, a := range approvals.Items {
				if a.State == "pending" && a.ExecutionID == run.ExecutionID {
					approvalID = a.ID
					break
				}
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	if approvalID == "" {
		t.Fatalf("execution never paused for approval")
	}
	if s := h.call(t, "GET", "/api/v1/executions/"+run.ExecutionID, "", new(execution)); s != 200 {
		t.Fatalf("execution read: %d", s)
	}

	// Approve -> run resumes to completion.
	decideBody := `{"decision":"approved","comment":"gate5: approved for real-action verification"}`
	if s := h.call(t, "POST", "/api/v1/approvals/"+approvalID+"/decide", decideBody, nil); s != 200 {
		t.Fatalf("decide: %d", s)
	}
	var e execution
	deadline = time.Now().Add(90 * time.Second)
	lastState := "(unreadable)"
	for time.Now().Before(deadline) {
		if s := h.call(t, "GET", "/api/v1/executions/"+run.ExecutionID, "", &e); s == 200 {
			lastState = e.Status
			switch e.Status {
			case "completed", "failed", "cancelled", "timed_out":
				goto done
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if true {
		var detail struct {
			Status   string    `json:"status"`
			NodeRuns []nodeRun `json:"nodeRuns"`
		}
		h.call(t, "GET", "/api/v1/executions/"+run.ExecutionID, "", &detail)
		for _, n := range detail.NodeRuns {
			t.Logf("node %s: %s (attempt %d) err=%q out=%.120s", n.NodeKey, n.Status, n.Attempt, n.Error, n.Output)
		}
		var allApprovals struct {
			Items []struct {
				ID    string `json:"id"`
				State string `json:"state"`
			} `json:"items"`
		}
		if s := h.call(t, "GET", "/api/v1/approvals?state=all", "", &allApprovals); s == 200 {
			for _, a := range allApprovals.Items {
				t.Logf("approval %s: %s", a.ID, a.State)
			}
		}
		t.Fatalf("approved run never reached terminal state; list status %s, detail %s", lastState, detail.Status)
	}
done:
	if e.Status != "completed" {
		t.Fatalf("approved run ended %s (nodeRuns: %+v)", e.Status, e.NodeRuns)
	}

	// Rejection path: a second run parks, reject cancels it.
	var run2 struct {
		ExecutionID string `json:"executionId"`
	}
	h.call(t, "POST", "/api/v1/playbooks/"+approvalPb.ID+"/run", "{}", &run2)
	deadline = time.Now().Add(60 * time.Second)
	rejectID := ""
	for time.Now().Before(deadline) && rejectID == "" {
		if s := h.call(t, "GET", "/api/v1/approvals?state=pending", "", &approvals); s == 200 {
			for _, a := range approvals.Items {
				if a.State == "pending" && a.ExecutionID == run2.ExecutionID {
					rejectID = a.ID
					break
				}
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	if rejectID == "" {
		t.Fatalf("second run never parked for approval")
	}
	if s := h.call(t, "POST", "/api/v1/approvals/"+rejectID+"/decide", `{"decision":"rejected","comment":"gate5: rejection path"}`, nil); s != 200 {
		t.Fatalf("reject: %d", s)
	}
	e = waitTerminal(t, h, run2.ExecutionID)
	if e.Status != "cancelled" {
		t.Fatalf("rejected run ended %s, want cancelled", e.Status)
	}
}

// listen binds the server's addr (port 0 -> ephemeral) and returns the ln.
func listen(t *testing.T, srv *http.Server) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// ingestCritical posts a critical detection for hostname through the
// loopback ingest listener with the bare X-Aegis-Signature scheme.
func ingestCritical(t *testing.T, h *harness, hostname string) {
	t.Helper()
	payload := fmt.Sprintf(`{"kind":"detections","data":[{"sev":"critical","hostname":%q,"rule":{"name":"Gate5 detection","level":15},"event":{"category":"intrusion"},"ts":"2026-12-05T10:00:00Z"}]}`, hostname)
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
	defer resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatalf("ingest: %d", resp.StatusCode)
	}
}
