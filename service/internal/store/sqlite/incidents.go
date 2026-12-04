package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"soar/backend/incidents"
)

// IncidentStore implements incidents.Store on SQLite.
type IncidentStore struct {
	db *sql.DB
}

var _ incidents.Store = (*IncidentStore)(nil)

func NewIncidentStore(db *sql.DB) *IncidentStore { return &IncidentStore{db: db} }

// scanSummary scans one summary row (shared by List and GetSummary).
func scanSummary(scan func(dest ...any) error) (*incidents.Summary, error) {
	var sum incidents.Summary
	var createdAt, updatedAt string
	if err := scan(&sum.ID, &sum.Ref, &sum.Title, &sum.Severity, &sum.Priority, &sum.Status,
		&sum.Assignee, &createdAt, &updatedAt, &sum.AlertCount, &sum.OpenTasks); err != nil {
		return nil, err
	}
	var err error
	if sum.CreatedAt, err = parseTS(createdAt); err != nil {
		return nil, err
	}
	if sum.UpdatedAt, err = parseTS(updatedAt); err != nil {
		return nil, err
	}
	return &sum, nil
}

// List returns summaries newest-updated-first with the total match count.
func (s *IncidentStore) List(ctx context.Context, status *string, openOnly bool, q string, limit, offset int) ([]incidents.Summary, int, error) {
	// statusCond mirrors the pgx store's two branch shapes ($1 referenced in
	// both — there kept for the extended protocol, here for clarity).
	statusCond := "?1 IS NULL OR status = ?1"
	if openOnly {
		statusCond = "?1 IS NULL AND status <> 'closed'"
	}
	// ILIKE -> LIKE: SQLite LIKE is case-insensitive for ASCII by default.
	search := "(?2 = '' OR title LIKE '%'||?2||'%' OR ref LIKE '%'||?2||'%')"

	base := fmt.Sprintf(` FROM incidents i LEFT JOIN users u ON u.id = i.assignee_id
		WHERE (%s) AND %s`, statusCond, search)

	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.ref, i.title, i.severity, i.priority, i.status,
			COALESCE(u.name, 'unassigned'), i.created_at, i.updated_at,
			(SELECT count(*) FROM incident_alerts ia WHERE ia.incident_id = i.id),
			(SELECT count(*) FROM incident_tasks t WHERE t.incident_id = i.id AND NOT t.done)`+
		base+` ORDER BY i.updated_at DESC LIMIT ?3 OFFSET ?4`,
		status, q, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []incidents.Summary
	for rows.Next() {
		sum, err := scanSummary(rows.Scan)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *sum)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// count(*) OVER() -> separate COUNT query.
	total := 0
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+base, status, q).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// nextIncidentRef increments the counter and renders INC-YYYY-NNNN
// (replaces the Postgres sequence + to_char/lpad expression).
func (s *IncidentStore) nextIncidentRef(ctx context.Context, tx *sql.Tx) (string, error) {
	var n int
	if err := tx.QueryRowContext(ctx,
		`UPDATE counters SET value = value + 1 WHERE key = 'incident_ref_seq' RETURNING value`).Scan(&n); err != nil {
		return "", fmt.Errorf("sqlite/incidents: ref counter: %w", err)
	}
	ref := "INC-" + strconv.Itoa(time.Now().UTC().Year()) + "-" + pad4(n)
	return ref, nil
}

func pad4(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}

// Create inserts the incident (ref generated here), links and escalates the
// alerts and writes the timeline entries atomically.
func (s *IncidentStore) Create(ctx context.Context, in incidents.CreateInput, createdText, linkedText string) (uuid.UUID, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	id, ref := uuidNewString(), ""
	ref, err = s.nextIncidentRef(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	now := nowTS()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incidents (id, ref, title, severity, priority, assignee_id, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, ref, in.Title, in.Severity, in.Priority, in.AssigneeID, in.CreatedBy, now, now); err != nil {
		return uuid.Nil, err
	}

	idParsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := addTimelineTx(ctx, tx, idParsed, "auto", in.CreatedBy, createdText); err != nil {
		return uuid.Nil, err
	}

	for _, alertID := range in.AlertIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, id, alertID.String()); err != nil {
			return uuid.Nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE alerts SET status = CASE WHEN status IN ('new','assigned') THEN 'escalated' ELSE status END,
				updated_at = ?
			WHERE id = ?`, now, alertID.String()); err != nil {
			return uuid.Nil, err
		}
	}
	if len(in.AlertIDs) > 0 {
		if err := addTimelineTx(ctx, tx, idParsed, "auto", in.CreatedBy, linkedText); err != nil {
			return uuid.Nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// GetSummary returns one incident summary; incidents.ErrNotFound when missing.
func (s *IncidentStore) GetSummary(ctx context.Context, id uuid.UUID) (*incidents.Summary, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.ref, i.title, i.severity, i.priority, i.status,
			COALESCE(u.name, 'unassigned'), i.created_at, i.updated_at,
			(SELECT count(*) FROM incident_alerts ia WHERE ia.incident_id = i.id),
			(SELECT count(*) FROM incident_tasks t WHERE t.incident_id = i.id AND NOT t.done)
		FROM incidents i LEFT JOIN users u ON u.id = i.assignee_id
		WHERE i.id = ?`, id.String())
	sum, err := scanSummary(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, incidents.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return sum, nil
}

// GetDetail returns the summary plus alert ids, notes, tasks, evidence and
// timeline.
func (s *IncidentStore) GetDetail(ctx context.Context, id uuid.UUID) (*incidents.Detail, error) {
	sum, err := s.GetSummary(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &incidents.Detail{Summary: *sum, Notes: []incidents.Note{}, Tasks: []incidents.Task{}, Evidence: []incidents.Evidence{}, Timeline: []incidents.TimelineEntry{}, AlertIDs: []string{}}

	alertIDs, err := s.LinkedAlertIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	d.AlertIDs = append(d.AlertIDs, alertIDs...)

	nrows, err := s.db.QueryContext(ctx, `
		SELECT n.id, u.name, n.author_id, n.body, n.created_at
		FROM incident_notes n JOIN users u ON u.id = n.author_id
		WHERE n.incident_id = ? ORDER BY n.created_at DESC`, id.String())
	if err != nil {
		return nil, err
	}
	defer nrows.Close()
	for nrows.Next() {
		var n incidents.Note
		var createdAt string
		if err := nrows.Scan(&n.ID, &n.Author, &n.AuthorID, &n.Body, &createdAt); err != nil {
			return nil, err
		}
		if n.CreatedAt, err = parseTS(createdAt); err != nil {
			return nil, err
		}
		d.Notes = append(d.Notes, n)
	}
	if err := nrows.Err(); err != nil {
		return nil, err
	}

	trows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.title, COALESCE(u.name, 'unassigned'), t.assignee_id, t.due_at, t.done, t.created_at
		FROM incident_tasks t LEFT JOIN users u ON u.id = t.assignee_id
		WHERE t.incident_id = ? ORDER BY t.created_at`, id.String())
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var t incidents.Task
		var due, createdAt sql.NullString
		var assigneeID sql.NullString
		var done int
		if err := trows.Scan(&t.ID, &t.Title, &t.Assignee, &assigneeID, &due, &done, &createdAt); err != nil {
			return nil, err
		}
		t.Done = done == 1
		if assigneeID.Valid && assigneeID.String != "" {
			t.AssigneeID = &assigneeID.String
		}
		if t.Due, err = parseNullTS(due); err != nil {
			return nil, err
		}
		if t.CreatedAt, err = parseTS(createdAt.String); err != nil {
			return nil, err
		}
		d.Tasks = append(d.Tasks, t)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}

	erows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.name, e.kind, e.size_bytes, COALESCE(e.content,''), COALESCE(u.name,'system'), e.created_at
		FROM evidence e LEFT JOIN users u ON u.id = e.uploaded_by
		WHERE e.incident_id = ? ORDER BY e.created_at DESC`, id.String())
	if err != nil {
		return nil, err
	}
	defer erows.Close()
	for erows.Next() {
		var ev incidents.Evidence
		var size int64
		var createdAt string
		if err := erows.Scan(&ev.ID, &ev.Name, &ev.Kind, &size, &ev.Content, &ev.UploadedBy, &createdAt); err != nil {
			return nil, err
		}
		ev.Size = incidents.HumanSize(size)
		if ev.CreatedAt, err = parseTS(createdAt); err != nil {
			return nil, err
		}
		d.Evidence = append(d.Evidence, ev)
	}
	if err := erows.Err(); err != nil {
		return nil, err
	}

	tlrows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.ts, t.kind, COALESCE(u.name, 'system'), t.text
		FROM incident_timeline t LEFT JOIN users u ON u.id = t.actor_id
		WHERE t.incident_id = ? ORDER BY t.ts ASC`, id.String())
	if err != nil {
		return nil, err
	}
	defer tlrows.Close()
	for tlrows.Next() {
		var e incidents.TimelineEntry
		var ts string
		if err := tlrows.Scan(&e.ID, &ts, &e.Kind, &e.Actor, &e.Text); err != nil {
			return nil, err
		}
		if e.TS, err = parseTS(ts); err != nil {
			return nil, err
		}
		d.Timeline = append(d.Timeline, e)
	}
	return d, tlrows.Err()
}

