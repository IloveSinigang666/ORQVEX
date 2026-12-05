// Playbook management: CRUD, version creation (compile + validate), stats.
// All SQL lives behind Store (pgx_store.go on Postgres); this file holds only
// business rules - graph validation/compilation, JSON marshaling and the
// success-rate math.
package playbooks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"soar/backend/engine"
	"soar/backend/nodes"
)

// GraphInput re-exported for handler ergonomics.
type GraphInput = engine.GraphInput

type Service struct {
	store    Store
	registry *nodes.Registry
}

func NewService(store Store, registry *nodes.Registry) *Service {
	return &Service{store: store, registry: registry}
}

type Summary struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Category      string     `json:"category"`
	Enabled       bool       `json:"enabled"`
	Version       int        `json:"version"`
	VersionCount  int        `json:"versionCount"`
	Runs          int        `json:"runs"`
	Completed     int        `json:"completed"`
	Failed        int        `json:"failed"`
	SuccessRate   float64    `json:"successRate"`
	AvgMs         *int       `json:"avgMs"`
	LastRun       *time.Time `json:"lastRun"`
}

type GraphNode struct {
	Key      string          `json:"key"`
	Type     string          `json:"type"`
	Label    string          `json:"label"`
	Config   json.RawMessage `json:"config"`
	Position struct {
		X float32 `json:"x"`
		Y float32 `json:"y"`
	} `json:"position"`
}

type GraphEdge struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Branch *string `json:"branch"`
}

func (s *Service) List(ctx context.Context) ([]Summary, error) {
	out, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Runs > 0 {
			out[i].SuccessRate = float64(out[i].Completed) / float64(out[i].Runs) * 100
		}
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Summary, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		if p.ID == id.String() {
			return &p, nil
		}
	}
	return nil, ErrNotFound
}

// GetGraph returns the current version's nodes/edges (for the builder + exports).
func (s *Service) GetGraph(ctx context.Context, id uuid.UUID) (*GraphInput, int, error) {
	return s.store.GetGraph(ctx, id)
}

// Create makes a new playbook with version 1 compiled from the graph.
func (s *Service) Create(ctx context.Context, name, description, category string, graph GraphInput, createdBy *uuid.UUID) (*Summary, error) {
	compiled, err := engine.ValidateAndCompile(s.registry, graph)
	if err != nil {
		return nil, err
	}
	id, err := s.store.Create(ctx, name, description, category, graph, createdBy, mustJSON(compiled))
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// AddVersion compiles and stores a new version, bumping current_version.
func (s *Service) AddVersion(ctx context.Context, playbookID uuid.UUID, graph GraphInput, createdBy *uuid.UUID) (int, error) {
	compiled, err := engine.ValidateAndCompile(s.registry, graph)
	if err != nil {
		return 0, err
	}
	compiled.VersionID = "" // set after insert
	version, err := s.store.AddVersion(ctx, playbookID, graph, createdBy, mustJSON(compiled))
	if err != nil {
		return 0, err
	}
	return version, nil
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func (s *Service) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	return s.store.SetEnabled(ctx, id, enabled)
}

// LatestVersion returns the newest version id for a playbook.
func (s *Service) LatestVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error) {
	return s.store.LatestVersion(ctx, playbookID)
}
