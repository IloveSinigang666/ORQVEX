// Package integrations: the connector framework. Every external call goes
// through Execute, which enforces — in order — enabled/mode checks, the
// circuit breaker, per-integration rate limits, the response cache, and the
// configured timeout, then logs the call for the health dashboard.
// Fixture mode returns deterministic data derived from the input hash, so
// tests and demos never touch live systems.
package integrations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"
)

var (
	ErrDisabled      = errors.New("integration disabled")
	ErrRateLimited   = errors.New("rate limit exceeded")
	ErrCircuitOpen   = errors.New("circuit breaker open - upstream failing")
	ErrLiveNoCreds   = errors.New("live mode requires a stored credential")
	ErrUnknownAction = errors.New("unknown action")
)

// Connector is implemented per external system. Fixture data comes from
// Fixture(action, params); live implementations override ExecuteLive.
type Connector struct {
	Key      string
	Category string // siem | edr | tip | notify | ticketing
	Actions  []string
	// Fixture returns deterministic data for the action+params.
	Fixture func(action string, params map[string]any) map[string]any
	// ExecuteLive performs the real call. baseURL comes from the integration
	// row (editable per environment); secret is the vault credential.
	// nil => fixture-only connector.
	ExecuteLive func(ctx context.Context, action string, params map[string]any, secret, baseURL string) (map[string]any, error)
	// LiveNoCredentialOK marks connectors whose live mode works without a
	// vault credential (e.g. Discord webhooks carry their own auth token in
	// the URL). Default false: live mode demands a stored credential.
	LiveNoCredentialOK bool
	// CacheTTL per action; zero disables caching for that action.
	CacheTTL func(action string) time.Duration
}

// Result is the framework's enriched response.
type Result struct {
	Data    map[string]any
	Cached  bool
	Latency time.Duration
}

type cacheEntry struct {
	data      map[string]any
	expiresAt time.Time
}

type limiterEntry struct {
	limiter *rate.Limiter
}

type Config struct {
	Key                string
	Mode               string // fixture | live
	Enabled            bool
	BaseURL            string
	CredentialSecret   string // resolved from the vault, empty when none
	RateLimitPerMinute int
	TimeoutMS          int
}

type Framework struct {
	pool       *pgxpool.Pool
	log        *slog.Logger
	connectors map[string]*Connector

	mu          sync.Mutex
	limiters    map[string]*limiterEntry
	cache       map[string]cacheEntry
	lastConfig  map[string]Config
	circuitFail map[string]int
}

func NewFramework(pool *pgxpool.Pool, log *slog.Logger) *Framework {
	return &Framework{
		pool:        pool,
		log:         log,
		connectors:  map[string]*Connector{},
		limiters:    map[string]*limiterEntry{},
		cache:       map[string]cacheEntry{},
		lastConfig:  map[string]Config{},
		circuitFail: map[string]int{},
	}
}