// Update applies the non-nil fields of in inside one transaction.
func (s *IncidentStore) Update(ctx context.Context, id uuid.UUID, in incidents.UpdateInput, actorID *uuid.UUID, closedText, statusText string, assigneeText func(assignee string) string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := nowTS()

	if in.Status != nil && *in.Status == "closed" {
		tag, err := tx.ExecContext(ctx, `
			UPDATE incidents SET status = 'closed', closed_at = ?, updated_at = ?
			WHERE id = ? AND status <> 'closed'`, now, now, id.String())
		if err != nil {
			return err
		}
		if n, _ := tag.RowsAffected(); n > 0 {
			if err := addTimelineTx(ctx, tx, id, "status", actorID, closedText); err != nil {
				return err
			}
		}
	} else if in.Status != nil {
		tag, err := tx.ExecContext(ctx, `
			UPDATE incidents SET status = ?, updated_at = ? WHERE id = ?`, *in.Status, now, id.String())
		if err != nil {
			return err
		}
		if n, _ := tag.RowsAffected(); n > 0 {
			if err := addTimelineTx(ctx, tx, id, "status", actorID, statusText); err != nil {
				return err
			}
		}
	}
	if in.AssigneeID != nil {
		var name string
		err := tx.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, in.AssigneeID.String()).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return incidents.ErrAssigneeNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE incidents SET assignee_id = ?, updated_at = ? WHERE id = ?`, in.AssigneeID.String(), now, id.String()); err != nil {
			return err
		}
		if err := addTimelineTx(ctx, tx, id, "auto", actorID, assigneeText(name)); err != nil {
			return err
		}
	}
	if in.Title != nil {
		if _, err := tx.ExecContext(ctx, `
			UPDATE incidents SET title = ?, updated_at = ? WHERE id = ?`, *in.Title, now, id.String()); err != nil {
			return err
		}
	}
	if in.Severity != nil {
		if _, err := tx.ExecContext(ctx, `
			UPDATE incidents SET severity = ?, updated_at = ? WHERE id = ?`, *in.Severity, now, id.String()); err != nil {
			return err
		}
	}
	if in.Priority != nil {
		if _, err := tx.ExecContext(ctx, `
			UPDATE incidents SET priority = ?, updated_at = ? WHERE id = ?`, *in.Priority, now, id.String()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AddNote inserts a note, writes the timeline entry and touches the incident.
func (s *IncidentStore) AddNote(ctx context.Context, incidentID uuid.UUID, authorID uuid.UUID, body, timelineText string) (string, time.Time, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback() }()

	noteID, createdAt := uuidNewString(), nowTS()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incident_notes (id, incident_id, author_id, body, created_at)
		VALUES (?, ?, ?, ?, ?)`, noteID, incidentID.String(), authorID.String(), body, createdAt); err != nil {
		return "", time.Time{}, err
	}
	if err := addTimelineTx(ctx, tx, incidentID, "note", &authorID, timelineText); err != nil {
		return "", time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String()); err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, err
	}
	t, err := parseTS(createdAt)
	if err != nil {
		return "", time.Time{}, err
	}
	return noteID, t, nil
}

