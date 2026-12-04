// Incident management: cases with notes, tasks, evidence, linked alerts and
// an auto-generated timeline. Every mutation writes an audit entry (done by
// the handlers) and a timeline entry here.
package incidents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("not found")

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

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
	// $1 must stay referenced in both branches: the extended protocol infers
	// the parameter count from the statement text, and an unreferenced $1
	// would make the bind message supply more params than the statement takes.
	statusCond := "$1::text IS NULL OR status = $1"
	if openOnly {
		statusCond = "$1::text IS NULL AND status <> 'closed'"
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT i.id, i.ref, i.title, i.severity, i.priority, i.status,
			COALESCE(u.name, 'unassigned'), i.created_at, i.updated_at,
			(SELECT count(*) FROM incident_alerts ia WHERE ia.incident_id = i.id),
			(SELECT count(*) FROM incident_tasks t WHERE t.incident_id = i.id AND NOT t.done),
			count(*) OVER()
		FROM incidents i
		LEFT JOIN users u ON u.id = i.assignee_id
		WHERE (%s)
		  AND ($2 = '' OR i.title ILIKE '%%'||$2||'%%' OR i.ref ILIKE '%%'||$2||'%%')
		ORDER BY i.updated_at DESC
		LIMIT $3 OFFSET $4`, statusCond), status, q, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []Summary
	total := 0
	for rows.Next() {
		var sum Summary
		if err := rows.Scan(&sum.ID, &sum.Ref, &sum.Title, &sum.Severity, &sum.Priority, &sum.Status,
			&sum.Assignee, &sum.CreatedAt, &sum.UpdatedAt, &sum.AlertCount, &sum.OpenTasks, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		err = s.pool.QueryRow(ctx, fmt.Sprintf(`
			SELECT count(*) FROM incidents i WHERE (%s)
			  AND ($2 = '' OR i.title ILIKE '%%'||$2||'%%' OR i.ref ILIKE '%%'||$2||'%%')`,
			statusCond), status, q).Scan(&total)
		if err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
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
	// — the DB enforces a P1..P4 CHECK constraint).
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id uuid.UUID
	var ref string
	err = tx.QueryRow(ctx, `
		INSERT INTO incidents (ref, title, severity, priority, assignee_id, created_by)
		VALUES ('INC-' || to_char(now(), 'YYYY') || '-' || lpad(nextval('incident_ref_seq')::text, 4, '0'),
			$1, $2, $3, $4, $5)
		RETURNING id, ref`,
		in.Title, in.Severity, in.Priority, in.AssigneeID, in.CreatedBy).Scan(&id, &ref)
	if err != nil {
		return nil, err
	}

	if err := addTimelineTx(ctx, tx, id, "auto", in.CreatedBy, fmt.Sprintf("Incident created%s.", actorSuffix(in.CreatedByName))); err != nil {
		return nil, err
	}

	for _, alertID := range in.AlertIDs {
		_, err = tx.Exec(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, id, alertID)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			UPDATE alerts SET status = CASE WHEN status IN ('new','assigned') THEN 'escalated' ELSE status END,
				updated_at = now()
			WHERE id = $1`, alertID)
		if err != nil {
			return nil, err
		}
	}
	if len(in.AlertIDs) > 0 {
		if err := addTimelineTx(ctx, tx, id, "auto", in.CreatedBy,
			fmt.Sprintf("%d alert(s) linked and escalated.", len(in.AlertIDs))); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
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
	var sum Summary
	err := s.pool.QueryRow(ctx, `
		SELECT i.id, i.ref, i.title, i.severity, i.priority, i.status,
			COALESCE(u.name, 'unassigned'), i.created_at, i.updated_at,
			(SELECT count(*) FROM incident_alerts ia WHERE ia.incident_id = i.id),
			(SELECT count(*) FROM incident_tasks t WHERE t.incident_id = i.id AND NOT t.done)
		FROM incidents i LEFT JOIN users u ON u.id = i.assignee_id
		WHERE i.id = $1`, id).
		Scan(&sum.ID, &sum.Ref, &sum.Title, &sum.Severity, &sum.Priority, &sum.Status,
			&sum.Assignee, &sum.CreatedAt, &sum.UpdatedAt, &sum.AlertCount, &sum.OpenTasks)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sum, nil
}

