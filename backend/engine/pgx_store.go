// Postgres implementation of Store. Every SQL statement is copied verbatim
// from the original inline engine code - same queries, scans, transaction
// boundaries, RETURNING clauses and RowsAffected checks.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of Store.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewPgxStore returns the Postgres-backed engine store.
func NewPgxStore(pool *pgxpool.Pool) Store { return &pgxStore{pool: pool} }

var _ Store = (*pgxStore)(nil)

// ---- claim / lease / status ----

// LoadAndClaim claims the execution and loads its compiled graph in one
// transaction. A missing or non-claimable row yields claimed=false, mirroring
// the original pgx.ErrNoRows semantics the caller mapped to "execution not
// found". The compiled snapshot is validated before commit so a corrupt
// graph rolls the claim back exactly as the inline code did.
func (s *pgxStore) LoadAndClaim(ctx context.Context, execID uuid.UUID, leaseOwner string, leaseTTLSeconds int) (*ExecRow, []byte, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exec ExecRow
	var started *time.Time
	err = tx.QueryRow(ctx, `
		UPDATE executions SET status = 'running', started_at = COALESCE(started_at, now()),
			lease_owner = $2, lease_expires_at = now() + make_interval(secs => $3)
		WHERE id = $1 AND status IN ('queued','running')
		RETURNING id, playbook_id, version_id, status, trigger, trigger_ref, alert_id, input, vars, started_at`,
		execID, leaseOwner, leaseTTLSeconds).
		Scan(&exec.ID, &exec.PlaybookID, &exec.VersionID, &exec.Status, &exec.Trigger,
			&exec.TriggerRef, &exec.AlertID, &exec.Input, &exec.Vars, &exec.StartedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, false, nil // not found / not claimable
		}
		return nil, nil, false, err
	}
	exec.StartedAt = started // carried over verbatim from the inline implementation

	var compiledRaw []byte
	err = tx.QueryRow(ctx, `SELECT compiled FROM playbook_versions WHERE id = $1`, exec.VersionID).Scan(&compiledRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	var graph CompiledGraph
	if err := json.Unmarshal(compiledRaw, &graph); err != nil {
		return nil, nil, false, fmt.Errorf("corrupt compiled graph: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, false, err
	}
	return &exec, compiledRaw, true, nil
}

// HeartbeatLease extends the lease of a running execution.
func (s *pgxStore) HeartbeatLease(ctx context.Context, execID uuid.UUID, ttlSeconds float64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE executions SET lease_expires_at = now() + make_interval(secs => $1)
					 WHERE id = $2 AND status = 'running'`, ttlSeconds, execID)
	return err
}

// GetExecutionStatus reads the live execution status (cancellation poll).
func (s *pgxStore) GetExecutionStatus(ctx context.Context, execID uuid.UUID) (string, error) {
	var status string
	err := s.pool.QueryRow(ctx, `SELECT status FROM executions WHERE id = $1`, execID).Scan(&status)
	return status, err
}

// ---- node history (crash recovery) ----

// MaxNodeAttempts returns the highest attempt seen per node key.
func (s *pgxStore) MaxNodeAttempts(ctx context.Context, execID uuid.UUID) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT node_key, max(attempt) FROM node_executions
		WHERE execution_id = $1 GROUP BY node_key`, execID)
	if err != nil {
		return nil, err
	}
	maxAttempts := map[string]int{}
	for rows.Next() {
		var key string
		var attempt int
		if err := rows.Scan(&key, &attempt); err == nil {
			maxAttempts[key] = attempt
		}
	}
	rows.Close()
	return maxAttempts, nil
}

// LatestNodeStatuses returns the newest-attempt row per node key.
func (s *pgxStore) LatestNodeStatuses(ctx context.Context, execID uuid.UUID) ([]NodeHistoryRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (node_key) node_key, status, output
		FROM node_executions
		WHERE execution_id = $1
		ORDER BY node_key, attempt DESC`, execID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NodeHistoryRow
	for rows.Next() {
		var r NodeHistoryRow
		if err := rows.Scan(&r.Key, &r.Status, &r.Output); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// ---- node execution rows ----

// UpsertNodeRunning writes/refreshes the per-attempt running row.
func (s *pgxStore) UpsertNodeRunning(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string, attempt int, input, logs []byte) error {
	_, err := s.pool.Exec(ctx, `
			INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, started_at, input, logs)
			VALUES ($1, $2, $3, $4, $5, 'running', now(), $6, $7)
			ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'running', started_at = now()`,
		execID, nodeKey, nodeType, label, attempt, input, logs)
	return err
}

// UpdateNodeLogs stores final logs on the last attempt row.
func (s *pgxStore) UpdateNodeLogs(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, logs []byte) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE node_executions SET logs = $2 WHERE execution_id = $1 AND node_key = $3 AND attempt = $4`,
		execID, logs, nodeKey, attempt)
	return err
}