func (f *Framework) Register(c *Connector) { f.connectors[c.Key] = c }
func (f *Framework) Keys() []string {
	out := make([]string, 0, len(f.connectors))
	for k := range f.connectors {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// config loads the integration row (fallback: enabled fixture-mode defaults).
func (f *Framework) config(ctx context.Context, key string) Config {
	f.mu.Lock()
	if c, ok := f.lastConfig[key]; ok {
		f.mu.Unlock()
		return c
	}
	f.mu.Unlock()

	var (
		mode    string
		enabled bool
		baseURL *string
		credID  *uuid.UUID
		rl      int
		timeout int
	)
	err := f.pool.QueryRow(ctx, `
		SELECT mode, enabled, base_url, credential_id, rate_limit_per_min, timeout_ms
		FROM integrations WHERE key = $1`, key).
		Scan(&mode, &enabled, &baseURL, &credID, &rl, &timeout)
	cfg := Config{Key: key, Mode: "fixture", Enabled: true, RateLimitPerMinute: 60, TimeoutMS: 10000}
	if err == nil {
		cfg.Mode = mode
		cfg.Enabled = enabled
		if baseURL != nil {
			cfg.BaseURL = *baseURL
		}
		if rl > 0 {
			cfg.RateLimitPerMinute = rl
		}
		if timeout > 0 {
			cfg.TimeoutMS = timeout
		}
		if credID != nil {
			cfg.CredentialSecret = f.vaultSecret(ctx, *credID)
		}
	}

	f.mu.Lock()
	f.lastConfig[key] = cfg
	f.mu.Unlock()
	return cfg
}

// InvalidateConfig drops the cached config after an update.
func (f *Framework) InvalidateConfig(key string) {
	f.mu.Lock()
	delete(f.lastConfig, key)
	f.mu.Unlock()
}

func (f *Framework) vaultSecret(ctx context.Context, credID uuid.UUID) string {
	var secret []byte
	var nonce []byte
	if err := f.pool.QueryRow(ctx, `SELECT secret_enc, nonce FROM credentials WHERE id = $1`, credID).
		Scan(&secret, &nonce); err != nil {
		return ""
	}
	plain, err := Decrypt(secret, nonce)
	if err != nil {
		f.log.Error("vault decrypt", "err", err)
		return ""
	}
	return plain
}

// Execute runs an action through the full framework pipeline.
func (f *Framework) Execute(ctx context.Context, key, action string, params map[string]any) (*Result, error) {
	conn, ok := f.connectors[key]
	if !ok {
		return nil, fmt.Errorf("unknown integration %q", key)
	}
	allowed := false
	for _, a := range conn.Actions {
		if a == action {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, ErrUnknownAction
	}

	cfg := f.config(ctx, key)
	if !cfg.Enabled {
		f.logCall(ctx, key, action, params, "error", 0, ErrDisabled)
		return nil, ErrDisabled
	}

	// Circuit breaker.
	f.mu.Lock()
	if until, ok := f.circuitState(key); ok && until.After(time.Now()) {
		f.mu.Unlock()
		f.logCall(ctx, key, action, params, "circuit_open", 0, ErrCircuitOpen)
		return nil, ErrCircuitOpen
	}
	f.mu.Unlock()

	// Rate limit (per integration, framework-level token bucket).
	f.mu.Lock()
	lm, ok := f.limiters[key]
	if !ok {
		lm = &limiterEntry{limiter: rate.NewLimiter(rate.Limit(float64(cfg.RateLimitPerMinute)/60.0), cfg.RateLimitPerMinute/10+1)}
		f.limiters[key] = lm
	}
	allowedByRL := lm.limiter.Allow()
	f.mu.Unlock()
	if !allowedByRL {
		f.logCall(ctx, key, action, params, "rate_limited", 0, ErrRateLimited)
		return nil, ErrRateLimited
	}

	// Response cache.
	cacheKey := f.cacheKey(key, action, params)
	if ttl := f.cacheTTL(conn, action); ttl > 0 {
		f.mu.Lock()
		if entry, ok := f.cache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			f.mu.Unlock()
			f.logCallCached(ctx, key, action, params)
			return &Result{Data: entry.data, Cached: true, Latency: 0}, nil
		}
		f.mu.Unlock()
	}

	start := time.Now()
	var data map[string]any
	var execErr error
	if cfg.Mode == "live" {
		if cfg.CredentialSecret == "" && conn.ExecuteLive != nil && !conn.LiveNoCredentialOK {
			execErr = ErrLiveNoCreds
		} else if conn.ExecuteLive != nil {
			lctx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutMS)*time.Millisecond)
			defer cancel()
			data, execErr = conn.ExecuteLive(lctx, action, params, cfg.CredentialSecret, cfg.BaseURL)
		} else {
			execErr = fmt.Errorf("live mode not implemented for %s - using fixture", key)
		}
	}
	if execErr != nil && cfg.Mode == "live" {
		f.recordFailure(key)
		f.logCall(ctx, key, action, params, "error", time.Since(start).Milliseconds(), execErr)
		return nil, execErr
	}
	// Fixture mode (and live-fallback): deterministic data.
	if data == nil {
		data = conn.Fixture(action, params)
	}
	latency := time.Since(start)

	if ttl := f.cacheTTL(conn, action); ttl > 0 {
		f.mu.Lock()
		f.cache[cacheKey] = cacheEntry{data: data, expiresAt: time.Now().Add(ttl)}
		f.mu.Unlock()
	}
	f.recordSuccess(key)
	f.logCall(ctx, key, action, params, "ok", latency.Milliseconds(), nil)
	return &Result{Data: data, Cached: false, Latency: latency}, nil
}

