package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"soar/backend/playbooks"
)

// PlaybookStore implements playbooks.Store on SQLite.
type PlaybookStore struct {
	db *sql.DB
}

var _ playbooks.Store = (*PlaybookStore)(nil)

func NewPlaybookStore(db *sql.DB) *PlaybookStore { return &PlaybookStore{db: db} }

// List returns all playbooks with version/run stats.
func (s *PlaybookStore) List(ctx context.Context) ([]playbooks.Summary, error) {
	rows, err := s.db.QueryContext(ctx, `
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

	out := []playbooks.Summary{}
	for rows.Next() {
		var sum playbooks.Summary
		var id, enabled string
		var avg sql.NullFloat64
		var lastRun sql.NullString
		if err := rows.Scan(&id, &sum.Name, &sum.Description, &sum.Category, &enabled, &sum.Version,
			&sum.VersionCount, &sum.Runs, &sum.Completed, &sum.Failed, &avg, &lastRun); err != nil {
			return nil, err
		}
		if sum.ID = id; id != "" {
			if _, err := uuid.Parse(id); err != nil {
				return nil, fmt.Errorf("sqlite/playbooks: bad id %q: %w", id, err)
			}
		}
		sum.Enabled = enabled == "1"
		if avg.Valid {
			ms := int(avg.Float64)
			sum.AvgMs = &ms
		}
		if lastRun.Valid && lastRun.String != "" {
			if t, err := parseTS(lastRun.String); err == nil {
				sum.LastRun = &t
			}
		}
		out = append(out, sum)
	}
	return out, rows.Err()
}

// GetGraph returns the current version's nodes/edges (builder + exports).
func (s *PlaybookStore) GetGraph(ctx context.Context, id uuid.UUID) (*playbooks.GraphInput, int, error) {
	var versionID string
	var version int
	err := s.db.QueryRowContext(ctx, `
		SELECT pv.id, pv.version FROM playbook_versions pv
		JOIN playbooks p ON p.id = pv.playbook_id
		WHERE p.id = ? ORDER BY pv.version DESC LIMIT 1`, id.String()).Scan(&versionID, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, playbooks.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}

	in := &playbooks.GraphInput{}
	nrows, err := s.db.QueryContext(ctx, `
		SELECT node_key, type, label, config, COALESCE(position_x, 0), COALESCE(position_y, 0)
		FROM workflow_nodes WHERE version_id = ? ORDER BY node_key`, versionID)
	if err != nil {
		return nil, 0, err
	}
	defer nrows.Close()
	for nrows.Next() {
		var n playbooks.GraphNode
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

	erows, err := s.db.QueryContext(ctx, `
		SELECT source_key, target_key, branch FROM workflow_edges WHERE version_id = ?`, versionID)
	if err != nil {
		return nil, 0, err
	}
	defer erows.Close()
	for erows.Next() {
		var e playbooks.GraphEdge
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
func (s *PlaybookStore) Create(ctx context.Context, name, description, category string, graph playbooks.GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (uuid.UUID, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	id := uuidNew()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO playbooks (id, name, description, category, current_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)`, id, name, description, category, nowTS(), nowTS()); err != nil {
		return uuid.Nil, err
	}
	if err := s.persistVersion(ctx, tx, id, 1, graph, createdBy, compiledJSON); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// AddVersion stores a new version, bumping current_version.
func (s *PlaybookStore) AddVersion(ctx context.Context, playbookID uuid.UUID, graph playbooks.GraphInput, createdBy *uuid.UUID, compiledJSON []byte) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var version int
	err = tx.QueryRowContext(ctx, `
		UPDATE playbooks SET current_version = current_version + 1, updated_at = ?
		WHERE id = ? RETURNING current_version`, nowTS(), playbookID.String()).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, playbooks.ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	if err := s.persistVersion(ctx, tx, playbookID.String(), version, graph, createdBy, compiledJSON); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return version, nil
}

// persistVersion inserts one playbook version row plus its nodes/edges inside
// an open transaction.
func (s *PlaybookStore) persistVersion(ctx context.Context, tx *sql.Tx, playbookID string, version int, graph playbooks.GraphInput, createdBy *uuid.UUID, compiledJSON []byte) error {
	versionID := uuidNew()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO playbook_versions (id, playbook_id, version, compiled, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, versionID, playbookID, version, compiledJSON, createdBy, nowTS()); err != nil {
		return err
	}
	return s.persistNodesEdges(ctx, tx, versionID, graph)
}

func (s *PlaybookStore) persistNodesEdges(ctx context.Context, tx *sql.Tx, versionID string, graph playbooks.GraphInput) error {
	for _, n := range graph.Nodes {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_nodes (id, version_id, node_key, type, label, config, position_x, position_y)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			uuidNew(), versionID, n.Key, n.Type, n.Label, playbooks.EmptyIfNil(n.Config), n.Position.X, n.Position.Y); err != nil {
			return err
		}
	}
	for _, e := range graph.Edges {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_edges (id, version_id, source_key, target_key, branch)
			VALUES (?, ?, ?, ?, ?)`, uuidNew(), versionID, e.Source, e.Target, e.Branch); err != nil {
			return err
		}
	}
	return nil
}

func (s *PlaybookStore) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE playbooks SET enabled = ?, updated_at = ? WHERE id = ?`, boolInt(enabled), nowTS(), id.String())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return playbooks.ErrNotFound
	}
	return nil
}

// LatestVersion returns the newest version id for a playbook.
func (s *PlaybookStore) LatestVersion(ctx context.Context, playbookID uuid.UUID) (uuid.UUID, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM playbook_versions WHERE playbook_id = ? ORDER BY version DESC LIMIT 1`,
		playbookID.String()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, playbooks.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}
