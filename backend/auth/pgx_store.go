package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of Store.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewStore returns the Postgres-backed auth store.
func NewStore(pool *pgxpool.Pool) Store { return &pgxStore{pool: pool} }

var _ Store = (*pgxStore)(nil)

// SelectUserForLogin fetches the login credential row. Unknown email maps to
// ErrInvalidCredentials so the Service never touches pgx.
func (s *pgxStore) SelectUserForLogin(ctx context.Context, email string) (UserCredentials, error) {
	var cred UserCredentials
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.password_hash, u.active, u.name, r.name
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE lower(u.email) = lower($1)`, email).
		Scan(&cred.ID, &cred.PasswordHash, &cred.Active, &cred.Name, &cred.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserCredentials{}, ErrInvalidCredentials
	}
	if err != nil {
		return UserCredentials{}, err
	}
	return cred, nil
}

// InsertSession persists a refresh session.
func (s *pgxStore) InsertSession(ctx context.Context, userID uuid.UUID, refreshTokenHash string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, refresh_token_hash, expires_at)
		VALUES ($1, $2, $3)`, userID, refreshTokenHash, expiresAt)
	return err
}

// UpdateUserLastActive stamps login activity.
func (s *pgxStore) UpdateUserLastActive(ctx context.Context, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_active_at = now() WHERE id = $1`, userID)
	return err
}

// SelectSessionByRefreshHash fetches the live session for a refresh token
// hash. Unknown/expired/revoked maps to ErrInvalidSession.
func (s *pgxStore) SelectSessionByRefreshHash(ctx context.Context, refreshTokenHash string) (SessionRow, error) {
	var se SessionRow
	err := s.pool.QueryRow(ctx, `
		SELECT se.id, u.id, u.name, r.name, u.active
		FROM sessions se
		JOIN users u ON u.id = se.user_id
		JOIN roles r ON r.id = u.role_id
		WHERE se.refresh_token_hash = $1
		  AND se.expires_at > now()
		  AND se.revoked_at IS NULL`, refreshTokenHash).
		Scan(&se.SessionID, &se.UserID, &se.Name, &se.Role, &se.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionRow{}, ErrInvalidSession
	}
	if err != nil {
		return SessionRow{}, err
	}
	return se, nil
}

// RevokeSessionByID revokes a session during refresh rotation. The RETURNING
// id scan is kept verbatim; a vanished row surfaces as a raw error, exactly
// as before.
func (s *pgxStore) RevokeSessionByID(ctx context.Context, sessionID uuid.UUID) error {
	var id uuid.UUID
	return s.pool.QueryRow(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE id = $1
		RETURNING id`, sessionID).Scan(&id)
}

// RevokeSessionByRefreshHash revokes the session a refresh token belongs to
// (logout). No matching session is a no-op, as before.
func (s *pgxStore) RevokeSessionByRefreshHash(ctx context.Context, refreshTokenHash string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL`, refreshTokenHash)
	return err
}

// SelectPermissionNamesForRole lists the permission names granted to a role.
// Scan errors skip a row and iteration errors are ignored — the original
// Permissions.Has loop verbatim, so the cache behaves identically.
func (s *pgxStore) SelectPermissionNamesForRole(ctx context.Context, role string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT perm.name
		FROM roles r
		JOIN role_permissions rp ON rp.role_id = r.id
		JOIN permissions perm ON perm.id = rp.permission_id
		WHERE r.name = $1`, role)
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
