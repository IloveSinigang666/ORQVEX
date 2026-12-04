package session

import (
	"log/slog"
	"strings"
	"testing"

	"soar/service/internal/store"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	db, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	m, err := New(store.NewKV(db))
	if err != nil {
		t.Fatalf("new session manager: %v", err)
	}
	return m
}

func TestMintAndVerify(t *testing.T) {
	m := newManager(t)
	tok, err := m.Mint()
	if err != nil {
		t.Fatal(err)
	}
	claims, err := m.Verify(tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Typ != "access" {
		t.Fatalf("typ = %q", claims.Typ)
	}
	if claims.UserID != m.Admin().ID || claims.Name != LocalAdminName || claims.Role != "admin" {
		t.Fatalf("claims mismatch: %+v", claims)
	}
	if claims.Subject != m.Admin().ID {
		t.Fatalf("sub mismatch: %q", claims.Subject)
	}
}

func TestVerifyRejectsTampered(t *testing.T) {
	m := newManager(t)
	tok, _ := m.Mint()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("unexpected token shape")
	}
	if _, err := m.Verify(parts[0] + "." + parts[1] + ".AAAA"); err == nil {
		t.Fatal("tampered signature accepted")
	}
}

func TestIdentityPersistsAcrossManagers(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	kv := store.NewKV(db)

	m1, err := New(kv)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := New(kv)
	if err != nil {
		t.Fatal(err)
	}
	if m1.Admin().ID != m2.Admin().ID {
		t.Fatal("admin id should persist across restarts")
	}
	// A token minted before "restart" still verifies after.
	tok, _ := m1.Mint()
	if _, err := m2.Verify(tok); err != nil {
		t.Fatalf("token should survive restart: %v", err)
	}
}
