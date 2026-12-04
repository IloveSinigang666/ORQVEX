-- SOAR Phase 4: connector framework — integration configs, call log,
-- credential vault, indicator enrichment.

BEGIN;

CREATE TABLE integrations (
    key                 TEXT PRIMARY KEY,
    name                TEXT NOT NULL,
    category            TEXT NOT NULL CHECK (category IN ('siem','edr','tip','notify','ticketing')),
    mode                TEXT NOT NULL DEFAULT 'fixture' CHECK (mode IN ('fixture','live')),
    enabled             BOOLEAN NOT NULL DEFAULT true,
    base_url            TEXT,
    credential_id       UUID,
    rate_limit_per_min  INT NOT NULL DEFAULT 60,
    timeout_ms          INT NOT NULL DEFAULT 10000,
    allowed_domains     TEXT[] NOT NULL DEFAULT '{}',
    last_health_at      TIMESTAMPTZ,
    last_health_status  TEXT,          -- healthy | degraded | error
    last_health_latency_ms INT,
    consecutive_failures INT NOT NULL DEFAULT 0,
    circuit_open_until  TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE connector_calls (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    integration_key TEXT NOT NULL,
    action          TEXT NOT NULL,
    params_hash     TEXT NOT NULL,
    params_summary  TEXT NOT NULL DEFAULT '',   -- redacted summary for the UI
    status          TEXT NOT NULL,              -- ok | error | rate_limited | circuit_open | cached
    latency_ms      INT NOT NULL DEFAULT 0,
    error           TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_calls_recent ON connector_calls(created_at DESC);
CREATE INDEX idx_calls_integration ON connector_calls(integration_key, created_at DESC);

CREATE TABLE credentials (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL UNIQUE,
    type          TEXT NOT NULL DEFAULT 'api_key' CHECK (type IN ('api_key','oauth2','hmac_secret','basic')),
    secret_enc    BYTEA NOT NULL,               -- AES-256-GCM envelope
    nonce         BYTEA NOT NULL,
    masked        TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_rotated  TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ
);

ALTER TABLE alert_indicators ADD COLUMN IF NOT EXISTS enrichment JSONB;
ALTER TABLE integrations ADD CONSTRAINT fk_integrations_credential
    FOREIGN KEY (credential_id) REFERENCES credentials(id);

COMMIT;
