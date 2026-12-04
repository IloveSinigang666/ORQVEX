package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"soar/backend/engine"
)

// EngineStore implements engine.Store on SQLite.
//
// Porting notes (mirrors of pgx mechanisms):
//   - make_interval / now() + interval  -> Go-computed fixed-width UTC bounds
//   - DISTINCT ON (node_key) ... ORDER BY node_key, attempt DESC
//        -> GROUP BY node_key + bare columns with MAX(attempt) (SQLite
//           documents that bare columns come from the max row)
//   - compiled @> '{"nodes":[{"type":"trigger.alert"}]}'
//        -> EXISTS (SELECT 1 FROM json_each(compiled,'$.nodes')
//                   WHERE json_extract(value,'$.type') = 'trigger.alert')
//   - logs = logs || $x::jsonb -> json_insert(logs,'$[#]',json(?))
//   - EXTRACT(EPOCH ...) * 1000 -> julianday difference * 86400000
//   - UPDATE ... FROM (FailInterruptedNodes) -> SQLite UPDATE...FROM (3.33+)
type EngineStore struct {
	db *sql.DB
}

var _ engine.Store = (*EngineStore)(nil)

func NewEngineStore(db *sql.DB) *EngineStore { return &EngineStore{db: db} }

// ---- claim / lease / status ----

// LoadAndClaim claims the execution and loads its compiled graph in one
// transaction. A missing or non-claimable row yields claimed=false.
func (s *EngineStore) LoadAndClaim(ctx context.Context, execID uuid.UUID, leaseOwner string, leaseTTLSeconds int) (*engine.ExecRow, []byte, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	lease := fmtTS(now.Add(time.Duration(leaseTTLSeconds) * time.Second))

	var exec engine.ExecRow
	var started sql.NullString
	err = tx.QueryRowContext(ctx, `
		UPDATE executions SET status = 'running', started_at = COALESCE(started_at, ?2),
			lease_owner = ?3, lease_expires_at = ?4
		WHERE id = ?1 AND status IN ('queued','running')
		RETURNING id, playbook_id, version_id, status, trigger, trigger_ref, alert_id,
			CAST(input AS BLOB), CAST(vars AS BLOB), started_at`,
		execID.String(), fmtTS(now), leaseOwner, lease).
		Scan(&exec.ID, &exec.PlaybookID, &exec.VersionID, &exec.Status, &exec.Trigger,
			&exec.TriggerRef, &exec.AlertID, &exec.Input, &exec.Vars, &started)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, nil // not found / not claimable
		}
		return nil, nil, false, err
	}
	if started.Valid && started.String != "" {
		if t, err := parseTS(started.String); err == nil {
			exec.StartedAt = &t
		}
	}

	var compiledRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT compiled FROM playbook_versions WHERE id = ?`, exec.VersionID.String()).Scan(&compiledRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	var graph engine.CompiledGraph
	if err := json.Unmarshal(compiledRaw, &graph); err != nil {
		return nil, nil, false, fmt.Errorf("corrupt compiled graph: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, false, err
	}
	return &exec, compiledRaw, true, nil
}

// HeartbeatLease extends the lease of a running execution.
func (s *EngineStore) HeartbeatLease(ctx context.Context, execID uuid.UUID, ttlSeconds float64) error {
	lease := fmtTS(time.Now().UTC().Add(time.Duration(ttlSeconds * float64(time.Second))))
	_, err := s.db.ExecContext(ctx,
		`UPDATE executions SET lease_expires_at = ? WHERE id = ? AND status = 'running'`, lease, execID.String())
	return err
}

// GetExecutionStatus reads the live execution status (cancellation poll).
func (s *EngineStore) GetExecutionStatus(ctx context.Context, execID uuid.UUID) (string, error) {
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM executions WHERE id = ?`, execID.String()).Scan(&status)
	return status, err
}

// ---- node history (crash recovery) ----

