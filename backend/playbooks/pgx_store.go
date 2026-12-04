package playbooks

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of Store.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewPGXStore returns the Postgres-backed playbook store.
func NewPGXStore(pool *pgxpool.Pool) *pgxStore { return &pgxStore{pool: pool} }

var _ Store = (*pgxStore)(nil)

// List returns all playbooks with version/run stats.
func (s *pgxStore) List(ctx context.Context) ([]Summary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.description, p.category, p.enabled, p.current_version,
			(SELECT count(*) FROM playbook_versions pv WHERE pv.playbook_id = p.id),
			(SELECT count(*) FROM executions e WHERE e.playbook_id = p.id),
			(SELECT count(*) FROM executions e WHERE e.playbook_id = p.id AND e.status = 'completed'),
			(SELECT count(*) FROM executions e WHERE e.playbook_id = p.id AND e.status IN ('failed','timed_out')),
			(SELECT avg(e.duration_ms) FROM executions e WHERE e.playbook_id = p.id AND e.duration_ms IS NOT NULL),
			(SELECT max(e.started_at) FROM executions e WHERE e.playbook_id = p.id)
		FROM playbooks p
		ORDER BY p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Summary{}
	for rows.Next() {
		var s Summary
		var avg *float64
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.Category, &s.Enabled, &s.Version,
			&s.VersionCount, &s.Runs, &s.Completed, &s.Failed, &avg, &s.LastRun); err != nil {
			return nil, err
		}
		if avg != nil {
			ms := int(*avg)
			s.AvgMs = &ms
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetGraph returns the current version's nodes/edges (for the builder + exports).
func (s *pgxStore) GetGraph(ctx context.Context, id uuid.UUID) (*GraphInput, int, error) {
	var versionID uuid.UUID
	var version int
	err := s.pool.QueryRow(ctx, `
		SELECT pv.id, pv.version FROM playbook_versions pv
		JOIN playbooks p ON p.id = pv.playbook_id
		WHERE p.id = $1 ORDER BY pv.version DESC LIMIT 1`, id).Scan(&versionID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}

	in := &GraphInput{}
	nrows, err := s.pool.Query(ctx, `
		SELECT node_key, type, label, config, COALESCE(position_x, 0), COALESCE(position_y, 0)
		FROM workflow_nodes WHERE version_id = $1 ORDER BY node_key`, versionID)
	if err != nil {
		return nil, 0, err
	}
	defer nrows.Close()
	for nrows.Next() {
		var n GraphNode
		if err := nrows.Scan(&n.Key, &n.Type, &n.Label, &n.Config, &n.Position.X, &n.Position.Y); err != nil {
			return nil, 0, err
		}
		in.Nodes = append(in.Nodes, struct {
			Key      string          `json:"key"`
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Config   json.RawMessage `json:"config"`
			Position struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			} `json:"position"`
		}{n.Key, n.Type, n.Label, n.Config, n.Position})
	}
	if err := nrows.Err(); err != nil {
		return nil, 0, err
	}

	erows, err := s.pool.Query(ctx, `
		SELECT source_key, target_key, branch FROM workflow_edges WHERE version_id = $1`, versionID)
	if err != nil {
		return nil, 0, err
	}
	defer erows.Close()
	for erows.Next() {
		var e GraphEdge
		if err := erows.Scan(&e.Source, &e.Target, &e.Branch); err != nil {
			return nil, 0, err
		}
		in.Edges = append(in.Edges, struct {
			Source string  `json:"source"`
			Target string  `json:"target"`
			Branch *string `json:"branch"`
		}{e.Source, e.Target, e.Branch})
	}
	return in, version, erows.Err()
}

// Create makes a new playbook with version 1.
func (s *pgxStore) Create(ctx context.Context, name, description, category string, graph GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO playbooks (name, description, category, current_version)
		VALUES ($1, $2, $3, 1) RETURNING id`, name, description, category).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.persistVersion(ctx, tx, id, 1, graph, createdBy, compiledJSON); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// AddVersion stores a new version, bumping current_version.
func (s *pgxStore) AddVersion(ctx context.Context, playbookID uuid.UUID, graph GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var version int
	err = tx.QueryRow(ctx, `
		UPDATE playbooks SET current_version = current_version + 1, updated_at = now()
		WHERE id = $1 RETURNING current_version`, playbookID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO playbook_versions (playbook_id, version, compiled, created_by)
		VALUES ($1, $2, $3, $4) RETURNING id`,
		playbookID, version, compiledJSON, createdBy).Scan(&versionID)
	if err != nil {
		return 0, err
	}
	if err := s.persistNodesEdges(ctx, tx, versionID, graph); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return version, nil
}

// persistVersion inserts one playbook version row plus its nodes/edges inside
// an open transaction.
func (s *pgxStore) persistVersion(ctx context.Context, tx pgx.Tx, playbookID uuid.UUID, version int, graph GraphInput, createdBy *uuid.UUID, compiledJSON []byte) error {
	var versionID uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO playbook_versions (playbook_id, version, compiled, created_by)
		VALUES ($1, $2, $3, $4) RETURNING id`, playbookID, version, compiledJSON, createdBy).Scan(&versionID)
	if err != nil {
		return err
	}
	return s.persistNodesEdges(ctx, tx, versionID, graph)
}

func (s *pgxStore) persistNodesEdges(ctx context.Context, tx pgx.Tx, versionID uuid.UUID, graph GraphInput) error {
	for _, n := range graph.Nodes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_nodes (version_id, node_key, type, label, config, position_x, position_y)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			versionID, n.Key, n.Type, n.Label, EmptyIfNil(n.Config), n.Position.X, n.Position.Y); err != nil {
			return err
		}
	}
	for _, e := range graph.Edges {
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_edges (version_id, source_key, target_key, branch)
			VALUES ($1, $2, $3, $4)`, versionID, e.Source, e.Target, e.Branch); err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE playbooks SET enabled = $2, updated_at = now() WHERE id = $1`, id, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// LatestVersion returns the newest version id for a playbook.
func (s *pgxStore) LatestVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM playbook_versions WHERE playbook_id = $1 ORDER BY version DESC LIMIT 1`,
		playbookID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return id, err
}
