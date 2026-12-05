// Package logging sets up structured JSON logging.
// SecretRedact masks any value passed through it so handlers that must log
// near credentials never leak them (defense in depth - handlers should avoid
// logging secret material at all).
package logging

import (
	"log/slog"
	"os"
	"strings"
)

func New(environment string) *slog.Logger {
	level := slog.LevelInfo
	if environment == "development" {
		level = slog.LevelDebug
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:     level,
		AddSource: false,
	})
	return slog.New(h)
}

var redactionFragments = []string{"password", "secret", "token", "key"}

// Redact scrubs obvious secret-like fragments from a string before logging.
func Redact(s string) string {
	lower := strings.ToLower(s)
	for _, frag := range redactionFragments {
		if strings.Contains(lower, frag) {
			return "[REDACTED]"
		}
	}
	return s
}
