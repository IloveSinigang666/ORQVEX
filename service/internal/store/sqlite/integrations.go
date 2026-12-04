package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"soar/backend/integrations"
)

// IntegrationStore implements integrations.ConfigStore and VaultStore on
// SQLite. One struct satisfies both interfaces, mirroring the pgx store.
type IntegrationStore struct {
	db *sql.DB
}

var _ integrations.ConfigStore = (*IntegrationStore)(nil)
var _ integrations.VaultStore = (*IntegrationStore)(nil)

func NewIntegrationStore(db *sql.DB) *IntegrationStore { return &IntegrationStore{db: db} }

// SelectIntegrationConfig reads the integration row for the Execute path.
func (s *IntegrationStore) SelectIntegrationConfig(ctx context.Context, key string) (integrations.IntegrationConfigRow, error) {
	var row integrations.IntegrationConfigRow
	var enabled int
	var credentialID sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT mode, enabled, base_url, credential_id, rate_limit_per_min, timeout_ms
		FROM integrations WHERE key = ?`, key).
		Scan(&row.Mode, &enabled, &row.BaseURL, &credentialID, &row.RateLimitPerMin, &row.TimeoutMS)
	if err != nil {
		return row, err
	}
	row.Enabled = enabled == 1
	if credentialID.Valid && credentialID.String != "" {
		if row.CredentialID, err = uuidPtr(credentialID.String); err != nil {
			return row, err
		}
	}
	return row, nil
}

// InsertIntegrationRow seeds one integration config row, ignoring duplicates.
func (s *IntegrationStore) InsertIntegrationRow(ctx context.Context, key, name, category, mode string, rateLimitPerMin int) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO integrations (key, name, category, mode, rate_limit_per_min, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (key) DO NOTHING`, key, name, category, mode, rateLimitPerMin, nowTS())
	return err
}

// ListIntegrations returns all integration rows with 24h call stats.
func (s *IntegrationStore) ListIntegrations(ctx context.Context) ([]integrations.IntegrationRow, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-24 * time.Hour)) // now() - interval '24 hours'
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.key, i.name, i.category, i.mode, i.enabled, i.base_url, i.rate_limit_per_min, i.timeout_ms,
			(i.credential_id IS NOT NULL), i.credential_id, i.last_health_at, COALESCE(i.last_health_status, 'unknown'),
			i.last_health_latency_ms,
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > ? AND c.status IN ('ok','cached')),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > ? AND c.status = 'cached'),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > ? AND c.status IN ('error','rate_limited','circuit_open'))
		FROM integrations i ORDER BY i.category, i.name`, cutoff, cutoff, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []integrations.IntegrationRow{}
	for rows.Next() {
		var r integrations.IntegrationRow
		var enabled int
		var credentialID sql.NullString
		var lastHealthAt sql.NullString
		var healthLatency sql.NullInt64
		if err := rows.Scan(&r.Key, &r.Name, &r.Category, &r.Mode, &enabled, &r.BaseURL, &r.RateLimit, &r.TimeoutMS,
			&r.HasCredential, &credentialID, &lastHealthAt, &r.HealthStatus, &healthLatency,
			&r.CallsToday, &r.CachedCalls, &r.ErrorsToday); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		if credentialID.Valid && credentialID.String != "" {
			r.CredentialID = &credentialID.String
		}
		if lastHealthAt.Valid && lastHealthAt.String != "" {
			if t, err := parseTS(lastHealthAt.String); err == nil {
				r.LastHealthAt = &t
			}
		}
		if healthLatency.Valid {
			v := int(healthLatency.Int64)
			r.HealthLatency = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetIntegrationMode updates only the mode.
func (s *IntegrationStore) SetIntegrationMode(ctx context.Context, key, mode string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE integrations SET mode = ? WHERE key = ?`, mode, key)
	return err
}

// SetIntegrationModeAndEnabled updates mode and enabled together.
func (s *IntegrationStore) SetIntegrationModeAndEnabled(ctx context.Context, key, mode string, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE integrations SET mode = ?, enabled = ? WHERE key = ?`, mode, boolInt(enabled), key)
	return err
}

// SetIntegrationConfig applies the partial update: NULL args leave columns
// untouched, empty strings clear base_url / credential_id (NULLIF semantics).
func (s *IntegrationStore) SetIntegrationConfig(ctx context.Context, key string, mode *string, enabled *bool, baseURL, credentialID *string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE integrations SET
			mode          = CASE WHEN ?2 IS NULL THEN mode          ELSE ?2 END,
			enabled       = CASE WHEN ?3 IS NULL THEN enabled       ELSE ?3 END,
			base_url      = CASE WHEN ?4 IS NULL THEN base_url      ELSE NULLIF(?4, '') END,
			credential_id = CASE WHEN ?5 IS NULL THEN credential_id ELSE NULLIF(?5, '') END
		WHERE key = ?1`, key,
		derefStr(mode), derefBoolInt(enabled), derefStr(baseURL), derefStr(credentialID))
	return err
}

// UpdateIntegrationHealth records a health probe on the integration row.
func (s *IntegrationStore) UpdateIntegrationHealth(ctx context.Context, key, status string, latencyMs int) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE integrations SET last_health_at = ?, last_health_status = ?, last_health_latency_ms = ?
		WHERE key = ?`, nowTS(), status, latencyMs, key)
	return err
}

// InsertConnectorCall appends a row to the connector call log.
func (s *IntegrationStore) InsertConnectorCall(ctx context.Context, integrationKey, action, paramsHash, paramsSummary, status string, latencyMs int64, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO connector_calls (id, integration_key, action, params_hash, params_summary, status, latency_ms, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?)`,
		uuidNew(), integrationKey, action, paramsHash, paramsSummary, status, latencyMs, errMsg, nowTS())
	return err
}

// SelectCredentialSecret reads the encrypted secret and nonce for a
// credential. Not-found surfaces raw (sql.ErrNoRows), as before.
func (s *IntegrationStore) SelectCredentialSecret(ctx context.Context, credentialID uuid.UUID) ([]byte, []byte, error) {
	var secret []byte
	var nonce []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret_enc, nonce FROM credentials WHERE id = ?`, credentialID.String()).
		Scan(&secret, &nonce)
	return secret, nonce, err
}

func derefStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefBoolInt(p *bool) any {
	if p == nil {
		return nil
	}
	return boolInt(*p)
}
