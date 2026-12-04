package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"

	"soar/backend/nodes"
)

// NotificationsStore implements nodes.NotificationsStore on SQLite
// (notify.in_app node writes).
type NotificationsStore struct {
	db *sql.DB
}

var _ nodes.NotificationsStore = (*NotificationsStore)(nil)

func NewNotificationsStore(db *sql.DB) *NotificationsStore { return &NotificationsStore{db: db} }

// Insert queues one notification for a role target.
func (s *NotificationsStore) Insert(ctx context.Context, roleTarget, title, body string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO notifications (id, role_target, title, body, kind, created_at)
		VALUES (?, ?, ?, ?, 'system', ?)`, uuidNew(), roleTarget, title, body, nowTS())
	return err
}

// SimActionsStore implements nodes.SimActionsStore on SQLite
// (response.block_ip / response.isolate_host node writes).
type SimActionsStore struct {
	db *sql.DB
}

var _ nodes.SimActionsStore = (*SimActionsStore)(nil)

func NewSimActionsStore(db *sql.DB) *SimActionsStore { return &SimActionsStore{db: db} }

// Insert records one simulated action row.
func (s *SimActionsStore) Insert(ctx context.Context, executionID uuid.UUID, nodeKey, action string, params map[string]any) error {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		paramsJSON = []byte("{}")
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO simulated_actions (id, execution_id, node_key, action, params, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		uuidNew(), executionID.String(), nodeKey, action, string(paramsJSON), nowTS())
	return err
}
