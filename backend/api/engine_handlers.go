package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"soar/backend/engine"
	"soar/backend/playbooks"
)

// ---- playbooks ----

// handleListNodeTypes exposes the server's node registry so the builder
// palette can never drift from what the engine can actually execute.
func (s *Server) handleListNodeTypes(w http.ResponseWriter, r *http.Request) {
	defs := s.registry.All()
	sort.Slice(defs, func(i, j int) bool {
		if defs[i].Category != defs[j].Category {
			return defs[i].Category < defs[j].Category
		}
		return defs[i].Type < defs[j].Type
	})
	items := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		fields := make([]map[string]any, 0, len(d.Fields))
		for _, f := range d.Fields {
			fields = append(fields, map[string]any{
				"key": f.Key, "label": f.Label, "type": f.Type,
				"required": f.Required, "options": f.Options, "default": f.Default,
			})
		}
		items = append(items, map[string]any{
			"type": d.Type, "label": d.Label, "category": d.Category,
			"desc": d.Desc, "inputs": d.Inputs, "outputs": d.Outputs, "fields": fields,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleValidateGraph compiles without persisting - the builder's Validate
// button and the authoritative pre-save check.
func (s *Server) handleValidateGraph(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Graph engine.GraphInput `json:"graph"`
	}
	if !decodeBody(w, r, &body, 512<<10) {
		return
	}
	type issue struct {
		NodeKey string `json:"nodeKey,omitempty"`
		Level   string `json:"level"`
		Msg     string `json:"msg"`
	}
	if _, err := engine.ValidateAndCompile(s.registry, body.Graph); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"valid": false,
			"issues": []issue{{Level: "error", Msg: err.Error()}},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "issues": []issue{}})
}

func (s *Server) handleListPlaybooks(w http.ResponseWriter, r *http.Request) {
	items, err := s.playbooks.List(r.Context())
	if err != nil {
		s.log.Error("list playbooks", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleGetPlaybook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid playbook id")
		return
	}
	sum, err := s.playbooks.Get(r.Context(), id)
	if errors.Is(err, playbooks.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "playbook not found")
		return
	}
	if err != nil {
		s.log.Error("get playbook", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	graph, version, err := s.playbooks.GetGraph(r.Context(), id)
	if err != nil {
		s.log.Error("get playbook graph", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"playbook": sum, "version": version, "graph": graph,
	})
}

func (s *Server) handleCreatePlaybook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string              `json:"name"`
		Description string              `json:"description"`
		Category    string              `json:"category"`
		Graph       engine.GraphInput   `json:"graph"`
	}
	if !decodeBody(w, r, &body, 512<<10) {
		return
	}
	if body.Name == "" {
		errorJSON(w, http.StatusBadRequest, "name is required")
		return
	}
	if body.Category == "" {
		body.Category = "general"
	}
	actorID, _ := actorClaims(r)
	sum, err := s.playbooks.Create(r.Context(), body.Name, body.Description, body.Category, body.Graph, actorID)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName(r), "playbook.create", sum.Name, clientIP(r))
	writeJSON(w, http.StatusCreated, sum)
}

func (s *Server) handleAddPlaybookVersion(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid playbook id")
		return
	}
	var body struct {
		Graph engine.GraphInput `json:"graph"`
	}
	if !decodeBody(w, r, &body, 512<<10) {
		return
	}
	actorID, _ := actorClaims(r)
	version, err := s.playbooks.AddVersion(r.Context(), id, body.Graph, actorID)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName(r), "playbook.version.publish", id.String()+" v"+strconv.Itoa(version), clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]any{"version": version})
}