// MaxNodeAttempts returns the highest attempt seen per node key.
func (s *EngineStore) MaxNodeAttempts(ctx context.Context, execID uuid.UUID) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT node_key, max(attempt) FROM node_executions
		WHERE execution_id = ? GROUP BY node_key`, execID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	maxAttempts := map[string]int{}
	for rows.Next() {
		var key string
		var attempt int
		if err := rows.Scan(&key, &attempt); err == nil {
			maxAttempts[key] = attempt
		}
	}
	return maxAttempts, rows.Err()
}

// LatestNodeStatuses returns the newest-attempt row per node key
// (DISTINCT ON -> GROUP BY + MAX(attempt) bare-column selection).
func (s *EngineStore) LatestNodeStatuses(ctx context.Context, execID uuid.UUID) ([]engine.NodeHistoryRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT node_key, status, output, MAX(attempt)
		FROM node_executions
		WHERE execution_id = ?
		GROUP BY node_key`, execID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.NodeHistoryRow
	for rows.Next() {
		var r engine.NodeHistoryRow
		if err := rows.Scan(&r.Key, &r.Status, &r.Output, new(int)); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- node execution rows ----

// UpsertNodeRunning writes/refreshes the per-attempt running row.
func (s *EngineStore) UpsertNodeRunning(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string, attempt int, input, logs []byte) error {
	_, err := s.db.ExecContext(ctx, `
			INSERT INTO node_executions (id, execution_id, node_key, node_type, label, attempt, status, started_at, input, logs)
			VALUES (?, ?, ?, ?, ?, ?, 'running', ?, ?, ?)
			ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'running', started_at = excluded.started_at`,
		uuidNew(), execID.String(), nodeKey, nodeType, label, attempt, nowTS(), input, logs)
	return err
}

// UpdateNodeLogs stores final logs on the last attempt row.
func (s *EngineStore) UpdateNodeLogs(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, logs []byte) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE node_executions SET logs = ? WHERE execution_id = ? AND node_key = ? AND attempt = ?`,
		logs, execID.String(), nodeKey, attempt)
	return err
}

// UpsertNodeSkipped writes the skipped row for a pruned node.
func (s *EngineStore) UpsertNodeSkipped(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO node_executions (id, execution_id, node_key, node_type, label, attempt, status, ended_at, logs)
		VALUES (?, ?, ?, ?, ?, 1, 'skipped', ?, '[]')
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'skipped', ended_at = excluded.ended_at`,
		uuidNew(), execID.String(), nodeKey, nodeType, label, nowTS())
	return err
}

// UpdateNodeCompletion marks the running attempt row terminal.
func (s *EngineStore) UpdateNodeCompletion(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, status string, output []byte, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE node_executions
		SET status = ?, output = ?, error = NULLIF(?, ''), ended_at = ?,
			duration_ms = CAST(MAX(0, (julianday(?) - julianday(started_at)) * 86400000.0) AS INTEGER)
		WHERE execution_id = ? AND node_key = ? AND attempt = ? AND status = 'running'`,
		status, output, errMsg, nowTS(), nowTS(), execID.String(), nodeKey, attempt)
	return err
}

// CancelPendingNodes cancels every non-terminal node row of the run.
func (s *EngineStore) CancelPendingNodes(ctx context.Context, execID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE node_executions SET status = 'cancelled', ended_at = ?
		WHERE execution_id = ? AND status IN ('running','pending')`, nowTS(), execID.String())
	return err
}

// ---- finalization ----

// LatestFailedNodeError returns the most recent failed node's error text.
func (s *EngineStore) LatestFailedNodeError(ctx context.Context, execID uuid.UUID) (*string, error) {
	var nodeErr sql.NullString
	err := s.db.QueryRowContext(ctx, `
			SELECT error FROM node_executions
			WHERE execution_id = ? AND status = 'failed' AND error IS NOT NULL
			ORDER BY ended_at DESC LIMIT 1`, execID.String()).Scan(&nodeErr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !nodeErr.Valid {
		return nil, nil
	}
	return &nodeErr.String, nil
}

// GetExecutionStartedAt returns the execution start timestamp.
func (s *EngineStore) GetExecutionStartedAt(ctx context.Context, execID uuid.UUID) (*time.Time, error) {
	var started sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT started_at FROM executions WHERE id = ?`, execID.String()).Scan(&started)
	if err != nil {
		return nil, err
	}
	return parseNullTS(started)
}

// FinalizeExecution records the terminal execution state.
func (s *EngineStore) FinalizeExecution(ctx context.Context, execID uuid.UUID, status string, ended time.Time, durationMs *int, errMsg *string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE executions SET status = ?, ended_at = ?, duration_ms = ?, error = ?,
			lease_owner = NULL, lease_expires_at = NULL
		WHERE id = ?`,
		status, fmtTS(ended), durationMs, errMsg, execID.String())
	return err
}

// ---- context loading ----

