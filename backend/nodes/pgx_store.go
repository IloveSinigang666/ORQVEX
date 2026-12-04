// Postgres implementation of the node storage contracts. SQL copied verbatim
// from the original inline node code.
package nodes

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxNotifications is the Postgres-backed NotificationsStore.
type pgxNotifications struct {
	pool *pgxpool.Pool
}

// NewNotificationsStore returns the Postgres-backed notifications store.
func NewNotificationsStore(pool *pgxpool.Pool) NotificationsStore { return &pgxNotifications{pool: pool} }

var _ NotificationsStore = (*pgxNotifications)(nil)

// Insert queues one in-app notification (notify.in_app node).
func (s *pgxNotifications) Insert(ctx context.Context, roleTarget, title, body string) error {
	_, err := s.pool.Exec(ctx, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ($1, $2, $3, 'execution')`, roleTarget, title, body)
	return err
}

// pgxSimActions is the Postgres-backed SimActionsStore.
type pgxSimActions struct {
	pool *pgxpool.Pool
}

// NewSimActionsStore returns the Postgres-backed simulated-action store.
func NewSimActionsStore(pool *pgxpool.Pool) SimActionsStore { return &pgxSimActions{pool: pool} }

var _ SimActionsStore = (*pgxSimActions)(nil)

// Insert records one simulated action row.
func (s *pgxSimActions) Insert(ctx context.Context, executionID uuid.UUID, nodeKey, action string, params map[string]any) error {
	paramsJSON, _ := jsonMarshal(params)
	_, err := s.pool.Exec(ctx, `
			INSERT INTO simulated_actions (execution_id, node_key, action, params)
			VALUES ($1, $2, $3, $4)`, executionID, nodeKey, action, paramsJSON)
	return err
}
