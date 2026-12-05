package api

// pgxQueries is the Postgres implementation of Queries. Every statement is
// the exact SQL previously inlined in the handlers - same columns, casts,
// window functions and filters. It is also the only file in the package
// allowed to import the pgx driver.

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/seed"
)

// pgxQueries holds the pool plus the seed surface (promoted through the
// embedded interface): the admin data reset re-seeds demo data through
// seed.Run with the same backing store.
type pgxQueries struct {
	seed.Queries
	pool *pgxpool.Pool
}

// NewPGXQueries returns the Postgres-backed API queries.
func NewPGXQueries(pool *pgxpool.Pool) *pgxQueries {
	return &pgxQueries{Queries: seed.NewPGXQueries(pool), pool: pool}
}

var _ Queries = (*pgxQueries)(nil)

// ---- executions & node runs ----

func (s *pgxQueries) ListExecutions(ctx context.Context, status string, playbookID *uuid.UUID, limit, offset int) ([]ExecutionRow, int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id) AS nodes_total,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status = 'succeeded'),
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status IN ('failed','timed_out')),
			count(*) OVER()
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id
		WHERE ($1 = '' OR e.status = $1)
		  AND ($2::uuid IS NULL OR e.playbook_id = $2)
		ORDER BY e.created_at DESC
		LIMIT $3 OFFSET $4`,
		status, playbookID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []ExecutionRow{}
	total := 0
	for rows.Next() {
		var e ExecutionRow
		if err := rows.Scan(&e.ID, &e.PlaybookID, &e.Playbook, &e.VersionID, &e.Version, &e.Trigger, &e.TriggerRef,
			&e.Status, &e.StartedAt, &e.EndedAt, &e.DurationMs, &e.Error,
			&e.NodesTotal, &e.NodesOK, &e.NodesFailed, &e.Total); err != nil {
			continue
		}
		total = e.Total
		items = append(items, e)
	}
	return items, total, nil
}

func (s *pgxQueries) GetExecution(ctx context.Context, id uuid.UUID) (ExecutionDetail, error) {
	var d ExecutionDetail
	err := s.pool.QueryRow(ctx, `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error, e.alert_id
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id
		WHERE e.id = $1`, id).
		Scan(&d.ID, &d.PlaybookID, &d.Playbook, &d.VersionID, &d.Version, &d.Trigger, &d.TriggerRef,
			&d.Status, &d.StartedAt, &d.EndedAt, &d.DurationMs, &d.Error, &d.AlertID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExecutionDetail{}, ErrNotFound
	}
	if err != nil {
		return ExecutionDetail{}, err
	}
	return d, nil
}

func (s *pgxQueries) ListExecutionNodes(ctx context.Context, executionID uuid.UUID) ([]ExecutionNode, error) {
	nrows, err := s.pool.Query(ctx, `
		SELECT id, node_key, node_type, label, attempt, status, COALESCE(input,'{}'::jsonb),
			COALESCE(output,'{}'::jsonb), error, started_at, ended_at, duration_ms, logs
		FROM node_executions
		WHERE execution_id = $1
		ORDER BY COALESCE(started_at, ended_at, now()), node_key, attempt`, executionID)
	if err != nil {
		return nil, err
	}
	defer nrows.Close()

	items := []ExecutionNode{}
	for nrows.Next() {
		var n ExecutionNode
		if err := nrows.Scan(&n.ID, &n.NodeKey, &n.NodeType, &n.Label, &n.Attempt, &n.Status,
			&n.Input, &n.Output, &n.Error, &n.StartedAt, &n.EndedAt, &n.DurationMs, &n.Logs); err != nil {
			continue
		}
		items = append(items, n)
	}
	return items, nil
}

func (s *pgxQueries) CancelExecution(ctx context.Context, id uuid.UUID) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE executions SET status = 'cancelled', ended_at = now(), error = 'cancelled by user'
		WHERE id = $1 AND status IN ('queued','running','waiting_approval')`, id)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *pgxQueries) CancelExecutionNodes(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE node_executions SET status = 'cancelled', ended_at = now()
		WHERE execution_id = $1 AND status IN ('pending','running')`, id)
	return err
}

func (s *pgxQueries) RetryExecutionPrep(ctx context.Context, id uuid.UUID) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		WITH max_attempts AS (
			SELECT node_key, max(attempt) AS ma FROM node_executions
			WHERE execution_id = $1 GROUP BY node_key
		)
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, input)
		SELECT ne.execution_id, ne.node_key, ne.node_type, ne.label, ma.ma + 1, 'pending', ne.input
		FROM node_executions ne
		JOIN max_attempts ma ON ma.node_key = ne.node_key
		WHERE ne.execution_id = $1 AND ne.attempt = ma.ma AND ne.status = 'failed'
		ON CONFLICT DO NOTHING`, id)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *pgxQueries) RetryExecutionRequeue(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE executions SET status = 'queued', ended_at = NULL, error = NULL
		WHERE id = $1 AND status IN ('failed','cancelled')`, id)
	return err
}

// ---- notifications & scheduled jobs ----

func (s *pgxQueries) ListNotifications(ctx context.Context, userID *uuid.UUID, role string) ([]Notification, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, body, kind, read, created_at
		FROM notifications
		WHERE user_id = $1 OR role_target = $2 OR user_id IS NULL
		ORDER BY created_at DESC LIMIT 30`,
		userID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Notification{}
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Title, &n.Body, &n.Kind, &n.Read, &n.CreatedAt); err == nil {
			items = append(items, n)
		}
	}
	return items, nil
}

