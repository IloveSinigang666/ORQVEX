package api

// Queries is the API handlers' data-access surface: one method per SQL
// statement site in the handlers, with the statement text owned by the
// store implementation (pgx here; the desktop service implements the same
// interface on SQLite). Handlers never touch a driver — they map the
// sentinel errors below to HTTP responses exactly as they previously
// mapped pgconn/pgx errors.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"soar/backend/seed"
)

// ErrNotFound is returned by single-row queries that matched nothing.
// Handlers map it to 404 where they previously mapped pgx.ErrNoRows.
var ErrNotFound = errors.New("not found")

// ErrNameTaken is returned when the unique constraint rejects a webhook
// source name. The handler maps it to 409 (was: pgconn.PgError 23505).
var ErrNameTaken = errors.New("webhook source name already exists")

// Queries includes the seed surface: the admin data reset re-seeds demo
// data through seed.Run with the same backing store.
type Queries interface {
	seed.Queries

	// ---- executions & node runs ----

	// ListExecutions returns one page of executions (status/playbook filters,
	// empty string = no filter) plus the total from count(*) OVER().
	ListExecutions(ctx context.Context, status string, playbookID *uuid.UUID, limit, offset int) ([]ExecutionRow, int, error)
	// GetExecution fetches one execution header. ErrNotFound if missing.
	GetExecution(ctx context.Context, id uuid.UUID) (ExecutionDetail, error)
	// ListExecutionNodes returns the node runs of one execution in run order.
	ListExecutionNodes(ctx context.Context, executionID uuid.UUID) ([]ExecutionNode, error)
	// CancelExecution marks a queued/running/waiting execution cancelled and
	// reports whether the row was affected (0 = already terminal).
	CancelExecution(ctx context.Context, id uuid.UUID) (int64, error)
	// CancelExecutionNodes marks pending/running nodes of the execution cancelled.
	CancelExecutionNodes(ctx context.Context, id uuid.UUID) error
	// RetryExecutionPrep re-inserts failed nodes as pending with attempt+1 and
	// reports whether any node was requeued.
	RetryExecutionPrep(ctx context.Context, id uuid.UUID) (int64, error)
	// RetryExecutionRequeue puts a failed/cancelled execution back into the queue.
	RetryExecutionRequeue(ctx context.Context, id uuid.UUID) error

	// ---- notifications & scheduled jobs ----

	// ListNotifications returns the 30 newest notifications visible to the user.
	ListNotifications(ctx context.Context, userID *uuid.UUID, role string) ([]Notification, error)
	// ListJobs returns every scheduled job with its playbook name.
	ListJobs(ctx context.Context) ([]ScheduledJob, error)
	// CreateJob inserts a scheduled job and returns its id.
	CreateJob(ctx context.Context, name string, playbookID uuid.UUID, cron string) (uuid.UUID, error)
	// SetJobEnabled toggles a job and reports whether the row existed.
	SetJobEnabled(ctx context.Context, id uuid.UUID, enabled bool) (int64, error)

	// ---- webhook sources (ingestion) ----

	// GetWebhookSourceByName resolves an ingest source by name for HMAC
	// verification. ErrNotFound if unknown.
	GetWebhookSourceByName(ctx context.Context, name string) (WebhookSourceAuth, error)
	// ListWebhookSources returns all ingest sources ordered by name.
	ListWebhookSources(ctx context.Context) ([]WebhookSource, error)
	// CreateWebhookSource registers a source; ErrNameTaken on duplicate name.
	CreateWebhookSource(ctx context.Context, name, secret string) (uuid.UUID, error)
	// RotateWebhookSource replaces the secret and returns the source name.
	// ErrNotFound if missing.
	RotateWebhookSource(ctx context.Context, id uuid.UUID, secret string) (string, error)

	// ---- reports ----

	// ExecutionReportByPlaybook aggregates executions of the last 30 days per playbook.
	ExecutionReportByPlaybook(ctx context.Context) ([]ExecutionReportRow, error)
	// RecentExecutionTotals counts executions of the last 30 days by status.
	RecentExecutionTotals(ctx context.Context) (ExecutionTotals, error)
	// RecentIncidentCount counts incidents opened in the last 30 days.
	RecentIncidentCount(ctx context.Context) (int, error)
	// IntegrationHealthRows returns health + 24h call/error counters per integration.
	IntegrationHealthRows(ctx context.Context) ([]IntegrationHealthRow, error)

	// ---- integrations & vault ----

	// ListConnectorCalls returns the 30 newest calls of one integration.
	ListConnectorCalls(ctx context.Context, integrationKey string) ([]ConnectorCall, error)
	// ListCredentials returns all vault credentials ordered by name.
	ListCredentials(ctx context.Context) ([]Credential, error)
	// CreateCredential stores an encrypted credential and returns its id.
	CreateCredential(ctx context.Context, name, credType string, secretEnc, nonce []byte, masked string) (uuid.UUID, error)
	// RotateCredential replaces the encrypted secret and reports whether the
	// row existed.
	RotateCredential(ctx context.Context, id uuid.UUID, secretEnc, nonce []byte, masked string) (int64, error)
	// ListAlertIndicators returns an alert's indicators for enrichment, strongest first.
	ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]AlertIndicator, error)
	// SetAlertIndicatorEnrichment persists one enrichment result.
	SetAlertIndicatorEnrichment(ctx context.Context, indicatorID string, enrichment []byte) error
	// ListEnrichedIndicators returns the refreshed indicators after enrichment.
	ListEnrichedIndicators(ctx context.Context, alertID uuid.UUID) ([]EnrichedIndicator, error)

	// ---- approvals ----

	// ListApprovals returns the 100 newest approvals, optionally filtered by state.
	ListApprovals(ctx context.Context, state *string) ([]Approval, error)

	// ---- admin maintenance ----

	// CountTable counts the rows of one activity table.
	CountTable(ctx context.Context, table string) (int64, error)
	// TruncateActivityTables wipes the activity tables in one statement.
	TruncateActivityTables(ctx context.Context, tables []string) error

	// ---- users ----

	// ListUsers returns active users with their role names.
	ListUsers(ctx context.Context) ([]User, error)
}

