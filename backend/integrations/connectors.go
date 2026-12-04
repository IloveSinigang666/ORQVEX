// Concrete connectors. Fixture mode is deterministic (seeded by input), so
// demos, tests and CI never touch live systems; live mode activates per
// integration when a credential is stored in the vault.
package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

func verdictFromScore(score int) string {
	switch {
	case score >= 75:
		return "malicious"
	case score >= 25:
		return "suspicious"
	default:
		return "benign"
	}
}

func registerAll(f *Framework) {
	// ---- Threat intelligence ----
	f.Register(&Connector{
		Key: "abuseipdb", Category: "tip",
		Actions: []string{"lookup_ip"},
		Fixture: func(action string, p map[string]any) map[string]any {
			ip := fmt.Sprintf("%v", p["ip"])
			score := deterministicSeed("abuseipdb", ip) % 100
			reports := deterministicSeed("abuseipdb-reports", ip) % 480 + 3
			return map[string]any{
				"ip": ip, "score": score, "reports": reports,
				"verdict":   verdictFromScore(score),
				"usageType": []string{"dataCenter", "isp", "commercial", "residential"}[deterministicSeed("abuseipdb-usage", ip)%4],
				"source":    "abuseipdb (fixture)",
			}
		},
		CacheTTL: func(string) time.Duration { return 12 * time.Hour },
	})
	f.Register(&Connector{
		Key: "virustotal", Category: "tip",
		Actions: []string{"lookup"},
		Fixture: func(action string, p map[string]any) map[string]any {
			ind := fmt.Sprintf("%v", p["indicator"])
			detections := deterministicSeed("vt", ind) % 70
			total := 70
			verdict := "benign"
			if detections >= 20 {
				verdict = "malicious"
			} else if detections >= 3 {
				verdict = "suspicious"
			}
			return map[string]any{
				"indicator": ind, "detections": detections, "total": total,
				"verdict": verdict, "source": "virustotal (fixture)",
			}
		},
		CacheTTL: func(string) time.Duration { return 12 * time.Hour },
	})
	f.Register(&Connector{
		Key: "otx", Category: "tip",
		Actions: []string{"lookup"},
		Fixture: func(action string, p map[string]any) map[string]any {
			ind := fmt.Sprintf("%v", p["indicator"])
			pulses := deterministicSeed("otx", ind) % 9
			return map[string]any{
				"indicator": ind, "pulses": pulses,
				"verdict": map[bool]string{true: "malicious", false: "unknown"}[pulses > 4],
				"source":  "alienvault otx (fixture)",
			}
		},
		CacheTTL: func(string) time.Duration { return 12 * time.Hour },
	})
	f.Register(&Connector{
		Key: "threatfox", Category: "tip",
		Actions: []string{"lookup"},
		Fixture: func(action string, p map[string]any) map[string]any {
			ind := fmt.Sprintf("%v", p["indicator"])
			iocs := deterministicSeed("threatfox", ind) % 4
			return map[string]any{
				"indicator": ind, "iocs": iocs,
				"verdict": map[bool]string{true: "malicious", false: "unknown"}[iocs > 0],
				"source":  "threatfox (fixture)",
			}
		},
		CacheTTL: func(string) time.Duration { return 12 * time.Hour },
	})
	f.Register(&Connector{
		Key: "misp", Category: "tip",
		Actions: []string{"lookup"},
		Fixture: func(action string, p map[string]any) map[string]any {
			ind := fmt.Sprintf("%v", p["indicator"])
			events := deterministicSeed("misp", ind) % 5
			return map[string]any{
				"indicator": ind, "events": events,
				"verdict": map[bool]string{true: "malicious", false: "unknown"}[events > 1],
				"source":  "misp (fixture)",
			}
		},
		CacheTTL: func(string) time.Duration { return 12 * time.Hour },
	})

	// ---- Data collection ----
	f.Register(&Connector{
		Key: "wazuh-siem", Category: "siem",
		Actions: []string{"search"},
		Fixture: func(action string, p map[string]any) map[string]any {
			q := fmt.Sprintf("%v", p["query"])
			count := deterministicSeed("siem", q) % 40 + 3
			events := make([]map[string]any, 0, 3)
			for i := 0; i < 3; i++ {
				events = append(events, map[string]any{
					"ts":      time.Now().UTC().Add(-time.Duration(i) * time.Hour).Format(time.RFC3339),
					"rule":    fmt.Sprintf("synthetic rule %d", deterministicSeed("siem-rule", q, fmt.Sprint(i))%900+100),
					"level":   deterministicSeed("siem-level", q, fmt.Sprint(i))%10 + 3,
					"summary": fmt.Sprintf("related synthetic event %d for %s", i+1, truncate(q, 40)),
				})
			}
			return map[string]any{"count": count, "results": events, "source": "wazuh siem (fixture)"}
		},
		CacheTTL: func(action string) time.Duration {
			if action == "search" {
				return 5 * time.Minute
			}
			return 0
		},
	})
	f.Register(&Connector{
		Key: "crowdstrike-edr", Category: "edr",
		Actions: []string{"asset", "detections"},
		Fixture: func(action string, p map[string]any) map[string]any {
			asset := fmt.Sprintf("%v", p["asset"])
			return map[string]any{
				"asset": asset,
				"os":    []string{"Windows 11 23H2", "Ubuntu 22.04 LTS", "Windows Server 2022"}[deterministicSeed("edr-os", asset)%3],
				"agentStatus": []string{"normal", "normal", "contained"}[deterministicSeed("edr-status", asset)%3],
				"detections":  deterministicSeed("edr-det", asset) % 4,
				"source":      "crowdstrike edr (fixture)",
			}
		},
		CacheTTL: func(action string) time.Duration { return 10 * time.Minute },
	})

	// ---- Notifications (fixture records delivery; live posts to webhook) ----
	f.Register(&Connector{
		Key: "slack", Category: "notify",
		Actions: []string{"post"},
		Fixture: func(action string, p map[string]any) map[string]any {
			channel := fmt.Sprintf("%v", p["channel"])
			return map[string]any{
				"delivered": true, "channel": channel,
				"messageId": fmt.Sprintf("fx-%d", deterministicSeed("slack", channel, fmt.Sprint(p["message"]))),
				"source":    "slack (fixture)",
			}
		},
		ExecuteLive: func(ctx context.Context, action string, p map[string]any, secret, baseURL string) (map[string]any, error) {
			return nil, fmt.Errorf("slack live webhook posting lands with the Phase 5 notification service")
		},
		// Never cache notification sends - a repeat must really re-send.
		CacheTTL: func(string) time.Duration { return 0 },
	})
	f.Register(&Connector{
		Key: "smtp-email", Category: "notify",
		Actions: []string{"send"},
		Fixture: func(action string, p map[string]any) map[string]any {
			to := fmt.Sprintf("%v", p["to"])
			return map[string]any{
				"delivered": true, "to": to,
				"messageId": fmt.Sprintf("fx-%d", deterministicSeed("smtp", to, fmt.Sprint(p["subject"]))),
				"source":    "smtp (fixture)",
			}
		},
		ExecuteLive: func(ctx context.Context, action string, p map[string]any, secret, baseURL string) (map[string]any, error) {
			return sendSMTP(ctx, baseURL, secret, p)
		},
		CacheTTL: func(string) time.Duration { return 0 },
	})

	// ---- Discord (live posts to a Discord webhook URL from Base URL) ----
	f.Register(&Connector{
		Key: "discord", Category: "notify",
		Actions:            []string{"post"},
		LiveNoCredentialOK: true, // the webhook URL carries its own auth token
		Fixture: func(action string, p map[string]any) map[string]any {
			return map[string]any{
				"delivered": true,
				"messageId": fmt.Sprintf("fx-%d", deterministicSeed("discord", fmt.Sprint(p["title"]), fmt.Sprint(p["message"]))),
				"source":    "discord (fixture)",
			}
		},
		ExecuteLive: func(ctx context.Context, action string, p map[string]any, secret, baseURL string) (map[string]any, error) {
			return postDiscord(ctx, baseURL, p)
		},
		CacheTTL: func(string) time.Duration { return 0 },
	})
}

