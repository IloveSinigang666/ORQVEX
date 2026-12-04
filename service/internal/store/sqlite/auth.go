package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"soar/backend/auth"
)

// AuthStore implements auth.Store on SQLite.
type AuthStore struct {
	db *sql.DB
}

var _ auth.Store = (*AuthStore)(nil)

func NewAuthStore(db *sql.DB) *AuthStore { return &AuthStore{db: db} }

// SelectUserForLogin fetches the login credential row. Unknown email maps to
// ErrInvalidCredentials so the Service never sees driver errors.
func (s *AuthStore) SelectUserForLogin(ctx context.Context, email string) (auth.UserCredentials, error) {
	var cred auth.UserCredentials
	var active int
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.password_hash, u.active, u.name, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE lower(u.email) = lower(?)`, email).
		Scan(&cred.ID, &cred.PasswordHash, &active, &cred.Name, &cred.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.UserCredentials{}, auth.ErrInvalidCredentials
	}
	if err != nil {
		return auth.UserCredentials{}, err
	}
	cred.Active = active == 1
	return cred, nil
}

// InsertSession persists a refresh session.
func (s *AuthStore) InsertSession(ctx context.Context, userID uuid.UUID, refreshTokenHash string, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, refresh_token_hash, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		uuidNew(), userID.String(), refreshTokenHash, fmtTS(expiresAt), nowTS())
	return err
}

// UpdateUserLastActive stamps login activity.
func (s *AuthStore) UpdateUserLastActive(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_active_at = ? WHERE id = ?`, nowTS(), userID.String())
	return err
}

// SelectSessionByRefreshHash fetches the live session for a refresh token
// hash. Unknown/expired/revoked maps to ErrInvalidSession.
func (s *AuthStore) SelectSessionByRefreshHash(ctx context.Context, refreshTokenHash string) (auth.SessionRow, error) {
	var se auth.SessionRow
	var active int
	err := s.db.QueryRowContext(ctx, `
		SELECT se.id, u.id, u.name, r.name, u.active
		FROM sessions se
		JOIN users u ON u.id = se.user_id
		JOIN roles r ON r.id = u.role_id
		WHERE se.refresh_token_hash = ?
		  AND se.expires_at > ?
		  AND se.revoked_at IS NULL`, refreshTokenHash, nowTS()).
		Scan(&se.SessionID, &se.UserID, &se.Name, &se.Role, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.SessionRow{}, auth.ErrInvalidSession
	}
	if err != nil {
		return auth.SessionRow{}, err
	}
	se.Active = active == 1
	return se, nil
}

// RevokeSessionByID revokes a session during refresh rotation. A vanished
// row surfaces as a raw sql.ErrNoRows, matching the pgx RETURNING scan.
func (s *AuthStore) RevokeSessionByID(ctx context.Context, sessionID uuid.UUID) error {
	var id string
	return s.db.QueryRowContext(ctx, `
		UPDATE sessions SET revoked_at = ?
		WHERE id = ?
		RETURNING id`, nowTS(), sessionID.String()).Scan(&id)
}

// RevokeSessionByRefreshHash revokes the session a refresh token belongs to
// (logout). No matching session is a no-op, as before.
func (s *AuthStore) RevokeSessionByRefreshHash(ctx context.Context, refreshTokenHash string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = ?
		WHERE refresh_token_hash = ? AND revoked_at IS NULL`, nowTS(), refreshTokenHash)
	return err
}

// SelectPermissionNamesForRole lists the permission names granted to a role.
// Scan errors skip a row — the pgx loop verbatim, so the cache behaves
// identically.
func (s *AuthStore) SelectPermissionNamesForRole(ctx context.Context, role string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT perm.name
		FROM roles r
		JOIN role_permissions rp ON rp.role_id = r.id
		JOIN permissions perm ON perm.id = rp.permission_id
		WHERE r.name = ?`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}
