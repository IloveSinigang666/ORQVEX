package store

import (
	"log/slog"
	"strings"
	"testing"
)

// TestAuditImmutabilityTrigger proves the SQLite port preserved the
// DB-level tamper rejection from the Postgres trigger: UPDATE and DELETE
// on audit_logs must be physically rejected.
func TestAuditImmutabilityTrigger(t *testing.T) {
	db, _ := testDB(t)
	if err := Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit_logs (id, ts, action, prev_hash, row_hash) VALUES ('a', '2026-01-01T00:00:00.000000Z', 'test', '', 'deadbeef')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE audit_logs SET action = 'tampered'`); err == nil {
		t.Fatal("UPDATE on audit_logs must be rejected by trigger")
	} else if !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("unexpected rejection reason: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM audit_logs`); err == nil {
		t.Fatal("DELETE on audit_logs must be rejected by trigger")
	}
}

// TestCountersSeed checks the incident ref counter seeded at 99 (first
// increment yields 100, matching the Postgres sequence START 100).
func TestCountersSeed(t *testing.T) {
	db, _ := testDB(t)
	if err := Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := db.QueryRow(`SELECT value FROM counters WHERE key = 'incident_ref_seq'`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != 99 {
		t.Fatalf("counter seed = %d, want 99", v)
	}
}
