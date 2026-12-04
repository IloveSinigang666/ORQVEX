package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"soar/backend/internal/engine"
	"soar/backend/internal/playbooks"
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

// handleValidateGraph compiles without persisting — the builder's Validate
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

	rows, err := s.pool.Query(r.Context(), `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id) AS nodes_total,
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status = 'succeeded'),
			(SELECT count(*) FROM node_executions ne WHERE ne.execution_id = e.id AND ne.status IN ('failed','timed_out')),
			count(*) OVER()
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id
		WHERE ($1 = '' OR e.status = $1)
		  AND ($2::uuid IS NULL OR e.playbook_id = $2)
		ORDER BY e.created_at DESC
		LIMIT $3 OFFSET $4`,
		status, uuidOrNull(playbook), limit, offset)
	if err != nil {
		s.log.Error("list executions", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()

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
		Total       int        `json:"-"`
	}
	items := []execRow{}
	total := 0
	for rows.Next() {
		var e execRow
		var versionID string // selected but not surfaced
		if err := rows.Scan(&e.ID, &e.PlaybookID, &e.Playbook, &versionID, &e.Version, &e.Trigger, &e.TriggerRef,
			&e.Status, &e.StartedAt, &e.EndedAt, &e.DurationMs, &e.Error,
			&e.NodesTotal, &e.NodesOK, &e.NodesFailed, &e.Total); err != nil {
			s.log.Error("scan execution", "err", err)
			continue
		}
		total = e.Total
		items = append(items, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleGetExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid execution id")
		return
	}
	var (
		execID, playbookID, versionID uuid.UUID
		playbook                      string
		version                       int
		trigger                       string
		triggerRef                    *string
		status                        string
		startedAt, endedAt            *time.Time
		durationMs                    *int
		execError                     *string
		alertID                       *uuid.UUID
	)
	err = s.pool.QueryRow(r.Context(), `
		SELECT e.id, e.playbook_id, p.name, e.version_id, pv.version, e.trigger, e.trigger_ref,
			e.status, e.started_at, e.ended_at, e.duration_ms, e.error, e.alert_id
		FROM executions e
		JOIN playbooks p ON p.id = e.playbook_id
		JOIN playbook_versions pv ON pv.id = e.version_id
		WHERE e.id = $1`, id).
		Scan(&execID, &playbookID, &playbook, &versionID, &version, &trigger, &triggerRef,
			&status, &startedAt, &endedAt, &durationMs, &execError, &alertID)
	if errors.Is(err, pgx.ErrNoRows) {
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
	nrows, err := s.pool.Query(r.Context(), `
		SELECT id, node_key, node_type, label, attempt, status, COALESCE(input,'{}'::jsonb),
			COALESCE(output,'{}'::jsonb), error, started_at, ended_at, duration_ms, logs
		FROM node_executions
		WHERE execution_id = $1
		ORDER BY COALESCE(started_at, ended_at, now()), node_key, attempt`, id)
	if err != nil {
		s.log.Error("node executions query", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer nrows.Close()
	nodesOut := []nodeRow{}
	for nrows.Next() {
		var n nodeRow
		if err := nrows.Scan(&n.ID, &n.NodeKey, &n.NodeType, &n.Label, &n.Attempt, &n.Status,
			&n.Input, &n.Output, &n.Error, &n.StartedAt, &n.EndedAt, &n.DurationMs, &n.Logs); err != nil {
			s.log.Error("scan node execution", "err", err)
			continue
		}
		nodesOut = append(nodesOut, n)
	}
	var alertRef *string
	if alertID != nil {
		s := alertID.String()
		alertRef = &s
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": execID.String(), "playbookId": playbookID.String(), "playbookName": playbook,
		"version": version, "trigger": trigger, "triggerRef": triggerRef, "status": status,
		"startedAt": startedAt, "endedAt": endedAt, "durationMs": durationMs, "error": execError,
		"alertId": alertRef, "nodeRuns": nodesOut,
	})
}

func (s *Server) handleCancelExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid execution id")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE executions SET status = 'cancelled', ended_at = now(), error = 'cancelled by user'
		WHERE id = $1 AND status IN ('queued','running','waiting_approval')`, id)
	if err != nil {
		s.log.Error("cancel execution", "err", err)
		errorJSON(w, http.StatusInternalServerError, "cancel failed")
		return
	}
	if tag.RowsAffected() == 0 {
		// Mark terminal nodes cancelled too (worker checks DB between nodes).
		_, _ = s.pool.Exec(r.Context(), `
			UPDATE node_executions SET status = 'cancelled', ended_at = now()
			WHERE execution_id = $1 AND status IN ('pending','running')`, id)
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
	tag, err := s.pool.Exec(r.Context(), `
		WITH max_attempts AS (
			SELECT node_key, max(attempt) AS ma FROM node_executions
			WHERE execution_id = $1 GROUP BY node_key
		)
		INSERT INTO node_executions (execution_id, node_key, node_type, label, attempt, status, input)
		SELECT ne.execution_id, ne.node_key, ne.node_type, ne.label, ma.ma + 1, 'pending', ne.input
		FROM node_executions ne
		JOIN max_attempts ma ON ma.node_key = ne.node_key
		WHERE ne.execution_id = $1 AND ne.attempt = ma.ma AND ne.status = 'failed'
		ON CONFLICT DO NOTHING`, id)
	if err != nil {
		s.log.Error("retry prep", "err", err)
		errorJSON(w, http.StatusInternalServerError, "retry failed")
		return
	}
	requeued := tag.RowsAffected() > 0
	_, err = s.pool.Exec(r.Context(), `
		UPDATE executions SET status = 'queued', ended_at = NULL, error = NULL
		WHERE id = $1 AND status IN ('failed','cancelled')`, id)
	if err != nil {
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
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, title, body, kind, read, created_at
		FROM notifications
		WHERE user_id = $1 OR role_target = $2 OR user_id IS NULL
		ORDER BY created_at DESC LIMIT 30`,
		actorUUIDOrNil(r), actorRole(r))
	if err != nil {
		s.log.Error("list notifications", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()
	type ntf struct {
		ID        string    `json:"id"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		Kind      string    `json:"kind"`
		Read      bool      `json:"read"`
		CreatedAt time.Time `json:"ts"`
	}
	items := []ntf{}
	for rows.Next() {
		var n ntf
		if err := rows.Scan(&n.ID, &n.Title, &n.Body, &n.Kind, &n.Read, &n.CreatedAt); err == nil {
			items = append(items, n)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---- scheduled jobs ----

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT j.id, j.name, j.playbook_id, p.name, j.cron, j.enabled, j.last_run_at, j.last_status
		FROM scheduled_jobs j JOIN playbooks p ON p.id = j.playbook_id
		ORDER BY j.name`)
	if err != nil {
		s.log.Error("list jobs", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()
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
	for rows.Next() {
		var j jobRow
		if err := rows.Scan(&j.ID, &j.Name, &j.PlaybookID, &j.Playbook, &j.Cron, &j.Enabled, &j.LastRun, &j.LastStatus); err == nil {
			items = append(items, j)
		}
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
	var id uuid.UUID
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO scheduled_jobs (name, playbook_id, cron) VALUES ($1, $2, $3)
		RETURNING id`, body.Name, playbookID, body.Cron).Scan(&id)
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
	tag, err := s.pool.Exec(r.Context(), `UPDATE scheduled_jobs SET enabled = $2 WHERE id = $1`, id, *body.Enabled)
	if err != nil || tag.RowsAffected() == 0 {
		errorJSON(w, http.StatusNotFound, "job not found")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "job.toggle", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": *body.Enabled})
}
