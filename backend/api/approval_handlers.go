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
	rows, err := s.q.ListApprovals(r.Context(), stateParam)
	if err != nil {
		s.log.Error("list approvals", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}

	type approvalRow struct {
		ID          string     `json:"id"`
		Action      string     `json:"action"`
		Detail      string     `json:"detail"`
		Severity    string     `json:"severity"`
		Playbook    string     `json:"playbookName"`
		ExecutionID string     `json:"executionId"`
		AlertRef    *string    `json:"alertRef"`
		State       string     `json:"state"`
		RequestedAt time.Time  `json:"requestedAt"`
		ExpiresAt   time.Time  `json:"expiresAt"`
		DecidedBy   string     `json:"decidedBy"`
		DecidedAt   *time.Time `json:"decidedAt"`
		Comment     string     `json:"comment"`
	}
	items := []approvalRow{}
	for _, a := range rows {
		items = append(items, approvalRow{
			ID: a.ID, Action: a.Action, Detail: a.Detail, Severity: a.Severity,
			Playbook: a.Playbook, ExecutionID: a.ExecutionID, AlertRef: a.AlertRef,
			State: a.State, RequestedAt: a.RequestedAt, ExpiresAt: a.ExpiresAt,
			DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt, Comment: a.Comment,
		})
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
