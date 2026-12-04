// Package auth: password hashing, JWT issue/verify and DB-backed refresh
// sessions with rotation and revocation.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	AccessTokenTTL  = time.Hour
	RefreshTokenTTL = 72 * time.Hour
)

type Claims struct {
	UserID string `json:"uid"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Typ    string `json:"typ"` // access | refresh
	jwt.RegisteredClaims
}

type Service struct {
	secret []byte
	pool   *pgxpool.Pool
}

func New(secret string, pool *pgxpool.Pool) *Service {
	return &Service{secret: []byte(secret), pool: pool}
}

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	return string(b), err
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) sign(claims Claims) (string, error) {
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.secret)
}

// Login validates credentials and returns an access token plus a rotating
// refresh token (persisted as a SHA-256 hash for revocation).
func (s *Service) Login(ctx context.Context, email, password string) (access, refresh string, userID uuid.UUID, name, role string, err error) {
	var (
		id       uuid.UUID
		hash     string
		active   bool
		userName string
		roleName string
	)
	err = s.pool.QueryRow(ctx, `
		SELECT u.id, u.password_hash, u.active, u.name, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE lower(u.email) = lower($1)`, email).Scan(&id, &hash, &active, &userName, &roleName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", uuid.Nil, "", "", ErrInvalidCredentials
	}
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	if !active {
		return "", "", uuid.Nil, "", "", ErrAccountDisabled
	}
	if !CheckPassword(hash, password) {
		return "", "", uuid.Nil, "", "", ErrInvalidCredentials
	}

	access, err = s.sign(Claims{
		UserID: id.String(), Name: userName, Role: roleName, Typ: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   id.String(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(AccessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	})
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	refresh = randomToken()
	sum := sha256.Sum256([]byte(refresh))
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, refresh_token_hash, expires_at)
		VALUES ($1, $2, $3)`, id, hex.EncodeToString(sum[:]), time.Now().Add(RefreshTokenTTL))
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	_, err = s.pool.Exec(ctx, `UPDATE users SET last_active_at = now() WHERE id = $1`, id)
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	return access, refresh, id, userName, roleName, nil
}

// Refresh rotates the refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (access, newRefresh string, userID uuid.UUID, name, role string, err error) {
	sum := sha256.Sum256([]byte(refreshToken))
	var (
		sessionID uuid.UUID
		id        uuid.UUID
		userName  string
		roleName  string
		active    bool
	)
	err = s.pool.QueryRow(ctx, `
		SELECT se.id, u.id, u.name, r.name, u.active
		FROM sessions se
		JOIN users u ON u.id = se.user_id
		JOIN roles r ON r.id = u.role_id
		WHERE se.refresh_token_hash = $1
		  AND se.expires_at > now()
		  AND se.revoked_at IS NULL`, hex.EncodeToString(sum[:])).
		Scan(&sessionID, &id, &userName, &roleName, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", uuid.Nil, "", "", ErrInvalidSession
	}
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	if !active {
		return "", "", uuid.Nil, "", "", ErrAccountDisabled
	}

	// Rotate: revoke old session, issue a new refresh token.
	newRefresh = randomToken()
	nsum := sha256.Sum256([]byte(newRefresh))
	err = s.pool.QueryRow(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE id = $1
		RETURNING id`, sessionID).Scan(&sessionID)
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, refresh_token_hash, expires_at)
		VALUES ($1, $2, $3)`, id, hex.EncodeToString(nsum[:]), time.Now().Add(RefreshTokenTTL))
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	access, err = s.sign(Claims{
		UserID: id.String(), Name: userName, Role: roleName, Typ: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   id.String(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(AccessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	})
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	return access, newRefresh, id, userName, roleName, nil
}

// Logout revokes the session the refresh token belongs to.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	sum := sha256.Sum256([]byte(refreshToken))
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL`, hex.EncodeToString(sum[:]))
	return err
}

// Verify parses an access token and returns its claims.
func (s *Service) Verify(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return s.secret, nil
	})
	if err != nil {
		return nil, err
	}
	if claims.Typ != "access" {
		return nil, ErrWrongTokenType
	}
	return claims, nil
}

// Errors surfaced to handlers for clean status mapping.
var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountDisabled    = errors.New("account disabled")
	ErrInvalidSession     = errors.New("invalid or expired session")
	ErrWrongTokenType     = errors.New("wrong token type")
)
