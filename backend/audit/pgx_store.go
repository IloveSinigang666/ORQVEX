package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of ChainStore.
type pgxStore struct {
	pool *pgxpool.Pool
}

// New returns the Postgres-backed audit chain store.
func New(pool *pgxpool.Pool) ChainStore { return &pgxStore{pool: pool} }

var _ ChainStore = (*pgxStore)(nil)

// Hash computes the chain hash for a row.
func Hash(prev, ts, actor, action, target, ip string) string {
	h := sha256.Sum256([]byte(prev + "|" + ts + "|" + actor + "|" + action + "|" + target + "|" + ip))
	return hex.EncodeToString(h[:])
}

// Insert appends an entry, extending the chain under an advisory lock.
func (s *pgxStore) Insert(ctx context.Context, actorID *uuid.UUID, actorName, action, target, ip string) error {
	if actorName == "" {
		actorName = "system"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize chain extension across all writers.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(918273645)`); err != nil {
		return err
	}

	var prev string
	err = tx.QueryRow(ctx,
		`SELECT row_hash FROM audit_logs ORDER BY ts DESC, id DESC LIMIT 1`).Scan(&prev)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	ts := time.Now().UTC()
	rowHash := Hash(prev, HashTS(ts), actorName, action, target, ip)

	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (ts, actor_id, actor_name, action, target, ip, prev_hash, row_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		ts, actorID, actorName, action, target, ip, prev, rowHash)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// List returns newest-first entries with optional action/actor filters.
func (s *pgxStore) List(ctx context.Context, action, actor string, limit, offset int) ([]Entry, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, actor_id, actor_name, action, target, ip, prev_hash, row_hash, count(*) OVER()
		FROM audit_logs
		WHERE ($1 = '' OR action = $1)
		  AND ($2 = '' OR actor_name ILIKE '%' || $2 || '%')
		ORDER BY ts DESC, id DESC
		LIMIT $3 OFFSET $4`,
		action, actor, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var entries []Entry
	total := 0
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.TS, &e.ActorID, &e.ActorName, &e.Action, &e.Target, &e.IP, &e.PrevHash, &e.RowHash, &total); err != nil {
			return nil, 0, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// VerifyResult reports chain integrity.
type VerifyResult struct {
	Valid    bool   `json:"valid"`
	Count    int    `json:"count"`
	BrokeAt  string `json:"brokeAt,omitempty"`
	LastHash string `json:"lastHash"`
}

// Verify fetches the chain ascending and delegates the walk to VerifyChain.
func (s *pgxStore) Verify(ctx context.Context) (VerifyResult, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, actor_name, action, target, ip, prev_hash, row_hash
		FROM audit_logs ORDER BY ts ASC, id ASC`)
	if err != nil {
		return VerifyResult{}, err
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.TS, &e.ActorName, &e.Action, &e.Target, &e.IP, &e.PrevHash, &e.RowHash); err != nil {
			return VerifyResult{}, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return VerifyResult{}, err
	}
	return VerifyChain(entries), nil
}

func chainBreak(count int, id uuid.UUID, reason string) string {
	return fmt.Sprintf("row %d (%s): %s", count, id, reason)
}
