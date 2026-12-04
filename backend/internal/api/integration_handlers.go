package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"soar/backend/internal/integrations"
)

// ---- integrations ----

func (s *Server) handleListIntegrations(w http.ResponseWriter, r *http.Request) {
	items, err := s.integrations.List(r.Context())
	if err != nil {
		s.log.Error("list integrations", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleTestIntegration(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	status, latency, err := s.fw.TestConnection(r.Context(), key)
	if err != nil && status == "error" && err.Error() != "" && !isIntegrationErr(err) {
		// Unknown integration â€” 404. Everything else is a health result.
		errorJSON(w, http.StatusNotFound, "unknown integration")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "integration.test", key+" -> "+status, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "status": status, "latencyMs": latency})
}

func isIntegrationErr(err error) bool {
	for _, e := range []error{integrations.ErrDisabled, integrations.ErrRateLimited, integrations.ErrCircuitOpen, integrations.ErrLiveNoCreds, integrations.ErrUnknownAction} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func (s *Server) handleUpdateIntegration(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var body struct {
		Mode         *string `json:"mode"`
		Enabled      *bool   `json:"enabled"`
		BaseURL      *string `json:"baseUrl"`
		CredentialID *string `json:"credentialId"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	if body.Mode != nil {
		switch *body.Mode {
		case "fixture", "live":
		default:
			errorJSON(w, http.StatusBadRequest, "mode must be fixture or live")
			return
		}
	}
	if err := s.integrations.SetConfig(r.Context(), key, body.Mode, body.Enabled, body.BaseURL, body.CredentialID); err != nil {
		s.log.Error("update integration", "err", err)
		errorJSON(w, http.StatusBadRequest, "update failed (bad credential id?)")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "integration.update", key, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func derefOr(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

func (s *Server) handleIntegrationUsage(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	rows, err := s.pool.Query(r.Context(), `
		SELECT action, status, latency_ms, params_summary, created_at
		FROM connector_calls
		WHERE integration_key = $1
		ORDER BY created_at DESC LIMIT 30`, key)
	if err != nil {
		s.log.Error("integration usage", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()
	type callRow struct {
		Action   string    `json:"action"`
		Status   string    `json:"status"`
		LatencyMs int      `json:"latencyMs"`
		Params   string    `json:"params"`
		At       time.Time `json:"ts"`
	}
	items := []callRow{}
	for rows.Next() {
		var c callRow
		if err := rows.Scan(&c.Action, &c.Status, &c.LatencyMs, &c.Params, &c.At); err == nil {
			items = append(items, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---- credentials (vault) ----

func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name, type, masked, created_at, last_rotated, last_used_at
		FROM credentials ORDER BY name`)
	if err != nil {
		s.log.Error("list credentials", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()
	type credRow struct {
		ID          string     `json:"id"`
		Name        string     `json:"name"`
		Type        string     `json:"type"`
		Masked      string     `json:"masked"`
		CreatedAt   time.Time  `json:"createdAt"`
		LastRotated time.Time  `json:"lastRotated"`
		LastUsed    *time.Time `json:"lastUsed"`
	}
	items := []credRow{}
	for rows.Next() {
		var c credRow
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Masked, &c.CreatedAt, &c.LastRotated, &c.LastUsed); err == nil {
			items = append(items, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateCredential(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string `json:"name"`
		Type   string `json:"type"`
		Secret string `json:"secret"`
	}
	if !decodeBody(w, r, &body, 16<<10) {
		return
	}
	if body.Name == "" || body.Secret == "" {
		errorJSON(w, http.StatusBadRequest, "name and secret are required")
		return
	}
	if body.Type == "" {
		body.Type = "api_key"
	}
	ct, nonce, err := integrations.Encrypt(body.Secret)
	if err != nil {
		s.log.Error("vault encrypt", "err", err)
		errorJSON(w, http.StatusInternalServerError, "encryption failed")
		return
	}
	var id uuid.UUID
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO credentials (name, type, secret_enc, nonce, masked)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		body.Name, body.Type, ct, nonce, integrations.Mask(body.Secret)).Scan(&id)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "create failed (duplicate name?)")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "credential.create", body.Name, clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]string{"id": id.String(), "masked": integrations.Mask(body.Secret)})
}

func (s *Server) handleRotateCredential(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid credential id")
		return
	}
	var body struct {
		Secret string `json:"secret"`
	}
	_ = decodeOptionalBody(r, &body)
	secret := body.Secret
	if secret == "" {
		// Auto-generate a strong rotation secret.
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	ct, nonce, err := integrations.Encrypt(secret)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, "encryption failed")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE credentials SET secret_enc = $2, nonce = $3, masked = $4, last_rotated = now()
		WHERE id = $1`, id, ct, nonce, integrations.Mask(secret))
	if err != nil || tag.RowsAffected() == 0 {
		errorJSON(w, http.StatusNotFound, "credential not found")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "credential.rotate", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"masked": integrations.Mask(secret)})
}

// ---- alert enrichment ----

func (s *Server) handleEnrichAlert(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid alert id")
		return
	}
	var body struct {
		IndicatorID string `json:"indicatorId"`
	}
	_ = decodeOptionalBody(r, &body)

	irows, err := s.pool.Query(r.Context(), `
		SELECT i.id, i.type, i.value
		FROM alert_indicators i WHERE i.alert_id = $1
		ORDER BY i.confidence DESC`, id)
	if err != nil {
		s.log.Error("enrich query", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	type ind struct {
		id    string
		typ   string
		value string
	}
	targets := []ind{}
	for irows.Next() {
		var i ind
		if err := irows.Scan(&i.id, &i.typ, &i.value); err == nil {
			targets = append(targets, i)
		}
	}
	irows.Close()
	if body.IndicatorID != "" {
		filtered := targets[:0]
		for _, t := range targets {
			if t.id == body.IndicatorID {
				filtered = append(filtered, t)
			}
		}
		targets = filtered
	}
	if len(targets) > 12 {
		targets = targets[:12]
	}
	if len(targets) == 0 {
		errorJSON(w, http.StatusNotFound, "no indicators to enrich")
		return
	}

	enriched := 0
	var lastErr error
	for _, t := range targets {
		enrichment, err := s.integrations.EnrichIndicator(r.Context(), t.typ, t.value)
		if err != nil {
			lastErr = err
			continue
		}
		b, _ := json.Marshal(enrichment)
		if _, err := s.pool.Exec(r.Context(), `
			UPDATE alert_indicators SET enrichment = $2 WHERE id = $1`, t.id, b); err == nil {
			enriched++
		}
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name,
		"alert.enrich", id.String()+" ("+fmt.Sprintf("%d", enriched)+" indicators)", clientIP(r))
	if enriched == 0 && lastErr != nil {
		status := http.StatusBadGateway
		if errors.Is(lastErr, integrations.ErrRateLimited) {
			status = http.StatusTooManyRequests
		}
		errorJSON(w, status, "enrichment failed: "+lastErr.Error())
		return
	}

	// Return the refreshed indicators.
	irows2, err := s.pool.Query(r.Context(), `
		SELECT id, type, value, confidence, tlp, COALESCE(enrichment::text, '')
		FROM alert_indicators WHERE alert_id = $1 ORDER BY confidence DESC`, id)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer irows2.Close()
	type indOut struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		Value      string          `json:"value"`
		Confidence int             `json:"confidence"`
		TLP        string          `json:"tlp"`
		Enrichment json.RawMessage `json:"enrichment,omitempty"`
	}
	items := []indOut{}
	for irows2.Next() {
		var o indOut
		var enrichTxt string
		if err := irows2.Scan(&o.ID, &o.Type, &o.Value, &o.Confidence, &o.TLP, &enrichTxt); err == nil {
			if enrichTxt != "" {
				o.Enrichment = json.RawMessage(enrichTxt)
			}
			items = append(items, o)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"enriched": enriched, "indicators": items})
}
