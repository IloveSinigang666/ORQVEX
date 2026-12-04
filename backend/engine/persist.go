// Persistence helpers: node-run state, execution finalization, alert fetch.
package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"soar/backend/nodes"
)

func marshalOrEmpty(v any) []byte {
	if v == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func marshalLogs(lines []nodes.LogLine) []byte {
	if lines == nil {
		lines = []nodes.LogLine{}
	}
	b, err := json.Marshal(lines)
	if err != nil {
		return []byte("[]")
	}
	return b
}

func (e *Engine) persistNodeSkipped(ctx context.Context, rs *runState, key string) {
	cn := rs.graph.nodeByKey(key)
	err := e.store.UpsertNodeSkipped(ctx, rs.exec.ID, key, cn.Type, cn.Label)
	if err != nil {
		e.log.Error("persist skip", "err", err, "node", key)
	}
}

func (e *Engine) persistNodeCompletion(ctx context.Context, rs *runState, key string, output map[string]any, err error) {
	st := rs.status[key]
	status := st.status
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		if len(errMsg) > 1000 {
			errMsg = errMsg[:1000]
		}
	}
	// Only the attempt row that actually ran gets the terminal state — stale
	// rows from interrupted runs must never be resurrected as 'succeeded'.
	execErr := e.store.UpdateNodeCompletion(ctx, rs.exec.ID, key, st.attempt, status, marshalOrEmpty(output), errMsg)
	if execErr != nil {
		e.log.Error("persist completion", "err", execErr, "node", key)
	}
}

// persistNodeStatuses is used on cancellation so the UI reflects reality.
func (e *Engine) persistNodeStatuses(ctx context.Context, rs *runState) {
	for key, st := range rs.status {
		if st.status == "running" {
			e.persistNodeCompletion(ctx, rs, key, st.output, nil)
		}
	}
	_ = e.store.CancelPendingNodes(ctx, rs.exec.ID)
}

// finalizeExecution records the terminal state and duration.
func (e *Engine) finalizeExecution(ctx context.Context, execID uuid.UUID, status string, rs *runState, ended time.Time) error {
	var errMsg *string
	if status == "failed" {
		// Surface the first failed node's error.
		nodeErr, _ := e.store.LatestFailedNodeError(ctx, execID)
		if nodeErr != nil {
			errMsg = nodeErr
		}
	}
	started, _ := e.store.GetExecutionStartedAt(ctx, execID)
	var durMs *int
	if started != nil {
		d := int(ended.Sub(*started).Milliseconds())
		durMs = &d
	}
	return e.store.FinalizeExecution(ctx, execID, status, ended, durMs, errMsg)
}

// playbookName resolves a playbook display name (used in approval records).
func (e *Engine) playbookName(ctx context.Context, id uuid.UUID) (string, error) {
	return e.store.GetPlaybookName(ctx, id)
}

// fetchAlertMap loads the triggering alert as a generic map for the context.
func (e *Engine) fetchAlertMap(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	row, err := e.store.GetAlertRow(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}
	raw := map[string]any{
		"id": row.ID, "dedupKey": row.DedupKey, "title": row.Title, "description": row.Description,
		"severity": row.Severity, "confidence": row.Confidence, "category": row.Category,
		"sourceType": row.SourceType, "source": row.SourceName, "sourceRef": row.SourceRef,
		"receivedAt": row.ReceivedAt.UTC().Format(time.RFC3339), "status": row.Status,
		"asset":     map[string]any{"hostname": row.Hostname, "ip": row.IP, "os": row.OS, "owner": row.Owner},
		"labels":    row.Labels,
	}
	if row.Correlation != nil {
		raw["correlationId"] = *row.Correlation
	}
	// indicators
	inds, ierr := e.store.ListAlertIndicators(ctx, id)
	if ierr == nil {
		list := []any{}
		for _, ind := range inds {
			list = append(list, map[string]any{"type": ind.Type, "value": ind.Value, "confidence": ind.Confidence, "tlp": ind.TLP})
		}
		raw["indicators"] = list
	}
	var m map[string]any
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// Recovery sweep: requeue executions whose lease expired while running and
// mark their interrupted node attempts as failed so history stays accurate.
func (e *Engine) RecoverySweep(ctx context.Context) (int, error) {
	n, err := e.store.RequeueExpiredLeases(ctx)
	if err != nil {
		return 0, err
	}
	_ = e.store.FailInterruptedNodes(ctx)
	return int(n), nil
}

// TriggerFromAlert fans out alert-triggered playbooks. Returns execution IDs created.
func (e *Engine) TriggerFromAlert(ctx context.Context, alertID uuid.UUID, severity string) ([]uuid.UUID, error) {
	refs, err := e.store.ListAlertTriggeredPlaybooks(ctx)
	if err != nil {
		return nil, err
	}

	var created []uuid.UUID
	for _, ref := range refs {
		// Check the trigger node's severity filter.
		compiledRaw, err := e.store.GetPlaybookCompiled(ctx, ref.VersionID)
		if err != nil {
			continue
		}
		var graph CompiledGraph
		if err := json.Unmarshal(compiledRaw, &graph); err != nil {
			continue
		}
		passes := true
		for _, n := range graph.Nodes {
			if n.Type == "trigger.alert" {
				var cfg struct {
					Severity string `json:"severity"`
				}
				_ = json.Unmarshal(n.Config, &cfg)
				minRank := nodes.SeverityRank[cfg.Severity]
				if minRank == 0 {
					minRank = nodes.SeverityRank["medium"]
				}
				if nodes.SeverityRank[severity] < minRank {
					passes = false
				}
				break
			}
		}
		if !passes {
			continue
		}
		execID, err := e.CreateExecution(ctx, ref.PlaybookID, ref.VersionID, "alert", alertID.String(), &alertID, map[string]any{})
		if err != nil {
			e.log.Error("trigger from alert", "err", err, "playbook", ref.PlaybookID)
			continue
		}
		created = append(created, execID)
	}
	return created, nil
}

// CreateExecution inserts a queued execution row.
func (e *Engine) CreateExecution(ctx context.Context, playbookID, versionID uuid.UUID, trigger, triggerRef string, alertID *uuid.UUID, input map[string]any) (uuid.UUID, error) {
	return e.store.CreateExecution(ctx, playbookID, versionID, trigger, triggerRef, alertID, marshalOrEmpty(input))
}
