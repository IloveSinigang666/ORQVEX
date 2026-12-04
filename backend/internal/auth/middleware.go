package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ctxKey int

const claimsKey ctxKey = 1

// FromContext returns the authenticated claims, if any.
func FromContext(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(claimsKey).(*Claims)
	return c, ok
}

// Permissions caches role → permission sets with a short TTL. Roles change
// rarely; this avoids a join on every request while staying correct within
// a minute of a role edit.
type Permissions struct {
	pool  *pgxpool.Pool
	mu    sync.Mutex
	cache map[smallintEntry]cacheEntry
	log   *slog.Logger
}

type smallintEntry struct {
	role string
}

type cacheEntry struct {
	perms     map[string]bool
	expiresAt time.Time
}

func NewPermissions(pool *pgxpool.Pool, log *slog.Logger) *Permissions {
	return &Permissions{pool: pool, cache: make(map[smallintEntry]cacheEntry), log: log}
}

// Has checks whether a role holds a permission.
func (p *Permissions) Has(ctx context.Context, role, perm string) bool {
	p.mu.Lock()
	entry, ok := p.cache[smallintEntry{role}]
	p.mu.Unlock()
	if ok && time.Now().Before(entry.expiresAt) {
		return entry.perms[perm]
	}

	rows, err := p.pool.Query(ctx, `
		SELECT perm.name
		FROM roles r
		JOIN role_permissions rp ON rp.role_id = r.id
		JOIN permissions perm ON perm.id = rp.permission_id
		WHERE r.name = $1`, role)
	if err != nil {
		p.log.Error("load role permissions", "role", role, "err", err)
		return false
	}
	defer rows.Close()

	perms := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		perms[name] = true
	}

	p.mu.Lock()
	p.cache[smallintEntry{role}] = cacheEntry{perms: perms, expiresAt: time.Now().Add(time.Minute)}
	p.mu.Unlock()
	return perms[perm]
}

// Middleware authenticates the bearer token and stores claims in context.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			httpError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := s.Verify(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			httpError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey, claims)))
	})
}

// RequirePerm wraps a handler with an additional permission check.
func (s *Service) RequirePerm(perms *Permissions, perm string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, ok := FromContext(r.Context())
		if !ok {
			httpError(w, http.StatusUnauthorized, "not authenticated")
			return
		}
		if !perms.Has(r.Context(), claims.Role, perm) {
			httpError(w, http.StatusForbidden, "permission denied: "+perm)
			return
		}
		next(w, r)
	}
}

func httpError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]string{"error": msg})
	_, _ = w.Write(b)
}
