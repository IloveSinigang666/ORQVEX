package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"soar/backend/alerts"
	"soar/backend/api"
	"soar/backend/nodes"
	"soar/backend/playbooks"
	"soar/backend/seed"
)

// Queries implements BOTH api.Queries and seed.Queries on SQLite — the
// admin data reset re-seeds demo data through seed.Run with the same
// backing store, mirroring the pgx arrangement.
type Queries struct {
	db *sql.DB
}

var _ api.Queries = (*Queries)(nil)
var _ seed.Queries = (*Queries)(nil)

func NewQueries(db *sql.DB) *Queries { return &Queries{db: db} }

// AlertService binds the standard alert ingestion service to the same db.
func (q *Queries) AlertService() *alerts.Service {
	return alerts.NewService(NewAlertStore(q.db), time.Minute) // wide window: no demo self-dedup
}

// PlaybookService binds the standard playbook service to the same db.
func (q *Queries) PlaybookService(reg *nodes.Registry) *playbooks.Service {
	return playbooks.NewService(NewPlaybookStore(q.db), reg)
}

// ---- seed: roles, permissions, users, webhook sources, demo data ----

func (q *Queries) InsertRole(ctx context.Context, role string) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO roles (name) VALUES (?) ON CONFLICT DO NOTHING`, role)
	return err
}

func (q *Queries) InsertPermission(ctx context.Context, permission string) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO permissions (name) VALUES (?) ON CONFLICT DO NOTHING`, permission)
	return err
}

func (q *Queries) InsertRolePermission(ctx context.Context, role, permission string) error {
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO role_permissions (role_id, permission_id)
		SELECT r.id, p.id FROM roles r, permissions p
		WHERE r.name = ? AND p.name = ?
		ON CONFLICT DO NOTHING`, role, permission)
	return err
}

func (q *Queries) CountUsersWithEmail(ctx context.Context, email string) (int, error) {
	var count int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = lower(?)`, email).Scan(&count)
	return count, err
}

func (q *Queries) InsertUser(ctx context.Context, email, name, passwordHash, role string) error {
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO users (id, email, name, password_hash, role_id, created_at)
		SELECT ?, ?, ?, ?, r.id, ? FROM roles r WHERE r.name = ?`,
		uuidNew(), email, name, passwordHash, nowTS(), role)
	return err
}

func (q *Queries) CountWebhookSources(ctx context.Context) (int, error) {
	var sourceCount int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM webhook_sources`).Scan(&sourceCount)
	return sourceCount, err
}

func (q *Queries) WebhookSourceExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := q.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM webhook_sources WHERE name = ?)`, name).Scan(&exists)
	return exists, err
}

func (q *Queries) InsertWebhookSource(ctx context.Context, name, secret string) error {
	_, err := q.db.ExecContext(ctx,
		`INSERT INTO webhook_sources (id, name, secret, enabled, created_at) VALUES (?, ?, ?, 1, ?)`,
		uuidNew(), name, secret, nowTS())
	return err
}

func (q *Queries) GetWebhookSourceSecret(ctx context.Context, name string) (string, error) {
	var secret string
	err := q.db.QueryRowContext(ctx, `SELECT secret FROM webhook_sources WHERE name = ?`, name).Scan(&secret)
	return secret, err
}

func (q *Queries) CountAlerts(ctx context.Context) (int, error) {
	var alertCount int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM alerts`).Scan(&alertCount)
	return alertCount, err
}

// InsertDemoIncident replaces the PG CTE (sequence + to_char + lpad) with the
// counters table used by the incidents store.
func (q *Queries) InsertDemoIncident(ctx context.Context) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx,
		`UPDATE counters SET value = value + 1 WHERE key = 'incident_ref_seq' RETURNING value`).Scan(&n); err != nil {
		return err
	}
	ref := "INC-" + strconv.Itoa(time.Now().UTC().Year()) + "-" + pad4(n)
	incidentID := uuidNew()
	now := nowTS()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incidents (id, ref, title, severity, priority, status, created_by, created_at, updated_at)
		VALUES (?, ?, 'Credential stuffing against VPN gateway', 'critical', 'P1', 'investigating', NULL, ?, ?)`,
		incidentID, ref, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incident_timeline (id, incident_id, kind, text, ts)
		VALUES (?, ?, 'auto', 'Seeded demo case — credential stuffing investigation (synthetic lab data).', ?)`,
		uuidNew(), incidentID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *Queries) LinkDemoIncidentAlert(ctx context.Context, alertID string) error {
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO incident_alerts (incident_id, alert_id)
		SELECT i.id, ? FROM incidents i WHERE i.status <> 'closed' LIMIT 1
		ON CONFLICT DO NOTHING`, alertID)
	return err
}

func (q *Queries) CountPlaybooks(ctx context.Context) (int, error) {
	var playbooksCount int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM playbooks`).Scan(&playbooksCount)
	return playbooksCount, err
}

