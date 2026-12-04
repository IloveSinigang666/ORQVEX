package api

// Webhook source administration. Each source authenticates inbound webhook
// ingestion with its own HMAC secret (POST /api/v1/ingest/webhook/{source}).
// Managed under the integrations.manage permission; the full secret is only
// ever returned at creation/rotation time — listings show a masked prefix.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"soar/backend/internal/auth"
)

var sourceNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type webhookSourceRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	SecretMask  string `json:"secretMasked"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

func maskSecret(s string) string {
	if len(s) > 12 {
		return s[:12] + "…"
	}
	return "…"
}

func (s *Server) handleListWebhookSources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name, enabled, secret, created_at::text
		FROM webhook_sources ORDER BY name`)
	if err != nil {
		s.log.Error("list webhook sources", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()
	items := []webhookSourceRow{}
	for rows.Next() {
		var it webhookSourceRow
		if err := rows.Scan(&it.ID, &it.Name, &it.Enabled, &it.SecretMask, &it.CreatedAt); err != nil {
			s.log.Error("scan webhook source", "err", err)
			errorJSON(w, http.StatusInternalServerError, "query failed")
			return
		}
		it.SecretMask = maskSecret(it.SecretMask)
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleCreateWebhookSource registers a new ingest source and returns its
// HMAC secret exactly once — paste it into the sending system (e.g. the
// Aegis EDR webhook configuration).
func (s *Server) handleCreateWebhookSource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decodeBody(w, r, &body, 1024) {
		return
	}
	name := strings.ToLower(strings.TrimSpace(body.Name))
	if !sourceNameRe.MatchString(name) {
		errorJSON(w, http.StatusBadRequest, "name must be 1-40 chars: lowercase letters, digits, dashes")
		return
	}

	secret, err := newWebhookSecret()
	if err != nil {
		s.log.Error("generate webhook secret", "err", err)
		errorJSON(w, http.StatusInternalServerError, "secret generation failed")
		return
	}

	var id uuid.UUID
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO webhook_sources (name, secret) VALUES ($1, $2)
		RETURNING id`, name, secret).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			errorJSON(w, http.StatusConflict, "source name already exists")
			return
		}
		s.log.Error("create webhook source", "err", err)
		errorJSON(w, http.StatusInternalServerError, "create failed")
		return
	}

	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "ingest.source_created", name, clientIP(r))
	s.log.Info("webhook source created", "source", name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":          id.String(),
		"name":        name,
		"secret":      secret, // shown once
		"ingestUrl":   "/api/v1/ingest/webhook/" + name,
		"description": body.Description,
	})
}

// handleRotateWebhookSource replaces the source secret. The old signature
// stops verifying immediately; return the new secret once.
func (s *Server) handleRotateWebhookSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid source id")
		return
	}
	secret, err := newWebhookSecret()
	if err != nil {
		s.log.Error("generate webhook secret", "err", err)
		errorJSON(w, http.StatusInternalServerError, "secret generation failed")
		return
	}
	var name string
	err = s.pool.QueryRow(r.Context(), `
		UPDATE webhook_sources SET secret = $2 WHERE id = $1 RETURNING name`, id, secret).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		errorJSON(w, http.StatusNotFound, "source not found")
		return
	}
	if err != nil {
		s.log.Error("rotate webhook source", "err", err)
		errorJSON(w, http.StatusInternalServerError, "rotate failed")
		return
	}

	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "ingest.source_rotated", name, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"id":     id.String(),
		"name":   name,
		"secret": secret, // shown once
	})
}

func newWebhookSecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "whsec-" + hex.EncodeToString(buf), nil
}
