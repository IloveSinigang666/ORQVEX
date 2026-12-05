package auth

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// UserCredentials is the login lookup row: the user's credential and role.
type UserCredentials struct {
	ID           uuid.UUID
	PasswordHash string
	Active       bool
	Name         string
	Role         string
}

// SessionRow is the refresh-token lookup row: the live session plus the
// user and role it belongs to.
type SessionRow struct {
	SessionID uuid.UUID
	UserID    uuid.UUID
	Name      string
	Role      string
	Active    bool
}

// Store is the auth data access surface: user credential lookup, refresh
// sessions and role permissions. The lab runs it on Postgres (pgx_store.go);
// the desktop service implements it on SQLite. bcrypt hashing, JWT
// signing/verification and the refresh-token SHA-256 hashing stay in the
// Service - the store only ever receives the hex refresh-token hash.
//
// Not-found mapping: the Postgres store translates pgx.ErrNoRows into this
// package's existing sentinels (ErrInvalidCredentials for the login lookup,
// ErrInvalidSession for the session lookup); the Service relies on those
// sentinels only and never imports a database driver.
type Store interface {
	// SelectUserForLogin fetches the credential row for an email login.
	// Returns ErrInvalidCredentials when no user matches the email.
	SelectUserForLogin(ctx context.Context, email string) (UserCredentials, error)
	// InsertSession persists a new refresh session (first login or rotation).
	InsertSession(ctx context.Context, userID uuid.UUID, refreshTokenHash string, expiresAt time.Time) error
	// UpdateUserLastActive stamps the user's activity after a login.
	UpdateUserLastActive(ctx context.Context, userID uuid.UUID) error
	// SelectSessionByRefreshHash fetches the live session for a refresh
	// token hash (unexpired and unrevoked). Returns ErrInvalidSession when
	// no session matches.
	SelectSessionByRefreshHash(ctx context.Context, refreshTokenHash string) (SessionRow, error)
	// RevokeSessionByID revokes a session by id during refresh rotation.
	RevokeSessionByID(ctx context.Context, sessionID uuid.UUID) error
	// RevokeSessionByRefreshHash revokes the session a refresh token
	// belongs to (logout). A missing token is a no-op.
	RevokeSessionByRefreshHash(ctx context.Context, refreshTokenHash string) error
	// SelectPermissionNamesForRole lists the permission names granted to a
	// role - the Permissions cache fill on expiry.
	SelectPermissionNamesForRole(ctx context.Context, role string) ([]string, error)
}
