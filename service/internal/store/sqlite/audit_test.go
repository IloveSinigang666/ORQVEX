package sqlite

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"testing"

	"soar/service/internal/store"
)

func testDBFull(t *testing.T) (*sql.DB, func()) {
	t.Helper()
	db, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	return db, func() { _ = db.Close() }
}

func TestAuditChainOnSQLite(t *testing.T) {
	db, done := testDBFull(t)
	defer done()

	s := NewAuditStore(db)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if err := s.Insert(ctx, nil, "tester", "test.action", "target-1", "127.0.0.1"); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	res, err := s.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Count != 5 {
		t.Fatalf("verify = %+v", res)
	}
	if res.LastHash == "" {
		t.Fatal("last hash empty")
	}

	entries, total, err := s.List(ctx, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 5 || len(entries) != 5 {
		t.Fatalf("list = %d entries, total %d", len(entries), total)
	}
	// Newest first.
	if !entries[0].TS.After(entries[4].TS) && entries[0].TS != entries[4].TS {
		t.Fatalf("list not newest-first: %v vs %v", entries[0].TS, entries[4].TS)
	}

	// Filtered list.
	entries, total, err = s.List(ctx, "test.action", "tester", 10, 0)
	if err != nil || total != 5 {
		t.Fatalf("filtered list: total=%d err=%v", total, err)
	}
	_, total, err = s.List(ctx, "nope", "", 10, 0)
	if err != nil || total != 0 {
		t.Fatalf("no-match list: total=%d err=%v", total, err)
	}
}

func TestAuditChainConcurrentInserts(t *testing.T) {
	db, done := testDBFull(t)
	defer done()

	s := NewAuditStore(db)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Insert(context.Background(), nil, "conc", "test.concurrent", "", ""); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent insert failed: %v", err)
	}

	res, err := s.Verify(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Count != 8 {
		t.Fatalf("verify after concurrency = %+v", res)
	}
}
