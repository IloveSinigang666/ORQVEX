package alerts

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Store is the alert persistence surface. The lab runs it on Postgres
// (pgx_store.go); the desktop service implements it on SQLite. It is dumb
// data access: normalization, dedupe-key computation and correlation
// decisions all live in the Service.
type Store interface {
	// InsertRawEvent persists one raw payload for forensics and returns its ID.
	InsertRawEvent(ctx context.Context, sourceID *uuid.UUID, sourceType, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error)
	// InsertRawWebhookEvent is the envelope variant: source_type is recorded
	// as 'webhook' regardless of the caller-labeled source type.
	InsertRawWebhookEvent(ctx context.Context, sourceID *uuid.UUID, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error)

	// AbsorbDuplicate bumps duplicate_count on the newest alert sharing
	// dedupKey within windowSecs and returns its ID with ok=true. ok=false
	// means no in-window duplicate exists and the caller must insert fresh.
	AbsorbDuplicate(ctx context.Context, dedupKey string, windowSecs float64) (absorbedID *uuid.UUID, ok bool, err error)
	// InsertAlert persists one alert plus its indicators in a single
	// transaction and returns the new alert ID.
	InsertAlert(ctx context.Context, p InsertAlertParams) (uuid.UUID, error)

	// ListAlerts returns newest-first alerts matching the filter plus the
	// total match count.
	ListAlerts(ctx context.Context, f ListFilter) ([]AlertDTO, int, error)
	// CountAlerts is the total-only variant used when a page comes back empty.
	CountAlerts(ctx context.Context, f ListFilter) (int, error)
	// GetAlert fetches one alert; returns ErrNotFound when absent.
	GetAlert(ctx context.Context, id uuid.UUID) (*AlertDTO, error)
	// ListIndicators returns an alert's indicators, strongest confidence first.
	ListIndicators(ctx context.Context, alertID uuid.UUID) ([]IndicatorDTO, error)
	// GetRawEvent returns the raw payload an alert was raised from;
	// returns ErrNotFound when no raw event is linked.
	GetRawEvent(ctx context.Context, alertID uuid.UUID) (rawEventID *uuid.UUID, payload []byte, receivedAt time.Time, err error)

	// Assign sets the assignee and returns the assignee's display name;
	// returns ErrNotFound when the alert or user does not exist.
	Assign(ctx context.Context, id uuid.UUID, assigneeID *uuid.UUID) (assignee string, err error)
	// SetStatus updates lifecycle status and returns rows affected (0 = absent).
	SetStatus(ctx context.Context, id uuid.UUID, status string) (int64, error)

	// FindRecentRelated returns the newest alert (7d) sharing at least one
	// indicator value with alertID; returns ErrNotFound when none exists.
	FindRecentRelated(ctx context.Context, alertID uuid.UUID) (relatedID uuid.UUID, err error)
	// GetCorrelationID returns an alert's correlation ID;
	// returns ErrNotFound when the alert does not exist.
	GetCorrelationID(ctx context.Context, id uuid.UUID) (*string, error)
	// SetCorrelationIfNull stamps correlation on both alerts, leaving any
	// existing value untouched.
	SetCorrelationIfNull(ctx context.Context, alertID uuid.UUID, correlation string, relatedID uuid.UUID) error
	// SetCorrelation force-stamps correlation on one alert.
	SetCorrelation(ctx context.Context, id uuid.UUID, correlation string) error
	// FindOpenIncident returns the newest non-closed incident linked to an
	// alert; returns ErrNotFound when none is linked.
	FindOpenIncident(ctx context.Context, alertID uuid.UUID) (incidentID uuid.UUID, ref string, err error)
	// LinkIncidentAlert attaches an alert to an incident (idempotent).
	LinkIncidentAlert(ctx context.Context, incidentID, alertID uuid.UUID) error
	// AddIncidentTimeline appends an auto-generated timeline entry.
	AddIncidentTimeline(ctx context.Context, incidentID uuid.UUID, text string) error
	// TouchIncident bumps an incident's updated_at.
	TouchIncident(ctx context.Context, incidentID uuid.UUID) error
}

// InsertAlertParams carries the exact bound values of the alerts INSERT. The
// service pre-shapes nullable columns: asset fields are nil when the
// normalized value is the empty string, SourceTS is nil when unknown, and
// Correlation is always nil until the correlation service lands (Phase 5).
type InsertAlertParams struct {
	DedupKey      string
	Title         string
	Description   string
	Severity      string
	Confidence    int
	Category      string
	SourceType    string
	SourceName    string
	SourceRef     string
	SourceTS      any
	AssetHostname any
	AssetIP       any
	AssetOS       any
	AssetOwner    any
	Labels        []string
	RawEventID    uuid.UUID
	Correlation   any
	// Indicators are upserted into alert_indicators inside the same
	// transaction, keyed to the new alert ID.
	Indicators []Indicator
}

// FinalizeAlert assembles driver-independent DTO fields after a scan:
// stringifies the assignee UUID, fills the asset block, and guarantees
// non-nil labels/indicators slices. Store implementations call it so DTO
// shaping cannot drift between drivers.
func FinalizeAlert(a *AlertDTO, assigneeID *uuid.UUID, hostname, ip, osName, owner string, srcTS *time.Time, labels []string) {
	if assigneeID != nil {
		s := assigneeID.String()
		a.AssigneeID = &s
	}
	a.Asset = AssetDTO{Hostname: hostname, IP: ip, OS: osName, Owner: owner}
	a.SourceTS = srcTS
	a.Labels = labels
	a.Indicators = []IndicatorDTO{}
}
