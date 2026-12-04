// Package sqlite implements the desktop store layer: the same exported
// interfaces the lab packages define, backed by SQLite instead of Postgres.
//
// Timestamp contract: TEXT columns hold fixed-width UTC
// "2006-01-02T15:04:05.000000Z" (layout below) so lexicographic comparison
// equals chronological comparison — every ORDER BY ts DESC / received_at > ?
// query depends on it. Times are parsed back with the same layout.
package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// tsLayout is the fixed-width UTC text format for all timestamp columns.
const tsLayout = "2006-01-02T15:04:05.000000Z07:00"

// nowTS renders the current UTC time in the column format.
func nowTS() string { return time.Now().UTC().Format(tsLayout) }

// fmtTS renders t in the column format (UTC, fixed width).
func fmtTS(t time.Time) string { return t.UTC().Format(tsLayout) }

// parseTS parses a column value back into time.Time.
func parseTS(s string) (time.Time, error) {
	t, err := time.Parse(tsLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("sqlite: parse timestamp %q: %w", s, err)
	}
	return t, nil
}

// nullTS renders a nullable time (nil -> NULL).
func nullTS(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTS(*t)
}

// scanTSScan helper: parse a nullable timestamp string.
func parseNullTS(s sql.NullString) (*time.Time, error) {
	if !s.Valid || s.String == "" {
		return nil, nil
	}
	t, err := parseTS(s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// marshalJSON encodes v (nil -> '{}').
func marshalJSON(v any) (string, error) {
	if v == nil {
		return "{}", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("sqlite: marshal json: %w", err)
	}
	return string(b), nil
}

// uuidNew generates a UUID string (Go-side generation replaces
// gen_random_uuid()).
func uuidNew() string { return uuidNewString() }