func (s *pgxQueries) ListJobs(ctx context.Context) ([]ScheduledJob, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT j.id, j.name, j.playbook_id, p.name, j.cron, j.enabled, j.last_run_at, j.last_status
		FROM scheduled_jobs j JOIN playbooks p ON p.id = j.playbook_id
		ORDER BY j.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ScheduledJob{}
	for rows.Next() {
		var j ScheduledJob
		if err := rows.Scan(&j.ID, &j.Name, &j.PlaybookID, &j.Playbook, &j.Cron, &j.Enabled, &j.LastRun, &j.LastStatus); err == nil {
			items = append(items, j)
		}
	}
	return items, nil
}

func (s *pgxQueries) CreateJob(ctx context.Context, name string, playbookID uuid.UUID, cron string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO scheduled_jobs (name, playbook_id, cron) VALUES ($1, $2, $3)
		RETURNING id`, name, playbookID, cron).Scan(&id)
	return id, err
}

func (s *pgxQueries) SetJobEnabled(ctx context.Context, id uuid.UUID, enabled bool) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE scheduled_jobs SET enabled = $2 WHERE id = $1`, id, enabled)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ---- webhook sources (ingestion) ----

func (s *pgxQueries) GetWebhookSourceByName(ctx context.Context, name string) (WebhookSourceAuth, error) {
	var src WebhookSourceAuth
	err := s.pool.QueryRow(ctx,
		`SELECT id, secret, enabled FROM webhook_sources WHERE name = $1`, name).
		Scan(&src.ID, &src.Secret, &src.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebhookSourceAuth{}, ErrNotFound
	}
	if err != nil {
		return WebhookSourceAuth{}, err
	}
	return src, nil
}

func (s *pgxQueries) ListWebhookSources(ctx context.Context) ([]WebhookSource, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, enabled, secret, created_at::text
		FROM webhook_sources ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []WebhookSource{}
	for rows.Next() {
		var it WebhookSource
		if err := rows.Scan(&it.ID, &it.Name, &it.Enabled, &it.Secret, &it.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, nil
}

func (s *pgxQueries) CreateWebhookSource(ctx context.Context, name, secret string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO webhook_sources (name, secret) VALUES ($1, $2)
		RETURNING id`, name, secret).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return uuid.Nil, ErrNameTaken
		}
		return uuid.Nil, err
	}
	return id, nil
}

func (s *pgxQueries) RotateWebhookSource(ctx context.Context, id uuid.UUID, secret string) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `
		UPDATE webhook_sources SET secret = $2 WHERE id = $1 RETURNING name`, id, secret).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

// ---- reports ----

func (s *pgxQueries) ExecutionReportByPlaybook(ctx context.Context) ([]ExecutionReportRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.name, count(*) FILTER (WHERE e.status = 'completed'),
			count(*) FILTER (WHERE e.status IN ('failed','timed_out')),
			count(*), COALESCE(avg(e.duration_ms), 0)
		FROM executions e JOIN playbooks p ON p.id = e.playbook_id
		WHERE e.created_at > now() - interval '30 days'
		GROUP BY p.name ORDER BY count(*) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ExecutionReportRow{}
	for rows.Next() {
		var r ExecutionReportRow
		if err := rows.Scan(&r.Playbook, &r.Completed, &r.Failed, &r.Total, &r.AvgMs); err == nil {
			items = append(items, r)
		}
	}
	return items, nil
}

func (s *pgxQueries) RecentExecutionTotals(ctx context.Context) (ExecutionTotals, error) {
	var t ExecutionTotals
	err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE status = 'completed'),
			count(*) FILTER (WHERE status = 'waiting_approval')
		FROM executions WHERE created_at > now() - interval '30 days'`).
		Scan(&t.Total, &t.Completed, &t.Approvals)
	return t, err
}

func (s *pgxQueries) RecentIncidentCount(ctx context.Context) (int, error) {
	var incidents int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM incidents WHERE created_at > now() - interval '30 days'`).Scan(&incidents)
	return incidents, err
}

func (s *pgxQueries) IntegrationHealthRows(ctx context.Context) ([]IntegrationHealthRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT name, mode, COALESCE(last_health_status, 'unknown'),
			COALESCE(last_health_latency_ms, 0),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours'),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours' AND c.status IN ('error','rate_limited','circuit_open'))
		FROM integrations i ORDER BY category, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []IntegrationHealthRow{}
	for rows.Next() {
		var r IntegrationHealthRow
		if err := rows.Scan(&r.Name, &r.Mode, &r.Health, &r.LatencyMs, &r.Calls24h, &r.Errors24h); err == nil {
			items = append(items, r)
		}
	}
	return items, nil
}

// ---- integrations & vault ----

func (s *pgxQueries) ListConnectorCalls(ctx context.Context, integrationKey string) ([]ConnectorCall, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT action, status, latency_ms, params_summary, created_at
		FROM connector_calls
		WHERE integration_key = $1
		ORDER BY created_at DESC LIMIT 30`, integrationKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ConnectorCall{}
	for rows.Next() {
		var c ConnectorCall
		if err := rows.Scan(&c.Action, &c.Status, &c.LatencyMs, &c.Params, &c.At); err == nil {
			items = append(items, c)
		}
	}
	return items, nil
}

func (s *pgxQueries) ListCredentials(ctx context.Context) ([]Credential, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, type, masked, created_at, last_rotated, last_used_at
		FROM credentials ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Credential{}
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Masked, &c.CreatedAt, &c.LastRotated, &c.LastUsedAt); err == nil {
			items = append(items, c)
		}
	}
	return items, nil
}

