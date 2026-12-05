// Engine storage contract: every SQL statement site the executor, worker and
// approval flows touch, behind one interface. Postgres lives in pgx_store.go;
// the desktop service implements the same methods on SQLite. One method per
// statement site; transactional multi-statement flows are single methods so
// the transaction boundary cannot drift between drivers.
package engine

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Store is the engine's data access surface.
type Store interface {
	// --- claim / lease / status ---

	// LoadAndClaim atomically transitions a queued (or leased) execution to
	// running and loads its compiled graph inside one transaction. claimed is
	// false when the row does not exist or is not claimable; err is reserved
	// for real failures (begin/scan/commit, corrupt compiled graph).
	LoadAndClaim(ctx context.Context, execID uuid.UUID, leaseOwner string, leaseTTLSeconds int) (exec *ExecRow, compiled []byte, claimed bool, err error)
	// HeartbeatLease extends the lease of a running execution.
	HeartbeatLease(ctx context.Context, execID uuid.UUID, ttlSeconds float64) error
	// GetExecutionStatus reads the live execution status (cancellation poll).
	GetExecutionStatus(ctx context.Context, execID uuid.UUID) (string, error)

	// --- node history (crash recovery) ---

	// MaxNodeAttempts returns the highest attempt seen per node key.
	MaxNodeAttempts(ctx context.Context, execID uuid.UUID) (map[string]int, error)
	// LatestNodeStatuses returns the newest-attempt row per node key.
	LatestNodeStatuses(ctx context.Context, execID uuid.UUID) ([]NodeHistoryRow, error)

	// --- node execution rows ---

	// UpsertNodeRunning writes/refreshes the per-attempt running row.
	UpsertNodeRunning(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string, attempt int, input, logs []byte) error
	// UpdateNodeLogs stores final logs on the last attempt row.
	UpdateNodeLogs(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, logs []byte) error
	// UpsertNodeSkipped writes the skipped row for a pruned node.
	UpsertNodeSkipped(ctx context.Context, execID uuid.UUID, nodeKey, nodeType, label string) error
	// UpdateNodeCompletion marks the running attempt row terminal. Only the
	// attempt row that actually ran may transition - stale rows from
	// interrupted runs must never be resurrected.
	UpdateNodeCompletion(ctx context.Context, execID uuid.UUID, nodeKey string, attempt int, status string, output []byte, errMsg string) error
	// CancelPendingNodes cancels every non-terminal node row of the run.
	CancelPendingNodes(ctx context.Context, execID uuid.UUID) error

	// --- finalization ---

	// LatestFailedNodeError returns the most recent failed node's error text.
	LatestFailedNodeError(ctx context.Context, execID uuid.UUID) (*string, error)
	// GetExecutionStartedAt returns the execution start timestamp.
	GetExecutionStartedAt(ctx context.Context, execID uuid.UUID) (*time.Time, error)
	// FinalizeExecution records the terminal execution state.
	FinalizeExecution(ctx context.Context, execID uuid.UUID, status string, ended time.Time, durationMs *int, errMsg *string) error

	// --- context loading ---

	// GetPlaybookName resolves a playbook display name.
	GetPlaybookName(ctx context.Context, id uuid.UUID) (string, error)
	// GetAlertRow loads the triggering alert row (nil when missing).
	GetAlertRow(ctx context.Context, id uuid.UUID) (*AlertRow, error)
	// ListAlertIndicators returns the alert's indicators.
	ListAlertIndicators(ctx context.Context, alertID uuid.UUID) ([]AlertIndicator, error)

	// --- recovery / fan-out ---

	// RequeueExpiredLeases requeues executions whose lease lapsed while
	// running; returns how many rows were requeued.
	RequeueExpiredLeases(ctx context.Context) (int64, error)
	// FailInterruptedNodes marks running attempts of queued executions failed.
	FailInterruptedNodes(ctx context.Context) error
	// ListAlertTriggeredPlaybooks returns enabled playbooks whose latest
	// version contains an alert trigger.
	ListAlertTriggeredPlaybooks(ctx context.Context) ([]PlaybookVersionRef, error)
	// GetPlaybookCompiled loads a version's compiled snapshot.
	GetPlaybookCompiled(ctx context.Context, versionID uuid.UUID) ([]byte, error)
	// CreateExecution inserts a queued execution and returns its id.
	CreateExecution(ctx context.Context, playbookID, versionID uuid.UUID, trigger, triggerRef string, alertID *uuid.UUID, input []byte) (uuid.UUID, error)

	// --- approvals ---

	// PauseForApproval runs the whole pause transaction (node row upsert,
	// approval request, role notifications, execution status) and returns the
	// new approval id.
	PauseForApproval(ctx context.Context, p ApprovalPause) (uuid.UUID, error)
	// GetApprovalTarget reads an approval request's execution/node/state.
	GetApprovalTarget(ctx context.Context, approvalID uuid.UUID) (ApprovalTarget, error)
	// DecideApproval applies the decision transaction (approval row, node row,
	// execution status, notification - branch per decision).
	DecideApproval(ctx context.Context, d ApprovalDecision) error
	// ExpireApprovalRequests expires overdue pending approvals and returns
	// the affected rows.
	ExpireApprovalRequests(ctx context.Context) ([]ExpiredApproval, error)
	// FailExpiredApprovalNode cancels the parked node row.
	FailExpiredApprovalNode(ctx context.Context, execID uuid.UUID, nodeKey string) error
	// FailExpiredApprovalExec fails the parked execution.
	FailExpiredApprovalExec(ctx context.Context, execID uuid.UUID) error
	// NotifyAdminApprovalExpired sends the escalation notification.
	NotifyAdminApprovalExpired(ctx context.Context, body string) error

	// --- scheduler ---

	// ListQueuedExecutions returns up to 100 queued executions, oldest first.
	ListQueuedExecutions(ctx context.Context) ([]uuid.UUID, error)
	// ListDueScheduledJobs lists enabled scheduled jobs eligible to fire.
	ListDueScheduledJobs(ctx context.Context) ([]ScheduledJobRow, error)
	// ClaimScheduledJob claims a job row for this minute; false = raced or
	// already claimed.
	ClaimScheduledJob(ctx context.Context, jobID uuid.UUID) (bool, error)
	// LatestEnabledVersion returns the newest version of an enabled playbook.
	LatestEnabledVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error)
	// MarkScheduledJobFailed records the scheduler failure status.
	MarkScheduledJobFailed(ctx context.Context, jobID uuid.UUID) error
}

