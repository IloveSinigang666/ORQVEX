// Service wiring: seed integration rows, expose lists/usage to the API, and
// the MITRE lookup used by the intel node.
package integrations

import (
	"context"
	"time"
)

type IntegrationRow struct {
	Key            string     `json:"key"`
	Name           string     `json:"name"`
	Category       string     `json:"category"`
	Mode           string     `json:"mode"`
	Enabled        bool       `json:"enabled"`
	BaseURL        *string    `json:"baseUrl,omitempty"`
	RateLimit      int        `json:"rateLimitPerMin"`
	TimeoutMS      int        `json:"timeoutMs"`
	HasCredential  bool       `json:"hasCredential"`
	CredentialID   *string    `json:"credentialId,omitempty"`
	LastHealthAt   *time.Time `json:"lastHealthAt"`
	HealthStatus   string     `json:"healthStatus"`
	HealthLatency  *int       `json:"healthLatencyMs"`
	CallsToday     int        `json:"callsToday"`
	CachedCalls    int        `json:"cachedCalls"`
	ErrorsToday    int        `json:"errorsToday"`
}

type Service struct {
	store ConfigStore
	fw    *Framework
}

func NewService(store ConfigStore, fw *Framework) *Service {
	return &Service{store: store, fw: fw}
}

// SeedRows idempotently creates the integration config rows.
func (s *Service) SeedRows(ctx context.Context) error {
	rows := []struct{ key, name, category, mode string; rl int }{
		{"abuseipdb", "AbuseIPDB", "tip", "fixture", 60},
		{"virustotal", "VirusTotal", "tip", "fixture", 60},
		{"otx", "AlienVault OTX", "tip", "fixture", 60},
		{"threatfox", "ThreatFox", "tip", "fixture", 60},
		{"misp", "MISP", "tip", "fixture", 120},
		{"wazuh-siem", "Wazuh SIEM", "siem", "fixture", 120},
		{"crowdstrike-edr", "CrowdStrike Falcon", "edr", "fixture", 60},
		{"aegis-edr", "Aegis EDR", "edr", "fixture", 60},
		{"slack", "Slack", "notify", "fixture", 60},
		{"discord", "Discord", "notify", "fixture", 30},
		{"smtp-email", "Email (SMTP)", "notify", "fixture", 30},
	}
	for _, r := range rows {
		if err := s.store.InsertIntegrationRow(ctx, r.key, r.name, r.category, r.mode, r.rl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) List(ctx context.Context) ([]IntegrationRow, error) {
	return s.store.ListIntegrations(ctx)
}

func (s *Service) SetMode(ctx context.Context, key, mode string, enabled *bool) error {
	if enabled != nil {
		return s.store.SetIntegrationModeAndEnabled(ctx, key, mode, *enabled)
	}
	return s.store.SetIntegrationMode(ctx, key, mode)
}

// SetConfig updates mode/enabled plus the environment-specific bits: the
// upstream base URL and the linked vault credential. Empty strings clear
// base_url / credential_id; nil pointers leave the column untouched. The
// framework's cached config is invalidated so the change is immediate.
func (s *Service) SetConfig(ctx context.Context, key string, mode *string, enabled *bool, baseURL, credentialID *string) error {
	if err := s.store.SetIntegrationConfig(ctx, key, mode, enabled, baseURL, credentialID); err != nil {
		return err
	}
	s.fw.InvalidateConfig(key)
	return nil
}

// EnrichIndicator picks the right connector per indicator type and stores the
// merged result on the indicator row.
func (s *Service) EnrichIndicator(ctx context.Context, indicatorType, value string) (map[string]any, error) {
	var results []map[string]any
	switch indicatorType {
	case "ip":
		r, err := s.fw.Execute(ctx, "abuseipdb", "lookup_ip", map[string]any{"ip": value})
		if err != nil { return nil, err }
		results = append(results, r.Data)
		r2, err := s.fw.Execute(ctx, "otx", "lookup", map[string]any{"indicator": value})
		if err == nil { results = append(results, r2.Data) }
	case "hash_sha256", "hash_md5":
		r, err := s.fw.Execute(ctx, "virustotal", "lookup", map[string]any{"indicator": value, "type": indicatorType})
		if err != nil { return nil, err }
		results = append(results, r.Data)
		r2, err := s.fw.Execute(ctx, "misp", "lookup", map[string]any{"indicator": value})
		if err == nil { results = append(results, r2.Data) }
	case "domain", "url":
		r, err := s.fw.Execute(ctx, "virustotal", "lookup", map[string]any{"indicator": value})
		if err != nil { return nil, err }
		results = append(results, r.Data)
		r2, err := s.fw.Execute(ctx, "threatfox", "lookup", map[string]any{"indicator": value})
		if err == nil { results = append(results, r2.Data) }
	default:
		r, err := s.fw.Execute(ctx, "otx", "lookup", map[string]any{"indicator": value})
		if err != nil { return nil, err }
		results = append(results, r.Data)
	}

	// Aggregate into a single verdict block.
	verdict := "unknown"
	sources := make([]string, 0, len(results))
	for _, r := range results {
		if v, ok := r["verdict"].(string); ok && v == "malicious" {
			verdict = "malicious"
			break
		}
		if v, ok := r["verdict"].(string); ok && v == "suspicious" {
			verdict = "suspicious"
		}
		if src, ok := r["source"].(string); ok {
			sources = append(sources, src)
		}
	}
	enrichment := map[string]any{
		"verdict":    verdict,
		"sources":    sources,
		"results":    results,
		"enrichedAt": time.Now().UTC().Format(time.RFC3339),
	}
	return enrichment, nil
}