func (s *Service) GetDetail(ctx context.Context, id uuid.UUID) (*Detail, error) {
	sum, err := s.GetSummary(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &Detail{Summary: *sum, Notes: []Note{}, Tasks: []Task{}, Evidence: []Evidence{}, Timeline: []TimelineEntry{}, AlertIDs: []string{}}

	arows, err := s.pool.Query(ctx, `
		SELECT a.id FROM incident_alerts ia JOIN alerts a ON a.id = ia.alert_id
		WHERE ia.incident_id = $1 ORDER BY ia.linked_at`, id)
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var aid string
		if err := arows.Scan(&aid); err != nil {
			return nil, err
		}
		d.AlertIDs = append(d.AlertIDs, aid)
	}
	if err := arows.Err(); err != nil {
		return nil, err
	}
	arows.Close()

	nrows, err := s.pool.Query(ctx, `
		SELECT n.id, u.name, n.author_id::text, n.body, n.created_at
		FROM incident_notes n JOIN users u ON u.id = n.author_id
		WHERE n.incident_id = $1 ORDER BY n.created_at DESC`, id)
	if err != nil {
		return nil, err
	}
	defer nrows.Close()
	for nrows.Next() {
		var n Note
		if err := nrows.Scan(&n.ID, &n.Author, &n.AuthorID, &n.Body, &n.CreatedAt); err != nil {
			return nil, err
		}
		d.Notes = append(d.Notes, n)
	}
	if err := nrows.Err(); err != nil {
		return nil, err
	}

	trows, err := s.pool.Query(ctx, `
		SELECT t.id, t.title, COALESCE(u.name, 'unassigned'), t.assignee_id::text, t.due_at, t.done, t.created_at
		FROM incident_tasks t LEFT JOIN users u ON u.id = t.assignee_id
		WHERE t.incident_id = $1 ORDER BY t.created_at`, id)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var t Task
		if err := trows.Scan(&t.ID, &t.Title, &t.Assignee, &t.AssigneeID, &t.Due, &t.Done, &t.CreatedAt); err != nil {
			return nil, err
		}
		d.Tasks = append(d.Tasks, t)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}

	erows, err := s.pool.Query(ctx, `
		SELECT e.id, e.name, e.kind, e.size_bytes, COALESCE(e.content,''), COALESCE(u.name,'system'), e.created_at
		FROM evidence e LEFT JOIN users u ON u.id = e.uploaded_by
		WHERE e.incident_id = $1 ORDER BY e.created_at DESC`, id)
	if err != nil {
		return nil, err
	}
	defer erows.Close()
	for erows.Next() {
		var ev Evidence
		var size int64
		if err := erows.Scan(&ev.ID, &ev.Name, &ev.Kind, &size, &ev.Content, &ev.UploadedBy, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.Size = humanSize(size)
		d.Evidence = append(d.Evidence, ev)
	}
	if err := erows.Err(); err != nil {
		return nil, err
	}

	tlrows, err := s.pool.Query(ctx, `
		SELECT t.id, t.ts, t.kind, COALESCE(u.name, 'system'), t.text
		FROM incident_timeline t LEFT JOIN users u ON u.id = t.actor_id
		WHERE t.incident_id = $1 ORDER BY t.ts ASC`, id)
	if err != nil {
		return nil, err
	}
	defer tlrows.Close()
	for tlrows.Next() {
		var e TimelineEntry
		if err := tlrows.Scan(&e.ID, &e.TS, &e.Kind, &e.Actor, &e.Text); err != nil {
			return nil, err
		}
		d.Timeline = append(d.Timeline, e)
	}
	if err := tlrows.Err(); err != nil {
		return nil, err
	}
	return d, nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if in.Status != nil && *in.Status == "closed" {
		tag, err := tx.Exec(ctx, `
			UPDATE incidents SET status = 'closed', closed_at = now(), updated_at = now()
			WHERE id = $1 AND status <> 'closed'`, id)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			if err := addTimelineTx(ctx, tx, id, "status", actorID,
				fmt.Sprintf("Incident closed by %s.", actorName)); err != nil {
				return nil, err
			}
		}
	} else if in.Status != nil {
		tag, err := tx.Exec(ctx, `
			UPDATE incidents SET status = $2, updated_at = now() WHERE id = $1`, id, *in.Status)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			if err := addTimelineTx(ctx, tx, id, "status", actorID,
				fmt.Sprintf("Status changed to %s by %s.", *in.Status, actorName)); err != nil {
				return nil, err
			}
		}
	}
	if in.AssigneeID != nil {
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, *in.AssigneeID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("assignee not found")
		}
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE incidents SET assignee_id = $2, updated_at = now() WHERE id = $1`, id, *in.AssigneeID); err != nil {
			return nil, err
		}
		if err := addTimelineTx(ctx, tx, id, "auto", actorID,
			fmt.Sprintf("Assigned to %s by %s.", name, actorName)); err != nil {
			return nil, err
		}
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE incidents SET title = $2, updated_at = now() WHERE id = $1`, id, strings.TrimSpace(*in.Title)); err != nil {
			return nil, err
		}
	}
	if in.Severity != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE incidents SET severity = $2, updated_at = now() WHERE id = $1`, id, *in.Severity); err != nil {
			return nil, err
		}
	}
	if in.Priority != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE incidents SET priority = $2, updated_at = now() WHERE id = $1`, id, *in.Priority); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetSummary(ctx, id)
}

