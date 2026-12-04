package sqlite

import (
	"encoding/json"
	"testing"

	"soar/service/internal/store"
)

// Regression (mission quality rule: "Go 1.27 + SQLite: TEXT into
// json.RawMessage fails — CAST AS BLOB"): on Go 1.27 encoding/json.RawMessage
// is jsontext.Value, which database/sql cannot scan a TEXT string into.
// Every json.RawMessage read must CAST AS BLOB.
func TestScanRawMessageRequiresBlobCast(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/p.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (vars TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO t (vars) VALUES ('{"a":1}')`); err != nil {
		t.Fatal(err)
	}

	var v json.RawMessage
	if err := db.QueryRow(`SELECT vars FROM t`).Scan(&v); err == nil {
		t.Fatal("TEXT into json.RawMessage unexpectedly succeeded — revisit this test")
	}

	if err := db.QueryRow(`SELECT CAST(vars AS BLOB) FROM t`).Scan(&v); err != nil {
		t.Fatalf("CAST AS BLOB into json.RawMessage: %v", err)
	}
	if string(v) != `{"a":1}` {
		t.Fatalf("value mismatch: %s", v)
	}
}