func (s *Server) handleUpdatePlaybook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid playbook id")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	if body.Enabled == nil {
		errorJSON(w, http.StatusBadRequest, "enabled is required")
		return
	}
	if err := s.playbooks.SetEnabled(r.Context(), id, *body.Enabled); err != nil {
		if errors.Is(err, playbooks.ErrNotFound) {
			errorJSON(w, http.StatusNotFound, "playbook not found")
			return
		}
		s.log.Error("update playbook", "err", err)
		errorJSON(w, http.StatusInternalServerError, "update failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name,
		"playbook.toggle", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": *body.Enabled})
}

func (s *Server) handleRunPlaybook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid playbook id")
		return
	}
	var body struct {
		AlertID string `json:"alertId"`
	}
	_ = decodeOptionalBody(r, &body)

	var alertID *uuid.UUID
	triggerRef := ""
	if body.AlertID != "" {
		parsed, err := uuid.Parse(body.AlertID)
		if err != nil {
			errorJSON(w, http.StatusBadRequest, "invalid alertId")
			return
		}
		alertID = &parsed
		triggerRef = parsed.String()
	}

	versionID, err := s.playbooks.LatestVersion(r.Context(), id)
	if errors.Is(err, playbooks.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "playbook has no versions")
		return
	}
	if err != nil {
		s.log.Error("run playbook", "err", err)
		errorJSON(w, http.StatusInternalServerError, "run failed")
		return
	}

	actorID, actorName := actorClaims(r)
	execID, err := s.engine.CreateExecution(r.Context(), id, versionID, "manual", triggerRef, alertID, map[string]any{})
	if err != nil {
		s.log.Error("create execution", "err", err)
		errorJSON(w, http.StatusInternalServerError, "run failed")
		return
	}
	if err := s.worker.Enqueue(r.Context(), execID); err != nil {
		s.log.Error("enqueue execution", "err", err)
		errorJSON(w, http.StatusInternalServerError, "enqueue failed")
		return
	}
	_ = s.audit.Insert(r.Context(), actorID, actorName, "execution.start",
		execID.String()+" ("+id.String()+")", clientIP(r))
	writeJSON(w, http.StatusAccepted, map[string]any{"executionId": execID.String()})
}

// decodeOptionalBody tolerates an empty body.
func decodeOptionalBody(r *http.Request, dst any) bool {
	if r.ContentLength == 0 {
		return true
	}
	dec := jsonNewDecoder(r.Body)
	return dec.Decode(dst) == nil || true
}

// ---- executions ----