// GetPlaybookName resolves a playbook display name.
func (s *EngineStore) GetPlaybookName(ctx context.Context, id uuid.UUID) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM playbooks WHERE id = ?`, id.String()).Scan(&name)
	return name, err
}

// GetAlertRow loads the triggering alert row (nil when missing).
func (s *EngineStore) GetAlertRow(ctx context.Context, id uuid.UUID) (*engine.AlertRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.dedup_key, a.title, a.description, a.severity, a.confidence, a.category,
			a.source_type, a.source_name, a.source_ref, a.received_at, a.status,
			COALESCE(a.asset_hostname,''), COALESCE(a.asset_ip,''), COALESCE(a.asset_os,''), COALESCE(a.asset_owner,''),
			a.labels, a.correlation_id
		FROM alerts a WHERE a.id = ?`, id.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var r engine.AlertRow
	var labelsJSON string
	var receivedAt string
	var correlation sql.NullString
	if err := rows.Scan(&r.ID, &r.DedupKey, &r.Title, &r.Description, &r.Severity, &r.Confidence, &r.Category,
		&r.SourceType, &r.SourceName, &r.SourceRef, &receivedAt, &r.Status,
		&r.Hostname, &r.IP, &r.OS, &r.Owner, &labelsJSON, &correlation); err != nil {
		return nil, err
	}
	if r.ReceivedAt, err = parseTS(receivedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(labelsJSON), &r.Labels)
	if correlation.Valid && correlation.String != "" {
		r.Correlation = &correlation.String
	}
	return &r, rows.Err()
}

// ListAlertIndicators returns the alert's indicators.
func (s *EngineStore) ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]engine.AlertIndicator, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT type, value, confidence, tlp FROM alert_indicators WHERE alert_id = ?`, alertID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []engine.AlertIndicator{}
	for rows.Next() {
		var ind engine.AlertIndicator
		if err := rows.Scan(&ind.Type, &ind.Value, &ind.Confidence, &ind.TLP); err == nil {
			out = append(out, ind)
		}
	}
	return out, rows.Err()
}

// ---- recovery / fan-out ----

// RequeueExpiredLeases requeues executions whose lease lapsed while running.
func (s *EngineStore) RequeueExpiredLeases(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
		WHERE status = 'running' AND lease_expires_at < ?`, nowTS())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FailInterruptedNodes marks running attempts of queued executions failed