func (s *pgxQueries) CreateCredential(ctx context.Context, name, credType string, secretEnc, nonce []byte, masked string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO credentials (name, type, secret_enc, nonce, masked)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		name, credType, secretEnc, nonce, masked).Scan(&id)
	return id, err
}

func (s *pgxQueries) RotateCredential(ctx context.Context, id uuid.UUID, secretEnc, nonce []byte, masked string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE credentials SET secret_enc = $2, nonce = $3, masked = $4, last_rotated = now()
		WHERE id = $1`, id, secretEnc, nonce, masked)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *pgxQueries) ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]AlertIndicator, error) {
	irows, err := s.pool.Query(ctx, `
		SELECT i.id, i.type, i.value
		FROM alert_indicators i WHERE i.alert_id = $1
		ORDER BY i.confidence DESC`, alertID)
	if err != nil {
		return nil, err
	}
	defer irows.Close()

	items := []AlertIndicator{}
	for irows.Next() {
		var i AlertIndicator
		if err := irows.Scan(&i.ID, &i.Type, &i.Value); err == nil {
			items = append(items, i)
		}
	}
	return items, nil
}

func (s *pgxQueries) SetAlertIndicatorEnrichment(ctx context.Context, indicatorID string, enrichment []byte) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE alert_indicators SET enrichment = $2 WHERE id = $1`, indicatorID, enrichment)
	return err
}

func (s *pgxQueries) ListEnrichedIndicators(ctx context.Context, alertID uuid.UUID) ([]EnrichedIndicator, error) {
	irows, err := s.pool.Query(ctx, `
		SELECT id, type, value, confidence, tlp, COALESCE(enrichment::text, '')
		FROM alert_indicators WHERE alert_id = $1 ORDER BY confidence DESC`, alertID)
	if err != nil {
		return nil, err
	}
	defer irows.Close()

	items := []EnrichedIndicator{}
	for irows.Next() {
		var o EnrichedIndicator
		if err := irows.Scan(&o.ID, &o.Type, &o.Value, &o.Confidence, &o.TLP, &o.Enrichment); err == nil {
			items = append(items, o)
		}
	}
	return items, nil
}

// ---- approvals ----

func (s *pgxQueries) ListApprovals(ctx context.Context, state *string) ([]Approval, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.action, a.detail, a.severity, a.playbook_name, a.execution_id,
			a.alert_ref, a.state, a.requested_at, a.expires_at,
			COALESCE(a.decided_by_name, ''), a.decided_at, COALESCE(a.comment, '')
		FROM approval_requests a
		WHERE ($1::text IS NULL OR a.state = $1)
		ORDER BY a.requested_at DESC LIMIT 100`, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Approval{}
	for rows.Next() {
		var a Approval
		if err := rows.Scan(&a.ID, &a.Action, &a.Detail, &a.Severity, &a.Playbook, &a.ExecutionID,
			&a.AlertRef, &a.State, &a.RequestedAt, &a.ExpiresAt, &a.DecidedBy, &a.DecidedAt, &a.Comment); err == nil {
			items = append(items, a)
		}
	}
	return items, nil
}

// ---- admin maintenance ----

func (s *pgxQueries) CountTable(ctx context.Context, table string) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n)
	return n, err
}

func (s *pgxQueries) TruncateActivityTables(ctx context.Context, tables []string) error {
	_, err := s.pool.Exec(ctx, "TRUNCATE "+strings.Join(tables, ", ")+" RESTART IDENTITY CASCADE")
	return err
}

// ---- users ----

func (s *pgxQueries) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name, u.email, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE u.active
		ORDER BY r.name, u.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
			continue
		}
		items = append(items, u)
	}
	return items, nil
}
