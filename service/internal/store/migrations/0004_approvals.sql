-- SOAR desktop — 0004 human approval gates (SQLite port of 0004_approvals.sql).

CREATE TABLE approval_requests (
    id              TEXT PRIMARY KEY,
    execution_id    TEXT NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
    node_key        TEXT NOT NULL,
    action          TEXT NOT NULL,
    detail          TEXT NOT NULL DEFAULT '',
    severity        TEXT NOT NULL DEFAULT 'high',
    playbook_name   TEXT NOT NULL DEFAULT '',
    alert_ref       TEXT,
    state           TEXT NOT NULL DEFAULT 'pending'
                    CHECK (state IN ('pending','approved','rejected','expired')),
    requested_at    TEXT NOT NULL,
    expires_at      TEXT NOT NULL,
    decided_by      TEXT REFERENCES users(id),
    decided_by_name TEXT,
    decided_at      TEXT,
    comment         TEXT
);
CREATE INDEX idx_approvals_state ON approval_requests(state, requested_at DESC);
CREATE INDEX idx_approvals_exec ON approval_requests(execution_id);
