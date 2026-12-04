-- SOAR desktop — 0001 identity/ingestion/incidents/audit (SQLite port of
-- backend/internal/db/migrations/0001_init.sql).
--
-- Port conventions (mirrored by every 000N here):
--   uuid PKs              -> TEXT PRIMARY KEY (generated in Go)
--   TIMESTAMPTZ           -> TEXT holding fixed-width UTC
--                            "2006-01-02T15:04:05.000000Z" (lexicographic ==
--                            chronological; stores parse with that layout)
--   JSONB                 -> TEXT (JSON string; scanned via CAST AS BLOB)
--   TEXT[]                -> TEXT (JSON array string)
--   BYTEA                 -> BLOB
--   identity SMALLINT     -> INTEGER PRIMARY KEY (rowid alias)
--   CREATE SEQUENCE       -> counters table (Go-side increment)
--   partial indexes       -> supported natively
--   immutability trigger  -> BEFORE UPDATE/DELETE triggers + RAISE(ABORT)

CREATE TABLE roles (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE permissions (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE role_permissions (
    role_id       INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id INTEGER NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE users (
    id             TEXT PRIMARY KEY,
    email          TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    password_hash  TEXT NOT NULL,
    role_id        INTEGER NOT NULL REFERENCES roles(id),
    active         INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
    created_at     TEXT NOT NULL,
    last_active_at TEXT
);

CREATE TABLE sessions (
    id                 TEXT PRIMARY KEY,
    user_id            TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_token_hash TEXT NOT NULL,
    expires_at         TEXT NOT NULL,
    revoked_at         TEXT,
    created_at         TEXT NOT NULL
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_refresh ON sessions(refresh_token_hash);

CREATE TABLE api_keys (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL,
    key_hash     TEXT NOT NULL UNIQUE,
    created_at   TEXT NOT NULL,
    last_used_at TEXT,
    revoked_at   TEXT
);

CREATE TABLE webhook_sources (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    secret     TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    created_at TEXT NOT NULL
);

-- ============ Ingestion & alerts ============

CREATE TABLE raw_events (
    id              TEXT PRIMARY KEY,
    source_id       TEXT REFERENCES webhook_sources(id),
    source_type     TEXT NOT NULL,            -- webhook | api | manual | import
    received_at     TEXT NOT NULL,
    remote_addr     TEXT,
    signature_valid INTEGER CHECK (signature_valid IN (0,1)),
    payload         TEXT NOT NULL             -- JSON (was JSONB)
);
CREATE INDEX idx_raw_events_received ON raw_events(received_at DESC);

CREATE TABLE alerts (
    id              TEXT PRIMARY KEY,
    dedup_key       TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    severity        TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low','info')),
    confidence      INTEGER NOT NULL DEFAULT 50 CHECK (confidence BETWEEN 0 AND 100),
    category        TEXT NOT NULL DEFAULT 'other',
    source_type     TEXT NOT NULL,
    source_name     TEXT NOT NULL DEFAULT '',
    source_ref      TEXT NOT NULL DEFAULT '',
    received_at     TEXT NOT NULL,
    source_ts       TEXT,
    asset_hostname  TEXT,
    asset_ip        TEXT,
    asset_os        TEXT,
    asset_owner     TEXT,
    correlation_id  TEXT,
    status          TEXT NOT NULL DEFAULT 'new'
                    CHECK (status IN ('new','assigned','escalated','closed','duplicate')),
    assignee_id     TEXT REFERENCES users(id),
    labels          TEXT NOT NULL DEFAULT '[]',  -- JSON array (was TEXT[])
    duplicate_count INTEGER NOT NULL DEFAULT 1,
    raw_event_id    TEXT REFERENCES raw_events(id),
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX idx_alerts_dedup ON alerts(dedup_key, received_at DESC);
CREATE INDEX idx_alerts_received ON alerts(received_at DESC);
CREATE INDEX idx_alerts_severity ON alerts(severity);
CREATE INDEX idx_alerts_status ON alerts(status);
CREATE INDEX idx_alerts_assignee ON alerts(assignee_id);

CREATE TABLE alert_indicators (
    id         TEXT PRIMARY KEY,
    alert_id   TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    type       TEXT NOT NULL CHECK (type IN ('ip','domain','url','hash_sha256','hash_md5','email','user')),
    value      TEXT NOT NULL,
    confidence INTEGER NOT NULL DEFAULT 50,
    tlp        TEXT NOT NULL DEFAULT 'amber',
    enrichment TEXT,                            -- JSON (added in PG 0003)
    UNIQUE (alert_id, type, value)
);
CREATE INDEX idx_indicators_value ON alert_indicators(value);

-- ============ Incidents ============

-- Replaces CREATE SEQUENCE incident_ref_seq START 100.
CREATE TABLE counters (
    key   TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);
INSERT INTO counters (key, value) VALUES ('incident_ref_seq', 99);

CREATE TABLE incidents (
    id          TEXT PRIMARY KEY,
    ref         TEXT NOT NULL UNIQUE,
    title       TEXT NOT NULL,
    severity    TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low','info')),
    priority    TEXT NOT NULL CHECK (priority IN ('P1','P2','P3','P4')),
    status      TEXT NOT NULL DEFAULT 'new'
                CHECK (status IN ('new','triage','investigating','contained','eradicated','recovered','closed')),
    assignee_id TEXT REFERENCES users(id),
    created_by  TEXT REFERENCES users(id),
    closed_at   TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX idx_incidents_status ON incidents(status);
CREATE INDEX idx_incidents_updated ON incidents(updated_at DESC);
CREATE INDEX idx_incidents_assignee ON incidents(assignee_id);

CREATE TABLE incident_alerts (
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    alert_id    TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    linked_at   TEXT NOT NULL,
    PRIMARY KEY (incident_id, alert_id)
);
CREATE INDEX idx_incident_alerts_alert ON incident_alerts(alert_id);

CREATE TABLE incident_notes (
    id          TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    author_id   TEXT NOT NULL REFERENCES users(id),
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_notes_incident ON incident_notes(incident_id, created_at DESC);

CREATE TABLE incident_tasks (
    id          TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    assignee_id TEXT REFERENCES users(id),
    due_at      TEXT,
    done        INTEGER NOT NULL DEFAULT 0 CHECK (done IN (0,1)),
    done_at     TEXT,
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_tasks_incident ON incident_tasks(incident_id);
CREATE INDEX idx_tasks_assignee ON incident_tasks(assignee_id) WHERE NOT done;

CREATE TABLE evidence (
    id          TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'file' CHECK (kind IN ('raw','file','log_excerpt','screenshot')),
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    content     TEXT,                             -- small inline content
    uploaded_by TEXT REFERENCES users(id),
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_evidence_incident ON evidence(incident_id);

CREATE TABLE incident_timeline (
    id          TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    ts          TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('auto','note','status','task','evidence','approval')),
    actor_id    TEXT REFERENCES users(id),
    text        TEXT NOT NULL
);
CREATE INDEX idx_timeline_incident ON incident_timeline(incident_id, ts DESC);

-- ============ Audit log (append-only, hash-chained) ============

CREATE TABLE audit_logs (
    id         TEXT PRIMARY KEY,
    ts         TEXT NOT NULL,
    actor_id   TEXT REFERENCES users(id),
    actor_name TEXT NOT NULL DEFAULT 'system',
    action     TEXT NOT NULL,
    target     TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    prev_hash  TEXT NOT NULL DEFAULT '',
    row_hash   TEXT NOT NULL
);
CREATE INDEX idx_audit_ts ON audit_logs(ts DESC);
CREATE INDEX idx_audit_action ON audit_logs(action);

-- Tamper-evidence at the database level (was a plpgsql trigger).
CREATE TRIGGER audit_logs_no_mutation_update
    BEFORE UPDATE ON audit_logs
BEGIN
    SELECT RAISE(ABORT, 'audit_logs is append-only: UPDATE rejected');
END;

CREATE TRIGGER audit_logs_no_mutation_delete
    BEFORE DELETE ON audit_logs
BEGIN
    SELECT RAISE(ABORT, 'audit_logs is append-only: DELETE rejected');
END;
