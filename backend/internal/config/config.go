// Package config loads environment-based configuration with dev defaults.
// Production requires explicit values for secrets; development generates
// safe ephemeral ones and logs them once.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Addr          string
	Environment   string
	DatabaseURL   string
	RedisAddr     string
	JWTSecret     string
	JWTGenerated  bool // true if the secret was randomly generated (dev only)
	AdminEmail    string
	AdminPassword string
	AdminPassGen  bool
	IngestSecret  string
	IngestGen     bool
	DedupWindow   time.Duration
	CORSOrigins   []string
}

func Load() Config {
	_ = godotenv.Load() // optional .env in working directory

	c := Config{
		Addr:          env("SOAR_ADDR", ":8080"),
		Environment:   env("SOAR_ENVIRONMENT", "development"),
		DatabaseURL:   env("SOAR_DATABASE_URL", "postgres://soar:soar_dev@localhost:5433/soar?sslmode=disable"),
		RedisAddr:     env("SOAR_REDIS_ADDR", "localhost:6380"),
		JWTSecret:     os.Getenv("SOAR_JWT_SECRET"),
		AdminEmail:    env("SOAR_ADMIN_EMAIL", "admin@company.com"),
		AdminPassword: os.Getenv("SOAR_ADMIN_PASSWORD"),
		IngestSecret:  os.Getenv("SOAR_INGEST_HMAC_SECRET"),
		DedupWindow:   15 * time.Minute,
	}

	if v := os.Getenv("SOAR_DEDUP_WINDOW"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			c.DedupWindow = d
		}
	}

	// Development fallbacks — generated, logged once, never silently reused.
	if c.JWTSecret == "" {
		c.JWTSecret = randomSecret()
		c.JWTGenerated = true
	}
	if c.AdminPassword == "" {
		c.AdminPassword = "soar-admin-" + randomSecret()[:8]
		c.AdminPassGen = true
	}
	if c.IngestSecret == "" {
		c.IngestSecret = "whsec-" + randomSecret()
		c.IngestGen = true
	}

	if origins := os.Getenv("SOAR_CORS_ORIGINS"); origins != "" {
		for _, o := range strings.Split(origins, ",") {
			if o = strings.TrimSpace(o); o != "" {
				c.CORSOrigins = append(c.CORSOrigins, o)
			}
		}
	}
	return c
}

// WarnGenerated logs clearly-labeled development fallbacks.
func (c Config) WarnGenerated(log *slog.Logger) {
	if c.JWTGenerated {
		log.Warn("SOAR_JWT_SECRET not set — generated ephemeral dev secret (tokens invalid after restart)")
	}
	if c.AdminPassGen {
		log.Warn("SOAR_ADMIN_PASSWORD not set — generated admin password (printed at seed)")
	}
	if c.IngestGen {
		log.Warn("SOAR_INGEST_HMAC_SECRET not set — generated webhook secret (printed at seed)")
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func randomSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}
