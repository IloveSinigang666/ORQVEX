package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"soar/backend/internal/auth"
)

// ---- auth ----

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	if body.Email == "" || body.Password == "" {
		errorJSON(w, http.StatusBadRequest, "email and password are required")
		return
	}
	access, refresh, id, name, role, err := s.authSvc.Login(r.Context(), body.Email, body.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrAccountDisabled):
			errorJSON(w, http.StatusUnauthorized, "invalid credentials")
		default:
			s.log.Error("login", "err", err)
			errorJSON(w, http.StatusInternalServerError, "login failed")
		}
		return
	}
	_ = s.audit.Insert(r.Context(), &id, name, "auth.login", body.Email, clientIP(r)) // id is uuid.UUID
	writeJSON(w, http.StatusOK, map[string]any{
		"accessToken":  access,
		"refreshToken": refresh,
		"expiresIn":    int(auth.AccessTokenTTL.Seconds()),
		"user": map[string]string{
			"id": id.String(), "name": name, "email": body.Email, "role": role,
		},
	})
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decodeBody(w, r, &body, 4096) {
		return
	}
	access, refresh, id, name, role, err := s.authSvc.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidSession), errors.Is(err, auth.ErrAccountDisabled):
			errorJSON(w, http.StatusUnauthorized, "invalid or expired session")
		default:
			s.log.Error("refresh", "err", err)
			errorJSON(w, http.StatusInternalServerError, "refresh failed")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accessToken":  access,
		"refreshToken": refresh,
		"expiresIn":    int(auth.AccessTokenTTL.Seconds()),
		"user": map[string]string{
			"id": id.String(), "name": name, "role": role,
		},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}
	// Logout is best-effort: consume body if present, revoke session.
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.RefreshToken != "" {
		if err := s.authSvc.Logout(r.Context(), body.RefreshToken); err != nil {
			s.log.Error("logout", "err", err)
		}
		if claims, ok := auth.FromContext(r.Context()); ok {
			_ = s.audit.Insert(r.Context(), actorUUID(claims), claims.Name, "auth.logout", claims.UserID, clientIP(r))
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.FromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{
		"id": claims.UserID, "name": claims.Name, "role": claims.Role,
	})
}

// ---- users (for assignment dropdowns) ----

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	pool := s.pool
	rows, err := pool.Query(r.Context(), `
		SELECT u.id, u.name, u.email, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE u.active
		ORDER BY r.name, u.name`)
	if err != nil {
		s.log.Error("list users", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()

	type userRow struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	users := []userRow{}
	for rows.Next() {
		var u userRow
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
			s.log.Error("scan user", "err", err)
			continue
		}
		users = append(users, u)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}
