// Incident management: cases with notes, tasks, evidence, linked alerts and
// an auto-generated timeline. Every mutation writes an audit entry (done by
// the handlers) and a timeline entry here. All SQL lives behind Store
// (pgx_store.go on Postgres); this file holds only business rules.
package incidents

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	store Store
}

func NewService(store Store) *Service { return &Service{store: store} }

// ---- DTOs ----

type Summary struct {
	ID        string    `json:"id"`
	Ref       string    `json:"ref"`
	Title     string    `json:"title"`
	Severity  string    `json:"severity"`
	Priority  string    `json:"priority"`
	Status    string    `json:"status"`
	Assignee  string    `json:"assignee"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	AlertCount int      `json:"alertCount"`
	OpenTasks int       `json:"openTasks"`
}

type Note struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	AuthorID  string    `json:"authorId"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"ts"`
}

type Task struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Assignee  string     `json:"assignee"`
	AssigneeID *string   `json:"assigneeId"`
	Due       *time.Time `json:"due"`
	Done      bool       `json:"done"`
	CreatedAt time.Time  `json:"createdAt"`
}

type Evidence struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Size       string    `json:"size"`
	Content    string    `json:"preview,omitempty"`
	UploadedBy string    `json:"uploadedBy"`
	CreatedAt  time.Time `json:"capturedAt"`
}

type TimelineEntry struct {
	ID     string    `json:"id"`
	TS     time.Time `json:"ts"`
	Kind   string    `json:"kind"`
	Actor  string    `json:"actor"`
	Text   string    `json:"text"`
}

type Detail struct {
	Summary
	Alerts   []interface{} `json:"-"` // filled by handler via alerts.Service
	AlertIDs []string      `json:"alertIds"`
	Notes    []Note        `json:"notes"`
	Tasks    []Task        `json:"tasks"`
	Evidence []Evidence    `json:"evidence"`
	Timeline []TimelineEntry `json:"timeline"`
}

// ---- list ----

func (s *Service) List(ctx context.Context, status *string, openOnly bool, q string, limit, offset int) ([]Summary, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.store.List(ctx, status, openOnly, q, limit, offset)
}

// ---- create ----

type CreateInput struct {
	Title     string
	Severity  string
	Priority  string
	AssigneeID *uuid.UUID
	CreatedBy *uuid.UUID
	CreatedByName string
	AlertIDs  []uuid.UUID
}

func (s *Service) Create(ctx context.Context, in CreateInput) (*Summary, error) {
	// Derive priority from severity when unspecified (must happen before INSERT
	// - the DB enforces a P1..P4 CHECK constraint).
	if in.Priority == "" {
		switch in.Severity {
		case "critical":
			in.Priority = "P1"
		case "high":
			in.Priority = "P2"
		case "medium":
			in.Priority = "P3"
		default:
			in.Priority = "P4"
		}
	}

	linkedText := ""
	if len(in.AlertIDs) > 0 {
		linkedText = fmt.Sprintf("%d alert(s) linked and escalated.", len(in.AlertIDs))
	}
	id, err := s.store.Create(ctx, in,
		fmt.Sprintf("Incident created%s.", actorSuffix(in.CreatedByName)), linkedText)
	if err != nil {
		return nil, err
	}
	return s.GetSummary(ctx, id)
}

func actorSuffix(name string) string {
	if name == "" {
		return ""
	}
	return " by " + name
}

// ---- reads ----

func (s *Service) GetSummary(ctx context.Context, id uuid.UUID) (*Summary, error) {
	return s.store.GetSummary(ctx, id)
}

func (s *Service) GetDetail(ctx context.Context, id uuid.UUID) (*Detail, error) {
	return s.store.GetDetail(ctx, id)
}

// ---- mutations ----

type UpdateInput struct {
	Title     *string
	Severity  *string
	Priority  *string
	Status    *string
	AssigneeID *uuid.UUID
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput, actorID *uuid.UUID, actorName string) (*Summary, error) {
	closedText, statusText := "", ""
	if in.Status != nil {
		if *in.Status == "closed" {
			closedText = fmt.Sprintf("Incident closed by %s.", actorName)
		} else {
			statusText = fmt.Sprintf("Status changed to %s by %s.", *in.Status, actorName)
		}
	}
	// Blank titles are ignored; stored titles are trimmed.
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			in.Title = nil
		} else {
			in.Title = &title
		}
	}
	if err := s.store.Update(ctx, id, in, actorID, closedText, statusText,
		func(assignee string) string {
			return fmt.Sprintf("Assigned to %s by %s.", assignee, actorName)
		}); err != nil {
		return nil, err
	}
	return s.GetSummary(ctx, id)
}

func (s *Service) AddNote(ctx context.Context, id uuid.UUID, authorID uuid.UUID, authorName, body string) (*Note, error) {
	preview := body
	if len(preview) > 90 {
		preview = preview[:87] + "…"
	}
	noteID, createdAt, err := s.store.AddNote(ctx, id, authorID, body, preview)
	if err != nil {
		return nil, err
	}
	return &Note{ID: noteID, Author: authorName, AuthorID: authorID.String(), Body: body, CreatedAt: createdAt}, nil
}

func (s *Service) AddTask(ctx context.Context, id uuid.UUID, title string, assigneeID *uuid.UUID, due *time.Time, actorID *uuid.UUID, actorName string) (*Task, error) {
	taskID, createdAt, assigneeName, err := s.store.AddTask(ctx, id, title, assigneeID, due, actorID,
		func(name string) string {
			return fmt.Sprintf("Task assigned to %s: %s", name, title)
		})
	if err != nil {
		return nil, err
	}
	var dueOut *time.Time
	return &Task{ID: taskID, Title: title, Assignee: assigneeName, Due: dueOut, Done: false, CreatedAt: createdAt}, nil
}

func (s *Service) SetTaskDone(ctx context.Context, incidentID, taskID uuid.UUID, done bool, actorID *uuid.UUID, actorName string) error {
	if err := s.store.SetTaskDone(ctx, incidentID, taskID, done); err != nil {
		return err
	}
	verb := "completed"
	if !done {
		verb = "reopened"
	}
	return s.store.AddTimeline(ctx, incidentID, "task", actorID, fmt.Sprintf("Task %s by %s.", verb, actorName))
}

func (s *Service) AddEvidence(ctx context.Context, id uuid.UUID, name, kind, content string, uploadedBy *uuid.UUID, actorName string) (*Evidence, error) {
	evID, createdAt, err := s.store.AddEvidence(ctx, id, name, kind, content, uploadedBy,
		fmt.Sprintf("Evidence attached by %s: %s", actorName, name))
	if err != nil {
		return nil, err
	}
	return &Evidence{ID: evID, Name: name, Kind: kind, Size: HumanSize(int64(len(content))), Content: content, UploadedBy: actorName, CreatedAt: createdAt}, nil
}

func (s *Service) LinkAlert(ctx context.Context, id, alertID uuid.UUID, actorID *uuid.UUID) error {
	return s.store.LinkAlert(ctx, id, alertID, actorID, fmt.Sprintf("Alert %s linked to case.", alertID))
}

// LinkedAlertIDs returns the alert IDs attached to a case.
func (s *Service) LinkedAlertIDs(ctx context.Context, id uuid.UUID) ([]string, error) {
	return s.store.LinkedAlertIDs(ctx, id)
}

// ---- node-adapter helpers (system actor) ----

// AddNodeNote appends a note attributed to the automation (no user actor).
func (s *Service) AddNodeNote(ctx context.Context, incidentID uuid.UUID, body string) error {
	// find any admin to attribute; system-level notes use the first admin
	authorID, err := s.store.FirstAdminID(ctx)
	if err != nil {
		authorID = uuid.Nil
	}
	_, err = s.AddNote(ctx, incidentID, authorID, "playbook", body)
	return err
}

// UpdateNodeStatus changes status attributed to the automation.
func (s *Service) UpdateNodeStatus(ctx context.Context, incidentID uuid.UUID, status string) error {
	_, err := s.Update(ctx, incidentID, UpdateInput{Status: &status}, nil, "playbook")
	return err
}

// AddNodeTask creates a task attributed to the automation.
func (s *Service) AddNodeTask(ctx context.Context, incidentID uuid.UUID, title string) error {
	var assignee *uuid.UUID
	authorID, _ := s.store.FirstAdminID(ctx)
	_, err := s.AddTask(ctx, incidentID, title, assignee, nil, &authorID, "playbook")
	return err
}