// AddTask inserts a task, resolves the assignee name and writes the timeline.
func (s *IncidentStore) AddTask(ctx context.Context, incidentID uuid.UUID, title string, assigneeID *uuid.UUID, due *time.Time, actorID *uuid.UUID, timelineText func(assigneeName string) string) (string, time.Time, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, "", err
	}
	defer func() { _ = tx.Rollback() }()

	taskID, createdAt := uuidNewString(), nowTS()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incident_tasks (id, incident_id, title, assignee_id, due_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, taskID, incidentID.String(), title, assigneeID, nullTS(due), createdAt); err != nil {
		return "", time.Time{}, "", err
	}
	assigneeName := "unassigned"
	if assigneeID != nil {
		err := tx.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, assigneeID.String()).Scan(&assigneeName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", time.Time{}, "", err
		}
	}
	if err := addTimelineTx(ctx, tx, incidentID, "task", actorID, timelineText(assigneeName)); err != nil {
		return "", time.Time{}, "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String()); err != nil {
		return "", time.Time{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, "", err
	}
	t, err := parseTS(createdAt)
	if err != nil {
		return "", time.Time{}, "", err
	}
	return taskID, t, assigneeName, nil
}

// SetTaskDone flips a task's done flag; incidents.ErrNotFound when missing.
func (s *IncidentStore) SetTaskDone(ctx context.Context, incidentID, taskID uuid.UUID, done bool) error {
	tag, err := s.db.ExecContext(ctx, `
		UPDATE incident_tasks SET done = ?, done_at = CASE WHEN ? THEN ? ELSE NULL END
		WHERE id = ? AND incident_id = ?`, boolInt(done), boolInt(done), nowTS(), taskID.String(), incidentID.String())
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return incidents.ErrNotFound
	}
	return nil
}

