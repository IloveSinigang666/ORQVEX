package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"soar/backend/audit"
)

// AuditStore implements audit.ChainStore on SQLite.
//
// Postgres serialized chain extension with pg_advisory_xact_lock; the
// desktop equivalent is BEGIN IMMEDIATE — a write transaction that takes
// the database write lock before reading the previous hash, so two
// concurrent inserts can never interleave read-prev → write.
type AuditStore struct {
	db *sql.DB
}

var _ audit.ChainStore = (*AuditStore)(nil)

func NewAuditStore(db *sql.DB) *AuditStore { return &AuditStore{db: db} }

// Insert appends one entry, extending the chain atomically.
//
// Ordering note: the chain tip is read by rowid DESC — the true insertion
// order — and Verify walks rowid ASC. Timestamps alone cannot order the
// chain here because SQLite stores microseconds (fixed-width text) and
// concurrent inserts can tie; Postgres sidesteps ties via nanosecond
// storage, so this is a deliberate, documented divergence in mechanism
// (semantics identical: verify-walk order == tip-read order).
func (s *AuditStore) Insert(ctx context.Context, actorID *uuid.UUID, actorName, action, target, ip string) error {
	if actorName == "" {
		actorName = "system"
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("sqlite/audit: begin: %w", err)
	}
	rollback := func() { _, _ = conn.ExecContext(context.Background(), `ROLLBACK`) }

	var prev string
	err = conn.QueryRowContext(ctx,
		`SELECT row_hash FROM audit_logs ORDER BY rowid DESC LIMIT 1`).Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		rollback()
		return err
	}

	ts := time.Now().UTC()
	rowHash := audit.Hash(prev, audit.HashTS(ts), actorName, action, target, ip)

	_, err = conn.ExecContext(ctx, `
		INSERT INTO audit_logs (id, ts, actor_id, actor_name, action, target, ip, prev_hash, row_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uuidNew(), fmtTS(ts), actorID, actorName, action, target, ip, prev, rowHash)
	if err != nil {
		rollback()
		return err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("sqlite/audit: commit: %w", err)
	}
	return nil
}

// List returns newest-first entries with optional action/actor filters.
func (s *AuditStore) List(ctx context.Context, action, actor string, limit, offset int) ([]audit.Entry, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// count(*) OVER() window -> separate COUNT query (SQLite port).
	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE (? = '' OR action = ?)
		  AND (? = '' OR actor_name LIKE '%' || ? || '%')`,
		action, action, actor, actor).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, ts, actor_id, actor_name, action, target, ip, prev_hash, row_hash
		FROM audit_logs
		WHERE (? = '' OR action = ?)
		  AND (? = '' OR actor_name LIKE '%' || ? || '%')
		ORDER BY ts DESC, id DESC
		LIMIT ? OFFSET ?`,
		action, action, actor, actor, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var entries []audit.Entry
	for rows.Next() {
		var e audit.Entry
		var ts string
		var actorID sql.NullString
		if err := rows.Scan(&e.ID, &ts, &actorID, &e.ActorName, &e.Action, &e.Target, &e.IP, &e.PrevHash, &e.RowHash); err != nil {
			return nil, 0, err
		}
		e.TS, err = parseTS(ts)
		if err != nil {
			return nil, 0, err
		}
		if actorID.Valid && actorID.String != "" {
			id, err := uuid.Parse(actorID.String)
			if err != nil {
				return nil, 0, err
			}
			e.ActorID = &id
		}
		entries = append(entries, e)
	}
	return entries, total, rows.Err()
}

// Verify fetches the chain in insertion order (rowid ASC — must match the
// tip-read order in Insert) and delegates to the shared walk.
func (s *AuditStore) Verify(ctx context.Context) (audit.VerifyResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, ts, actor_name, action, target, ip, prev_hash, row_hash
		FROM audit_logs ORDER BY rowid ASC`)
	if err != nil {
		return audit.VerifyResult{}, err
	}
	defer rows.Close()

	var entries []audit.Entry
	for rows.Next() {
		var e audit.Entry
		var ts string
		if err := rows.Scan(&e.ID, &ts, &e.ActorName, &e.Action, &e.Target, &e.IP, &e.PrevHash, &e.RowHash); err != nil {
			return audit.VerifyResult{}, err
		}
		if e.TS, err = parseTS(ts); err != nil {
			return audit.VerifyResult{}, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return audit.VerifyResult{}, err
	}
	return audit.VerifyChain(entries), nil
}
