// Service wiring: seed integration rows, expose lists/usage to the API, and
// the MITRE lookup used by the intel node.
package integrations

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	pool *pgxpool.Pool
	fw   *Framework
}

func NewService(pool *pgxpool.Pool, fw *Framework) *Service {
	return &Service{pool: pool, fw: fw}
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
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO integrations (key, name, category, mode, rate_limit_per_min)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (key) DO NOTHING`, r.key, r.name, r.category, r.mode, r.rl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) List(ctx context.Context) ([]IntegrationRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT i.key, i.name, i.category, i.mode, i.enabled, i.base_url, i.rate_limit_per_min, i.timeout_ms,
			(i.credential_id IS NOT NULL), i.credential_id::text, i.last_health_at, COALESCE(i.last_health_status, 'unknown'),
			i.last_health_latency_ms,
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours' AND c.status IN ('ok','cached')),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours' AND c.status = 'cached'),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours' AND c.status IN ('error','rate_limited','circuit_open'))
		FROM integrations i ORDER BY i.category, i.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IntegrationRow{}
	for rows.Next() {
		var r IntegrationRow
		if err := rows.Scan(&r.Key, &r.Name, &r.Category, &r.Mode, &r.Enabled, &r.BaseURL, &r.RateLimit, &r.TimeoutMS,
			&r.HasCredential, &r.CredentialID, &r.LastHealthAt, &r.HealthStatus, &r.HealthLatency,
			&r.CallsToday, &r.CachedCalls, &r.ErrorsToday); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) SetMode(ctx context.Context, key, mode string, enabled *bool) error {
	if enabled != nil {
		_, err := s.pool.Exec(ctx, `UPDATE integrations SET mode = $2, enabled = $3 WHERE key = $1`, key, mode, *enabled)
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE integrations SET mode = $2 WHERE key = $1`, key, mode)
	return err
}

// SetConfig updates mode/enabled plus the environment-specific bits: the
// upstream base URL and the linked vault credential. Empty strings clear
// base_url / credential_id; nil pointers leave the column untouched. The
// framework's cached config is invalidated so the change is immediate.
func (s *Service) SetConfig(ctx context.Context, key string, mode *string, enabled *bool, baseURL, credentialID *string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE integrations SET
			mode          = CASE WHEN $2::text  IS NULL THEN mode          ELSE $2::text  END,
			enabled       = CASE WHEN $3::bool  IS NULL THEN enabled       ELSE $3::bool  END,
			base_url      = CASE WHEN $4::text  IS NULL THEN base_url      ELSE NULLIF($4::text, '') END,
			credential_id = CASE WHEN $5::text  IS NULL THEN credential_id ELSE NULLIF($5::text, '')::uuid END
		WHERE key = $1`, key,
		derefStr(mode), derefBool(enabled), derefStr(baseURL), derefStr(credentialID))
	if err != nil {
		return err
	}
	s.fw.InvalidateConfig(key)
	return nil
}

func derefStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefBool(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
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
