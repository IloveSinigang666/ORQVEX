// Node storage contracts: narrow interfaces for the direct DB writes nodes
// perform. Postgres lives in pgx_store.go; the desktop service implements the
// same methods on SQLite.
package nodes

import (
	"context"

	"github.com/google/uuid"
)

// NotificationsStore queues in-app notifications (notify.in_app node).
type NotificationsStore interface {
	// Insert queues one notification for a role target.
	Insert(ctx context.Context, roleTarget, title, body string) error
}

// SimActionsStore records simulated response actions for the run trail
// (response.block_ip / response.isolate_host nodes).
type SimActionsStore interface {
	// Insert records one simulated action row.
	Insert(ctx context.Context, executionID uuid.UUID, nodeKey, action string, params map[string]any) error
}