// UpsertNodeSkipped writes the skipped row for a pruned node.
func (s *pgxStore) UpsertNodeSkipped(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, ended_at, logs)
		VALUES ($1, $2, $3, $4, 1, 'skipped', now(), '[]')
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'skipped', ended_at = now()`,
		execID, nodeKey, nodeType, label)
	return err
}

// UpdateNodeCompletion marks the running attempt row terminal.
func (s *pgxStore) UpdateNodeCompletion(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, status string, output []byte, errMsg string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE node_executions
		SET status = $4, output = $5, error = NULLIF($6, ''), ended_at = now(),
			duration_ms = GREATEST(0, EXTRACT(EPOCH FROM (now() - started_at)) * 1000)::int
		WHERE execution_id = $1 AND node_key = $2 AND attempt = $3 AND status = 'running'`,
		execID, nodeKey, attempt, status, output, errMsg)
	return err
}

// CancelPendingNodes cancels every non-terminal node row of the run.
func (s *pgxStore) CancelPendingNodes(ctx context.Context, execID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE node_executions SET status = 'cancelled', ended_at = now()
		WHERE execution_id = $1 AND status IN ('running','pending')`, execID)
	return err
}

// ---- finalization ----

// LatestFailedNodeError returns the most recent failed node's error text.
func (s *pgxStore) LatestFailedNodeError(ctx context.Context, execID uuid.UUID) (*string, error) {
	var nodeErr *string
	err := s.pool.QueryRow(ctx, `
			SELECT error FROM node_executions
			WHERE execution_id = $1 AND status = 'failed' AND error IS NOT NULL
			ORDER BY ended_at DESC LIMIT 1`, execID).Scan(&nodeErr)
	return nodeErr, err
}

// GetExecutionStartedAt returns the execution start timestamp.
func (s *pgxStore) GetExecutionStartedAt(ctx context.Context, execID uuid.UUID) (*time.Time, error) {
	var started *time.Time
	err := s.pool.QueryRow(ctx, `SELECT started_at FROM executions WHERE id = $1`, execID).Scan(&started)
	return started, err
}

// FinalizeExecution records the terminal execution state.
func (s *pgxStore) FinalizeExecution(ctx context.Context, execID uuid.UUID, status string, ended time.Time, durationMs *int, errMsg *string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE executions SET status = $2, ended_at = $3, duration_ms = $4, error = $5,
			lease_owner = NULL, lease_expires_at = NULL
		WHERE id = $1`,
		execID, status, ended, durationMs, errMsg)
	return err
}

// ---- context loading ----

// GetPlaybookName resolves a playbook display name.
func (s *pgxStore) GetPlaybookName(ctx context.Context, id uuid.UUID) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `SELECT name FROM playbooks WHERE id = $1`, id).Scan(&name)
	return name, err
}

// GetAlertRow loads the triggering alert row (nil when missing).
func (s *pgxStore) GetAlertRow(ctx context.Context, id uuid.UUID) (*AlertRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.dedup_key, a.title, a.description, a.severity, a.confidence, a.category,
			a.source_type, a.source_name, a.source_ref, a.received_at, a.status,
			COALESCE(a.asset_hostname,''), COALESCE(a.asset_ip,''), COALESCE(a.asset_os,''), COALESCE(a.asset_owner,''),
			a.labels, a.correlation_id
		FROM alerts a WHERE a.id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	var r AlertRow
	if err := rows.Scan(&r.ID, &r.DedupKey, &r.Title, &r.Description, &r.Severity, &r.Confidence, &r.Category,
		&r.SourceType, &r.SourceName, &r.SourceRef, &r.ReceivedAt, &r.Status,
		&r.Hostname, &r.IP, &r.OS, &r.Owner, &r.Labels, &r.Correlation); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListAlertIndicators returns the alert's indicators.
func (s *pgxStore) ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]AlertIndicator, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT type, value, confidence, tlp FROM alert_indicators WHERE alert_id = $1`, alertID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertIndicator{}
	for rows.Next() {
		var ind AlertIndicator
		if err := rows.Scan(&ind.Type, &ind.Value, &ind.Confidence, &ind.TLP); err == nil {
			out = append(out, ind)
		}
	}
	return out, nil
}

// ---- recovery / fan-out ----

// RequeueExpiredLeases requeues executions whose lease lapsed while running.
func (s *pgxStore) RequeueExpiredLeases(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
		WHERE status = 'running' AND lease_expires_at < now()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// FailInterruptedNodes marks running attempts of queued executions failed.
func (s *pgxStore) FailInterruptedNodes(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE node_executions ne
		SET status = 'failed', error = 'interrupted by worker restart', ended_at = now()
		FROM executions e
		WHERE ne.execution_id = e.id AND e.status = 'queued' AND ne.status = 'running'`)
	return err
}