func (q *Queries) CountEndpointIsolationPlaybook(ctx context.Context) (int, error) {
	var count int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM playbooks WHERE name = 'Endpoint Isolation - Approval Required'`).Scan(&count)
	return count, err
}

func (q *Queries) CountEDRContainmentPlaybook(ctx context.Context) (int, error) {
	var count int
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM playbooks WHERE name = 'EDR Containment - Aegis Bridge'`).Scan(&count)
	return count, err
}

func (q *Queries) InsertTIFeedSyncJob(ctx context.Context, playbookID string) error {
	pbID, err := uuid.Parse(playbookID)
	if err != nil {
		return err
	}
	_, err = q.db.ExecContext(ctx, `
		INSERT INTO scheduled_jobs (id, name, playbook_id, cron, enabled, created_at)
		VALUES (?, 'TI feed sync - MISP', ?, '0 */6 * * *', 1, ?)
		ON CONFLICT (name) DO NOTHING`, uuidNew(), pbID.String(), nowTS())
	return err
}

// ---- executions & node runs ----

func (q *Queries) ListExecutions(ctx context.Context, status string, playbookID *uuid.UUID, limit, offset int) ([]api.ExecutionRow, int, error) {
	where := ` WHERE (?1 = '' OR e.status = ?1)
		  AND (?2 IS NULL OR e.playbook_id = ?2)`
	rows, err := q.db.QueryContext(ctx, `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id) AS nodes_total,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status = 'succeeded'),
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status IN ('failed','timed_out'))
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id`+where+`
		ORDER BY e.created_at DESC
		LIMIT ?3 OFFSET ?4`,
		status, playbookID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []api.ExecutionRow{}
	for rows.Next() {
		var e api.ExecutionRow
		var started, ended sql.NullString
		var triggerRef sql.NullString
		var execErr sql.NullString
		var durationMs sql.NullInt64
		if err := rows.Scan(&e.ID, &e.PlaybookID, &e.Playbook, &e.VersionID, &e.Version, &e.Trigger, &triggerRef,
			&e.Status, &started, &ended, &durationMs, &execErr,
			&e.NodesTotal, &e.NodesOK, &e.NodesFailed); err != nil {
			continue
		}
		if triggerRef.Valid {
			e.TriggerRef = &triggerRef.String
		}
		if execErr.Valid {
			e.Error = &execErr.String
		}
		if durationMs.Valid {
			v := int(durationMs.Int64)
			e.DurationMs = &v
		}
		if e.StartedAt = nullTimePtr(started); e.StartedAt != nil {
		}
		e.EndedAt = nullTimePtr(ended)
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// count(*) OVER() -> separate COUNT query (same WHERE).
	total := 0
	if err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id`+where,
		status, playbookID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func nullTimePtr(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	if t, err := parseTS(s.String); err == nil {
		return &t
	}
	return nil
}

func (q *Queries) GetExecution(ctx context.Context, id uuid.UUID) (api.ExecutionDetail, error) {
	var d api.ExecutionDetail
	var idStr, pbID, verID string
	var started, ended sql.NullString
	var triggerRef, execErr sql.NullString
	var durationMs sql.NullInt64
	var alertID sql.NullString
	err := q.db.QueryRowContext(ctx, `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error, e.alert_id
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id
		WHERE e.id = ?`, id.String()).
		Scan(&idStr, &pbID, &d.Playbook, &verID, &d.Version, &d.Trigger, &triggerRef,
			&d.Status, &started, &ended, &durationMs, &execErr, &alertID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ExecutionDetail{}, api.ErrNotFound
	}
	if err != nil {
		return api.ExecutionDetail{}, err
	}
	var parseErr error
	if d.ID, parseErr = uuid.Parse(idStr); parseErr != nil {
		return api.ExecutionDetail{}, parseErr
	}
	if d.PlaybookID, parseErr = uuid.Parse(pbID); parseErr != nil {
		return api.ExecutionDetail{}, parseErr
	}
	if d.VersionID, parseErr = uuid.Parse(verID); parseErr != nil {
		return api.ExecutionDetail{}, parseErr
	}
	if triggerRef.Valid {
		d.TriggerRef = &triggerRef.String
	}
	if execErr.Valid {
		d.Error = &execErr.String
	}
	if durationMs.Valid {
		v := int(durationMs.Int64)
		d.DurationMs = &v
	}
	d.StartedAt = nullTimePtr(started)
	d.EndedAt = nullTimePtr(ended)
	if alertID.Valid && alertID.String != "" {
		if d.AlertID, parseErr = uuidPtr(alertID.String); parseErr != nil {
			return api.ExecutionDetail{}, parseErr
		}
	}
	return d, nil
}

func (q *Queries) ListExecutionNodes(ctx context.Context, executionID uuid.UUID) ([]api.ExecutionNode, error) {
	nrows, err := q.db.QueryContext(ctx, `
		SELECT id, node_key, node_type, label, attempt, status, CAST(COALESCE(input,'{}') AS BLOB),
			CAST(COALESCE(output,'{}') AS BLOB), error, started_at, ended_at, duration_ms, CAST(logs AS BLOB)
		FROM node_executions
		WHERE execution_id = ?
		ORDER BY COALESCE(started_at, ended_at, ?), node_key, attempt`,
		executionID.String(), nowTS())
	if err != nil {
		return nil, err
	}
	defer nrows.Close()

	items := []api.ExecutionNode{}
	for nrows.Next() {
		var n api.ExecutionNode
		var started, ended sql.NullString
		var nodeErr sql.NullString
		var durationMs sql.NullInt64
		if err := nrows.Scan(&n.ID, &n.NodeKey, &n.NodeType, &n.Label, &n.Attempt, &n.Status,
			&n.Input, &n.Output, &nodeErr, &started, &ended, &durationMs, &n.Logs); err != nil {
			continue
		}
		if nodeErr.Valid {
			n.Error = &nodeErr.String
		}
		if durationMs.Valid {
			v := int(durationMs.Int64)
			n.DurationMs = &v
		}
		n.StartedAt = nullTimePtr(started)
		n.EndedAt = nullTimePtr(ended)
		items = append(items, n)
	}
	return items, nrows.Err()
}

func (q *Queries) CancelExecution(ctx context.Context, id uuid.UUID) (int64, error) {
	res, err := q.db.ExecContext(ctx, `
		UPDATE executions SET status = 'cancelled', ended_at = ?, error = 'cancelled by user'
		WHERE id = ? AND status IN ('queued','running','waiting_approval')`, nowTS(), id.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (q *Queries) CancelExecutionNodes(ctx context.Context, id uuid.UUID) error {
	_, err := q.db.ExecContext(ctx, `
		UPDATE node_executions SET status = 'cancelled', ended_at = ?
		WHERE execution_id = ? AND status IN ('pending','running')`, nowTS(), id.String())
	return err
}

func (q *Queries) RetryExecutionPrep(ctx context.Context, id uuid.UUID) (int64, error) {
	res, err := q.db.ExecContext(ctx, `
		WITH max_attempts AS (
			SELECT node_key, max(attempt) AS ma FROM node_executions
			WHERE execution_id = ? GROUP BY node_key
		)
		INSERT INTO node_executions (id, execution_id, node_key, node_type, label, attempt, status, input)
		SELECT ?, ne.execution_id, ne.node_key, ne.node_type, ne.label, ma.ma + 1, 'pending', ne.input
		FROM node_executions ne
		JOIN max_attempts ma ON ma.node_key = ne.node_key
		WHERE ne.execution_id = ? AND ne.attempt = ma.ma AND ne.status = 'failed'
		ON CONFLICT DO NOTHING`, id.String(), uuidNew(), id.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (q *Queries) RetryExecutionRequeue(ctx context.Context, id uuid.UUID) error {
	_, err := q.db.ExecContext(ctx, `
		UPDATE executions SET status = 'queued', ended_at = NULL, error = NULL
		WHERE id = ? AND status IN ('failed','cancelled')`, id.String())
	return err
}

// ---- notifications & scheduled jobs ----

func (q *Queries) ListNotifications(ctx context.Context, userID *uuid.UUID, role string) ([]api.Notification, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT id, title, body, kind, read, created_at
		FROM notifications
		WHERE user_id = ? OR role_target = ? OR user_id IS NULL
		ORDER BY created_at DESC LIMIT 30`, userID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.Notification{}
	for rows.Next() {
		var n api.Notification
		var read int
		var createdAt string
		if err := rows.Scan(&n.ID, &n.Title, &n.Body, &n.Kind, &read, &createdAt); err == nil {
			n.Read = read == 1
			if t, err := parseTS(createdAt); err == nil {
				n.CreatedAt = t
			}
			items = append(items, n)
		}
	}
	return items, rows.Err()
}

func (q *Queries) ListJobs(ctx context.Context) ([]api.ScheduledJob, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT j.id, j.name, j.playbook_id, p.name, j.cron, j.enabled, j.last_run_at, j.last_status
		FROM scheduled_jobs j JOIN playbooks p ON p.id = j.playbook_id
		ORDER BY j.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.ScheduledJob{}
	for rows.Next() {
		var j api.ScheduledJob
		var enabled int
		var lastRun sql.NullString
		var lastStatus sql.NullString
		if err := rows.Scan(&j.ID, &j.Name, &j.PlaybookID, &j.Playbook, &j.Cron, &enabled, &lastRun, &lastStatus); err == nil {
			j.Enabled = enabled == 1
			j.LastRun = nullTimePtr(lastRun)
			if lastStatus.Valid {
				j.LastStatus = &lastStatus.String
			}
			items = append(items, j)
		}
	}
	return items, rows.Err()
}

func (q *Queries) CreateJob(ctx context.Context, name string, playbookID uuid.UUID, cron string) (uuid.UUID, error) {
	id := uuidNew()
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO scheduled_jobs (id, name, playbook_id, cron, enabled, created_at)
		VALUES (?, ?, ?, ?, 1, ?)`, id, name, playbookID.String(), cron, nowTS())
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

func (q *Queries) SetJobEnabled(ctx context.Context, id uuid.UUID, enabled bool) (int64, error) {
	res, err := q.db.ExecContext(ctx, `UPDATE scheduled_jobs SET enabled = ? WHERE id = ?`, boolInt(enabled), id.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- webhook sources (ingestion) ----

func (q *Queries) GetWebhookSourceByName(ctx context.Context, name string) (api.WebhookSourceAuth, error) {
	var src api.WebhookSourceAuth
	var id string
	var enabled int
	err := q.db.QueryRowContext(ctx,
		`SELECT id, secret, enabled FROM webhook_sources WHERE name = ?`, name).
		Scan(&id, &src.Secret, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return api.WebhookSourceAuth{}, api.ErrNotFound
	}
	if err != nil {
		return api.WebhookSourceAuth{}, err
	}
	src.Enabled = enabled == 1
	if src.ID, err = uuidPtr(id); err != nil {
		return api.WebhookSourceAuth{}, err
	}
	return src, nil
}

func (q *Queries) ListWebhookSources(ctx context.Context) ([]api.WebhookSource, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT id, name, enabled, secret, created_at
		FROM webhook_sources ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.WebhookSource{}
	for rows.Next() {
		var it api.WebhookSource
		var enabled int
		if err := rows.Scan(&it.ID, &it.Name, &enabled, &it.Secret, &it.CreatedAt); err != nil {
			return nil, err
		}
		it.Enabled = enabled == 1
		items = append(items, it)
	}
	return items, rows.Err()
}

func (q *Queries) CreateWebhookSource(ctx context.Context, name, secret string) (uuid.UUID, error) {
	id := uuidNew()
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO webhook_sources (id, name, secret, enabled, created_at) VALUES (?, ?, ?, 1, ?)`,
		id, name, secret, nowTS())
	if err != nil {
		// Unique violation -> ErrNameTaken (was: pgconn 23505).
		if strings.Contains(err.Error(), "UNIQUE constraint failed: webhook_sources.name") {
			return uuid.Nil, api.ErrNameTaken
		}
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

func (q *Queries) RotateWebhookSource(ctx context.Context, id uuid.UUID, secret string) (string, error) {
	var name string
	err := q.db.QueryRowContext(ctx, `
		UPDATE webhook_sources SET secret = ? WHERE id = ? RETURNING name`, secret, id.String()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", api.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

// ---- reports (count(*) FILTER -> COALESCE(SUM(CASE ...))) ----

func (q *Queries) ExecutionReportByPlaybook(ctx context.Context) ([]api.ExecutionReportRow, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-30 * 24 * time.Hour)) // now() - interval '30 days'
	rows, err := q.db.QueryContext(ctx, `
		SELECT p.name,
			COALESCE(SUM(CASE WHEN e.status = 'completed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN e.status IN ('failed','timed_out') THEN 1 ELSE 0 END), 0),
			COUNT(*), COALESCE(AVG(e.duration_ms), 0)
		FROM executions e JOIN playbooks p ON p.id = e.playbook_id
		WHERE e.created_at > ?
		GROUP BY p.name ORDER BY COUNT(*) DESC`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.ExecutionReportRow{}
	for rows.Next() {
		var r api.ExecutionReportRow
		if err := rows.Scan(&r.Playbook, &r.Completed, &r.Failed, &r.Total, &r.AvgMs); err == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

func (q *Queries) RecentExecutionTotals(ctx context.Context) (api.ExecutionTotals, error) {
	var t api.ExecutionTotals
	cutoff := fmtTS(time.Now().UTC().Add(-30 * 24 * time.Hour))
	err := q.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'waiting_approval' THEN 1 ELSE 0 END), 0)
		FROM executions WHERE created_at > ?`, cutoff).
		Scan(&t.Total, &t.Completed, &t.Approvals)
	return t, err
}

func (q *Queries) RecentIncidentCount(ctx context.Context) (int, error) {
	var incidents int
	cutoff := fmtTS(time.Now().UTC().Add(-30 * 24 * time.Hour))
	err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM incidents WHERE created_at > ?`, cutoff).Scan(&incidents)
	return incidents, err
}

func (q *Queries) IntegrationHealthRows(ctx context.Context) ([]api.IntegrationHealthRow, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-24 * time.Hour)) // now() - interval '24 hours'
	rows, err := q.db.QueryContext(ctx, `
		SELECT name, mode, COALESCE(last_health_status, 'unknown'),
			COALESCE(last_health_latency_ms, 0),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > ?),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > ? AND c.status IN ('error','rate_limited','circuit_open'))
		FROM integrations i ORDER BY category, name`, cutoff, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.IntegrationHealthRow{}
	for rows.Next() {
		var r api.IntegrationHealthRow
		if err := rows.Scan(&r.Name, &r.Mode, &r.Health, &r.LatencyMs, &r.Calls24h, &r.Errors24h); err == nil {
			items = append(items, r)
		}
	}
	return items, rows.Err()
}

// ---- integrations & vault ----

func (q *Queries) ListConnectorCalls(ctx context.Context, integrationKey string) ([]api.ConnectorCall, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT action, status, latency_ms, params_summary, created_at
		FROM connector_calls
		WHERE integration_key = ?
		ORDER BY created_at DESC LIMIT 30`, integrationKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.ConnectorCall{}
	for rows.Next() {
		var c api.ConnectorCall
		var at string
		if err := rows.Scan(&c.Action, &c.Status, &c.LatencyMs, &c.Params, &at); err == nil {
			if t, err := parseTS(at); err == nil {
				c.At = t
			}
			items = append(items, c)
		}
	}
	return items, rows.Err()
}

func (q *Queries) ListCredentials(ctx context.Context) ([]api.Credential, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT id, name, type, masked, created_at, last_rotated, last_used_at
		FROM credentials ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.Credential{}
	for rows.Next() {
		var c api.Credential
		var createdAt, lastRotated string
		var lastUsed sql.NullString
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Masked, &createdAt, &lastRotated, &lastUsed); err == nil {
			if c.CreatedAt, err = parseTS(createdAt); err != nil {
				return nil, err
			}
			if c.LastRotated, err = parseTS(lastRotated); err != nil {
				return nil, err
			}
			if c.LastUsedAt, err = parseNullTS(lastUsed); err != nil {
				return nil, err
			}
			items = append(items, c)
		}
	}
	return items, rows.Err()
}

func (q *Queries) CreateCredential(ctx context.Context, name, credType string, secretEnc, nonce []byte, masked string) (uuid.UUID, error) {
	id := uuidNew()
	now := nowTS()
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO credentials (id, name, type, secret_enc, nonce, masked, created_at, last_rotated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, name, credType, secretEnc, nonce, masked, now, now)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

func (q *Queries) RotateCredential(ctx context.Context, id uuid.UUID, secretEnc, nonce []byte, masked string) (int64, error) {
	res, err := q.db.ExecContext(ctx, `
		UPDATE credentials SET secret_enc = ?, nonce = ?, masked = ?, last_rotated = ?
		WHERE id = ?`, secretEnc, nonce, masked, nowTS(), id.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (q *Queries) ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]api.AlertIndicator, error) {
	irows, err := q.db.QueryContext(ctx, `
		SELECT i.id, i.type, i.value
		FROM alert_indicators i WHERE i.alert_id = ?
		ORDER BY i.confidence DESC`, alertID.String())
	if err != nil {
		return nil, err
	}
	defer irows.Close()

	items := []api.AlertIndicator{}
	for irows.Next() {
		var i api.AlertIndicator
		if err := irows.Scan(&i.ID, &i.Type, &i.Value); err == nil {
			items = append(items, i)
		}
	}
	return items, irows.Err()
}

func (q *Queries) SetAlertIndicatorEnrichment(ctx context.Context, indicatorID string, enrichment []byte) error {
	_, err := q.db.ExecContext(ctx, `UPDATE alert_indicators SET enrichment = ? WHERE id = ?`, enrichment, indicatorID)
	return err
}

func (q *Queries) ListEnrichedIndicators(ctx context.Context, alertID uuid.UUID) ([]api.EnrichedIndicator, error) {
	irows, err := q.db.QueryContext(ctx, `
		SELECT id, type, value, confidence, tlp, COALESCE(enrichment, '')
		FROM alert_indicators WHERE alert_id = ? ORDER BY confidence DESC`, alertID.String())
	if err != nil {
		return nil, err
	}
	defer irows.Close()

	items := []api.EnrichedIndicator{}
	for irows.Next() {
		var o api.EnrichedIndicator
		if err := irows.Scan(&o.ID, &o.Type, &o.Value, &o.Confidence, &o.TLP, &o.Enrichment); err == nil {
			items = append(items, o)
		}
	}
	return items, irows.Err()
}

// ---- approvals ----

func (q *Queries) ListApprovals(ctx context.Context, state *string) ([]api.Approval, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT a.id, a.action, a.detail, a.severity, a.playbook_name, a.execution_id,
			a.alert_ref, a.state, a.requested_at, a.expires_at,
			COALESCE(a.decided_by_name, ''), a.decided_at, COALESCE(a.comment, '')
		FROM approval_requests a
		WHERE (? IS NULL OR a.state = ?)
		ORDER BY a.requested_at DESC LIMIT 100`, state, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.Approval{}
	for rows.Next() {
		var a api.Approval
		var requestedAt, expiresAt string
		var alertRef, decidedAt, comment sql.NullString
		if err := rows.Scan(&a.ID, &a.Action, &a.Detail, &a.Severity, &a.Playbook, &a.ExecutionID,
			&alertRef, &a.State, &requestedAt, &expiresAt, &a.DecidedBy, &decidedAt, &comment); err == nil {
			if alertRef.Valid {
				a.AlertRef = &alertRef.String
			}
			if comment.Valid {
				a.Comment = comment.String
			}
			var err2 error
			if a.RequestedAt, err2 = parseTS(requestedAt); err2 != nil {
				continue
			}
			if a.ExpiresAt, err2 = parseTS(expiresAt); err2 != nil {
				continue
			}
			a.DecidedAt = nullTimePtr(decidedAt)
			items = append(items, a)
		}
	}
	return items, rows.Err()
}

// ---- admin maintenance ----

func (q *Queries) CountTable(ctx context.Context, table string) (int64, error) {
	var n int64
	err := q.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n)
	return n, err
}

// deleteOrder is child-before-parent so foreign keys never block the wipe.
var deleteOrder = []string{
	"alert_indicators", "incident_alerts", "incident_notes", "incident_tasks",
	"incident_timeline", "evidence", "node_executions", "approval_requests",
	"simulated_actions", "executions", "connector_calls", "notifications",
	"alerts", "raw_events", "incidents", "sessions",
}

// TruncateActivityTables wipes the activity tables. TRUNCATE becomes ordered
// DELETEs. audit_logs is deliberately SKIPPED: the SQLite immutability
// trigger rejects deletes (the lab's TRUNCATE bypassed row triggers), and
// keeping the hash chain intact across resets is the safer desktop
// semantic — reset clears operational data, never the audit trail.
func (q *Queries) TruncateActivityTables(ctx context.Context, tables []string) error {
	requested := map[string]bool{}
	for _, t := range tables {
		requested[t] = true
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range deleteOrder {
		if !requested[t] {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- users ----

func (q *Queries) ListUsers(ctx context.Context) ([]api.User, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT u.id, u.name, u.email, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE u.active
		ORDER BY r.name, u.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []api.User{}
	for rows.Next() {
		var u api.User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
			continue
		}
		items = append(items, u)
	}
	return items, rows.Err()
}
