package integrations

import (
	"context"

	"github.com/google/uuid"
)

// IntegrationConfigRow is the raw integrations row read on the Execute path.
// Nullable columns stay pointers; the framework applies the fixture-mode
// fallbacks for zero values exactly as before.
type IntegrationConfigRow struct {
	Mode            string
	Enabled         bool
	BaseURL         *string
	CredentialID    *uuid.UUID
	RateLimitPerMin int
	TimeoutMS       int
}

// ConfigStore is the integration configuration + call-log data access
// surface (the integrations and connector_calls tables). The lab runs it on
// Postgres (pgx_store.go); the desktop service implements it on SQLite.
// All in-process framework state — limiters, response cache, circuit maps,
// the lastConfig cache — stays in Framework; the store only reads and
// writes rows. Vault crypto (Encrypt/Decrypt) also stays in the package.
type ConfigStore interface {
	// SelectIntegrationConfig reads the integration row for execution
	// config. Not-found is surfaced raw: the framework falls back to
	// enabled fixture-mode defaults on any error.
	SelectIntegrationConfig(ctx context.Context, key string) (IntegrationConfigRow, error)
	// InsertIntegrationRow idempotently seeds one integration config row
	// (ON CONFLICT (key) DO NOTHING).
	InsertIntegrationRow(ctx context.Context, key, name, category, mode string, rateLimitPerMin int) error
	// ListIntegrations returns every integration row with its 24h call
	// statistics, ordered by category then name.
	ListIntegrations(ctx context.Context) ([]IntegrationRow, error)
	// SetIntegrationMode updates only the mode.
	SetIntegrationMode(ctx context.Context, key, mode string) error
	// SetIntegrationModeAndEnabled updates mode and enabled together.
	SetIntegrationModeAndEnabled(ctx context.Context, key, mode string, enabled bool) error
	// SetIntegrationConfig applies the partial update: nil pointers leave a
	// column untouched, empty strings clear base_url / credential_id.
	SetIntegrationConfig(ctx context.Context, key string, mode *string, enabled *bool, baseURL, credentialID *string) error
	// UpdateIntegrationHealth records a TestConnection probe on the row.
	UpdateIntegrationHealth(ctx context.Context, key, status string, latencyMs int) error
	// InsertConnectorCall appends one row to the connector call log for the
	// health dashboard.
	InsertConnectorCall(ctx context.Context, integrationKey, action, paramsHash, paramsSummary, status string, latencyMs int64, errMsg string) error
}

// VaultStore is the credential-secret data access surface for this package
// (secret reads on the live-execute path). Credential CRUD lives in the api
// handlers, which keep their own store access.
type VaultStore interface {
	// SelectCredentialSecret returns the encrypted secret and its nonce.
	// Not-found is surfaced raw: the framework treats any error as "no
	// secret" (empty credential).
	SelectCredentialSecret(ctx context.Context, credentialID uuid.UUID) (secretEnc, nonce []byte, err error)
}