// ListAlertTriggeredPlaybooks returns enabled playbooks whose latest version
// contains an alert trigger.
func (s *pgxStore) ListAlertTriggeredPlaybooks(ctx context.Context) ([]PlaybookVersionRef, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT p.id, pv.id
		FROM playbooks p
		JOIN playbook_versions pv ON pv.id = (
			SELECT id FROM playbook_versions WHERE playbook_id = p.id ORDER BY version DESC LIMIT 1)
		WHERE p.enabled
		  AND pv.compiled @> '{"nodes": [{"type": "trigger.alert"}]}'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlaybookVersionRef
	for rows.Next() {
		var ref PlaybookVersionRef
		if err := rows.Scan(&ref.PlaybookID, &ref.VersionID); err != nil {
			continue
		}
		out = append(out, ref)
	}
	return out, nil
}

// GetPlaybookCompiled loads a version's compiled snapshot.
func (s *pgxStore) GetPlaybookCompiled(ctx context.Context, versionID uuid.UUID) ([]byte, error) {
	var compiledRaw []byte
	err := s.pool.QueryRow(ctx, `SELECT compiled FROM playbook_versions WHERE id = $1`, versionID).Scan(&compiledRaw)
	return compiledRaw, err
}

// CreateExecution inserts a queued execution and returns its id.
func (s *pgxStore) CreateExecution(ctx context.Context, playbookID, versionID uuid.UUID, trigger, triggerRef string, alertID *uuid.UUID, input []byte) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO executions (playbook_id, version_id, trigger, trigger_ref, alert_id, input)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6)
		RETURNING id`,
		playbookID, versionID, trigger, triggerRef, alertID, input).Scan(&id)
	return id, err
}

// ---- approvals ----

// PauseForApproval runs the whole pause transaction: node row upsert,
// approval request insert, role notifications, execution status flip.
func (s *pgxStore) PauseForApproval(ctx context.Context, p ApprovalPause) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Node row: waiting_approval (attempt preserved).
	if _, err = tx.Exec(ctx, `
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, started_at, input, logs)
		VALUES ($1, $2, $3, $4, $5, 'waiting_approval', now(), $6, $7)
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'waiting_approval', started_at = now()`,
		p.ExecID, p.NodeKey, p.NodeType, p.NodeLabel, p.Attempt, p.Input, p.Logs); err != nil {
		return uuid.Nil, err
	}

	// Approval request.
	var approvalID uuid.UUID
	if err = tx.QueryRow(ctx, `
		INSERT INTO approval_requests (execution_id, node_key, action, detail, severity, playbook_name, alert_ref, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), now() + make_interval(hours => $8))
		RETURNING id`,
		p.ExecID, p.NodeKey, p.Action, p.Detail, "high", p.PlaybookName, p.AlertRef, p.TTLHours).Scan(&approvalID); err != nil {
		return uuid.Nil, err
	}

	// Notify approver roles.
	for _, role := range p.Roles {
		if _, err := tx.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ($1, 'Approval required', $2, 'approval')`, role, p.NotifyBody); err != nil {
			return uuid.Nil, err
		}
	}

	// Execution: waiting_approval.
	if _, err := tx.Exec(ctx, `
		UPDATE executions SET status = 'waiting_approval', lease_owner = NULL, lease_expires_at = NULL
		WHERE id = $1`, p.ExecID); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return approvalID, nil
}

// GetApprovalTarget reads an approval request's execution/node/state.
func (s *pgxStore) GetApprovalTarget(ctx context.Context, approvalID uuid.UUID) (ApprovalTarget, error) {
	var t ApprovalTarget
	err := s.pool.QueryRow(ctx, `
		SELECT execution_id, node_key, state FROM approval_requests WHERE id = $1`, approvalID).
		Scan(&t.ExecID, &t.NodeKey, &t.State)
	return t, err
}