// Row and parameter types shared by Store implementations.

// NodeHistoryRow is the newest node_executions row for one node key.
type NodeHistoryRow struct {
	Key    string
	Status string
	Output []byte
}

// AlertRow is the alerts row backing the run-context alert map.
type AlertRow struct {
	ID          string
	DedupKey    string
	Title       string
	Description string
	Severity    string
	Confidence  int
	Category    string
	SourceType  string
	SourceName  string
	SourceRef   string
	ReceivedAt  time.Time
	Status      string
	Hostname    string
	IP          string
	OS          string
	Owner       string
	Labels      []string
	Correlation *string
}

// AlertIndicator is one alert_indicators row.
type AlertIndicator struct {
	Type       string
	Value      string
	Confidence int
	TLP        string
}

// PlaybookVersionRef pairs a playbook with a compiled version.
type PlaybookVersionRef struct {
	PlaybookID uuid.UUID
	VersionID  uuid.UUID
}

// ScheduledJobRow is one enabled scheduled job.
type ScheduledJobRow struct {
	ID         uuid.UUID
	Name       string
	PlaybookID uuid.UUID
	Cron       string
}

// ApprovalPause carries everything the pause transaction writes.
type ApprovalPause struct {
	ExecID       uuid.UUID
	NodeKey      string
	NodeType     string
	NodeLabel    string
	Attempt      int
	Input        []byte
	Logs         []byte
	Action       string
	Detail       string
	PlaybookName string
	AlertRef     string
	TTLHours     float64
	Roles        []string
	NotifyBody   string
}

// ApprovalTarget identifies the run/node an approval request gates.
type ApprovalTarget struct {
	ExecID  uuid.UUID
	NodeKey string
	State   string
}

// ApprovalDecision carries everything the decision transaction writes.
type ApprovalDecision struct {
	ApprovalID        uuid.UUID
	Decision          string
	ExecID            uuid.UUID
	NodeKey           string
	DeciderID         *uuid.UUID
	DeciderName       string
	Comment           string
	ApprovedOutput    []byte
	ApprovedLog       []byte
	RejectedLog       []byte
	GrantedNotifyBody string
	RejectError       string
}

// ExpiredApproval is one approval request flipped to expired.
type ExpiredApproval struct {
	ID      uuid.UUID
	ExecID  uuid.UUID
	NodeKey string
	Action  string
}
