// Approval gates: pause executions at consequential actions until an
// authorized analyst decides. Approve resumes the run; reject/expiry halts it.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"soar/backend/nodes"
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

	p := ApprovalPause{
		ExecID:       rs.exec.ID,
		NodeKey:      key,
		NodeType:     cn.Type,
		NodeLabel:    cn.Label,
		Attempt:      attempt,
		Input:        marshalOrEmpty(e.collectInputs(rs, key)),
		Logs:         marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "approval gate opened - execution paused", Level: "warn"}}),
		Action:       action,
		Detail:       detail,
		PlaybookName: rs.execPlaybookName,
		AlertRef:     alertIDStr,
		TTLHours:     ttl,
		Roles:        []string{"approver", "admin"},
		NotifyBody:   action + " - expires in " + fmt.Sprintf("%.0fh", ttl),
	}
	approvalID, err := e.store.PauseForApproval(ctx, p)
	if err != nil {
		e.log.Error("approval pause", "err", err)
		return "failed", err
	}

	e.log.Info("execution paused for approval", "exec", rs.exec.ID, "approval", approvalID, "alert", alertTitle)
	_ = alertTitle
	return "waiting_approval", nil
}

// DecideApproval applies an approval decision: approved resumes the execution
// (node succeeded with decision output); rejected cancels the run.
func (e *Engine) DecideApproval(ctx context.Context, approvalID uuid.UUID, decision, comment, deciderName string, deciderID *uuid.UUID) error {
	target, err := e.store.GetApprovalTarget(ctx, approvalID)
	if err != nil {
		return err
	}
	if target.State != "pending" {
		return fmt.Errorf("approval already %s", target.State)
	}

	d := ApprovalDecision{
		ApprovalID:  approvalID,
		Decision:    decision,
		ExecID:      target.ExecID,
		NodeKey:     target.NodeKey,
		DeciderID:   deciderID,
		DeciderName: deciderName,
		Comment:     comment,
		RejectError: "rejected by " + deciderName,
	}
	switch decision {
	case "approved":
		d.ApprovedOutput = marshalOrEmpty(map[string]any{"decision": "approved", "approvedBy": deciderName})
		d.ApprovedLog = marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "approved by " + deciderName + " - resuming", Level: "info"}})
		d.GrantedNotifyBody = deciderName + " approved: " + deciderName
	case "rejected":
		d.RejectedLog = marshalLogs([]nodes.LogLine{{TS: time.Now().UTC(), Msg: "rejected by " + deciderName + " - execution halted", Level: "error"}})
	}
	if err := e.store.DecideApproval(ctx, d); err != nil {
		return err
	}

	if decision == "approved" {
		// Re-enqueue for the workers.
		if err := e.enqueue(ctx, target.ExecID); err != nil {
			return err
		}
	}
	e.log.Info("approval decided", "approval", approvalID, "decision", decision, "by", deciderName)
	return nil
}

// ExpireApprovals marks overdue approvals and fails their executions with an
// escalation notification to admins.
func (e *Engine) ExpireApprovals(ctx context.Context) (int, error) {
	list, err := e.store.ExpireApprovalRequests(ctx)
	if err != nil {
		return 0, err
	}

	for _, x := range list {
		if err := e.store.FailExpiredApprovalNode(ctx, x.ExecID, x.NodeKey); err != nil {
			continue
		}
		if err := e.store.FailExpiredApprovalExec(ctx, x.ExecID); err != nil {
			continue
		}
		_ = e.store.NotifyAdminApprovalExpired(ctx, "No decision on: "+x.Action)
		e.log.Warn("approval expired", "approval", x.ID, "exec", x.ExecID)
	}
	return len(list), nil
}