// DecideApproval applies the decision transaction.
func (s *pgxStore) DecideApproval(ctx context.Context, d ApprovalDecision) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE approval_requests SET state = $2, decided_by = $3, decided_by_name = $4, decided_at = now(), comment = $5
		WHERE id = $1 AND state = 'pending'`, d.ApprovalID, d.Decision, d.DeciderID, d.DeciderName, d.Comment); err != nil {
		return err
	}

	switch d.Decision {
	case "approved":
		if _, err := tx.Exec(ctx, `
			UPDATE node_executions
			SET status = 'succeeded', ended_at = now(), output = $3,
			    logs = logs || $4::jsonb
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`,
			d.ExecID, d.NodeKey, d.ApprovedOutput, d.ApprovedLog); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
			WHERE id = $1 AND status = 'waiting_approval'`, d.ExecID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ('analyst', 'Approval granted', $1, 'approval')`, d.GrantedNotifyBody); err != nil {
			return err
		}
	case "rejected":
		if _, err := tx.Exec(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = now(),
			    logs = logs || $3::jsonb
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`,
			d.ExecID, d.NodeKey, d.RejectedLog); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE executions SET status = 'cancelled', ended_at = now(), error = $2
			WHERE id = $1 AND status = 'waiting_approval'`, d.ExecID, d.RejectError); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ExpireApprovalRequests expires overdue pending approvals.
func (s *pgxStore) ExpireApprovalRequests(ctx context.Context) ([]ExpiredApproval, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE approval_requests SET state = 'expired'
		WHERE state = 'pending' AND expires_at < now()
		RETURNING id, execution_id, node_key, action`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []ExpiredApproval
	for rows.Next() {
		var x ExpiredApproval
		if err := rows.Scan(&x.ID, &x.ExecID, &x.NodeKey, &x.Action); err == nil {
			list = append(list, x)
		}
	}
	return list, nil
}

// FailExpiredApprovalNode cancels the parked node row.
func (s *pgxStore) FailExpiredApprovalNode(ctx context.Context, execID uuid.UUID, nodeKey string) error {
	_, err := s.pool.Exec(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = now(), error = 'approval expired'
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`, execID, nodeKey)
	return err
}

// FailExpiredApprovalExec fails the parked execution.
func (s *pgxStore) FailExpiredApprovalExec(ctx context.Context, execID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
			UPDATE executions SET status = 'failed', ended_at = now(), error = 'approval expired - escalated to admin'
			WHERE id = $1 AND status = 'waiting_approval'`, execID)
	return err
}

// NotifyAdminApprovalExpired sends the escalation notification.
func (s *pgxStore) NotifyAdminApprovalExpired(ctx context.Context, body string) error {
	_, err := s.pool.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ('admin', 'Approval expired - escalated', $1, 'approval')`, body)
	return err
}

// ---- scheduler ----

// ListQueuedExecutions returns up to 100 queued executions, oldest first.
func (s *pgxStore) ListQueuedExecutions(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id FROM executions WHERE status = 'queued' ORDER BY created_at ASC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ListDueScheduledJobs lists enabled scheduled jobs eligible to fire.
func (s *pgxStore) ListDueScheduledJobs(ctx context.Context) ([]ScheduledJobRow, error) {
	rows, err := s.pool.Query(ctx, `
				SELECT j.id, j.name, j.playbook_id, j.cron FROM scheduled_jobs j
				WHERE j.enabled
				  AND (j.last_run_at IS NULL OR j.last_run_at < now() - interval '1 minute')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []ScheduledJobRow
	for rows.Next() {
		var j ScheduledJobRow
		if err := rows.Scan(&j.ID, &j.Name, &j.PlaybookID, &j.Cron); err == nil {
			jobs = append(jobs, j)
		}
	}
	return jobs, nil
}

// ClaimScheduledJob claims a job row for this minute.
func (s *pgxStore) ClaimScheduledJob(ctx context.Context, jobID uuid.UUID) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
					UPDATE scheduled_jobs SET last_run_at = now(), last_status = 'queued'
					WHERE id = $1 AND (last_run_at IS NULL OR last_run_at < now() - interval '1 minute')`, jobID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// LatestEnabledVersion returns the newest version of an enabled playbook.
func (s *pgxStore) LatestEnabledVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error) {
	var versionID uuid.UUID
	err := s.pool.QueryRow(ctx, `
					SELECT pv.id FROM playbook_versions pv
					JOIN playbooks p ON p.id = pv.playbook_id
					WHERE pv.playbook_id = $1 AND p.enabled
					ORDER BY pv.version DESC LIMIT 1`, playbookID).Scan(&versionID)
	return versionID, err
}

// MarkScheduledJobFailed records the scheduler failure status.
func (s *pgxStore) MarkScheduledJobFailed(ctx context.Context, jobID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE scheduled_jobs SET last_status = 'failed: no enabled version' WHERE id = $1`, jobID)
	return err
}