// (UPDATE...FROM, supported by SQLite 3.33+).
func (s *EngineStore) FailInterruptedNodes(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE node_executions AS ne
		SET status = 'failed', error = 'interrupted by worker restart', ended_at = ?
		FROM executions AS e
		WHERE ne.execution_id = e.id AND e.status = 'queued' AND ne.status = 'running'`, nowTS())
	return err
}

// ListAlertTriggeredPlaybooks returns enabled playbooks whose latest version
// contains an alert trigger (jsonb @> containment -> json_each EXISTS).
func (s *EngineStore) ListAlertTriggeredPlaybooks(ctx context.Context) ([]engine.PlaybookVersionRef, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT p.id, pv.id
		FROM playbooks p
		JOIN playbook_versions pv ON pv.id = (
			SELECT id FROM playbook_versions WHERE playbook_id = p.id ORDER BY version DESC LIMIT 1)
		WHERE p.enabled
		  AND EXISTS (
			SELECT 1 FROM json_each(pv.compiled, '$.nodes')
			WHERE json_extract(value, '$.type') = 'trigger.alert'
		  )`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.PlaybookVersionRef
	for rows.Next() {
		var ref engine.PlaybookVersionRef
		var playbookID, versionID string
		if err := rows.Scan(&playbookID, &versionID); err != nil {
			continue
		}
		if ref.PlaybookID, err = uuid.Parse(playbookID); err != nil {
			continue
		}
		if ref.VersionID, err = uuid.Parse(versionID); err != nil {
			continue
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// GetPlaybookCompiled loads a version's compiled snapshot.
func (s *EngineStore) GetPlaybookCompiled(ctx context.Context, versionID uuid.UUID) ([]byte, error) {
	var compiledRaw []byte
	err := s.db.QueryRowContext(ctx, `SELECT compiled FROM playbook_versions WHERE id = ?`, versionID.String()).Scan(&compiledRaw)
	return compiledRaw, err
}

// CreateExecution inserts a queued execution and returns its id.
func (s *EngineStore) CreateExecution(ctx context.Context, playbookID, versionID uuid.UUID, trigger, triggerRef string, alertID *uuid.UUID, input []byte) (uuid.UUID, error) {
	id := uuidNew()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO executions (id, playbook_id, version_id, trigger, trigger_ref, alert_id, input, created_at)
		VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`,
		id, playbookID.String(), versionID.String(), trigger, triggerRef, alertID, input, nowTS())
	if err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// ---- approvals ----

// PauseForApproval runs the whole pause transaction: node row upsert,
// approval request insert, role notifications, execution status flip.
func (s *EngineStore) PauseForApproval(ctx context.Context, p engine.ApprovalPause) (uuid.UUID, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	expires := fmtTS(now.Add(time.Duration(p.TTLHours * float64(time.Hour))))

	// Node row: waiting_approval (attempt preserved).
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO node_executions (id, execution_id, node_key, node_type, label, attempt, status, started_at, input, logs)
		VALUES (?, ?, ?, ?, ?, ?, 'waiting_approval', ?, ?, ?)
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'waiting_approval', started_at = excluded.started_at`,
		uuidNew(), p.ExecID.String(), p.NodeKey, p.NodeType, p.NodeLabel, p.Attempt, fmtTS(now), p.Input, p.Logs); err != nil {
		return uuid.Nil, err
	}

	// Approval request.
	approvalID := uuidNew()
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO approval_requests (id, execution_id, node_key, action, detail, severity, playbook_name, alert_ref, expires_at, requested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)`,
		approvalID, p.ExecID.String(), p.NodeKey, p.Action, p.Detail, "high", p.PlaybookName, p.AlertRef, expires, fmtTS(now)); err != nil {
		return uuid.Nil, err
	}

	// Notify approver roles.
	for _, role := range p.Roles {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO notifications (id, role_target, title, body, kind, created_at)
			VALUES (?, ?, 'Approval required', ?, 'approval', ?)`, uuidNew(), role, p.NotifyBody, nowTS()); err != nil {
			return uuid.Nil, err
		}
	}

	// Execution: waiting_approval.
	if _, err := tx.ExecContext(ctx, `
		UPDATE executions SET status = 'waiting_approval', lease_owner = NULL, lease_expires_at = NULL
		WHERE id = ?`, p.ExecID.String()); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(approvalID)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// GetApprovalTarget reads an approval request's execution/node/state.
func (s *EngineStore) GetApprovalTarget(ctx context.Context, approvalID uuid.UUID) (engine.ApprovalTarget, error) {
	var t engine.ApprovalTarget
	var execID string
	err := s.db.QueryRowContext(ctx, `
		SELECT execution_id, node_key, state FROM approval_requests WHERE id = ?`, approvalID.String()).
		Scan(&execID, &t.NodeKey, &t.State)
	if err != nil {
		return t, err
	}
	t.ExecID, err = uuid.Parse(execID)
	return t, err
}

// DecideApproval applies the decision transaction.
func (s *EngineStore) DecideApproval(ctx context.Context, d engine.ApprovalDecision) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := nowTS()

	if _, err := tx.ExecContext(ctx, `
		UPDATE approval_requests SET state = ?, decided_by = ?, decided_by_name = ?, decided_at = ?, comment = ?
		WHERE id = ? AND state = 'pending'`,
		d.Decision, d.DeciderID, d.DeciderName, now, d.Comment, d.ApprovalID.String()); err != nil {
		return err
	}

	switch d.Decision {
	case "approved":
		if _, err := tx.ExecContext(ctx, `
			UPDATE node_executions
			SET status = 'succeeded', ended_at = ?, output = ?,
			    logs = json_insert(logs, '$[#]', json(?))
			WHERE execution_id = ? AND node_key = ? AND status = 'waiting_approval'`,
			now, d.ApprovedOutput, string(d.ApprovedLog), d.ExecID.String(), d.NodeKey); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
			WHERE id = ? AND status = 'waiting_approval'`, d.ExecID.String()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO notifications (id, role_target, title, body, kind, created_at)
			VALUES (?, 'analyst', 'Approval granted', ?, 'approval', ?)`, uuidNew(), d.GrantedNotifyBody, now); err != nil {
			return err
		}
	case "rejected":
		if _, err := tx.ExecContext(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = ?,
			    logs = json_insert(logs, '$[#]', json(?))
			WHERE execution_id = ? AND node_key = ? AND status = 'waiting_approval'`,
			now, string(d.RejectedLog), d.ExecID.String(), d.NodeKey); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE executions SET status = 'cancelled', ended_at = ?, error = ?
			WHERE id = ? AND status = 'waiting_approval'`, now, d.RejectError, d.ExecID.String()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ExpireApprovalRequests expires overdue pending approvals.
func (s *EngineStore) ExpireApprovalRequests(ctx context.Context) ([]engine.ExpiredApproval, error) {
	rows, err := s.db.QueryContext(ctx, `
		UPDATE approval_requests SET state = 'expired'
		WHERE state = 'pending' AND expires_at < ?
		RETURNING id, execution_id, node_key, action`, nowTS())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []engine.ExpiredApproval
	for rows.Next() {
		var x engine.ExpiredApproval
		var id, execID string
		if err := rows.Scan(&id, &execID, &x.NodeKey, &x.Action); err == nil {
			if x.ID, err = uuid.Parse(id); err != nil {
				continue
			}
			if x.ExecID, err = uuid.Parse(execID); err != nil {
				continue
			}
			list = append(list, x)
		}
	}
	return list, rows.Err()
}

// FailExpiredApprovalNode cancels the parked node row.
func (s *EngineStore) FailExpiredApprovalNode(ctx context.Context, execID uuid.UUID, nodeKey string) error {
	_, err := s.db.ExecContext(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = ?, error = 'approval expired'
			WHERE execution_id = ? AND node_key = ? AND status = 'waiting_approval'`, nowTS(), execID.String(), nodeKey)
	return err
}

// FailExpiredApprovalExec fails the parked execution.
func (s *EngineStore) FailExpiredApprovalExec(ctx context.Context, execID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `
			UPDATE executions SET status = 'failed', ended_at = ?, error = 'approval expired - escalated to admin'
			WHERE id = ? AND status = 'waiting_approval'`, nowTS(), execID.String())
	return err
}

// NotifyAdminApprovalExpired sends the escalation notification.
func (s *EngineStore) NotifyAdminApprovalExpired(ctx context.Context, body string) error {
	_, err := s.db.ExecContext(ctx, `
			INSERT INTO notifications (id, role_target, title, body, kind, created_at)
			VALUES (?, 'admin', 'Approval expired - escalated', ?, 'approval', ?)`, uuidNew(), body, nowTS())
	return err
}

// ---- scheduler ----

// ListQueuedExecutions returns up to 100 queued executions, oldest first.
func (s *EngineStore) ListQueuedExecutions(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM executions WHERE status = 'queued' ORDER BY created_at ASC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			if parsed, err := uuid.Parse(id); err == nil {
				ids = append(ids, parsed)
			}
		}
	}
	return ids, rows.Err()
}

// ListDueScheduledJobs lists enabled scheduled jobs eligible to fire.
func (s *EngineStore) ListDueScheduledJobs(ctx context.Context) ([]engine.ScheduledJobRow, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-time.Minute)) // now() - interval '1 minute'
	rows, err := s.db.QueryContext(ctx, `
				SELECT j.id, j.name, j.playbook_id, j.cron FROM scheduled_jobs j
				WHERE j.enabled
				  AND (j.last_run_at IS NULL OR j.last_run_at < ?)`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []engine.ScheduledJobRow
	for rows.Next() {
		var j engine.ScheduledJobRow
		var id, playbookID string
		if err := rows.Scan(&id, &j.Name, &playbookID, &j.Cron); err == nil {
			if j.ID, err = uuid.Parse(id); err != nil {
				continue
			}
			if j.PlaybookID, err = uuid.Parse(playbookID); err != nil {
				continue
			}
			jobs = append(jobs, j)
		}
	}
	return jobs, rows.Err()
}

// ClaimScheduledJob claims a job row for this minute.
func (s *EngineStore) ClaimScheduledJob(ctx context.Context, jobID uuid.UUID) (bool, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-time.Minute))
	res, err := s.db.ExecContext(ctx, `
					UPDATE scheduled_jobs SET last_run_at = ?, last_status = 'queued'
					WHERE id = ? AND (last_run_at IS NULL OR last_run_at < ?)`, nowTS(), jobID.String(), cutoff)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// LatestEnabledVersion returns the newest version of an enabled playbook.
func (s *EngineStore) LatestEnabledVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error) {
	var versionID string
	err := s.db.QueryRowContext(ctx, `
					SELECT pv.id FROM playbook_versions pv
					JOIN playbooks p ON p.id = pv.playbook_id
					WHERE pv.playbook_id = ? AND p.enabled
					ORDER BY pv.version DESC LIMIT 1`, playbookID.String()).Scan(&versionID)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(versionID)
}

// MarkScheduledJobFailed records the scheduler failure status.
func (s *EngineStore) MarkScheduledJobFailed(ctx context.Context, jobID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_jobs SET last_status = 'failed: no enabled version' WHERE id = ?`, jobID.String())
	return err
}
