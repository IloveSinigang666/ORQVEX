// Package api hosts the Phase 0 minimal local API slice served over the
// control pipe. It exercises the same bridge shape the REAL lab router
// takes over in Phase 1 (bearer middleware semantics included).
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"soar/service/internal/session"
)

// Deps wires the minimal slice.
type Deps struct {
	Session    *session.Manager
	StatusJSON func() []byte
	Log        *slog.Logger
}

// Handler builds the minimal mux behind the bridge.
func Handler(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/v1/service/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(d.StatusJSON())
	})

	mux.HandleFunc("GET /api/v1/auth/me", requireAuth(d.Log, d.Session, func(w http.ResponseWriter, r *http.Request) {
		claims, _ := sessionClaims(r)
		writeJSON(w, http.StatusOK, map[string]string{
			"id":   claims.UserID,
			"name": claims.Name,
			"role": claims.Role,
		})
	}))

	return mux
}

// requireAuth mirrors lab auth.Middleware: bearer token, verified, claims
// into context.
func requireAuth(log *slog.Logger, m *session.Manager, next http.HandlerFunc) http.HandlerFunc {
	if log == nil {
		log = slog.Default()
	}
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(header) <= len(prefix) || header[:len(prefix)] != prefix {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing bearer token"})
			return
		}
		claims, err := m.Verify(header[len(prefix):])
		if err != nil {
			log.Debug("auth verify failed", "err", err)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired token"})
			return
		}
		next(w, r.WithContext(withClaims(r.Context(), claims)))
	}
}

type ctxKey int

const claimsKey ctxKey = 1

func withClaims(parent context.Context, claims *session.Claims) context.Context {
	return context.WithValue(parent, claimsKey, claims)
}

func sessionClaims(r *http.Request) (*session.Claims, bool) {
	c, ok := r.Context().Value(claimsKey).(*session.Claims)
	return c, ok
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
