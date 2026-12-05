// Playbook data access. Store is the only way the service talks to the
// database: the lab runs it on Postgres (pgx_store.go); the desktop service
// implements it on SQLite. SQL text, scans, transactions and not-found
// mapping live behind this interface - business rules (validation, graph
// compilation, JSON marshaling, success-rate math) stay in service.go and are
// passed in as pre-marshaled compiled JSON.
package playbooks

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// ErrNotFound is returned when a playbook (or any of its versions) is missing.
var ErrNotFound = errors.New("playbook not found")

// Store is the playbook data access surface. One method per SQL statement
// site; operations that used to run inside a Service-managed transaction own
// the whole transaction now. (Service.Get has no SQL of its own - it filters
// List - so it is not part of the store.)
type Store interface {
	// List returns all playbooks ordered by name with version/run stats.
	// SuccessRate is left zero: the service computes it from Runs/Completed.
	List(ctx context.Context) ([]Summary, error)
	// GetGraph returns the current version's nodes/edges plus its version
	// number; ErrNotFound when the playbook has no versions.
	GetGraph(ctx context.Context, id uuid.UUID) (*GraphInput, int, error)
	// Create inserts a playbook with version 1 plus its nodes/edges,
	// atomically. compiledJSON is the service-marshaled compiled graph.
	// Returns the new playbook id.
	Create(ctx context.Context, name, description, category string, graph GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (uuid.UUID, error)
	// AddVersion stores a new version plus its nodes/edges and bumps
	// current_version, atomically. compiledJSON is the service-marshaled
	// compiled graph. Returns the new version number; ErrNotFound when the
	// playbook does not exist.
	AddVersion(ctx context.Context, playbookID uuid.UUID, graph GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (int, error)
	// SetEnabled flips a playbook's enabled flag; ErrNotFound when missing.
	SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error
	// LatestVersion returns the newest version id; ErrNotFound when none.
	LatestVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error)
}

// EmptyIfNil substitutes an empty JSON object for a missing node config so
// the JSONB column never stores NULL. Driver-independent: every store
// implementation applies it to node configs before binding.
func EmptyIfNil(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}