func (s *Service) AddNote(ctx context.Context, id uuid.UUID, authorID uuid.UUID, authorName, body string) (*Note, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var noteID string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO incident_notes (incident_id, author_id, body)
		VALUES ($1, $2, $3) RETURNING id, created_at`, id, authorID, body).Scan(&noteID, &createdAt)
	if err != nil {
		return nil, err
	}
	preview := body
	if len(preview) > 90 {
		preview = preview[:87] + "…"
	}
	if err := addTimelineTx(ctx, tx, id, "note", &authorID, preview); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &Note{ID: noteID, Author: authorName, AuthorID: authorID.String(), Body: body, CreatedAt: createdAt}, nil
}

func (s *Service) AddTask(ctx context.Context, id uuid.UUID, title string, assigneeID *uuid.UUID, due *time.Time, actorID *uuid.UUID, actorName string) (*Task, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var taskID string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO incident_tasks (incident_id, title, assignee_id, due_at)
		VALUES ($1, $2, $3, $4) RETURNING id, created_at`, id, title, assigneeID, due).Scan(&taskID, &createdAt)
	if err != nil {
		return nil, err
	}
	assigneeName := "unassigned"
	if assigneeID != nil {
		err := tx.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, *assigneeID).Scan(&assigneeName)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if err := addTimelineTx(ctx, tx, id, "task", actorID,
		fmt.Sprintf("Task assigned to %s: %s", assigneeName, title)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	var dueOut *time.Time
	return &Task{ID: taskID, Title: title, Assignee: assigneeName, Due: dueOut, Done: false, CreatedAt: createdAt}, nil
}

func (s *Service) SetTaskDone(ctx context.Context, incidentID, taskID uuid.UUID, done bool, actorID *uuid.UUID, actorName string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE incident_tasks SET done = $3, done_at = CASE WHEN $3 THEN now() ELSE NULL END
		WHERE id = $2 AND incident_id = $1`, incidentID, taskID, done)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	verb := "completed"
	if !done {
		verb = "reopened"
	}
	return s.addTimeline(ctx, incidentID, "task", actorID, fmt.Sprintf("Task %s by %s.", verb, actorName))
}

func (s *Service) AddEvidence(ctx context.Context, id uuid.UUID, name, kind, content string, uploadedBy *uuid.UUID, actorName string) (*Evidence, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var evID string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO evidence (incident_id, name, kind, size_bytes, content, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at`,
		id, name, kind, len(content), content, uploadedBy).Scan(&evID, &createdAt)
	if err != nil {
		return nil, err
	}
	if err := addTimelineTx(ctx, tx, id, "evidence", uploadedBy,
		fmt.Sprintf("Evidence attached by %s: %s", actorName, name)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &Evidence{ID: evID, Name: name, Kind: kind, Size: humanSize(int64(len(content))), Content: content, UploadedBy: actorName, CreatedAt: createdAt}, nil
}

func (s *Service) LinkAlert(ctx context.Context, id, alertID uuid.UUID, actorID *uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO incident_alerts (incident_id, alert_id) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`, id, alertID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // already linked — idempotent
	}
	if _, err := tx.Exec(ctx, `
		UPDATE alerts SET status = CASE WHEN status IN ('new','assigned') THEN 'escalated' ELSE status END,
			updated_at = now()
		WHERE id = $1`, alertID); err != nil {
		return err
	}
	if err := addTimelineTx(ctx, tx, id, "auto", actorID, fmt.Sprintf("Alert %s linked to case.", alertID)); err != nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// LinkedAlertIDs returns the alert IDs attached to a case.
func (s *Service) LinkedAlertIDs(ctx context.Context, id uuid.UUID) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id FROM incident_alerts ia JOIN alerts a ON a.id = ia.alert_id
		WHERE ia.incident_id = $1 ORDER BY ia.linked_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var aid string
		if err := rows.Scan(&aid); err != nil {
			return nil, err
		}
		out = append(out, aid)
	}
	return out, rows.Err()
}

// ---- node-adapter helpers (system actor) ----

// AddNodeNote appends a note attributed to the automation (no user actor).
func (s *Service) AddNodeNote(ctx context.Context, incidentID uuid.UUID, body string) error {
	// find any admin to attribute; system-level notes use the first admin
	var authorID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.name = 'admin' AND u.active LIMIT 1`).Scan(&authorID)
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
	var authorID uuid.UUID
	_ = s.pool.QueryRow(ctx, `
		SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.name = 'admin' AND u.active LIMIT 1`).Scan(&authorID)
	_, err := s.AddTask(ctx, incidentID, title, assignee, nil, &authorID, "playbook")
	return err
}

// ---- timeline helpers ----

func (s *Service) addTimeline(ctx context.Context, incidentID uuid.UUID, kind string, actorID *uuid.UUID, text string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := addTimelineTx(ctx, tx, incidentID, kind, actorID, text); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, incidentID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func addTimelineTx(ctx context.Context, tx pgx.Tx, incidentID uuid.UUID, kind string, actorID *uuid.UUID, text string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO incident_timeline (incident_id, kind, actor_id, text)
		VALUES ($1, $2, $3, $4)`, incidentID, kind, actorID, text)
	return err
}
