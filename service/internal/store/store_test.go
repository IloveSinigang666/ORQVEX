package store

import (
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func testDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func TestOpenAndMigrate(t *testing.T) {
	db, path := testDB(t)
	if err := Migrate(db, slog.Default()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Reopen + re-migrate must be a no-op (idempotency).
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()
	if err := Migrate(db2, slog.Default()); err != nil {
		t.Fatalf("re-migrate: %v", err)
	}
	var n int
	if err := db2.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 { // 0000_control + 0001..0005
		t.Fatalf("want 6 recorded migrations, got %d", n)
	}
}

func TestKVRoundTrip(t *testing.T) {
	db, _ := testDB(t)
	if err := Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	kv := NewKV(db)

	if _, ok, err := kv.Get("missing"); err != nil || ok {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	if err := kv.Set("secret", "abc"); err != nil {
		t.Fatal(err)
	}
	v, ok, err := kv.Get("secret")
	if err != nil || !ok || v != "abc" {
		t.Fatalf("get: v=%q ok=%v err=%v", v, ok, err)
	}
	if err := kv.Set("secret", "xyz"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := kv.Get("secret"); v != "xyz" {
		t.Fatalf("overwrite failed: %q", v)
	}
}

func TestKVGetOrCreate(t *testing.T) {
	db, _ := testDB(t)
	if err := Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	kv := NewKV(db)
	calls := 0
	gen := func() (string, error) { calls++; return "generated", nil }

	v1, err := kv.GetOrCreate("uid", gen)
	if err != nil || v1 != "generated" {
		t.Fatalf("first: %q %v", v1, err)
	}
	v2, err := kv.GetOrCreate("uid", gen)
	if err != nil || v2 != "generated" {
		t.Fatalf("second: %q %v", v2, err)
	}
	if calls != 1 {
		t.Fatalf("generator ran %d times, want 1", calls)
	}
}

func TestDataDirOverride(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	t.Setenv("SOAR_DATA_DIR", dir)
	got, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("DataDir = %q, want %q", got, dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("data dir not created: %v", err)
	}
}
