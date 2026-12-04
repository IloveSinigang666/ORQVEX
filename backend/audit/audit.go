// Package audit implements the tamper-evident audit chain.
//
// Each row stores prev_hash and row_hash where:
//
//	row_hash = SHA256(prev_hash | ts | actor | action | target | ip)
//
// Inserts serialize on a Postgres advisory lock so concurrent writers extend
// the same chain. The database trigger added in the migration makes UPDATE and
// DELETE physically impossible, and Verify walks the chain to detect tampering.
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

type Entry struct {
	ID        uuid.UUID
	TS        time.Time
	ActorID   *uuid.UUID
	ActorName string
	Action    string
	Target    string
	IP        string
	PrevHash  string
	RowHash   string
}

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Hash computes the chain hash for a row.
func Hash(prev, ts, actor, action, target, ip string) string {
	h := sha256.Sum256([]byte(prev + "|" + ts + "|" + actor + "|" + action + "|" + target + "|" + ip))
	return hex.EncodeToString(h[:])
}

// hashTS renders a timestamp deterministically for the chain preimage.
// Postgres TIMESTAMPTZ stores microseconds while Go carries nanoseconds and
// RFC3339Nano trims trailing zeros — truncating to microseconds guarantees the
// preimage at insert time matches the preimage at verification time.
func hashTS(t time.Time) string {
	return t.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}

// Insert appends an entry, extending the chain under an advisory lock.
func (s *Store) Insert(ctx context.Context, actorID *uuid.UUID, actorName, action, target, ip string) error {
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
	rowHash := Hash(prev, hashTS(ts), actorName, action, target, ip)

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
func (s *Store) List(ctx context.Context, action, actor string, limit, offset int) ([]Entry, int, error) {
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

// Verify walks the whole chain and recomputes every hash.
func (s *Store) Verify(ctx context.Context) (VerifyResult, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, ts, actor_name, action, target, ip, prev_hash, row_hash
		FROM audit_logs ORDER BY ts ASC, id ASC`)
	if err != nil {
		return VerifyResult{}, err
	}
	defer rows.Close()

	res := VerifyResult{Valid: true}
	var expectedPrev string
	first := true
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.TS, &e.ActorName, &e.Action, &e.Target, &e.IP, &e.PrevHash, &e.RowHash); err != nil {
			return VerifyResult{}, err
		}
		res.Count++
		if !first && e.PrevHash != expectedPrev {
			res.Valid = false
			res.BrokeAt = fmt.Sprintf("row %d (%s): prev_hash mismatch", res.Count, e.ID)
			break
		}
		want := Hash(e.PrevHash, hashTS(e.TS), e.ActorName, e.Action, e.Target, e.IP)
		if want != e.RowHash {
			res.Valid = false
			res.BrokeAt = fmt.Sprintf("row %d (%s): row_hash mismatch", res.Count, e.ID)
			break
		}
		expectedPrev = e.RowHash
		first = false
	}
	if err := rows.Err(); err != nil {
		return VerifyResult{}, err
	}
	res.LastHash = expectedPrev
	return res, nil
}
