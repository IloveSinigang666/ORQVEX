// Package session mints the per-request JWTs the control bridge injects
// (auto-session, no login screen). Claims mirror backend/internal/auth
// exactly — {uid, name, role, typ:"access"} — so the lab auth middleware
// accepts desktop tokens unchanged once the real router is wired (Phase 1).
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"soar/service/internal/store"
)

// Claims mirrors auth.Claims field-for-field.
type Claims struct {
	UserID string `json:"uid"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Typ    string `json:"typ"` // always "access" here
	jwt.RegisteredClaims
}

// TTL for a minted token. Tokens are created fresh per pipe request, so a
// short TTL is safe and bounds any leaked token's usefulness.
const TTL = time.Hour

// Manager owns the service JWT secret and the local admin identity; both
// persist in the kv table so they survive restarts.
type Manager struct {
	secret []byte
	admin  Identity
}

// Identity is the auto-provisioned local administrator.
type Identity struct {
	ID   string
	Name string
	Role string
}

// LocalAdminName is the desktop equivalent of the seeded lab admin.
const LocalAdminName = "Administrator"

// New loads (or creates) the JWT secret and admin identity from kv.
func New(kv *store.KV) (*Manager, error) {
	secret, err := kv.GetOrCreate("jwt_secret", func() (string, error) {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		return hex.EncodeToString(b), nil
	})
	if err != nil {
		return nil, fmt.Errorf("session: jwt secret: %w", err)
	}

	uid, err := kv.GetOrCreate("admin_user_id", func() (string, error) {
		return uuid.NewString(), nil
	})
	if err != nil {
		return nil, fmt.Errorf("session: admin id: %w", err)
	}

	return &Manager{
		secret: []byte(secret),
		admin:  Identity{ID: uid, Name: LocalAdminName, Role: "admin"},
	}, nil
}

// Admin returns the local admin identity.
func (m *Manager) Admin() Identity { return m.admin }

// Secret returns the service JWT secret (HS256). The desktop auth service
// is constructed with the SAME secret so injected tokens verify.
func (m *Manager) Secret() string { return string(m.secret) }

// SetAdmin overrides the local admin identity (used after the desktop seed
// provisions the real admin user so token claims match DB rows).
func (m *Manager) SetAdmin(id Identity) { m.admin = id }

// Mint issues a fresh access token for the local admin.
func (m *Manager) Mint() (string, error) {
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		UserID: m.admin.ID, Name: m.admin.Name, Role: m.admin.Role, Typ: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   m.admin.ID,
			ExpiresAt: jwt.NewNumericDate(now.Add(TTL)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	})
	signed, err := tok.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("session: mint: %w", err)
	}
	return signed, nil
}

// Verify parses an access token (used by the Phase 0 minimal API slice;
// Phase 1 swaps in the lab auth.Service verification path).
func (m *Manager) Verify(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, fmt.Errorf("session: verify: %w", err)
	}
	if claims.Typ != "access" {
		return nil, fmt.Errorf("session: wrong token type %q", claims.Typ)
	}
	return claims, nil
}

// SecretFingerprint returns the first 8 hex chars of SHA-256(secret) —
// diagnostic only, never exposes the secret itself.
func (m *Manager) SecretFingerprint() string {
	sum := sha256.Sum256(m.secret)
	return hex.EncodeToString(sum[:8])
}