// RegisterAll wires every built-in connector into the framework.
func RegisterAll(f *Framework) {
	registerAll(f)
	registerAegisEDR(f)
}

// postDiscord delivers a message (or embed) to a Discord webhook. Base URL on
// the integration row is the full webhook URL (https://discord.com/api/webhooks/<id>/<token>).
func postDiscord(ctx context.Context, baseURL string, p map[string]any) (map[string]any, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("discord: no webhook URL set - paste it as the integration Base URL")
	}
	message := paramString(p, "message")
	title := paramString(p, "title")
	payload := map[string]any{"content": message}
	if title != "" {
		payload = map[string]any{"embeds": []map[string]any{{
			"title":       title,
			"description": message,
		}}}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(baseURL), bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("discord post: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return nil, fmt.Errorf("discord webhook: HTTP %d: %s", resp.StatusCode, truncate(string(data), 120))
	}
	return map[string]any{"delivered": true, "source": "discord (live)"}, nil
}

// aegisClient talks to the Aegis EDR API (the native Windows app's embedded
// server). The vault credential is either "email:password" (JWT fetched via
// POST /api/auth/login, cached for 50 minutes) or a bare API token issued in
// the EDR's settings — used directly as the bearer, no login round-trip.
// baseURL comes from the integration row (set per environment on the
// Integrations page - the EDR is not bound to a fixed host/port).
type aegisClient struct {
	mu    sync.Mutex
	token string
	exp   time.Time
}

