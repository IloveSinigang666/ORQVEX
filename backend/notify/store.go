package notify

import (
	"context"
	"errors"
)

// ErrNotFound is returned when a notification channel does not exist.
var ErrNotFound = errors.New("not found")

// Store is the notification-channel persistence surface. The lab runs it on
// Postgres (pgx_store.go); the desktop service implements it on SQLite.
// Dispatch/test delivery logic lives in the Service.
type Store interface {
	// List returns all channels, newest first.
	List(ctx context.Context) ([]Channel, error)
	// Create inserts a channel and returns the stored row.
	Create(ctx context.Context, name, kind, targetURL, minSeverity string) (Channel, error)
	// Get fetches one channel; returns ErrNotFound when absent.
	Get(ctx context.Context, id string) (Channel, error)
	// Delete removes a channel and returns rows affected (0 = absent).
	Delete(ctx context.Context, id string) (int64, error)
	// SetEnabled flips a channel's enabled flag and returns rows affected
	// (0 = absent).
	SetEnabled(ctx context.Context, id string, enabled bool) (int64, error)
}
