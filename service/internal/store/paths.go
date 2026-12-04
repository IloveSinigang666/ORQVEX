// Package store owns the desktop SQLite database: location, pragmas,
// migrations and the tiny kv table used for service state (JWT secret,
// local admin identity).
package store

import (
	"fmt"
	"os"
	"path/filepath"
)

// AppName is the product directory under %ProgramData%.
const AppName = "SOAR"

// DBFileName matches the locked architecture: %ProgramData%\SOAR\SOAR.db.
const DBFileName = "SOAR.db"

// DataDir returns (and creates) the per-machine data directory.
// SOAR_DATA_DIR overrides it for tests and portable runs.
func DataDir() (string, error) {
	dir := os.Getenv("SOAR_DATA_DIR")
	if dir == "" {
		programData := os.Getenv("ProgramData")
		if programData == "" {
			return "", fmt.Errorf("store: %%ProgramData%% is not set")
		}
		dir = filepath.Join(programData, AppName)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("store: create data dir: %w", err)
	}
	return dir, nil
}

// DBPath returns the full database file path.
func DBPath() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, DBFileName), nil
}
