-- SOAR Phase 5: human approval gates.

BEGIN;

CREATE TABLE approval_requests (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_id  UUID NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
    node_key      TEXT NOT NULL,
    action        TEXT NOT NULL,
    detail        TEXT NOT NULL DEFAULT '',
    severity      TEXT NOT NULL DEFAULT 'high',
    playbook_name TEXT NOT NULL DEFAULT '',
    alert_ref     TEXT,
    state         TEXT NOT NULL DEFAULT 'pending'
                  CHECK (state IN ('pending','approved','rejected','expired')),
    requested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at    TIMESTAMPTZ NOT NULL,
    decided_by    UUID REFERENCES users(id),
    decided_by_name TEXT,
    decided_at    TIMESTAMPTZ,
    comment       TEXT
);
CREATE INDEX idx_approvals_state ON approval_requests(state, requested_at DESC);
CREATE INDEX idx_approvals_exec ON approval_requests(execution_id);

COMMIT;
