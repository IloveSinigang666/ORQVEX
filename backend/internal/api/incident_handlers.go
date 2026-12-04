package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"soar/backend/internal/alerts"
	"soar/backend/internal/auth"
	"soar/backend/internal/incidents"
)

func authFromContext(r *http.Request) (*auth.Claims, bool) {
	return auth.FromContext(r.Context())
}

// actorUUID parses the authenticated user's id for audit entries.
func actorUUID(claims *auth.Claims) *uuid.UUID {
	id, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func actorClaims(r *http.Request) (*uuid.UUID, string) {
	claims, _ := authFromContext(r)
	uid, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, claims.Name
	}
	return &uid, claims.Name
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	qp := r.URL.Query()
	var status *string
	openOnly := false
	if v := qp.Get("status"); v != "" && v != "all" {
		if v == "open" {
			openOnly = true
		} else {
			status = &v
		}
	} else if v == "open" {
		openOnly = true
	}
	items, total, err := s.incidents.List(r.Context(), status, openOnly, strings.TrimSpace(qp.Get("q")),
		atoiDefault(qp.Get("limit"), 50), atoiDefault(qp.Get("offset"), 0))
	if err != nil {
		s.log.Error("list incidents", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleCreateIncident(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title      string   `json:"title"`
		Severity   string   `json:"severity"`
		Priority   string   `json:"priority"`
		AssigneeID string   `json:"assigneeId"`
		AlertIDs   []string `json:"alertIds"`
	}
	if !decodeBody(w, r, &body, 64<<10) {
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		errorJSON(w, http.StatusBadRequest, "title is required")
		return
	}
	switch body.Severity {
	case "critical", "high", "medium", "low", "info":
	case "":
		body.Severity = "medium"
	default:
		errorJSON(w, http.StatusBadRequest, "invalid severity")
		return
	}
	switch body.Priority {
	case "P1", "P2", "P3", "P4", "":
	default:
		errorJSON(w, http.StatusBadRequest, "invalid priority")
		return
	}

	var assigneeID *uuid.UUID
	if body.AssigneeID != "" {
		parsed, err := uuid.Parse(body.AssigneeID)
		if err != nil {
			errorJSON(w, http.StatusBadRequest, "invalid assigneeId")
			return
		}
		assigneeID = &parsed
	}
	var alertIDs []uuid.UUID
	if len(body.AlertIDs) > 50 {
		errorJSON(w, http.StatusBadRequest, "too many alertIds (max 50)")
		return
	}
	for _, raw := range body.AlertIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			errorJSON(w, http.StatusBadRequest, "invalid alertId: "+raw)
			return
		}
		alertIDs = append(alertIDs, parsed)
	}

	// Derive severity from the first linked alert when not provided.
	if body.Severity == "medium" && len(alertIDs) > 0 {
		if dto, err := s.alerts.Get(r.Context(), alertIDs[0]); err == nil {
			body.Severity = dto.Severity
		}
	}

	actorID, actorName := actorClaims(r)
	sum, err := s.incidents.Create(r.Context(), incidents.CreateInput{
		Title: strings.TrimSpace(body.Title), Severity: body.Severity, Priority: body.Priority,
		AssigneeID: assigneeID, CreatedBy: actorID, CreatedByName: actorName, AlertIDs: alertIDs,
	})
	if err != nil {
		s.log.Error("create incident", "err", err)
		errorJSON(w, http.StatusInternalServerError, "create failed")
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, "incident.create", sum.Ref, clientIP(r))
	writeJSON(w, http.StatusCreated, sum)
}

