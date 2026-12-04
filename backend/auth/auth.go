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
	store  Store
}

func New(secret string, store Store) *Service {
	return &Service{secret: []byte(secret), store: store}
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
	cred, err := s.store.SelectUserForLogin(ctx, email)
	if err != nil {
		// Unknown email arrives as ErrInvalidCredentials (store not-found).
		return "", "", uuid.Nil, "", "", err
	}
	if !cred.Active {
		return "", "", uuid.Nil, "", "", ErrAccountDisabled
	}
	if !CheckPassword(cred.PasswordHash, password) {
		return "", "", uuid.Nil, "", "", ErrInvalidCredentials
	}

	access, err = s.sign(Claims{
		UserID: cred.ID.String(), Name: cred.Name, Role: cred.Role, Typ: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   cred.ID.String(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(AccessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	})
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	refresh = randomToken()
	sum := sha256.Sum256([]byte(refresh))
	if err := s.store.InsertSession(ctx, cred.ID, hex.EncodeToString(sum[:]), time.Now().Add(RefreshTokenTTL)); err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	if err := s.store.UpdateUserLastActive(ctx, cred.ID); err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	return access, refresh, cred.ID, cred.Name, cred.Role, nil
}

// Refresh rotates the refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (access, newRefresh string, userID uuid.UUID, name, role string, err error) {
	sum := sha256.Sum256([]byte(refreshToken))
	se, err := s.store.SelectSessionByRefreshHash(ctx, hex.EncodeToString(sum[:]))
	if err != nil {
		// Unknown/expired/revoked session arrives as ErrInvalidSession
		// (store not-found).
		return "", "", uuid.Nil, "", "", err
	}
	if !se.Active {
		return "", "", uuid.Nil, "", "", ErrAccountDisabled
	}

	// Rotate: revoke old session, issue a new refresh token.
	newRefresh = randomToken()
	nsum := sha256.Sum256([]byte(newRefresh))
	if err := s.store.RevokeSessionByID(ctx, se.SessionID); err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	if err := s.store.InsertSession(ctx, se.UserID, hex.EncodeToString(nsum[:]), time.Now().Add(RefreshTokenTTL)); err != nil {
		return "", "", uuid.Nil, "", "", err
	}

	access, err = s.sign(Claims{
		UserID: se.UserID.String(), Name: se.Name, Role: se.Role, Typ: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   se.UserID.String(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(AccessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	})
	if err != nil {
		return "", "", uuid.Nil, "", "", err
	}
	return access, newRefresh, se.UserID, se.Name, se.Role, nil
}

// Logout revokes the session the refresh token belongs to.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	sum := sha256.Sum256([]byte(refreshToken))
	return s.store.RevokeSessionByRefreshHash(ctx, hex.EncodeToString(sum[:]))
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
