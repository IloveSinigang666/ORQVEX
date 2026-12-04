package api

import (
	"net/http"
	"time"

	"github.com/google/uuid"
)

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "pending"
	}
	var stateParam *string
	if state != "all" {
		stateParam = &state
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT a.id, a.action, a.detail, a.severity, a.playbook_name, a.execution_id,
			a.alert_ref, a.state, a.requested_at, a.expires_at,
			COALESCE(a.decided_by_name, ''), a.decided_at, COALESCE(a.comment, '')
		FROM approval_requests a
		WHERE ($1::text IS NULL OR a.state = $1)
		ORDER BY a.requested_at DESC LIMIT 100`, stateParam)
	if err != nil {
		s.log.Error("list approvals", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()

	type approvalRow struct {
		ID           string     `json:"id"`
		Action       string     `json:"action"`
		Detail       string     `json:"detail"`
		Severity     string     `json:"severity"`
		Playbook     string     `json:"playbookName"`
		ExecutionID  string     `json:"executionId"`
		AlertRef     *string    `json:"alertRef"`
		State        string     `json:"state"`
		RequestedAt  time.Time  `json:"requestedAt"`
		ExpiresAt    time.Time  `json:"expiresAt"`
		DecidedBy    string     `json:"decidedBy"`
		DecidedAt    *time.Time `json:"decidedAt"`
		Comment      string     `json:"comment"`
	}
	items := []approvalRow{}
	for rows.Next() {
		var a approvalRow
		if err := rows.Scan(&a.ID, &a.Action, &a.Detail, &a.Severity, &a.Playbook, &a.ExecutionID,
			&a.AlertRef, &a.State, &a.RequestedAt, &a.ExpiresAt, &a.DecidedBy, &a.DecidedAt, &a.Comment); err == nil {
			items = append(items, a)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDecideApproval(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid approval id")
		return
	}
	var body struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if !decodeBody(w, r, &body, 16<<10) {
		return
	}
	switch body.Decision {
	case "approved", "rejected":
	default:
		errorJSON(w, http.StatusBadRequest, "decision must be approved or rejected")
		return
	}
	if body.Decision == "rejected" && body.Comment == "" {
		errorJSON(w, http.StatusBadRequest, "a comment is required when rejecting")
		return
	}

	claims, _ := authFromContext(r)
	deciderID := actorUUID(claims)
	if err := s.engine.DecideApproval(r.Context(), id, body.Decision, body.Comment, claims.Name, deciderID); err != nil {
		if len(err.Error()) > 9 && err.Error()[:9] == "approval " {
			errorJSON(w, http.StatusConflict, err.Error())
			return
		}
		s.log.Error("decide approval", "err", err)
		errorJSON(w, http.StatusInternalServerError, "decision failed")
		return
	}
	_ = s.audit.Insert(r.Context(), deciderID, claims.Name,
		map[bool]string{true: "approval.grant", false: "approval.reject"}[body.Decision == "approved"],
		id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"decision": body.Decision})
}
