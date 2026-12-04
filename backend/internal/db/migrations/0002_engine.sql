-- SOAR Phase 2: workflow engine — playbooks, versions, executions, node runs.

BEGIN;

CREATE TABLE playbooks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL UNIQUE,
    description     TEXT NOT NULL DEFAULT '',
    category        TEXT NOT NULL DEFAULT 'general',
    enabled         BOOLEAN NOT NULL DEFAULT true,
    current_version INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE playbook_versions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    playbook_id UUID NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
    version     INT  NOT NULL,
    compiled    JSONB NOT NULL,          -- validated DAG snapshot consumed by the engine
    created_by  UUID REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (playbook_id, version)
);
CREATE INDEX idx_versions_playbook ON playbook_versions(playbook_id, version DESC);

CREATE TABLE workflow_nodes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version_id  UUID NOT NULL REFERENCES playbook_versions(id) ON DELETE CASCADE,
    node_key    TEXT NOT NULL,
    type        TEXT NOT NULL,
    label       TEXT NOT NULL,
    config      JSONB NOT NULL DEFAULT '{}',
    position_x  REAL,
    position_y  REAL,
    UNIQUE (version_id, node_key)
);

CREATE TABLE workflow_edges (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version_id  UUID NOT NULL REFERENCES playbook_versions(id) ON DELETE CASCADE,
    source_key  TEXT NOT NULL,
    target_key  TEXT NOT NULL,
    branch      TEXT,                    -- 'true'/'false' for condition branches
    UNIQUE (version_id, source_key, target_key, branch)
);

CREATE TABLE executions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    playbook_id     UUID NOT NULL REFERENCES playbooks(id),
    version_id      UUID NOT NULL REFERENCES playbook_versions(id),
    status          TEXT NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued','running','waiting_approval','completed','failed','cancelled','timed_out')),
    trigger         TEXT NOT NULL DEFAULT 'manual'
                    CHECK (trigger IN ('manual','webhook','schedule','alert','approval_resume')),
    trigger_ref     TEXT,
    alert_id        UUID REFERENCES alerts(id),
    input           JSONB NOT NULL DEFAULT '{}',
    vars            JSONB NOT NULL DEFAULT '{}',
    error           TEXT,
    started_at      TIMESTAMPTZ,
    ended_at        TIMESTAMPTZ,
    duration_ms     INT,
    lease_owner     TEXT,
    lease_expires_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_exec_status ON executions(status);
CREATE INDEX idx_exec_playbook ON executions(playbook_id, created_at DESC);
CREATE INDEX idx_exec_lease ON executions(lease_expires_at) WHERE status = 'running';

CREATE TABLE node_executions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_id UUID NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
    node_key     TEXT NOT NULL,
    node_type    TEXT NOT NULL,
    label        TEXT NOT NULL,
    attempt      INT NOT NULL DEFAULT 1,
    status       TEXT NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','running','succeeded','failed','skipped','cancelled','waiting_approval')),
    input        JSONB,
    output       JSONB,
    error        TEXT,
    started_at   TIMESTAMPTZ,
    ended_at     TIMESTAMPTZ,
    duration_ms  INT,
    logs         JSONB NOT NULL DEFAULT '[]',
    UNIQUE (execution_id, node_key, attempt)
);
CREATE INDEX idx_node_exec_exec ON node_executions(execution_id, node_key, attempt);

CREATE TABLE notifications (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID REFERENCES users(id),
    role_target TEXT,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    kind       TEXT NOT NULL DEFAULT 'system',
    read       BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_notifications_recent ON notifications(created_at DESC);

CREATE TABLE simulated_actions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_id UUID REFERENCES executions(id) ON DELETE SET NULL,
    node_key     TEXT,
    action       TEXT NOT NULL,
    params       JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE scheduled_jobs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    playbook_id UUID NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
    cron        TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT true,
    last_run_at TIMESTAMPTZ,
    last_status TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (name)
);

COMMIT;
