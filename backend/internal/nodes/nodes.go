// Package nodes: the node registry — the contract between the engine and
// every executable node type. Nodes receive a capability-limited context
// (config, parent outputs, run info, logger, services) and return an output
// map. Nothing else is reachable.
package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/internal/expr"
)

func renderTemplateString(s string, ctx map[string]any) any {
	if !strings.Contains(s, "{{") {
		return s
	}
	rendered := expr.Render(s, ctx)
	return rendered
}

type Category string

const (
	CategoryTrigger     Category = "trigger"
	CategoryCollection  Category = "collection"
	CategoryIntel       Category = "intel"
	CategoryCondition   Category = "condition"
	CategoryTransform   Category = "transform"
	CategoryIncident    Category = "incident"
	CategoryNotify      Category = "notify"
	CategoryApproval    Category = "approval"
	CategoryResponse    Category = "response"  // ALWAYS simulated in Phase 2
	CategoryUtility     Category = "utility"
)

// FieldDef describes a config field (validation + future builder UIs).
type FieldDef struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text|number|select|textarea|expression
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
	Default  any      `json:"default,omitempty"`
}

// Definition is the static metadata for a node type.
type Definition struct {
	Type      string
	Label     string
	Category  Category
	Desc      string
	Inputs    int // 0 or 1
	Outputs   int // 0, 1, or 2 (2 = condition true/false)
	Fields    []FieldDef
	New       func() Node
}

// ExecContext is everything a node may touch.
type ExecContext struct {
	Context     context.Context    // already carries timeout + cancellation
	ExecutionID uuid.UUID
	RunKey      string             // node key
	Attempt     int
	Config      map[string]any     // templated ({{ }} rendered) config
	Inputs      map[string]any     // parent node outputs keyed by node key
	Alert       map[string]any     // triggering alert (nil if none)
	Vars        map[string]any     // shared run variables
	Logger      *Logger            // appends structured, redacted log lines
	Deps        *Deps              // DB-backed services
}

type LogLine struct {
	TS    time.Time `json:"ts"`
	Msg   string    `json:"msg"`
	Level string    `json:"level"`
}

type Logger struct {
	lines []LogLine
}

func (l *Logger) Logf(level, format string, args ...any) {
	l.lines = append(l.lines, LogLine{TS: time.Now().UTC(), Msg: fmt.Sprintf(format, args...), Level: level})
}

func (l *Logger) Info(format string, args ...any)  { l.Logf("info", format, args...) }
func (l *Logger) Warn(format string, args ...any)  { l.Logf("warn", format, args...) }
func (l *Logger) Error(format string, args ...any) { l.Logf("error", format, args...) }
func (l *Logger) Lines() []LogLine                 { return l.lines }

// Trim keeps the most recent n lines.
func (l *Logger) Trim(n int) {
	if len(l.lines) > n {
		l.lines = l.lines[len(l.lines)-n:]
	}
}

// Deps bundles the services nodes may use. Nodes get the whole bundle but
// each node type only documents what it touches; the simulated response
// nodes never perform external calls by construction.
type Deps struct {
	Pool       *pgxpool.Pool
	Incidents  IncidentService
	Alerts     AlertService
	Audit      AuditService
	Connectors ConnectorService
}

// ConnectorService routes node calls through the integration framework
// (rate limits, cache, circuit breaker, fixture/live mode).
type ConnectorService interface {
	LookupIntel(ctx context.Context, provider, action string, params map[string]any) (map[string]any, error)
	SearchSIEM(ctx context.Context, query, timeRange string) (map[string]any, error)
	EDRAsset(ctx context.Context, asset string) (map[string]any, error)
	EDRIsolate(ctx context.Context, host, reason string) (map[string]any, error)
	EDRLiftIsolation(ctx context.Context, host string) (map[string]any, error)
	PostSlack(ctx context.Context, channel, message string) (map[string]any, error)
	SendEmail(ctx context.Context, from, to, subject, body string) (map[string]any, error)
	PostDiscord(ctx context.Context, title, message string) (map[string]any, error)
}

type IncidentService interface {
	CreateFromNode(ctx context.Context, title, severity, priority string, alertID *uuid.UUID) (id uuid.UUID, ref string, err error)
	AddNote(ctx context.Context, incidentID uuid.UUID, body string) error
	UpdateStatus(ctx context.Context, incidentID uuid.UUID, status string) error
	AddTask(ctx context.Context, incidentID uuid.UUID, title string) error
	LinkAlert(ctx context.Context, incidentID, alertID uuid.UUID) error
}

type AlertService interface {
	GetMap(ctx context.Context, id uuid.UUID) (map[string]any, error)
}

type AuditService interface {
	Record(ctx context.Context, action, target string)
}

// Node is the executable contract.
type Node interface {
	Execute(ctx *ExecContext) (map[string]any, error)
}

// Registry holds node definitions.
type Registry struct {
	defs map[string]*Definition
	deps *Deps
}

func NewDeps(pool *pgxpool.Pool, inc IncidentService, alerts AlertService, audit AuditService) *Deps {
	return &Deps{Pool: pool, Incidents: inc, Alerts: alerts, Audit: audit}
}

func NewRegistry(deps *Deps) *Registry {
	r := &Registry{defs: map[string]*Definition{}, deps: deps}
	registerBuiltins(r)
	return r
}

func (r *Registry) Register(d Definition) {
	d.New = bindDeps(d.Type, r.deps)
	r.defs[d.Type] = &d
}

func (r *Registry) Get(typ string) *Definition { return r.defs[typ] }
func (r *Registry) Deps() *Deps               { return r.deps }
func (r *Registry) All() []*Definition {
	out := make([]*Definition, 0, len(r.defs))
	for _, d := range r.defs {
		out = append(out, d)
	}
	return out
}

// RenderConfig templates {{ expressions }} inside a config map using the
// safe expression evaluator.
func RenderConfig(cfg map[string]any, ctx map[string]any) any {
	return renderConfig(cfg, ctx)
}

func renderConfig(v any, ctx map[string]any) any {
	switch t := v.(type) {
	case string:
		return renderTemplateString(t, ctx)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = renderConfig(val, ctx)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = renderConfig(val, ctx)
		}
		return out
	default:
		return v
	}
}

// ValidateConfig checks required fields and option membership.
func (r *Registry) ValidateConfig(typ string, raw json.RawMessage) error {
	def := r.Get(typ)
	if def == nil {
		return fmt.Errorf("unknown node type %q", typ)
	}
	var cfg map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return fmt.Errorf("config is not a valid JSON object: %w", err)
		}
	}
	for _, f := range def.Fields {
		v, ok := cfg[f.Key]
		if !ok || v == nil || v == "" {
			if f.Required {
				return fmt.Errorf("missing required config field %q", f.Key)
			}
			continue
		}
		if f.Type == "select" && len(f.Options) > 0 {
			s, isStr := v.(string)
			if !isStr {
				return fmt.Errorf("field %q must be a string", f.Key)
			}
			found := false
			for _, o := range f.Options {
				if o == s {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("field %q value %q not in options %v", f.Key, s, f.Options)
			}
		}
	}
	return nil
}

// New creates a fresh node instance for execution.
func (r *Registry) New(typ string) (Node, error) {
	def := r.Get(typ)
	if def == nil {
		return nil, fmt.Errorf("unknown node type %q", typ)
	}
	return def.New(), nil
}
