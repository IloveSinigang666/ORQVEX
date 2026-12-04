// Vault crypto: AES-256-GCM envelope encryption for stored credentials.
// The master key comes from SOAR_MASTER_KEY (hex, 32 bytes) or a generated
// dev keyfile. Secrets are never logged or returned by the API — only masks.
package integrations

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MasterKey resolves the 32-byte AES key: env var first, then a dev keyfile
// (created on first use so restarts can still decrypt).
func MasterKey() ([]byte, error) {
	if env := os.Getenv("SOAR_MASTER_KEY"); env != "" {
		key, err := hex.DecodeString(strings.TrimSpace(env))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("SOAR_MASTER_KEY must be 64 hex chars (32 bytes)")
		}
		return key, nil
	}
	// Dev fallback: persisted keyfile.
	path := filepath.Join(".masterkey")
	if b, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err == nil && len(key) == 32 {
			return key, nil
		}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func Encrypt(plaintext string) (ciphertext, nonce []byte, err error) {
	key, err := MasterKey()
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	n := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, nil, err
	}
	ct := gcm.Seal(nil, n, []byte(plaintext), nil)
	return ct, n, nil
}

func Decrypt(ciphertext, nonce []byte) (string, error) {
	key, err := MasterKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", errors.New("decrypt failed (wrong master key?)")
	}
	return string(plain), nil
}

// Mask derives the display form: "....last4".
func Mask(secret string) string {
	if len(secret) <= 4 {
		return "****"
	}
	return "......" + secret[len(secret)-4:]
}
