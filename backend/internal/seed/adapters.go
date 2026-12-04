// Adapters expose Phase 1 services through the node capability interfaces.
package seed

// (Implementation lives beside main's wiring; see cmd/soar-server/main.go.)

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/internal/audit"
	"soar/backend/internal/incidents"
)

// NodeIncidents adapts incidents.Service to nodes.IncidentService.
type NodeIncidents struct{ Svc *incidents.Service }

func (a NodeIncidents) CreateFromNode(ctx context.Context, title, severity, priority string, alertID *uuid.UUID) (uuid.UUID, string, error) {
	inc, err := a.Svc.Create(ctx, incidents.CreateInput{
		Title: title, Severity: severity, Priority: priority,
		AssigneeID: nil, CreatedBy: nil, CreatedByName: "playbook", AlertIDs: nil,
	})
	if err != nil {
		return uuid.Nil, "", err
	}
	id, err := uuid.Parse(inc.ID)
	if err != nil {
		return uuid.Nil, "", err
	}
	if alertID != nil {
		_ = a.Svc.LinkAlert(ctx, id, *alertID, nil)
	}
	return id, inc.Ref, nil
}

func (a NodeIncidents) AddNote(ctx context.Context, incidentID uuid.UUID, body string) error {
	return a.Svc.AddNodeNote(ctx, incidentID, body)
}

func (a NodeIncidents) UpdateStatus(ctx context.Context, incidentID uuid.UUID, status string) error {
	return a.Svc.UpdateNodeStatus(ctx, incidentID, status)
}

func (a NodeIncidents) AddTask(ctx context.Context, incidentID uuid.UUID, title string) error {
	return a.Svc.AddNodeTask(ctx, incidentID, title)
}

func (a NodeIncidents) LinkAlert(ctx context.Context, incidentID, alertID uuid.UUID) error {
	return a.Svc.LinkAlert(ctx, incidentID, alertID, nil)
}

// NodeAudit adapts audit.Store to nodes.AuditService.
type NodeAudit struct{ Svc *audit.Store }

func (a NodeAudit) Record(ctx context.Context, action, target string) {
	_ = a.Svc.Insert(ctx, nil, "playbook", action, target, "")
}

var _ = fmt.Sprintf
var _ = slog.Default
var _ = (*pgxpool.Pool)(nil)
