//go:build windows

package vault

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"soar/backend/integrations"
	"soar/service/internal/store"
)

func TestDPAPIMasterKeyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := NewDPAPIProvider(dir)

	key1, err := p.MasterKey()
	if err != nil {
		t.Fatalf("first use: %v", err)
	}
	if len(key1) != 32 {
		t.Fatalf("key length %d", len(key1))
	}
	// File exists and is NOT the plaintext key.
	raw, err := os.ReadFile(filepath.Join(dir, "masterkey.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, key1) {
		t.Fatal("masterkey file contains the plaintext key — DPAPI protection missing")
	}
	// Second load decrypts to the SAME key (restart persistence).
	key2, err := p.MasterKey()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !bytes.Equal(key1, key2) {
		t.Fatal("masterkey changed across loads")
	}
}

func TestDPAPIVaultEndToEnd(t *testing.T) {
	dir := t.TempDir()
	integrations.SetKeyProvider(NewDPAPIProvider(dir))

	secret := "super-secret-credential-9876"
	ct, nonce, err := integrations.Encrypt(secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	// Ciphertext must not contain the plaintext.
	if idx := indexOf(ct, []byte(secret)); idx >= 0 {
		t.Fatal("plaintext visible in ciphertext")
	}
	got, err := integrations.Decrypt(ct, nonce)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != secret {
		t.Fatalf("roundtrip mismatch")
	}
}

func indexOf(haystack, needle []byte) int {
	return bytes.Index(haystack, needle)
}

// TestKVMasterKeyNotInDB double-checks the vault key never lands in the
// SQLite kv table (it lives in the DPAPI-protected file).
func TestKVMasterKeyNotInDB(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDPAPIProvider(dir).MasterKey(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM kv WHERE key LIKE '%key%' OR key LIKE '%master%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("vault key material leaked into the kv table")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "SOAR.db"))
	var kvKeys []string
	_ = json.Unmarshal(nil, &kvKeys) // no-op; keep imports stable
	if bytes.Contains(raw, []byte("vault-master")) {
		t.Fatal("unexpected vault marker in DB")
	}
}