// ExecutionRow is one row of the executions list. Total is the window
// function value of the last scanned row (the page's total count).
type ExecutionRow struct {
	ID          string
	PlaybookID  string
	Playbook    string
	VersionID   string // selected but not surfaced
	Version     int
	Trigger     string
	TriggerRef  *string
	Status      string
	StartedAt   *time.Time
	EndedAt     *time.Time
	DurationMs  *int
	Error       *string
	NodesTotal  int
	NodesOK     int
	NodesFailed int
	Total       int
}

// ExecutionDetail is a single execution header (GetExecution).
type ExecutionDetail struct {
	ID         uuid.UUID
	PlaybookID uuid.UUID
	Playbook   string
	VersionID  uuid.UUID
	Version    int
	Trigger    string
	TriggerRef *string
	Status     string
	StartedAt  *time.Time
	EndedAt    *time.Time
	DurationMs *int
	Error      *string
	AlertID    *uuid.UUID
}

// ExecutionNode is one node run of an execution.
type ExecutionNode struct {
	ID         string
	NodeKey    string
	NodeType   string
	Label      string
	Attempt    int
	Status     string
	Input      json.RawMessage
	Output     json.RawMessage
	Error      *string
	StartedAt  *time.Time
	EndedAt    *time.Time
	DurationMs *int
	Logs       json.RawMessage
}

// Notification is one in-app notification row.
type Notification struct {
	ID        string
	Title     string
	Body      string
	Kind      string
	Read      bool
	CreatedAt time.Time
}

// ScheduledJob is one scheduled job with its playbook name.
type ScheduledJob struct {
	ID         string
	Name       string
	PlaybookID string
	Playbook   string
	Cron       string
	Enabled    bool
	LastRun    *time.Time
	LastStatus *string
}

// WebhookSourceAuth is the ingest-time lookup result for a webhook source.
type WebhookSourceAuth struct {
	ID      *uuid.UUID
	Secret  string
	Enabled bool
}

// WebhookSource is one ingest source as listed in the admin UI. Secret is
// raw; the handler applies the mask.
type WebhookSource struct {
	ID        string
	Name      string
	Enabled   bool
	Secret    string
	CreatedAt string
}

// ExecutionReportRow is one playbook line of the 30-day execution report.
type ExecutionReportRow struct {
	Playbook  string
	Completed int
	Failed    int
	Total     int
	AvgMs     float64
}

// ExecutionTotals counts the last 30 days of executions by status.
type ExecutionTotals struct {
	Total     int
	Completed int
	Approvals int
}

// IntegrationHealthRow is one integration line of the health report.
type IntegrationHealthRow struct {
	Name      string
	Mode      string
	Health    string
	LatencyMs int
	Calls24h  int
	Errors24h int
}

// ConnectorCall is one recorded integration call.
type ConnectorCall struct {
	Action    string
	Status    string
	LatencyMs int
	Params    string
	At        time.Time
}

// Credential is one vault credential as listed in the admin UI.
type Credential struct {
	ID          string
	Name        string
	Type        string
	Masked      string
	CreatedAt   time.Time
	LastRotated time.Time
	LastUsedAt  *time.Time
}

// AlertIndicator is an alert indicator selected for enrichment.
type AlertIndicator struct {
	ID    string
	Type  string
	Value string
}

// EnrichedIndicator is a refreshed indicator with its enrichment text
// (empty when never enriched).
type EnrichedIndicator struct {
	ID         string
	Type       string
	Value      string
	Confidence int
	TLP        string
	Enrichment string
}

// Approval is one approval request row.
type Approval struct {
	ID          string
	Action      string
	Detail      string
	Severity    string
	Playbook    string
	ExecutionID string
	AlertRef    *string
	State       string
	RequestedAt time.Time
	ExpiresAt   time.Time
	DecidedBy   string
	DecidedAt   *time.Time
	Comment     string
}

// User is one active user with its role name.
type User struct {
	ID    string
	Name  string
	Email string
	Role  string
}
