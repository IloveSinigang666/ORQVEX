package audit

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Entry is one audit row.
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

// ChainStore is the tamper-evident audit chain data access surface. The lab
// runs it on Postgres (pgx_store.go); the desktop service implements it on
// SQLite. Both must produce byte-identical chain preimages - use Hash and
// HashTS, never hand-format timestamps.
type ChainStore interface {
	// Insert appends one entry, extending the chain atomically.
	Insert(ctx context.Context, actorID *uuid.UUID, actorName, action, target, ip string) error
	// List returns newest-first entries with optional filters + total count.
	List(ctx context.Context, action, actor string, limit, offset int) ([]Entry, int, error)
	// Verify walks the whole chain and recomputes every hash.
	Verify(ctx context.Context) (VerifyResult, error)
}

// HashTS renders a timestamp deterministically for the chain preimage.
// Postgres TIMESTAMPTZ stores microseconds while Go carries nanoseconds and
// RFC3339Nano trims trailing zeros - truncating to microseconds guarantees
// the preimage at insert time matches the preimage at verification time.
// SQLite stores the same fixed-width UTC text (Phase 1 port).
func HashTS(t time.Time) string {
	return t.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}

// VerifyChain recomputes every row hash and checks linkage. Store
// implementations fetch entries ascending (ORDER BY ts ASC, id ASC) and
// delegate here so the walk logic cannot drift between drivers.
func VerifyChain(entries []Entry) VerifyResult {
	res := VerifyResult{Valid: true}
	var expectedPrev string
	for i, e := range entries {
		res.Count++
		if i > 0 && e.PrevHash != expectedPrev {
			res.Valid = false
			res.BrokeAt = chainBreak(res.Count, e.ID, "prev_hash mismatch")
			break
		}
		want := Hash(e.PrevHash, HashTS(e.TS), e.ActorName, e.Action, e.Target, e.IP)
		if want != e.RowHash {
			res.Valid = false
			res.BrokeAt = chainBreak(res.Count, e.ID, "row_hash mismatch")
			break
		}
		expectedPrev = e.RowHash
	}
	res.LastHash = expectedPrev
	return res
}
