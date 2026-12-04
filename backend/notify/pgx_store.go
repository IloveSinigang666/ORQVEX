package notify

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of Store.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewPGXStore returns the Postgres-backed notification-channel store.
func NewPGXStore(pool *pgxpool.Pool) *pgxStore { return &pgxStore{pool: pool} }

var _ Store = (*pgxStore)(nil)

// List returns all channels, newest first. created_at is cast to text so the
// DTO keeps its string shape.
func (s *pgxStore) List(ctx context.Context) ([]Channel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, kind, target_url, min_severity, enabled, created_at::text
		FROM notification_channels ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Create inserts a channel and returns the stored row.
func (s *pgxStore) Create(ctx context.Context, name, kind, targetURL, minSeverity string) (Channel, error) {
	var c Channel
	err := s.pool.QueryRow(ctx, `
		INSERT INTO notification_channels (name, kind, target_url, min_severity)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, kind, target_url, min_severity, enabled, created_at::text`,
		name, kind, targetURL, minSeverity).
		Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt)
	return c, err
}

// Get fetches one channel (used by the API test-fire).
func (s *pgxStore) Get(ctx context.Context, id string) (Channel, error) {
	var c Channel
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, kind, target_url, min_severity, enabled, created_at::text
		FROM notification_channels WHERE id = $1`, id).
		Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	return c, err
}

// Delete removes a channel and returns rows affected.
func (s *pgxStore) Delete(ctx context.Context, id string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM notification_channels WHERE id = $1`, id)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// SetEnabled flips a channel's enabled flag and returns rows affected.
func (s *pgxStore) SetEnabled(ctx context.Context, id string, enabled bool) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE notification_channels SET enabled = $2 WHERE id = $1`, id, enabled)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
