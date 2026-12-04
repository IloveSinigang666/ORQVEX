-- SOAR desktop — 0003 connector framework (SQLite port of 0003_integrations.sql).
-- credentials is created BEFORE integrations so the FK can be declared
-- inline (SQLite has no ALTER TABLE ... ADD CONSTRAINT).

CREATE TABLE credentials (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,
    type          TEXT NOT NULL DEFAULT 'api_key' CHECK (type IN ('api_key','oauth2','hmac_secret','basic','token')),
    secret_enc    BLOB NOT NULL,               -- AES-256-GCM envelope (was BYTEA)
    nonce         BLOB NOT NULL,
    masked        TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    last_rotated  TEXT NOT NULL,
    last_used_at  TEXT
);

CREATE TABLE integrations (
    key                 TEXT PRIMARY KEY,
    name                TEXT NOT NULL,
    category            TEXT NOT NULL CHECK (category IN ('siem','edr','tip','notify','ticketing')),
    mode                TEXT NOT NULL DEFAULT 'fixture' CHECK (mode IN ('fixture','live')),
    enabled             INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    base_url            TEXT,
    credential_id       TEXT REFERENCES credentials(id),
    rate_limit_per_min  INTEGER NOT NULL DEFAULT 60,
    timeout_ms          INTEGER NOT NULL DEFAULT 10000,
    allowed_domains     TEXT NOT NULL DEFAULT '[]',  -- JSON array (was TEXT[])
    last_health_at      TEXT,
    last_health_status  TEXT,          -- healthy | degraded | error
    last_health_latency_ms INTEGER,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    circuit_open_until  TEXT,
    created_at          TEXT NOT NULL
);

CREATE TABLE connector_calls (
    id              TEXT PRIMARY KEY,
    integration_key TEXT NOT NULL,
    action          TEXT NOT NULL,
    params_hash     TEXT NOT NULL,
    params_summary  TEXT NOT NULL DEFAULT '',   -- redacted summary for the UI
    status          TEXT NOT NULL,              -- ok | error | rate_limited | circuit_open | cached
    latency_ms      INTEGER NOT NULL DEFAULT 0,
    error           TEXT,
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_calls_recent ON connector_calls(created_at DESC);
CREATE INDEX idx_calls_integration ON connector_calls(integration_key, created_at DESC);
