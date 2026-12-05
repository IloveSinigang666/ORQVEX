package seed

// pgxQueries is the Postgres implementation of Queries. Every statement is
// the exact SQL previously inlined in the seeder - same idempotency (ON
// CONFLICT, existence checks) byte-for-byte. It is the only file in the
// package allowed to import the pgx driver.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/alerts"
	"soar/backend/nodes"
	"soar/backend/playbooks"
)

// pgxQueries is the Postgres-backed seed queries.
type pgxQueries struct {
	pool *pgxpool.Pool
}

// NewPGXQueries returns the Postgres-backed seed queries.
func NewPGXQueries(pool *pgxpool.Pool) *pgxQueries { return &pgxQueries{pool: pool} }

var _ Queries = (*pgxQueries)(nil)

// AlertService binds the standard alert ingestion service to the same pool.
func (s *pgxQueries) AlertService() *alerts.Service {
	return alerts.NewService(alerts.NewPGXStore(s.pool), time.Minute) // wide window: no demo self-dedup
}

// PlaybookService binds the standard playbook service to the same pool.
func (s *pgxQueries) PlaybookService(reg *nodes.Registry) *playbooks.Service {
	return playbooks.NewService(playbooks.NewPGXStore(s.pool), reg)
}

// ---- roles & permissions ----

func (s *pgxQueries) InsertRole(ctx context.Context, role string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO roles (name) VALUES ($1) ON CONFLICT DO NOTHING`, role)
	return err
}

func (s *pgxQueries) InsertPermission(ctx context.Context, permission string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO permissions (name) VALUES ($1) ON CONFLICT DO NOTHING`, permission)
	return err
}

func (s *pgxQueries) InsertRolePermission(ctx context.Context, role, permission string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO role_permissions (role_id, permission_id)
		SELECT r.id, p.id FROM roles r, permissions p
		WHERE r.name = $1 AND p.name = $2
		ON CONFLICT DO NOTHING`, role, permission)
	return err
}

// ---- users ----

func (s *pgxQueries) CountUsersWithEmail(ctx context.Context, email string) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, email).Scan(&count)
	return count, err
}

func (s *pgxQueries) InsertUser(ctx context.Context, email, name, passwordHash, role string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (email, name, password_hash, role_id)
		SELECT $1, $2, $3, r.id FROM roles r WHERE r.name = $4`,
		email, name, passwordHash, role)
	return err
}

// ---- webhook source ----

func (s *pgxQueries) CountWebhookSources(ctx context.Context) (int, error) {
	var sourceCount int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM webhook_sources`).Scan(&sourceCount)
	return sourceCount, err
}

func (s *pgxQueries) WebhookSourceExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM webhook_sources WHERE name = $1)`, name).Scan(&exists)
	return exists, err
}

func (s *pgxQueries) InsertWebhookSource(ctx context.Context, name, secret string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO webhook_sources (name, secret) VALUES ($1, $2)`, name, secret)
	return err
}

func (s *pgxQueries) GetWebhookSourceSecret(ctx context.Context, name string) (string, error) {
	var secret string
	err := s.pool.QueryRow(ctx, `SELECT secret FROM webhook_sources WHERE name = $1`, name).Scan(&secret)
	return secret, err
}

// ---- demo alerts & incident ----

func (s *pgxQueries) CountAlerts(ctx context.Context) (int, error) {
	var alertCount int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&alertCount)
	return alertCount, err
}

func (s *pgxQueries) InsertDemoIncident(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		WITH inc AS (
			INSERT INTO incidents (ref, title, severity, priority, status, created_by)
			VALUES ('INC-' || to_char(now(), 'YYYY') || '-' || lpad(nextval('incident_ref_seq')::text, 4, '0'),
				'Credential stuffing against VPN gateway', 'critical', 'P1', 'investigating', NULL)
			RETURNING id
		)
		INSERT INTO incident_timeline (incident_id, kind, text)
		SELECT id, 'auto', 'Seeded demo case - credential stuffing investigation (synthetic lab data).' FROM inc
		RETURNING (SELECT id FROM inc)`)
	return err
}

func (s *pgxQueries) LinkDemoIncidentAlert(ctx context.Context, alertID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO incident_alerts (incident_id, alert_id)
		SELECT i.id, $1 FROM incidents i WHERE i.status <> 'closed' LIMIT 1
		ON CONFLICT DO NOTHING`, alertID)
	return err
}

// ---- playbooks & scheduled jobs ----

func (s *pgxQueries) CountPlaybooks(ctx context.Context) (int, error) {
	var playbooksCount int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM playbooks`).Scan(&playbooksCount)
	return playbooksCount, err
}

func (s *pgxQueries) CountEndpointIsolationPlaybook(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM playbooks WHERE name = 'Endpoint Isolation - Approval Required'`).Scan(&count)
	return count, err
}

func (s *pgxQueries) CountEDRContainmentPlaybook(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM playbooks WHERE name = 'EDR Containment - Aegis Bridge'`).Scan(&count)
	return count, err
}

func (s *pgxQueries) InsertTIFeedSyncJob(ctx context.Context, playbookID string) error {
	pbID, err := uuid.Parse(playbookID)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO scheduled_jobs (name, playbook_id, cron)
		VALUES ('TI feed sync - MISP', $1, '0 */6 * * *')
		ON CONFLICT (name) DO NOTHING`, pbID)
	return err
}