func (c *aegisClient) jwt(ctx context.Context, baseURL, secret string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.exp) {
		return c.token, nil
	}
	// Bare token credential (service token): used directly, never expired
	// by this client — the EDR revokes/rotates it in its settings.
	if !strings.Contains(secret, ":") {
		if strings.TrimSpace(secret) == "" {
			return "", fmt.Errorf("aegis-edr credential is empty")
		}
		c.token, c.exp = strings.TrimSpace(secret), time.Now().Add(50*time.Minute)
		return c.token, nil
	}
	email, pass, ok := strings.Cut(secret, ":")
	if !ok || email == "" || pass == "" {
		return "", fmt.Errorf("aegis-edr credential must be email:password or a bare API token")
	}
	body, _ := json.Marshal(map[string]string{"email": email, "password": pass})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	var login struct {
		Token string `json:"token"`
	}
	if err := doJSON(req, &login); err != nil {
		return "", fmt.Errorf("aegis login: %w", err)
	}
	if login.Token == "" {
		return "", fmt.Errorf("aegis login: empty token (check credential)")
	}
	c.token, c.exp = login.Token, time.Now().Add(50*time.Minute)
	return c.token, nil
}

func (c *aegisClient) call(ctx context.Context, baseURL, method, path, token string, body any) (map[string]any, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("aegis-edr: no base URL set — configure it on the integration")
	}
	baseURL = strings.TrimRight(baseURL, "/")
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	var out map[string]any
	if err := doJSON(req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func doJSON(req *http.Request, out any) error {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d: %s", req.Method, req.URL.Path, resp.StatusCode, truncate(string(data), 160))
	}
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// registerAegisEDR wires the Aegis EDR response connector. Fixture mode keeps
// demos deterministic; live mode drives the real EDR API (proposal-only — the
// EDR console still approves every action).
func registerAegisEDR(f *Framework) {
	client := &aegisClient{}
	f.Register(&Connector{
		Key:      "aegis-edr",
		Category: "edr",
		Actions:  []string{"list_endpoints", "isolate_host", "lift_isolation"},
		Fixture: func(action string, p map[string]any) map[string]any {
			host := fmt.Sprintf("%v", p["host"])
			switch action {
			case "list_endpoints":
				return map[string]any{
					"count": 3,
					"endpoints": []map[string]any{
						{"id": "fx-ep-1", "hostname": "LT-ENG-117", "status": "online", "isolated": false},
						{"id": "fx-ep-2", "hostname": "SRV-FIN-02", "status": "online", "isolated": true},
						{"id": "fx-ep-3", "hostname": "PHOENIX-WS-01", "status": "degraded", "isolated": false},
					},
					"source": "aegis edr (fixture)",
				}
			case "isolate_host":
				return map[string]any{
					"responseId": fmt.Sprintf("fx-%d", deterministicSeed("aegis-isolate", host, fmt.Sprint(p["reason"]))),
					"host":       host, "kind": "isolate", "status": "pending_approval",
					"note":   "approval happens in the EDR console",
					"source": "aegis edr (fixture)",
				}
			case "lift_isolation":
				return map[string]any{
					"host": host, "status": "isolation_lifted",
					"source": "aegis edr (fixture)",
				}
			}
			return map[string]any{"source": "aegis edr (fixture)"}
		},
		ExecuteLive: func(ctx context.Context, action string, p map[string]any, secret, baseURL string) (map[string]any, error) {
			switch action {
			case "list_endpoints":
				token, err := client.jwt(ctx, baseURL, secret)
				if err != nil {
					return nil, err
				}
				return client.call(ctx, baseURL, http.MethodGet, "/api/endpoints?limit=100", token, nil)
			case "isolate_host":
				host := fmt.Sprintf("%v", p["host"])
				if host == "" || host == "<nil>" {
					return nil, fmt.Errorf("aegis-edr: host required")
				}
				token, err := client.jwt(ctx, baseURL, secret)
				if err != nil {
					return nil, err
				}
				endpointID, ok := p["endpointId"].(string)
				if !ok || endpointID == "" {
					// Resolve the endpoint by hostname.
					list, err := client.call(ctx, baseURL, http.MethodGet, "/api/endpoints?q="+url.QueryEscape(host)+"&limit=25", token, nil)
					if err != nil {
						return nil, err
					}
					endpointID = findEndpointID(list, host)
					if endpointID == "" {
						return nil, fmt.Errorf("aegis-edr: endpoint %q not found", host)
					}
				}
				detail := fmt.Sprintf("Proposed by SOAR playbook. Reason: %v", p["reason"])
				return client.call(ctx, baseURL, http.MethodPost, "/api/responses", token, map[string]any{
					"kind": "isolate", "endpointId": endpointID,
					"title": "SOAR containment: " + host, "detail": detail,
				})
			case "lift_isolation":
				host := fmt.Sprintf("%v", p["host"])
				token, err := client.jwt(ctx, baseURL, secret)
				if err != nil {
					return nil, err
				}
				endpointID, ok := p["endpointId"].(string)
				if !ok || endpointID == "" {
					list, err := client.call(ctx, baseURL, http.MethodGet, "/api/endpoints?q="+url.QueryEscape(host)+"&limit=25", token, nil)
					if err != nil {
						return nil, err
					}
					endpointID = findEndpointID(list, host)
					if endpointID == "" {
						return nil, fmt.Errorf("aegis-edr: endpoint %q not found", host)
					}
				}
				return client.call(ctx, baseURL, http.MethodPost, "/api/endpoints/"+endpointID+"/lift-isolation", token, nil)
			}
			return nil, ErrUnknownAction
		},
	})
}

// findEndpointID picks the endpoint whose hostname matches (case-insensitive).
func findEndpointID(list map[string]any, host string) string {
	items, _ := list["items"].([]any)
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		hn, _ := m["hostname"].(string)
		if strings.EqualFold(hn, host) {
			id, _ := m["id"].(string)
			return id
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// MITRE technique reference (local bundle - real data, no network).
var mitreTechniques = map[string]map[string]any{
	"T1110":  {"name": "Brute Force", "tactic": "Credential Access"},
	"T1071":  {"name": "Application Layer Protocol", "tactic": "Command and Control"},
	"T1566":  {"name": "Phishing", "tactic": "Initial Access"},
	"T1053":  {"name": "Scheduled Task/Job", "tactic": "Execution, Persistence"},
	"T1078":  {"name": "Valid Accounts", "tactic": "Defense Evasion, Persistence"},
	"T1490":  {"name": "Inhibit System Recovery", "tactic": "Impact"},
	"T1204":  {"name": "User Execution", "tactic": "Execution"},
	"T1059":  {"name": "Command and Scripting Interpreter", "tactic": "Execution"},
	"T1486":  {"name": "Data Encrypted for Impact", "tactic": "Impact"},
	"T1567":  {"name": "Exfiltration Over Web Service", "tactic": "Exfiltration"},
	"T1136":  {"name": "Create Account", "tactic": "Persistence"},
	"T1021":  {"name": "Remote Services", "tactic": "Lateral Movement"},
}
