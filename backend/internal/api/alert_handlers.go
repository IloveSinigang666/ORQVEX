package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"soar/backend/internal/alerts"
	"soar/backend/internal/auth"
)

// ---- ingestion ----

// asyncGate bounds post-ingestion background work (correlation + playbook
// fanout) so a burst can never starve the DB pool or block the API.
var asyncGate = make(chan struct{}, 4)

// verifyHMAC accepts two signature schemes:
//  1. "t=<unix>,v1=<hex>" — HMAC-SHA256(secret, t + "." + body) with a ±5 minute
//     timestamp window (replay protection). The preferred scheme.
//  2. bare "<hex>" — HMAC-SHA256(secret, body). Used by sources that sign only
//     the raw body, e.g. Aegis EDR webhooks (X-Aegis-Signature). No replay
//     window, but the body is still authenticated against the shared secret.
func verifyHMAC(secret, header string, body []byte) bool {
	header = strings.TrimSpace(header)
	if !strings.Contains(header, "=") {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expected := hex.EncodeToString(mac.Sum(nil))
		return hmac.Equal([]byte(expected), []byte(strings.ToLower(header)))
	}
	const window = 5 * time.Minute
	parts := strings.Split(header, ",")
	var tsStr, sig string
	for _, p := range parts {
		kv := strings.SplitN(strings.TrimSpace(p), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			tsStr = kv[1]
		case "v1":
			sig = kv[1]
		}
	}
	if tsStr == "" || sig == "" {
		return false
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	if now := time.Now().Unix(); now-ts > int64(window.Seconds()) || ts-now > int64(window.Seconds()) {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr + "."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(strings.ToLower(sig)))
}

func (s *Server) handleWebhookIngest(w http.ResponseWriter, r *http.Request) {
	sourceName := r.PathValue("source")

	var sourceID *uuid.UUID
	var secret string
	var enabled bool
	err := s.pool.QueryRow(r.Context(),
		`SELECT id, secret, enabled FROM webhook_sources WHERE name = $1`, sourceName).
		Scan(&sourceID, &secret, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		errorJSON(w, http.StatusNotFound, "unknown webhook source")
		return
	}
	if err != nil {
		s.log.Error("webhook lookup", "err", err)
		errorJSON(w, http.StatusInternalServerError, "ingestion failed")
		return
	}
	if !enabled {
		errorJSON(w, http.StatusForbidden, "webhook source disabled")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "failed to read body")
		return
	}
	if len(body) > 1<<20 {
		errorJSON(w, http.StatusRequestEntityTooLarge, "payload exceeds 1 MiB limit")
		return
	}

	sig := r.Header.Get("X-SOAR-Signature")
	if sig == "" {
		// Compatibility: sources that sign only the raw body (Aegis EDR).
		sig = r.Header.Get("X-Aegis-Signature")
	}
	if sig == "" {
		errorJSON(w, http.StatusUnauthorized, "missing signature header (X-SOAR-Signature or X-Aegis-Signature)")
		return
	}
	if !verifyHMAC(secret, sig, body) {
		_ = s.audit.Insert(r.Context(), nil, "system", "alert.ingest_rejected", "webhook:"+sourceName+" (bad signature)", clientIP(r))
		errorJSON(w, http.StatusUnauthorized, "invalid signature")
		return
	}

	results, err := s.alerts.IngestEnvelope(r.Context(), sourceID, sourceName, clientIP(r), true, body)
	if err != nil {
		if errors.Is(err, alerts.ErrPayloadTooLarge) {
			errorJSON(w, http.StatusRequestEntityTooLarge, "payload too large")
			return
		}
		s.log.Error("ingest webhook", "err", err)
		errorJSON(w, http.StatusBadRequest, "invalid event: "+err.Error())
		return
	}

	accepted, deduped := 0, 0
	var firstID string
	for _, res := range results {
		if firstID == "" {
			firstID = res.Alert.ID
		}
		if res.Deduped {
			deduped++
		} else {
			accepted++
		}
		action := "alert.ingest"
		if res.Deduped {
			action = "alert.deduplicated"
		}
		_ = s.audit.Insert(r.Context(), nil, "system", action,
			res.Alert.ID+" ("+sourceName+")", clientIP(r))
		s.log.Info("ingested alert", "alert", res.Alert.ID, "deduped", res.Deduped, "source", sourceName)
	}

	// Correlate + playbook fanout run async: ingestion must stay fast under load.
	for _, res := range results {
		if res.Deduped {
			continue
		}
		alertUUID, err := uuid.Parse(res.Alert.ID)
		if err != nil {
			continue
		}
		severity := res.Alert.Severity
		alertMap := alertToMap(res.Alert)
		asyncGate <- struct{}{} // bounded: max 4 concurrent background jobs
		go func(alertUUID uuid.UUID, severity string, alertMap map[string]any) {
			defer func() { <-asyncGate }()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			// Notification channels first (fast, user-visible fanout).
			if s.notify != nil {
				s.notify.Dispatch(ctx, alertMap)
			}
			if corr, corrErr := s.alerts.Correlate(ctx, alertUUID); corrErr == nil {
				if c, ok := corr["correlated"].(bool); ok && c {
					s.log.Info("alert correlated", "alert", alertUUID, "correlation", corr["correlationId"])
				}
			} else {
				s.log.Error("correlate", "err", corrErr)
			}
			created, err := s.engine.TriggerFromAlert(ctx, alertUUID, severity)
			if err != nil {
				s.log.Error("alert trigger fanout", "err", err)
				return
			}
			for _, execID := range created {
				if err := s.worker.Enqueue(ctx, execID); err != nil {
					s.log.Error("enqueue triggered execution", "err", err)
				} else {
					s.log.Info("playbook triggered by alert", "exec", execID, "alert", alertUUID)
				}
			}
		}(alertUUID, severity, alertMap)
	}

	// Single-event payloads keep the original response shape; batches get a
	// summary so senders can reconcile every alert.
	if len(results) == 1 {
		res := results[0]
		writeJSON(w, http.StatusAccepted, map[string]any{
			"alertId":        res.Alert.ID,
			"deduplicated":   res.Deduped,
			"duplicateCount": res.Alert.DuplicateCount,
		})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted":     accepted,
		"deduplicated": deduped,
		"alertIds":     alertIDs(results),
	})
}