func (s *Server) handleGetIncident(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	detail, err := s.incidents.GetDetail(r.Context(), id)
	if errors.Is(err, incidents.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "incident not found")
		return
	}
	if err != nil {
		s.log.Error("get incident", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}

	// Hydrate linked alerts for the UI.
	linked := []alerts.AlertDTO{}
	for _, rawID := range detail.AlertIDs {
		if aid, err := uuid.Parse(rawID); err == nil {
			if dto, err := s.alerts.Get(r.Context(), aid); err == nil {
				linked = append(linked, *dto)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": detail.ID, "ref": detail.Ref, "title": detail.Title,
		"severity": detail.Severity, "priority": detail.Priority, "status": detail.Status,
		"assignee": detail.Assignee, "createdAt": detail.CreatedAt, "updatedAt": detail.UpdatedAt,
		"alertCount": detail.AlertCount, "openTasks": detail.OpenTasks,
		"alertIds": detail.AlertIDs, "alerts": linked,
		"notes": detail.Notes, "tasks": detail.Tasks,
		"evidence": detail.Evidence, "timeline": detail.Timeline,
	})
}

func (s *Server) handleUpdateIncident(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	var body struct {
		Title      *string `json:"title"`
		Severity   *string `json:"severity"`
		Priority   *string `json:"priority"`
		Status     *string `json:"status"`
		AssigneeID *string `json:"assigneeId"`
	}
	if !decodeBody(w, r, &body, 16<<10) {
		return
	}
	if body.Severity != nil {
		switch *body.Severity {
		case "critical", "high", "medium", "low", "info":
		default:
			errorJSON(w, http.StatusBadRequest, "invalid severity")
			return
		}
	}
	if body.Status != nil {
		switch *body.Status {
		case "new", "triage", "investigating", "contained", "eradicated", "recovered", "closed":
		default:
			errorJSON(w, http.StatusBadRequest, "invalid status")
			return
		}
	}
	if body.Priority != nil {
		switch *body.Priority {
		case "P1", "P2", "P3", "P4":
		default:
			errorJSON(w, http.StatusBadRequest, "invalid priority")
			return
		}
	}

	in := incidents.UpdateInput{Title: body.Title, Severity: body.Severity, Priority: body.Priority, Status: body.Status}
	var assigneeID *uuid.UUID
	if body.AssigneeID != nil {
		if *body.AssigneeID == "" {
			in.AssigneeID = nil
		} else {
			parsed, err := uuid.Parse(*body.AssigneeID)
			if err != nil {
				errorJSON(w, http.StatusBadRequest, "invalid assigneeId")
				return
			}
			assigneeID = &parsed
			in.AssigneeID = assigneeID
		}
	}

	actorID, actorName := actorClaims(r)
	sum, err := s.incidents.Update(r.Context(), id, in, actorID, actorName)
	if err != nil {
		if errors.Is(err, incidents.ErrNotFound) || strings.Contains(err.Error(), "assignee not found") {
			errorJSON(w, http.StatusNotFound, err.Error())
			return
		}
		s.log.Error("update incident", "err", err)
		errorJSON(w, http.StatusInternalServerError, "update failed")
		return
	}
	verb := "incident.update"
	if body.Status != nil {
		verb = "incident.status"
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, verb, sum.Ref+" → "+sum.Status, clientIP(r))
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleAddNote(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if !decodeBody(w, r, &body, 64<<10) {
		return
	}
	if strings.TrimSpace(body.Body) == "" {
		errorJSON(w, http.StatusBadRequest, "body is required")
		return
	}
	actorID, actorName := actorClaims(r)
	note, err := s.incidents.AddNote(r.Context(), id, *actorID, actorName, strings.TrimSpace(body.Body))
	if err != nil {
		s.log.Error("add note", "err", err)
		errorJSON(w, http.StatusInternalServerError, "add note failed")
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, "incident.note", id.String(), clientIP(r))
	writeJSON(w, http.StatusCreated, note)
}

func (s *Server) handleAddTask(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	var body struct {
		Title      string `json:"title"`
		AssigneeID string `json:"assigneeId"`
		DueHours   *int   `json:"dueHours"`
	}
	if !decodeBody(w, r, &body, 16<<10) {
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		errorJSON(w, http.StatusBadRequest, "title is required")
		return
	}
	var assigneeID *uuid.UUID
	if body.AssigneeID != "" {
		parsed, err := uuid.Parse(body.AssigneeID)
		if err != nil {
			errorJSON(w, http.StatusBadRequest, "invalid assigneeId")
			return
		}
		assigneeID = &parsed
	}
	var due *time.Time
	if body.DueHours != nil && *body.DueHours > 0 {
		t := time.Now().Add(time.Duration(*body.DueHours) * time.Hour)
		due = &t
	}
	actorID, actorName := actorClaims(r)
	task, err := s.incidents.AddTask(r.Context(), id, strings.TrimSpace(body.Title), assigneeID, due, actorID, actorName)
	if err != nil {
		s.log.Error("add task", "err", err)
		errorJSON(w, http.StatusInternalServerError, "add task failed")
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, "incident.task", id.String(), clientIP(r))
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	incidentID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	taskID, err := uuid.Parse(r.PathValue("taskID"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var body struct {
		Done *bool `json:"done"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	if body.Done == nil {
		errorJSON(w, http.StatusBadRequest, "done is required")
		return
	}
	actorID, actorName := actorClaims(r)
	if err := s.incidents.SetTaskDone(r.Context(), incidentID, taskID, *body.Done, actorID, actorName); err != nil {
		if errors.Is(err, incidents.ErrNotFound) {
			errorJSON(w, http.StatusNotFound, "task not found")
			return
		}
		s.log.Error("update task", "err", err)
		errorJSON(w, http.StatusInternalServerError, "update failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"done": *body.Done})
}

func (s *Server) handleAddEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	var body struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Content string `json:"content"`
	}
	if !decodeBody(w, r, &body, 2<<20) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		errorJSON(w, http.StatusBadRequest, "name is required")
		return
	}
	switch body.Kind {
	case "raw", "file", "log_excerpt", "screenshot":
	case "":
		body.Kind = "file"
	default:
		errorJSON(w, http.StatusBadRequest, "invalid kind")
		return
	}
	actorID, actorName := actorClaims(r)
	ev, err := s.incidents.AddEvidence(r.Context(), id, strings.TrimSpace(body.Name), body.Kind, body.Content, actorID, actorName)
	if err != nil {
		s.log.Error("add evidence", "err", err)
		errorJSON(w, http.StatusInternalServerError, "add evidence failed")
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, "incident.evidence", id.String()+": "+ev.Name, clientIP(r))
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) handleLinkAlert(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	var body struct {
		AlertID string `json:"alertId"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	alertID, err := uuid.Parse(body.AlertID)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid alertId")
		return
	}
	// Verify the alert exists.
	if _, err := s.alerts.Get(r.Context(), alertID); err != nil {
		if errors.Is(err, alerts.ErrNotFound) {
			errorJSON(w, http.StatusNotFound, "alert not found")
			return
		}
		s.log.Error("link alert lookup", "err", err)
		errorJSON(w, http.StatusInternalServerError, "link failed")
		return
	}
	actorID, _ := actorClaims(r)
	if err := s.incidents.LinkAlert(r.Context(), id, alertID, actorID); err != nil {
		s.log.Error("link alert", "err", err)
		errorJSON(w, http.StatusInternalServerError, "link failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorID, claims.Name, "incident.link_alert", alertID.String()+" → "+id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"linked": alertID.String()})
}

func (s *Server) handleIncidentReport(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid incident id")
		return
	}
	d, err := s.incidents.GetDetail(r.Context(), id)
	if errors.Is(err, incidents.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "incident not found")
		return
	}
	if err != nil {
		s.log.Error("incident report", "err", err)
		errorJSON(w, http.StatusInternalServerError, "report failed")
		return
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Incident Report — %s\n\n", d.Ref)
	fmt.Fprintf(&b, "- **Title:** %s\n", d.Title)
	fmt.Fprintf(&b, "- **Severity / priority:** %s / %s\n", d.Severity, d.Priority)
	fmt.Fprintf(&b, "- **Status:** %s\n", d.Status)
	fmt.Fprintf(&b, "- **Assignee:** %s\n", d.Assignee)
	fmt.Fprintf(&b, "- **Created:** %s\n", d.CreatedAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- **Linked alerts:** %d\n\n", len(d.AlertIDs))
	b.WriteString("## Timeline\n")
	for _, t := range d.Timeline {
		fmt.Fprintf(&b, "- `%s` **%s** — %s\n", t.TS.UTC().Format(time.RFC3339), t.Actor, t.Text)
	}
	b.WriteString("\n## Tasks\n")
	for _, t := range d.Tasks {
		mark := " "
		if t.Done {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s — %s\n", mark, t.Title, t.Assignee)
	}
	b.WriteString("\n## Notes\n")
	for _, n := range d.Notes {
		fmt.Fprintf(&b, "- `%s` **%s**: %s\n", n.CreatedAt.UTC().Format(time.RFC3339), n.Author, n.Body)
	}
	b.WriteString("\n_Every change above is preserved in the hash-chained audit log._\n")

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s-report.md", d.Ref))
	_, _ = w.Write([]byte(b.String()))
}
