// Approval gates: pause executions at consequential actions until an
// authorized analyst decides. Approve resumes the run; reject/expiry halts it.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"soar/backend/internal/nodes"
)

// PauseForApproval parks a running execution: the approval node is persisted
// as waiting_approval, an approval_requests row is created (with approver
// notifications), and the execution status becomes waiting_approval.
func (e *Engine) PauseForApproval(ctx context.Context, rs *runState, key string, attempt int) (string, error) {
	cn := rs.graph.nodeByKey(key)
	cfg := map[string]any{}
	_ = json.Unmarshal(cn.Config, &cfg)

	roles, _ := cfg["roles"].(string)
	if roles == "" {
		roles = "approver"
	}
	ttl := 4.0
	if t, ok := cfg["ttl_hours"].(float64); ok && t > 0 && t <= 72 {
		ttl = t
	}

	alertTitle := ""
	alertIDStr := ""
	if rs.alert != nil {
		if t, ok := rs.alert["title"].(string); ok {
			alertTitle = t
		}
		if id, ok := rs.alert["id"].(string); ok {
			alertIDStr = id
		}
	}
	action := fmt.Sprintf("Approve continuation of %s", rs.execPlaybookName)
	detail := fmt.Sprintf("Execution %s paused at node %q. Review before the run continues.", rs.exec.ID, cn.Label)

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.log.Error("approval pause: begin", "err", err)
		return "failed", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Node row: waiting_approval (attempt preserved).
	if _, err = tx.Exec(ctx, `
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, started_at, input, logs)
		VALUES ($1, $2, $3, $4, $5, 'waiting_approval', now(), $6, $7)
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'waiting_approval', started_at = now()`,
		rs.exec.ID, key, cn.Type, cn.Label, attempt, marshalOrEmpty(e.collectInputs(rs, key)),
		marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "approval gate opened - execution paused", Level: "warn"}})); err != nil {
		e.log.Error("approval pause: node row", "err", err)
		return "failed", err
	}

	// Approval request.
	var approvalID uuid.UUID
	if err = tx.QueryRow(ctx, `
		INSERT INTO approval_requests (execution_id, node_key, action, detail, severity, playbook_name, alert_ref, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), now() + make_interval(hours => $8))
		RETURNING id`,
		rs.exec.ID, key, action, detail, "high", rs.execPlaybookName, alertIDStr, ttl).Scan(&approvalID); err != nil {
		e.log.Error("approval pause: request row", "err", err)
		return "failed", err
	}

	// Notify approver roles.
	for _, role := range []string{"approver", "admin"} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ($1, 'Approval required', $2, 'approval')`, role, action+" - expires in "+fmt.Sprintf("%.0fh", ttl)); err != nil {
			e.log.Error("approval pause: notify", "err", err, "role", role)
			return "failed", err
		}
	}

	// Execution: waiting_approval.
	if _, err := tx.Exec(ctx, `
		UPDATE executions SET status = 'waiting_approval', lease_owner = NULL, lease_expires_at = NULL
		WHERE id = $1`, rs.exec.ID); err != nil {
		e.log.Error("approval pause: exec status", "err", err)
		return "failed", err
	}
	if err := tx.Commit(ctx); err != nil {
		e.log.Error("approval pause: commit", "err", err)
		return "failed", err
	}

	e.log.Info("execution paused for approval", "exec", rs.exec.ID, "approval", approvalID, "alert", alertTitle)
	_ = alertTitle
	return "waiting_approval", nil
}

// DecideApproval applies an approval decision: approved resumes the execution
// (node succeeded with decision output); rejected cancels the run.
func (e *Engine) DecideApproval(ctx context.Context, approvalID uuid.UUID, decision, comment, deciderName string, deciderID *uuid.UUID) error {
	var execID uuid.UUID
	var nodeKey string
	var state string
	err := e.pool.QueryRow(ctx, `
		SELECT execution_id, node_key, state FROM approval_requests WHERE id = $1`, approvalID).
		Scan(&execID, &nodeKey, &state)
	if err != nil {
		return err
	}
	if state != "pending" {
		return fmt.Errorf("approval already %s", state)
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE approval_requests SET state = $2, decided_by = $3, decided_by_name = $4, decided_at = now(), comment = $5
		WHERE id = $1 AND state = 'pending'`, approvalID, decision, deciderID, deciderName, comment); err != nil {
		return err
	}

	switch decision {
	case "approved":
		if _, err := tx.Exec(ctx, `
			UPDATE node_executions
			SET status = 'succeeded', ended_at = now(), output = $3,
			    logs = logs || $4::jsonb
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`,
			execID, nodeKey,
			marshalOrEmpty(map[string]any{"decision": "approved", "approvedBy": deciderName}),
			marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "approved by " + deciderName + " - resuming", Level: "info"}})); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
			WHERE id = $1 AND status = 'waiting_approval'`, execID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ('analyst', 'Approval granted', $1, 'approval')`, deciderName+" approved: "+deciderName); err != nil {
			return err
		}
	case "rejected":
		if _, err := tx.Exec(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = now(),
			    logs = logs || $3::jsonb
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`,
			execID, nodeKey,
			marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "rejected by " + deciderName + " - execution halted", Level: "error"}})); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE executions SET status = 'cancelled', ended_at = now(), error = $2
			WHERE id = $1 AND status = 'waiting_approval'`, execID, "rejected by "+deciderName); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	if decision == "approved" {
		// Re-enqueue for the workers.
		if err := e.enqueue(ctx, execID); err != nil {
			return err
		}
	}
	e.log.Info("approval decided", "approval", approvalID, "decision", decision, "by", deciderName)
	return nil
}

// ExpireApprovals marks overdue approvals and fails their executions with an
// escalation notification to admins.
func (e *Engine) ExpireApprovals(ctx context.Context) (int, error) {
	rows, err := e.pool.Query(ctx, `
		UPDATE approval_requests SET state = 'expired'
		WHERE state = 'pending' AND expires_at < now()
		RETURNING id, execution_id, node_key, action`)
	if err != nil {
		return 0, err
	}
	type expired struct {
		id      uuid.UUID
		execID  uuid.UUID
		nodeKey string
		action  string
	}
	var list []expired
	for rows.Next() {
		var x expired
		if err := rows.Scan(&x.id, &x.execID, &x.nodeKey, &x.action); err == nil {
			list = append(list, x)
		}
	}
	rows.Close()

	for _, x := range list {
		if _, err := e.pool.Exec(ctx, `
			UPDATE node_executions SET status = 'cancelled', ended_at = now(), error = 'approval expired'
			WHERE execution_id = $1 AND node_key = $2 AND status = 'waiting_approval'`, x.execID, x.nodeKey); err != nil {
			continue
		}
		if _, err := e.pool.Exec(ctx, `
			UPDATE executions SET status = 'failed', ended_at = now(), error = 'approval expired - escalated to admin'
			WHERE id = $1 AND status = 'waiting_approval'`, x.execID); err != nil {
			continue
		}
		_, _ = e.pool.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ('admin', 'Approval expired - escalated', $1, 'approval')`, "No decision on: "+x.action)
		e.log.Warn("approval expired", "approval", x.id, "exec", x.execID)
	}
	return len(list), nil
}
