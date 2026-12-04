// Persistence helpers: node-run state, execution finalization, alert fetch.
package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"soar/backend/internal/nodes"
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
	_, err := e.pool.Exec(ctx, `
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, ended_at, logs)
		VALUES ($1, $2, $3, $4, 1, 'skipped', now(), '[]')
		ON CONFLICT (execution_id, node_key, attempt) DO UPDATE SET status = 'skipped', ended_at = now()`,
		rs.exec.ID, key, cn.Type, cn.Label)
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
	_, execErr := e.pool.Exec(ctx, `
		UPDATE node_executions
		SET status = $4, output = $5, error = NULLIF($6, ''), ended_at = now(),
			duration_ms = GREATEST(0, EXTRACT(EPOCH FROM (now() - started_at)) * 1000)::int
		WHERE execution_id = $1 AND node_key = $2 AND attempt = $3 AND status = 'running'`,
		rs.exec.ID, key, st.attempt, status, marshalOrEmpty(output), errMsg)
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
	_, _ = e.pool.Exec(ctx, `
		UPDATE node_executions SET status = 'cancelled', ended_at = now()
		WHERE execution_id = $1 AND status IN ('running','pending')`, rs.exec.ID)
}

// finalizeExecution records the terminal state and duration.
func (e *Engine) finalizeExecution(ctx context.Context, execID uuid.UUID, status string, rs *runState, ended time.Time) error {
	var errMsg *string
	if status == "failed" {
		// Surface the first failed node's error.
		var nodeErr *string
		_ = e.pool.QueryRow(ctx, `
			SELECT error FROM node_executions
			WHERE execution_id = $1 AND status = 'failed' AND error IS NOT NULL
			ORDER BY ended_at DESC LIMIT 1`, execID).Scan(&nodeErr)
		if nodeErr != nil {
			errMsg = nodeErr
		}
	}
	var started *time.Time
	_ = e.pool.QueryRow(ctx, `SELECT started_at FROM executions WHERE id = $1`, execID).Scan(&started)
	var durMs *int
	if started != nil {
		d := int(ended.Sub(*started).Milliseconds())
		durMs = &d
	}
	_, err := e.pool.Exec(ctx, `
		UPDATE executions SET status = $2, ended_at = $3, duration_ms = $4, error = $5,
			lease_owner = NULL, lease_expires_at = NULL
		WHERE id = $1`,
		execID, status, ended, durMs, errMsg)
	return err
}

// playbookName resolves a playbook display name (used in approval records).
func (e *Engine) playbookName(ctx context.Context, id uuid.UUID) (string, error) {
	var name string
	err := e.pool.QueryRow(ctx, `SELECT name FROM playbooks WHERE id = $1`, id).Scan(&name)
	return name, err
}

// fetchAlertMap loads the triggering alert as a generic map for the context.
func (e *Engine) fetchAlertMap(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	rows, err := e.pool.Query(ctx, `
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
	var m map[string]any
	var labels []string
	var correlation *string
	var received time.Time
	var idStr, dedup, title, desc, severity, category, sourceType, sourceName, sourceRef, status string
	var confidence int
	var hostname, ip, os, owner string
	if err := rows.Scan(&idStr, &dedup, &title, &desc, &severity, &confidence, &category,
		&sourceType, &sourceName, &sourceRef, &received, &status,
		&hostname, &ip, &os, &owner, &labels, &correlation); err != nil {
		return nil, err
	}
	raw := map[string]any{
		"id": idStr, "dedupKey": dedup, "title": title, "description": desc,
		"severity": severity, "confidence": confidence, "category": category,
		"sourceType": sourceType, "source": sourceName, "sourceRef": sourceRef,
		"receivedAt": received.UTC().Format(time.RFC3339), "status": status,
		"asset":     map[string]any{"hostname": hostname, "ip": ip, "os": os, "owner": owner},
		"labels":    labels,
	}
	if correlation != nil {
		raw["correlationId"] = *correlation
	}
	// indicators
	irows, err := e.pool.Query(ctx, `
		SELECT type, value, confidence, tlp FROM alert_indicators WHERE alert_id = $1`, id)
	if err == nil {
		defer irows.Close()
		inds := []any{}
		for irows.Next() {
			var t, v, tlp string
			var conf int
			if err := irows.Scan(&t, &v, &conf, &tlp); err == nil {
				inds = append(inds, map[string]any{"type": t, "value": v, "confidence": conf, "tlp": tlp})
			}
		}
		raw["indicators"] = inds
	}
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
	tag, err := e.pool.Exec(ctx, `
		UPDATE executions SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL
		WHERE status = 'running' AND lease_expires_at < now()`)
	if err != nil {
		return 0, err
	}
	_, _ = e.pool.Exec(ctx, `
		UPDATE node_executions ne
		SET status = 'failed', error = 'interrupted by worker restart', ended_at = now()
		FROM executions e
		WHERE ne.execution_id = e.id AND e.status = 'queued' AND ne.status = 'running'`)
	return int(tag.RowsAffected()), nil
}

// TriggerFromAlert fans out alert-triggered playbooks. Returns execution IDs created.
func (e *Engine) TriggerFromAlert(ctx context.Context, alertID uuid.UUID, severity string) ([]uuid.UUID, error) {
	rows, err := e.pool.Query(ctx, `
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

	var created []uuid.UUID
	for rows.Next() {
		var playbookID, versionID uuid.UUID
		if err := rows.Scan(&playbookID, &versionID); err != nil {
			continue
		}
		// Check the trigger node's severity filter.
		var compiledRaw []byte
		if err := e.pool.QueryRow(ctx, `SELECT compiled FROM playbook_versions WHERE id = $1`, versionID).Scan(&compiledRaw); err != nil {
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
		execID, err := e.CreateExecution(ctx, playbookID, versionID, "alert", alertID.String(), &alertID, map[string]any{})
		if err != nil {
			e.log.Error("trigger from alert", "err", err, "playbook", playbookID)
			continue
		}
		created = append(created, execID)
	}
	return created, nil
}

// CreateExecution inserts a queued execution row.
func (e *Engine) CreateExecution(ctx context.Context, playbookID, versionID uuid.UUID, trigger, triggerRef string, alertID *uuid.UUID, input map[string]any) (uuid.UUID, error) {
	var id uuid.UUID
	err := e.pool.QueryRow(ctx, `
		INSERT INTO executions (playbook_id, version_id, trigger, trigger_ref, alert_id, input)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6)
		RETURNING id`,
		playbookID, versionID, trigger, triggerRef, alertID, marshalOrEmpty(input)).Scan(&id)
	return id, err
}
