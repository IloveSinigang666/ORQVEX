// Package status describes the service for the UI probe
// (pipe_call service_status; polled fresh, never cached — quality rule).
package status

import (
	"encoding/json"
	"os"
	"time"
)

// Status is the service_status payload.
type Status struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	PID        int    `json:"pid"`
	Ready      bool   `json:"ready"`
	StartedAt  string `json:"startedAt"`
	DBPath     string `json:"dbPath"`
	DataDir    string `json:"dataDir"`
	PipeName   string `json:"pipeName"`
	IngestAddr string `json:"ingestAddr"`
}

// Snapshot renders the current status as JSON.
func Snapshot(name, version, dbPath, dataDir, pipeName, ingestAddr string, startedAt time.Time, ready bool) []byte {
	s := Status{
		Name:       name,
		Version:    version,
		PID:        pid(),
		Ready:      ready,
		StartedAt:  startedAt.UTC().Format(time.RFC3339),
		DBPath:     dbPath,
		DataDir:    dataDir,
		PipeName:   pipeName,
		IngestAddr: ingestAddr,
	}
	b, err := json.Marshal(s)
	if err != nil {
		return []byte(`{"name":"SOAR","ready":false,"error":"status marshal failed"}`)
	}
	return b
}

func pid() int { return os.Getpid() }
