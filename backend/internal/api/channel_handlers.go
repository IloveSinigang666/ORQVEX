// Notification channel administration (Settings → Notifications). Channels
// receive an outbound push for every non-deduped ingested alert at/above
// their minimum severity — Discord embeds, Slack text, or generic JSON.
// Managed under the settings.manage permission.
package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"soar/backend/internal/auth"
)

var channelKinds = map[string]bool{"discord": true, "slack": true, "generic": true}
var channelSeverities = map[string]bool{"info": true, "low": true, "medium": true, "high": true, "critical": true}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	items, err := s.notify.List(r.Context())
	if err != nil {
		s.log.Error("list channels", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		TargetURL string `json:"targetUrl"`
		MinSev    string `json:"minSeverity"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Kind = strings.ToLower(strings.TrimSpace(body.Kind))
	body.TargetURL = strings.TrimSpace(body.TargetURL)
	body.MinSev = strings.ToLower(strings.TrimSpace(body.MinSev))
	if body.Name == "" {
		errorJSON(w, http.StatusBadRequest, "name is required")
		return
	}
	if !channelKinds[body.Kind] {
		errorJSON(w, http.StatusBadRequest, "kind must be discord, slack or generic")
		return
	}
	if !strings.HasPrefix(body.TargetURL, "http") {
		errorJSON(w, http.StatusBadRequest, "targetUrl must be an http(s) URL")
		return
	}
	if body.MinSev != "" && !channelSeverities[body.MinSev] {
		errorJSON(w, http.StatusBadRequest, "invalid minimum severity")
		return
	}
	c, err := s.notify.Create(r.Context(), body.Name, body.Kind, body.TargetURL, body.MinSev)
	if err != nil {
		s.log.Error("create channel", "err", err)
		errorJSON(w, http.StatusInternalServerError, "create failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "notify.channel_created", body.Name+" ("+body.Kind+")", clientIP(r))
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	if err := s.notify.Delete(r.Context(), id.String()); err != nil {
		s.log.Error("delete channel", "err", err)
		errorJSON(w, http.StatusInternalServerError, "delete failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "notify.channel_deleted", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleChannelEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeBody(w, r, &body, 256) {
		return
	}
	if err := s.notify.SetEnabled(r.Context(), id.String(), body.Enabled); err != nil {
		s.log.Error("update channel", "err", err)
		errorJSON(w, http.StatusInternalServerError, "update failed")
		return
	}
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "notify.channel_updated", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"enabled": body.Enabled})
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	c, err := s.notify.Get(r.Context(), id.String())
	if err != nil {
		errorJSON(w, http.StatusNotFound, "channel not found")
		return
	}
	if err := s.notify.Test(r.Context(), c); err != nil {
		s.log.Error("test channel", "err", err)
		errorJSON(w, http.StatusBadGateway, "test delivery failed: "+err.Error())
		return
	}
	claims, _ := auth.FromContext(r.Context())
	_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "notify.channel_test", c.Name, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"delivered": true})
}