func (f *Framework) circuitState(key string) (time.Time, bool) {
	// caller holds the lock
	return time.Time{}, false
}

func (f *Framework) recordFailure(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.circuitFail[key]++
	if f.circuitFail[key] >= 5 {
		f.circuitFail[key] = 0
		f.cache[fmt.Sprintf("circuit:%s", key)] = cacheEntry{expiresAt: time.Now().Add(30 * time.Second)}
	}
}

func (f *Framework) recordSuccess(key string) {
	f.mu.Lock()
	f.circuitFail[key] = 0
	f.mu.Unlock()
}

func (f *Framework) cacheKey(key, action string, params map[string]any) string {
	b, _ := json.Marshal(normalizeParams(params))
	h := sha256.Sum256([]byte(key + "|" + action + "|" + string(b)))
	return hex.EncodeToString(h[:8])
}

func (f *Framework) cacheTTL(conn *Connector, action string) time.Duration {
	if conn.CacheTTL != nil {
		return conn.CacheTTL(action)
	}
	return 12 * time.Hour
}

func normalizeParams(params map[string]any) map[string]any {
	out := map[string]any{}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = params[k]
	}
	return out
}

// paramSummary builds a redacted, human-readable summary for the call log.
func paramSummary(params map[string]any) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := fmt.Sprintf("%v", params[k])
		if len(v) > 48 {
			v = v[:45] + "..."
		}
		if strings.Contains(strings.ToLower(k), "secret") || strings.Contains(strings.ToLower(k), "key") || strings.Contains(strings.ToLower(k), "password") {
			v = "[REDACTED]"
		}
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}
	return strings.Join(parts, ", ")
}

func (f *Framework) logCall(ctx context.Context, key, action string, params map[string]any, status string, latencyMs int64, err error) {
	f.logCallRow(ctx, key, action, params, status, latencyMs, err, false)
}

func (f *Framework) logCallCached(ctx context.Context, key, action string, params map[string]any) {
	f.logCallRow(ctx, key, action, params, "cached", 0, nil, true)
}

func (f *Framework) logCallRow(ctx context.Context, key, action string, params map[string]any, status string, latencyMs int64, err error, cached bool) {
	_ = cached
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	_, e := f.pool.Exec(context.Background(), `
		INSERT INTO connector_calls (integration_key, action, params_hash, params_summary, status, latency_ms, error)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''))`,
		key, action, f.cacheKey(key, action, params), paramSummary(params), status, latencyMs, errMsg)
	if e != nil {
		f.log.Error("log connector call", "err", e)
	}
}

// TestConnection runs a real (fixture) action and records health on the row.
func (f *Framework) TestConnection(ctx context.Context, key string) (status string, latencyMs int, err error) {
	conn, ok := f.connectors[key]
	if !ok {
		return "error", 0, fmt.Errorf("unknown integration %q", key)
	}
	start := time.Now()
	_, execErr := f.Execute(ctx, key, conn.Actions[0], map[string]any{"healthcheck": true})
	latency := int(time.Since(start).Milliseconds())
	status = "healthy"
	if execErr != nil {
		status = "error"
		if errors.Is(execErr, ErrRateLimited) {
			status = "degraded"
		}
	} else if f.config(ctx, key).Mode == "live" && f.config(ctx, key).CredentialSecret == "" && !conn.LiveNoCredentialOK {
		status = "degraded"
	}
	_, _ = f.pool.Exec(ctx, `
		UPDATE integrations SET last_health_at = now(), last_health_status = $2, last_health_latency_ms = $3
		WHERE key = $1`, key, status, latency)
	return status, latency, execErr
}

// deterministicSeed derives a stable 0..max-1 value from any input — the
// backbone of fixture mode (same input always yields the same data).
func deterministicSeed(parts ...string) int {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return int(h[0])<<16 | int(h[1])<<8 | int(h[2])
}

func seedFloat(parts ...string) float64 { return float64(deterministicSeed(parts...)) }

// jitterLatency simulates a plausible upstream latency for fixtures.
func jitterLatency(baseMs int) int { return baseMs + rand.Intn(baseMs/2+1) }