func (s *Server) handleListExecutions(w http.ResponseWriter, r *http.Request) {
	qp := r.URL.Query()
	limit := atoiDefault(qp.Get("limit"), 50)
	offset := atoiDefault(qp.Get("offset"), 0)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	status := qp.Get("status")
	playbook := qp.Get("playbookId")

	rows, total, err := s.q.ListExecutions(r.Context(), status, uuidOrNull(playbook), limit, offset)
	if err != nil {
		s.log.Error("list executions", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}

	type execRow struct {
		ID          string     `json:"id"`
		PlaybookID  string     `json:"playbookId"`
		Playbook    string     `json:"playbookName"`
		Version     int        `json:"version"`
		Trigger     string     `json:"trigger"`
		TriggerRef  *string    `json:"triggerRef"`
		Status      string     `json:"status"`
		StartedAt   *time.Time `json:"startedAt"`
		EndedAt     *time.Time `json:"endedAt"`
		DurationMs  *int       `json:"durationMs"`
		Error       *string    `json:"error"`
		NodesTotal  int        `json:"nodesTotal"`
		NodesOK     int        `json:"nodesSucceeded"`
		NodesFailed int        `json:"nodesFailed"`
	}
	items := []execRow{}
	for _, e := range rows {
		items = append(items, execRow{
			ID: e.ID, PlaybookID: e.PlaybookID, Playbook: e.Playbook, Version: e.Version,
			Trigger: e.Trigger, TriggerRef: e.TriggerRef, Status: e.Status,
			StartedAt: e.StartedAt, EndedAt: e.EndedAt, DurationMs: e.DurationMs, Error: e.Error,
			NodesTotal: e.NodesTotal, NodesOK: e.NodesOK, NodesFailed: e.NodesFailed,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleGetExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid execution id")
		return
	}
	detail, err := s.q.GetExecution(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "execution not found")
		return
	}
	if err != nil {
		s.log.Error("get execution", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}

	type nodeRow struct {
		ID         string          `json:"id"`
		NodeKey    string          `json:"nodeKey"`
		NodeType   string          `json:"nodeType"`
		Label      string          `json:"label"`
		Attempt    int             `json:"attempt"`
		Status     string          `json:"status"`
		Input      json.RawMessage `json:"input"`
		Output     json.RawMessage `json:"output"`
		Error      *string         `json:"error"`
		StartedAt  *time.Time      `json:"startedAt"`
		EndedAt    *time.Time      `json:"endedAt"`
		DurationMs *int            `json:"durationMs"`
		Logs       json.RawMessage `json:"logs"`
	}
	nrows, err := s.q.ListExecutionNodes(r.Context(), id)
	if err != nil {
		s.log.Error("node executions query", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	nodesOut := []nodeRow{}
	for _, n := range nrows {
		nodesOut = append(nodesOut, nodeRow{
			ID: n.ID, NodeKey: n.NodeKey, NodeType: n.NodeType, Label: n.Label, Attempt: n.Attempt,
			Status: n.Status, Input: n.Input, Output: n.Output, Error: n.Error,
			StartedAt: n.StartedAt, EndedAt: n.EndedAt, DurationMs: n.DurationMs, Logs: n.Logs,
		})
	}
	var alertRef *string
	if detail.AlertID != nil {
		s := detail.AlertID.String()
		alertRef = &s
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": detail.ID.String(), "playbookId": detail.PlaybookID.String(), "playbookName": detail.Playbook,
		"version": detail.Version, "trigger": detail.Trigger, "triggerRef": detail.TriggerRef, "status": detail.Status,
		"startedAt": detail.StartedAt, "endedAt": detail.EndedAt, "durationMs": detail.DurationMs, "error": detail.Error,
		"alertId": alertRef, "nodeRuns": nodesOut,
	})
}

func (s *Server) handleCancelExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid execution id")
		return
	}
	affected, err := s.q.CancelExecution(r.Context(), id)
	if err != nil {
		s.log.Error("cancel execution", "err", err)
		errorJSON(w, http.StatusInternalServerError, "cancel failed")
		return
	}
	if affected == 0 {
		// Mark terminal nodes cancelled too (worker checks DB between nodes).
		_ = s.q.CancelExecutionNodes(r.Context(), id)
		writeJSON(w, http.StatusOK, map[string]string{"status": "already-terminal"})
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "execution.cancel", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelling"})
}

func (s *Server) handleRetryExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid execution id")
		return
	}
	// Reset failed nodes to pending (attempt+1) and requeue.
	requeuedCount, err := s.q.RetryExecutionPrep(r.Context(), id)
	if err != nil {
		s.log.Error("retry prep", "err", err)
		errorJSON(w, http.StatusInternalServerError, "retry failed")
		return
	}
	requeued := requeuedCount > 0
	if err := s.q.RetryExecutionRequeue(r.Context(), id); err != nil {
		s.log.Error("retry requeue", "err", err)
		errorJSON(w, http.StatusInternalServerError, "retry failed")
		return
	}
	if err := s.worker.Enqueue(r.Context(), id); err != nil {
		s.log.Error("retry enqueue", "err", err)
		errorJSON(w, http.StatusInternalServerError, "enqueue failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "execution.retry", id.String(), clientIP(r))
	writeJSON(w, http.StatusAccepted, map[string]any{"requeued": true, "hadFailedNodes": requeued})
}

// ---- notifications ----

func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListNotifications(r.Context(), actorUUIDOrNil(r), actorRole(r))
	if err != nil {
		s.log.Error("list notifications", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	type ntf struct {
		ID        string    `json:"id"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		Kind      string    `json:"kind"`
		Read      bool      `json:"read"`
		CreatedAt time.Time `json:"ts"`
	}
	items := []ntf{}
	for _, n := range rows {
		items = append(items, ntf{
			ID: n.ID, Title: n.Title, Body: n.Body, Kind: n.Kind, Read: n.Read, CreatedAt: n.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---- scheduled jobs ----

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListJobs(r.Context())
	if err != nil {
		s.log.Error("list jobs", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	type jobRow struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		PlaybookID string     `json:"playbookId"`
		Playbook   string     `json:"playbookName"`
		Cron       string     `json:"cron"`
		Enabled    bool       `json:"enabled"`
		LastRun    *time.Time `json:"lastRun"`
		LastStatus *string    `json:"lastStatus"`
	}
	items := []jobRow{}
	for _, j := range rows {
		items = append(items, jobRow{
			ID: j.ID, Name: j.Name, PlaybookID: j.PlaybookID, Playbook: j.Playbook,
			Cron: j.Cron, Enabled: j.Enabled, LastRun: j.LastRun, LastStatus: j.LastStatus,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name       string `json:"name"`
		PlaybookID string `json:"playbookId"`
		Cron       string `json:"cron"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	playbookID, err := uuid.Parse(body.PlaybookID)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid playbookId")
		return
	}
	if body.Name == "" || body.Cron == "" {
		errorJSON(w, http.StatusBadRequest, "name and cron are required")
		return
	}
	// Validate cron syntax up front.
	parser := cronParser()
	if _, err := parser.Parse(body.Cron); err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid cron expression: "+err.Error())
		return
	}
	id, err := s.q.CreateJob(r.Context(), body.Name, playbookID, body.Cron)
	if err != nil {
		s.log.Error("create job", "err", err)
		errorJSON(w, http.StatusBadRequest, "create failed (duplicate name?)")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "job.create", body.Name, clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]string{"id": id.String()})
}

func (s *Server) handleUpdateJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid job id")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	if body.Enabled == nil {
		errorJSON(w, http.StatusBadRequest, "enabled is required")
		return
	}
	affected, err := s.q.SetJobEnabled(r.Context(), id, *body.Enabled)
	if err != nil || affected == 0 {
		errorJSON(w, http.StatusNotFound, "job not found")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "job.toggle", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": *body.Enabled})
}
