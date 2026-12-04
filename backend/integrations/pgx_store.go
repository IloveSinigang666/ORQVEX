package integrations

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of ConfigStore and VaultStore.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewConfigStore returns the Postgres-backed integration config store.
func NewConfigStore(pool *pgxpool.Pool) ConfigStore { return &pgxStore{pool: pool} }

// NewVaultStore returns the Postgres-backed credential vault store.
func NewVaultStore(pool *pgxpool.Pool) VaultStore { return &pgxStore{pool: pool} }

var _ ConfigStore = (*pgxStore)(nil)
var _ VaultStore = (*pgxStore)(nil)

// SelectIntegrationConfig reads the integration row for the Execute path.
func (s *pgxStore) SelectIntegrationConfig(ctx context.Context, key string) (IntegrationConfigRow, error) {
	var row IntegrationConfigRow
	err := s.pool.QueryRow(ctx, `
		SELECT mode, enabled, base_url, credential_id, rate_limit_per_min, timeout_ms
		FROM integrations WHERE key = $1`, key).
		Scan(&row.Mode, &row.Enabled, &row.BaseURL, &row.CredentialID, &row.RateLimitPerMin, &row.TimeoutMS)
	return row, err
}

// InsertIntegrationRow seeds one integration config row, ignoring duplicates.
func (s *pgxStore) InsertIntegrationRow(ctx context.Context, key, name, category, mode string, rateLimitPerMin int) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO integrations (key, name, category, mode, rate_limit_per_min)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (key) DO NOTHING`, key, name, category, mode, rateLimitPerMin)
	return err
}

// ListIntegrations returns all integration rows with 24h call stats.
func (s *pgxStore) ListIntegrations(ctx context.Context) ([]IntegrationRow, error) {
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

// SetIntegrationMode updates only the mode.
func (s *pgxStore) SetIntegrationMode(ctx context.Context, key, mode string) error {
	_, err := s.pool.Exec(ctx, `UPDATE integrations SET mode = $2 WHERE key = $1`, key, mode)
	return err
}

// SetIntegrationModeAndEnabled updates mode and enabled together.
func (s *pgxStore) SetIntegrationModeAndEnabled(ctx context.Context, key, mode string, enabled bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE integrations SET mode = $2, enabled = $3 WHERE key = $1`, key, mode, enabled)
	return err
}

// SetIntegrationConfig applies the partial update: NULL args leave columns
// untouched, empty strings clear base_url / credential_id.
func (s *pgxStore) SetIntegrationConfig(ctx context.Context, key string, mode *string, enabled *bool, baseURL, credentialID *string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE integrations SET
			mode          = CASE WHEN $2::text  IS NULL THEN mode          ELSE $2::text  END,
			enabled       = CASE WHEN $3::bool  IS NULL THEN enabled       ELSE $3::bool  END,
			base_url      = CASE WHEN $4::text  IS NULL THEN base_url      ELSE NULLIF($4::text, '') END,
			credential_id = CASE WHEN $5::text  IS NULL THEN credential_id ELSE NULLIF($5::text, '')::uuid END
		WHERE key = $1`, key,
		derefStr(mode), derefBool(enabled), derefStr(baseURL), derefStr(credentialID))
	return err
}

// UpdateIntegrationHealth records a health probe on the integration row.
func (s *pgxStore) UpdateIntegrationHealth(ctx context.Context, key, status string, latencyMs int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE integrations SET last_health_at = now(), last_health_status = $2, last_health_latency_ms = $3
		WHERE key = $1`, key, status, latencyMs)
	return err
}

// InsertConnectorCall appends a row to the connector call log.
func (s *pgxStore) InsertConnectorCall(ctx context.Context, integrationKey, action, paramsHash, paramsSummary, status string, latencyMs int64, errMsg string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO connector_calls (integration_key, action, params_hash, params_summary, status, latency_ms, error)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''))`,
		integrationKey, action, paramsHash, paramsSummary, status, latencyMs, errMsg)
	return err
}

// SelectCredentialSecret reads the encrypted secret and nonce for a
// credential. Not-found surfaces raw (pgx.ErrNoRows), as before.
func (s *pgxStore) SelectCredentialSecret(ctx context.Context, credentialID uuid.UUID) ([]byte, []byte, error) {
	var secret []byte
	var nonce []byte
	err := s.pool.QueryRow(ctx, `SELECT secret_enc, nonce FROM credentials WHERE id = $1`, credentialID).
		Scan(&secret, &nonce)
	return secret, nonce, err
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