// AddEvidence inserts an evidence row and writes the timeline entry.
func (s *IncidentStore) AddEvidence(ctx context.Context, incidentID uuid.UUID, name, kind, content string, uploadedBy *uuid.UUID, timelineText string) (string, time.Time, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback() }()

	evID, createdAt := uuidNewString(), nowTS()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO evidence (id, incident_id, name, kind, size_bytes, content, uploaded_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		evID, incidentID.String(), name, kind, len(content), content, uploadedBy, createdAt); err != nil {
		return "", time.Time{}, err
	}
	if err := addTimelineTx(ctx, tx, incidentID, "evidence", uploadedBy, timelineText); err != nil {
		return "", time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String()); err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, err
	}
	t, err := parseTS(createdAt)
	if err != nil {
		return "", time.Time{}, err
	}
	return evID, t, nil
}

// LinkAlert links an alert (idempotent) and escalates it.
func (s *IncidentStore) LinkAlert(ctx context.Context, incidentID, alertID uuid.UUID, actorID *uuid.UUID, timelineText string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	tag, err := tx.ExecContext(ctx, `
		INSERT INTO incident_alerts (incident_id, alert_id) VALUES (?, ?)
		ON CONFLICT DO NOTHING`, incidentID.String(), alertID.String())
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return nil // already linked — idempotent
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE alerts SET status = CASE WHEN status IN ('new','assigned') THEN 'escalated' ELSE status END,
			updated_at = ?
		WHERE id = ?`, nowTS(), alertID.String()); err != nil {
		return err
	}
	if err := addTimelineTx(ctx, tx, incidentID, "auto", actorID, timelineText); err != nil {
		return nil // preserved verbatim from the pgx store
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// LinkedAlertIDs returns the alert IDs attached to a case.
func (s *IncidentStore) LinkedAlertIDs(ctx context.Context, id uuid.UUID) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id FROM incident_alerts ia JOIN alerts a ON a.id = ia.alert_id
		WHERE ia.incident_id = ? ORDER BY ia.linked_at`, id.String())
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

// AddTimeline appends a timeline entry and touches the incident.
func (s *IncidentStore) AddTimeline(ctx context.Context, incidentID uuid.UUID, kind string, actorID *uuid.UUID, text string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := addTimelineTx(ctx, tx, incidentID, kind, actorID, text); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// FirstAdminID returns the first active admin.
func (s *IncidentStore) FirstAdminID(ctx context.Context) (uuid.UUID, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.name = 'admin' AND u.active LIMIT 1`).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

// addTimelineTx inserts one timeline entry inside an open transaction.
func addTimelineTx(ctx context.Context, tx *sql.Tx, incidentID uuid.UUID, kind string, actorID *uuid.UUID, text string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO incident_timeline (id, incident_id, kind, actor_id, text, ts)
		VALUES (?, ?, ?, ?, ?, ?)`, uuidNew(), incidentID.String(), kind, actorID, text, nowTS())
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
