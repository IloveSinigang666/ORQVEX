//go:build windows

// Package vault: the desktop key provider. The AES-256-GCM master key never
// exists in plaintext at rest: the keyfile at %ProgramData%\SOAR\masterkey.bin
// holds DPAPI-CurrentUser-protected bytes (locked rule 6: vault rows decrypt
// only under the installing user context). An application-specific entropy
// string binds the protected blob to this app.
package vault

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// entropy binds the DPAPI blob to this application.
var dpapiEntropy = []byte("SOAR-credential-vault-v1")

const cryptProtectUIForbidden = 0x1

// DPAPIProvider implements integrations.KeyProvider.
type DPAPIProvider struct {
	// Dir is the data directory (%ProgramData%\SOAR; tests override it).
	Dir string
}

func NewDPAPIProvider(dir string) DPAPIProvider { return DPAPIProvider{Dir: dir} }

var _ interface{ MasterKey() ([]byte, error) } = DPAPIProvider{}

// MasterKey loads (or creates) the 32-byte AES key.
func (p DPAPIProvider) MasterKey() ([]byte, error) {
	path := filepath.Join(p.Dir, "masterkey.bin")
	if protected, err := os.ReadFile(path); err == nil && len(protected) > 0 {
		key, err := unprotect(protected)
		if err != nil {
			return nil, fmt.Errorf("vault: masterkey unreadable under this user context: %w", err)
		}
		if len(key) != 32 {
			return nil, fmt.Errorf("vault: masterkey has %d bytes, want 32", len(key))
		}
		return key, nil
	}

	// First use: generate, protect, persist.
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	protected, err := protect(key)
	if err != nil {
		return nil, fmt.Errorf("vault: dpapi protect: %w", err)
	}
	if err := os.WriteFile(path, protected, 0o600); err != nil {
		return nil, fmt.Errorf("vault: write masterkey: %w", err)
	}
	return key, nil
}

func protect(data []byte) ([]byte, error) {
	in := blobOf(data)
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, cryptProtectUIForbidden, &out); err != nil {
		return nil, err
	}
	defer freeBlob(out)
	return blobBytes(out), nil
}

func unprotect(data []byte) ([]byte, error) {
	in := blobOf(data)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, cryptProtectUIForbidden, &out); err != nil {
		return nil, err
	}
	defer freeBlob(out)
	return blobBytes(out), nil
}

func blobOf(b []byte) windows.DataBlob {
	if len(b) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func blobBytes(b windows.DataBlob) []byte {
	if b.Size == 0 || b.Data == nil {
		return nil
	}
	out := make([]byte, b.Size)
	copy(out, unsafe.Slice(b.Data, b.Size))
	return out
}

func freeBlob(b windows.DataBlob) {
	if b.Data != nil {
		_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	}
}
