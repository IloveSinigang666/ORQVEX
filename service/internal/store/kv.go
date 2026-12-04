package store

import (
	"database/sql"
	"fmt"
	"time"
)

// KV is a tiny persistent key/value store for service state.
type KV struct{ db *sql.DB }

func NewKV(db *sql.DB) *KV { return &KV{db: db} }

// Get returns (value, true) or ("", false) when unset.
func (k *KV) Get(key string) (string, bool, error) {
	var v string
	err := k.db.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: kv get %s: %w", key, err)
	}
	return v, true, nil
}

// Set inserts or updates a key.
func (k *KV) Set(key, value string) error {
	_, err := k.db.Exec(`
		INSERT INTO kv (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: kv set %s: %w", key, err)
	}
	return nil
}

// GetOrCreate returns the stored value, generating and persisting a new one
// when the key is unset (JWT secret, admin user id, ...).
func (k *KV) GetOrCreate(key string, generate func() (string, error)) (string, error) {
	v, ok, err := k.Get(key)
	if err != nil {
		return "", err
	}
	if ok {
		return v, nil
	}
	v, err = generate()
	if err != nil {
		return "", err
	}
	if err := k.Set(key, v); err != nil {
		return "", err
	}
	return v, nil
}
