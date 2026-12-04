-- SOAR Phase 1 initial schema.
-- Conventions: uuid PKs, TIMESTAMPTZ everywhere, CHECK constraints for enums,
-- indexes for the query patterns the API actually uses.

BEGIN;

-- ============ Identity & access ============

CREATE TABLE roles (
    id   SMALLINT PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE permissions (
    id   SMALLINT PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE role_permissions (
    role_id       SMALLINT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id SMALLINT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE users (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email          TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    password_hash  TEXT NOT NULL,
    role_id        SMALLINT NOT NULL REFERENCES roles(id),
    active         BOOLEAN NOT NULL DEFAULT true,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_active_at TIMESTAMPTZ
);

CREATE TABLE sessions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_token_hash TEXT NOT NULL,
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_refresh ON sessions(refresh_token_hash);

CREATE TABLE api_keys (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL,
    key_hash     TEXT NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);

CREATE TABLE webhook_sources (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL UNIQUE,
    secret     TEXT NOT NULL,
    enabled    BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ Ingestion & alerts ============

CREATE TABLE raw_events (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id       UUID REFERENCES webhook_sources(id),
    source_type     TEXT NOT NULL,            -- webhook | api | manual | import
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    remote_addr     TEXT,
    signature_valid BOOLEAN,
    payload         JSONB NOT NULL
);
CREATE INDEX idx_raw_events_received ON raw_events(received_at DESC);

CREATE TABLE alerts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    dedup_key       TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    severity        TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low','info')),
    confidence      SMALLINT NOT NULL DEFAULT 50 CHECK (confidence BETWEEN 0 AND 100),
    category        TEXT NOT NULL DEFAULT 'other',
    source_type     TEXT NOT NULL,
    source_name     TEXT NOT NULL DEFAULT '',
    source_ref      TEXT NOT NULL DEFAULT '',
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    source_ts       TIMESTAMPTZ,
    asset_hostname  TEXT,
    asset_ip        TEXT,
    asset_os        TEXT,
    asset_owner     TEXT,
    correlation_id  TEXT,
    status          TEXT NOT NULL DEFAULT 'new'
                    CHECK (status IN ('new','assigned','escalated','closed','duplicate')),
    assignee_id     UUID REFERENCES users(id),
    labels          TEXT[] NOT NULL DEFAULT '{}',
    duplicate_count INT NOT NULL DEFAULT 1,
    raw_event_id    UUID REFERENCES raw_events(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_alerts_dedup ON alerts(dedup_key, received_at DESC);
CREATE INDEX idx_alerts_received ON alerts(received_at DESC);
CREATE INDEX idx_alerts_severity ON alerts(severity);
CREATE INDEX idx_alerts_status ON alerts(status);
CREATE INDEX idx_alerts_assignee ON alerts(assignee_id);

CREATE TABLE alert_indicators (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    alert_id   UUID NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    type       TEXT NOT NULL CHECK (type IN ('ip','domain','url','hash_sha256','hash_md5','email','user')),
    value      TEXT NOT NULL,
    confidence SMALLINT NOT NULL DEFAULT 50,
    tlp        TEXT NOT NULL DEFAULT 'amber',
    UNIQUE (alert_id, type, value)
);
CREATE INDEX idx_indicators_value ON alert_indicators(value);

-- ============ Incidents ============

CREATE SEQUENCE incident_ref_seq START 100;

CREATE TABLE incidents (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ref         TEXT NOT NULL UNIQUE,
    title       TEXT NOT NULL,
    severity    TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low','info')),
    priority    TEXT NOT NULL CHECK (priority IN ('P1','P2','P3','P4')),
    status      TEXT NOT NULL DEFAULT 'new'
                CHECK (status IN ('new','triage','investigating','contained','eradicated','recovered','closed')),
    assignee_id UUID REFERENCES users(id),
    created_by  UUID REFERENCES users(id),
    closed_at   TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_incidents_status ON incidents(status);
CREATE INDEX idx_incidents_updated ON incidents(updated_at DESC);
CREATE INDEX idx_incidents_assignee ON incidents(assignee_id);

CREATE TABLE incident_alerts (
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    alert_id    UUID NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    linked_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (incident_id, alert_id)
);
CREATE INDEX idx_incident_alerts_alert ON incident_alerts(alert_id);

CREATE TABLE incident_notes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    author_id   UUID NOT NULL REFERENCES users(id),
    body        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_notes_incident ON incident_notes(incident_id, created_at DESC);

CREATE TABLE incident_tasks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    assignee_id UUID REFERENCES users(id),
    due_at      TIMESTAMPTZ,
    done        BOOLEAN NOT NULL DEFAULT false,
    done_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tasks_incident ON incident_tasks(incident_id);
CREATE INDEX idx_tasks_assignee ON incident_tasks(assignee_id) WHERE NOT done;

CREATE TABLE evidence (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'file' CHECK (kind IN ('raw','file','log_excerpt','screenshot')),
    size_bytes  BIGINT NOT NULL DEFAULT 0,
    content     TEXT,                             -- Phase 1: small inline content
    uploaded_by UUID REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_evidence_incident ON evidence(incident_id);

CREATE TABLE incident_timeline (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
    kind        TEXT NOT NULL CHECK (kind IN ('auto','note','status','task','evidence','approval')),
    actor_id    UUID REFERENCES users(id),
    text        TEXT NOT NULL
);
CREATE INDEX idx_timeline_incident ON incident_timeline(incident_id, ts DESC);

-- ============ Audit log (append-only, hash-chained) ============

CREATE TABLE audit_logs (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ts         TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor_id   UUID REFERENCES users(id),
    actor_name TEXT NOT NULL DEFAULT 'system',
    action     TEXT NOT NULL,
    target     TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    prev_hash  TEXT NOT NULL DEFAULT '',
    row_hash   TEXT NOT NULL
);
CREATE INDEX idx_audit_ts ON audit_logs(ts DESC);
CREATE INDEX idx_audit_action ON audit_logs(action);

-- Tamper-evidence at the database level: UPDATE and DELETE are rejected.
CREATE FUNCTION audit_logs_immutable() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only: % rejected', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_logs_no_mutation
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION audit_logs_immutable();

COMMIT;
