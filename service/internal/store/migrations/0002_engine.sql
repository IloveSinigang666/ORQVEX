-- SOAR desktop — 0002 workflow engine (SQLite port of 0002_engine.sql).

CREATE TABLE playbooks (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    description     TEXT NOT NULL DEFAULT '',
    category        TEXT NOT NULL DEFAULT 'general',
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    current_version INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE playbook_versions (
    id          TEXT PRIMARY KEY,
    playbook_id TEXT NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    compiled    TEXT NOT NULL,               -- validated DAG snapshot (was JSONB)
    created_by  TEXT REFERENCES users(id),
    created_at  TEXT NOT NULL,
    UNIQUE (playbook_id, version)
);
CREATE INDEX idx_versions_playbook ON playbook_versions(playbook_id, version DESC);

CREATE TABLE workflow_nodes (
    id         TEXT PRIMARY KEY,
    version_id TEXT NOT NULL REFERENCES playbook_versions(id) ON DELETE CASCADE,
    node_key   TEXT NOT NULL,
    type       TEXT NOT NULL,
    label      TEXT NOT NULL,
    config     TEXT NOT NULL DEFAULT '{}',   -- JSON (was JSONB)
    position_x REAL,
    position_y REAL,
    UNIQUE (version_id, node_key)
);

CREATE TABLE workflow_edges (
    id         TEXT PRIMARY KEY,
    version_id TEXT NOT NULL REFERENCES playbook_versions(id) ON DELETE CASCADE,
    source_key TEXT NOT NULL,
    target_key TEXT NOT NULL,
    branch     TEXT,                         -- 'true'/'false' for condition branches
    UNIQUE (version_id, source_key, target_key, branch)
);

CREATE TABLE executions (
    id               TEXT PRIMARY KEY,
    playbook_id      TEXT NOT NULL REFERENCES playbooks(id),
    version_id       TEXT NOT NULL REFERENCES playbook_versions(id),
    status           TEXT NOT NULL DEFAULT 'queued'
                     CHECK (status IN ('queued','running','waiting_approval','completed','failed','cancelled','timed_out')),
    trigger          TEXT NOT NULL DEFAULT 'manual'
                     CHECK (trigger IN ('manual','webhook','schedule','alert','approval_resume')),
    trigger_ref      TEXT,
    alert_id         TEXT REFERENCES alerts(id),
    input            TEXT NOT NULL DEFAULT '{}',  -- JSON
    vars             TEXT NOT NULL DEFAULT '{}',  -- JSON
    error            TEXT,
    started_at       TEXT,
    ended_at         TEXT,
    duration_ms      INTEGER,
    lease_owner      TEXT,
    lease_expires_at TEXT,
    created_at       TEXT NOT NULL
);
CREATE INDEX idx_exec_status ON executions(status);
CREATE INDEX idx_exec_playbook ON executions(playbook_id, created_at DESC);
CREATE INDEX idx_exec_lease ON executions(lease_expires_at) WHERE status = 'running';

CREATE TABLE node_executions (
    id           TEXT PRIMARY KEY,
    execution_id TEXT NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
    node_key     TEXT NOT NULL,
    node_type    TEXT NOT NULL,
    label        TEXT NOT NULL,
    attempt      INTEGER NOT NULL DEFAULT 1,
    status       TEXT NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','running','succeeded','failed','skipped','cancelled','waiting_approval')),
    input        TEXT,                        -- JSON
    output       TEXT,                        -- JSON
    error        TEXT,
    started_at   TEXT,
    ended_at     TEXT,
    duration_ms  INTEGER,
    logs         TEXT NOT NULL DEFAULT '[]',  -- JSON
    UNIQUE (execution_id, node_key, attempt)
);
CREATE INDEX idx_node_exec_exec ON node_executions(execution_id, node_key, attempt);

CREATE TABLE notifications (
    id          TEXT PRIMARY KEY,
    user_id     TEXT REFERENCES users(id),
    role_target TEXT,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'system',
    read        INTEGER NOT NULL DEFAULT 0 CHECK (read IN (0,1)),
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_notifications_recent ON notifications(created_at DESC);

CREATE TABLE simulated_actions (
    id           TEXT PRIMARY KEY,
    execution_id TEXT REFERENCES executions(id) ON DELETE SET NULL,
    node_key     TEXT,
    action       TEXT NOT NULL,
    params       TEXT NOT NULL DEFAULT '{}',  -- JSON
    created_at   TEXT NOT NULL
);

CREATE TABLE scheduled_jobs (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    playbook_id TEXT NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
    cron        TEXT NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    last_run_at TEXT,
    last_status TEXT,
    created_at  TEXT NOT NULL,
    UNIQUE (name)
);
