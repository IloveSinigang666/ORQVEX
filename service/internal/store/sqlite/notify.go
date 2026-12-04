package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"soar/backend/notify"
)

// NotifyStore implements notify.Store on SQLite.
type NotifyStore struct {
	db *sql.DB
}

var _ notify.Store = (*NotifyStore)(nil)

func NewNotifyStore(db *sql.DB) *NotifyStore { return &NotifyStore{db: db} }

const channelCols = `id, name, kind, target_url, min_severity, enabled, created_at`

func scanChannel(scan func(dest ...any) error) (notify.Channel, error) {
	var c notify.Channel
	var enabled int
	if err := scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &enabled, &c.CreatedAt); err != nil {
		return c, err
	}
	c.Enabled = enabled == 1
	return c, nil
}

// List returns all channels, newest first. created_at keeps the DTO's string
// shape — SQLite stores the fixed-width text directly (the ::text cast is
// unnecessary here).
func (s *NotifyStore) List(ctx context.Context) ([]notify.Channel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+channelCols+` FROM notification_channels ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []notify.Channel{}
	for rows.Next() {
		c, err := scanChannel(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Create inserts a channel and returns the stored row.
func (s *NotifyStore) Create(ctx context.Context, name, kind, targetURL, minSeverity string) (notify.Channel, error) {
	id := uuidNew()
	createdAt := nowTS()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_channels (id, name, kind, target_url, min_severity, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)`, id, name, kind, targetURL, minSeverity, createdAt); err != nil {
		return notify.Channel{}, err
	}
	return s.Get(ctx, id)
}

// Get fetches one channel (used by the API test-fire).
func (s *NotifyStore) Get(ctx context.Context, id string) (notify.Channel, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+channelCols+` FROM notification_channels WHERE id = ?`, id)
	c, err := scanChannel(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return notify.Channel{}, notify.ErrNotFound
	}
	return c, err
}

// Delete removes a channel and returns rows affected.
func (s *NotifyStore) Delete(ctx context.Context, id string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetEnabled flips a channel's enabled flag and returns rows affected.
func (s *NotifyStore) SetEnabled(ctx context.Context, id string, enabled bool) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE notification_channels SET enabled = ? WHERE id = ?`, boolInt(enabled), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
