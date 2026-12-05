package seed

// Queries is the seed data-access surface: one method per SQL statement
// site in the seeder, with the statement text owned by the store
// implementation (pgx here; the desktop service implements the same
// interface on SQLite). All idempotency (ON CONFLICT, existence checks)
// lives in the implementations - the service code only decides what to
// seed and in which order.

import (
	"context"

	"soar/backend/alerts"
	"soar/backend/nodes"
	"soar/backend/playbooks"
)

// Queries also exposes the two services the seeder drives: demo alerts are
// ingested through the standard alerts path and demo playbook graphs are
// created through the compiler-backed playbooks service, so seeded data
// exercises the production code paths. Implementations bind both services
// to the same backing store as the seed queries.
type Queries interface {
	// AlertService returns the alert ingestion service bound to the same
	// store (demo alerts go through the standard dedup path).
	AlertService() *alerts.Service
	// PlaybookService returns the playbook service bound to the same store
	// and registry (demo graphs are created through the compile path).
	PlaybookService(reg *nodes.Registry) *playbooks.Service

	// ---- roles & permissions ----

	// InsertRole adds a role if absent.
	InsertRole(ctx context.Context, role string) error
	// InsertPermission adds a permission if absent.
	InsertPermission(ctx context.Context, permission string) error
	// InsertRolePermission links a role to a permission if absent.
	InsertRolePermission(ctx context.Context, role, permission string) error

	// ---- users ----

	// CountUsersWithEmail reports how many users share the email (case-insensitive).
	CountUsersWithEmail(ctx context.Context, email string) (int, error)
	// InsertUser creates a user in the given role.
	InsertUser(ctx context.Context, email, name, passwordHash, role string) error

	// ---- webhook source ----

	// CountWebhookSources reports how many ingest sources exist.
	CountWebhookSources(ctx context.Context) (int, error)
	// WebhookSourceExists reports whether a source with this name exists.
	WebhookSourceExists(ctx context.Context, name string) (bool, error)
	// InsertWebhookSource creates an ingest source with the given name.
	InsertWebhookSource(ctx context.Context, name, secret string) error
	// GetWebhookSourceSecret returns the named source's secret.
	GetWebhookSourceSecret(ctx context.Context, name string) (string, error)

	// ---- demo alerts & incident ----

	// CountAlerts reports how many alerts exist.
	CountAlerts(ctx context.Context) (int, error)
	// InsertDemoIncident opens the seeded demo case with its timeline entry.
	InsertDemoIncident(ctx context.Context) error
	// LinkDemoIncidentAlert links an alert to the first open incident.
	LinkDemoIncidentAlert(ctx context.Context, alertID string) error

	// ---- playbooks & scheduled jobs ----

	// CountPlaybooks reports how many playbooks exist.
	CountPlaybooks(ctx context.Context) (int, error)
	// CountEndpointIsolationPlaybook reports whether the Phase 5 approval
	// playbook exists.
	CountEndpointIsolationPlaybook(ctx context.Context) (int, error)
	// CountEDRContainmentPlaybook reports whether the EDR bridge playbook
	// exists.
	CountEDRContainmentPlaybook(ctx context.Context) (int, error)
	// InsertTIFeedSyncJob schedules the TI feed sync job (idempotent by name).
	InsertTIFeedSyncJob(ctx context.Context, playbookID string) error
}