func alertIDs(results []alerts.IngestResult) []string {
	ids := make([]string, 0, len(results))
	for _, res := range results {
		ids = append(ids, res.Alert.ID)
	}
	return ids
}

// handleManualIngest accepts a single event via API (alerts.write).
func (s *Server) handleManualIngest(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		errorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	res, err := s.alerts.Ingest(r.Context(), nil, "manual", "manual", clientIP(r), false, body)
	if err != nil {
		if errors.Is(err, alerts.ErrPayloadTooLarge) {
			errorJSON(w, http.StatusRequestEntityTooLarge, "payload too large")
			return
		}
		errorJSON(w, http.StatusBadRequest, "invalid event: "+err.Error())
		return
	}
	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "alert.manual_ingest", res.Alert.ID, clientIP(r))
	if !res.Deduped && s.notify != nil {
		alertMap := alertToMap(res.Alert)
		asyncGate <- struct{}{}
		go func(m map[string]any) {
			defer func() { <-asyncGate }()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s.notify.Dispatch(ctx, m)
		}(alertMap)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"alertId":      res.Alert.ID,
		"deduplicated": res.Deduped,
	})
}

// handleImportAlerts accepts a JSON array of events (up to 500).
func (s *Server) handleImportAlerts(w http.ResponseWriter, r *http.Request) {
	var batch []json.RawMessage
	if !decodeBody(w, r, &batch, 8<<20) {
		return
	}
	if len(batch) == 0 || len(batch) > 500 {
		errorJSON(w, http.StatusBadRequest, "import accepts 1–500 events")
		return
	}
	accepted, deduped, failed := 0, 0, 0
	var firstErr string
	for _, raw := range batch {
		res, err := s.alerts.Ingest(r.Context(), nil, "json-import", "import", clientIP(r), false, raw)
		if err != nil {
			failed++
			if firstErr == "" {
				firstErr = err.Error()
			}
			continue
		}
		accepted++
		if res.Deduped {
			deduped++
		}
	}
	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name,
		"alert.import", strconv.Itoa(accepted)+" accepted, "+strconv.Itoa(deduped)+" deduped", clientIP(r))
	status := http.StatusAccepted
	if accepted == 0 && len(batch) > 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{
		"accepted": accepted, "deduplicated": deduped, "failed": failed, "error": firstErr,
	})
}

// ---- queries ----

func (s *Server) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	qp := r.URL.Query()
	f := alerts.ListFilter{
		Q:      strings.TrimSpace(qp.Get("q")),
		Limit:  atoiDefault(qp.Get("limit"), 50),
		Offset: atoiDefault(qp.Get("offset"), 0),
	}
	if v := qp.Get("severity"); v != "" {
		f.Severity = &v
	}
	if v := qp.Get("status"); v != "" {
		f.Status = &v
	}
	if v := qp.Get("source"); v != "" {
		f.Source = &v
	}
	items, total, err := s.alerts.List(r.Context(), f)
	if err != nil {
		s.log.Error("list alerts", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleGetAlert(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid alert id")
		return
	}
	detail, err := s.alerts.GetDetail(r.Context(), id)
	if errors.Is(err, alerts.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "alert not found")
		return
	}
	if err != nil {
		s.log.Error("get alert", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAssignAlert(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid alert id")
		return
	}
	var body struct {
		AssigneeID string `json:"assigneeId"`
	}
	if !decodeBody(w, r, &body, 2048) {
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
	name, err := s.alerts.Assign(r.Context(), id, assigneeID)
	if errors.Is(err, alerts.ErrNotFound) {
		errorJSON(w, http.StatusNotFound, "alert or assignee not found")
		return
	}
	if err != nil {
		s.log.Error("assign alert", "err", err)
		errorJSON(w, http.StatusInternalServerError, "assign failed")
		return
	}
	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "alert.assign", id.String()+" → "+name, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"assignee": name})
}

func (s *Server) handleAlertStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid alert id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if !decodeBody(w, r, &body, 2048) {
		return
	}
	switch body.Status {
	case "new", "assigned", "escalated", "closed", "duplicate":
	default:
		errorJSON(w, http.StatusBadRequest, "invalid status")
		return
	}
	if err := s.alerts.SetStatus(r.Context(), id, body.Status); err != nil {
		if errors.Is(err, alerts.ErrNotFound) {
			errorJSON(w, http.StatusNotFound, "alert not found")
			return
		}
		s.log.Error("alert status", "err", err)
		errorJSON(w, http.StatusInternalServerError, "update failed")
		return
	}
	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "alert.status", id.String()+" → "+body.Status, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"status": body.Status})
}

// ---- small helpers ----

// alertToMap converts the alert DTO for the notification dispatcher.
func alertToMap(a alerts.AlertDTO) map[string]any {
	b, err := json.Marshal(a)
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]any{}
	}
	return m
}

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}
