package nodes

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// Severity ordering shared by condition nodes.
var SeverityRank = map[string]int{"info": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}

func cfgStr(cfg map[string]any, key string) string {
	if v, ok := cfg[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprintf("%v", v)
	}
	return ""
}

func cfgFloat(cfg map[string]any, key string) (float64, bool) {
	switch v := cfg[key].(type) {
	case float64:
		return v, true
	case string:
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func firstAlertFrom(ec *ExecContext) map[string]any {
	if ec.Alert != nil {
		return ec.Alert
	}
	// Fall back to an `alert` in any parent output.
	for _, out := range ec.Inputs {
		if m, ok := out.(map[string]any); ok {
			if a, ok := m["alert"].(map[string]any); ok {
				return a
			}
		}
	}
	return nil
}

// ---- registration ----

func registerBuiltins(r *Registry) {
	registerIntel(r)
	registerEDR(r)
	r.Register(Definition{
		Type: "intel.mitre", Label: "MITRE ATT&CK", Category: CategoryIntel,
		Desc: "Map a technique ID to tactic and reference (local ATT&CK bundle)",
		Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "technique", Label: "Technique ID (expression)", Type: "expression", Required: true, Default: "T1110"}},
		New:    func() Node { return &intelMitre{} },
	})

	// Triggers — trivial passthroughs; the engine injects run input.
	r.Register(Definition{
		Type: "trigger.manual", Label: "Manual run", Category: CategoryTrigger,
		Desc: "Started by an analyst from the UI", Inputs: 0, Outputs: 1,
		Fields: []FieldDef{{Key: "input", Label: "Input template", Type: "textarea", Default: "{}"}},
		New: func() Node { return &triggerManual{} },
	})
	r.Register(Definition{
		Type: "trigger.alert", Label: "Alert created", Category: CategoryTrigger,
		Desc: "Fires when a normalized alert matches the severity filter", Inputs: 0, Outputs: 1,
		Fields: []FieldDef{{Key: "severity", Label: "Minimum severity", Type: "select", Required: true,
			Options: []string{"info", "low", "medium", "high", "critical"}, Default: "medium"}},
		New: func() Node { return &triggerAlert{} },
	})
	r.Register(Definition{
		Type: "trigger.webhook", Label: "Webhook event", Category: CategoryTrigger,
		Desc: "Started by an authenticated webhook payload", Inputs: 0, Outputs: 1,
		Fields: []FieldDef{{Key: "path", Label: "Endpoint path", Type: "text", Required: true, Default: "/ingest/suspicious-ip"}},
		New: func() Node { return &triggerWebhook{} },
	})

	// Utility
	r.Register(Definition{
		Type: "util.log", Label: "Log entry", Category: CategoryUtility,
		Desc: "Write to the execution log", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "level", Label: "Level", Type: "select", Options: []string{"debug", "info", "warn", "error"}, Default: "info"},
			{Key: "message", Label: "Message", Type: "text", Required: true},
		},
		New: func() Node { return &utilLog{} },
	})
	r.Register(Definition{
		Type: "util.delay", Label: "Delay", Category: CategoryUtility,
		Desc: "Wait before continuing (honors cancellation)", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "seconds", Label: "Seconds", Type: "number", Required: true, Default: 5}},
		New: func() Node { return &utilDelay{} },
	})
	r.Register(Definition{
		Type: "util.set_var", Label: "Set variable", Category: CategoryUtility,
		Desc: "Store a value in run context", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "name", Label: "Variable name", Type: "text", Required: true},
			{Key: "value", Label: "Value", Type: "text", Required: true},
		},
		New: func() Node { return &utilSetVar{} },
	})

	// Conditions
	r.Register(Definition{
		Type: "condition.if", Label: "Condition", Category: CategoryCondition,
		Desc: "Branch on a safe expression", Inputs: 1, Outputs: 2,
		Fields: []FieldDef{{Key: "expression", Label: "Expression (true branch)", Type: "expression", Required: true}},
		New: func() Node { return &conditionIf{} },
	})
	r.Register(Definition{
		Type: "condition.severity_gte", Label: "Severity ≥", Category: CategoryCondition,
		Desc: "Branch on alert severity", Inputs: 1, Outputs: 2,
		Fields: []FieldDef{{Key: "severity", Label: "Minimum severity", Type: "select", Required: true,
			Options: []string{"low", "medium", "high", "critical"}, Default: "high"}},
		New: func() Node { return &conditionSeverity{} },
	})
	r.Register(Definition{
		Type: "condition.threshold", Label: "Score threshold", Category: CategoryCondition,
		Desc: "Compare a value against a threshold", Inputs: 1, Outputs: 2,
		Fields: []FieldDef{
			{Key: "value", Label: "Value (expression)", Type: "expression", Required: true},
			{Key: "op", Label: "Operator", Type: "select", Options: []string{">=", ">", "<=", "<", "=="}, Default: ">="},
			{Key: "threshold", Label: "Threshold", Type: "number", Required: true, Default: 70},
		},
		New: func() Node { return &conditionThreshold{} },
	})

	// Transforms
	r.Register(Definition{
		Type: "transform.extract", Label: "Extract value", Category: CategoryTransform,
		Desc: "Pull a nested value out of an input", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "path", Label: "Path into parent output", Type: "text", Required: true, Default: "alert.asset.hostname"}},
		New: func() Node { return &transformExtract{} },
	})
	r.Register(Definition{
		Type: "transform.build_json", Label: "Build JSON", Category: CategoryTransform,
		Desc: "Compose a JSON payload from a template", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "template", Label: "JSON template", Type: "textarea", Required: true, Default: `{ "text": "hello" }`}},
		New: func() Node { return &transformBuildJSON{} },
	})
	r.Register(Definition{
		Type: "transform.dedupe", Label: "Dedupe list", Category: CategoryTransform,
		Desc: "Remove duplicate entries by key", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "input", Label: "List (expression)", Type: "expression", Required: true},
			{Key: "key", Label: "Key path per item", Type: "text", Required: true, Default: "value"},
		},
		New: func() Node { return &transformDedupe{} },
	})

	// Data collection (Phase 2 scope: platform-local)
	r.Register(Definition{
		Type: "collect.alert_fetch", Label: "Fetch alert", Category: CategoryCollection,
		Desc: "Load the full normalized alert for this run", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "alert_id", Label: "Alert ID (expression, default: run alert)", Type: "expression"}},
		New: func() Node { return &collectAlertFetch{} },
	})

	// Incident management (real writes)
	r.Register(Definition{
		Type: "incident.create", Label: "Create incident", Category: CategoryIncident,
		Desc: "Open a new investigation case", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "title", Label: "Title", Type: "expression", Required: true},
			{Key: "severity", Label: "Severity", Type: "select", Options: []string{"critical", "high", "medium", "low", "info"}, Default: "high"},
			{Key: "priority", Label: "Priority", Type: "select", Options: []string{"P1", "P2", "P3", "P4"}},
			{Key: "link_alert", Label: "Link run alert", Type: "select", Options: []string{"yes", "no"}, Default: "yes"},
		},
		New: func() Node { return &incidentCreate{} },
	})
	r.Register(Definition{
		Type: "incident.update", Label: "Update incident", Category: CategoryIncident,
		Desc: "Change incident status", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "incident_id", Label: "Incident ID (expression; default: upstream incident)", Type: "expression"},
			{Key: "status", Label: "Status", Type: "select", Required: true,
				Options: []string{"triage", "investigating", "contained", "eradicated", "recovered", "closed"}, Default: "investigating"},
		},
		New: func() Node { return &incidentUpdate{} },
	})
	r.Register(Definition{
		Type: "incident.add_note", Label: "Add note", Category: CategoryIncident,
		Desc: "Append an investigation note", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "incident_id", Label: "Incident ID (expression; default: upstream incident)", Type: "expression"},
			{Key: "body", Label: "Note", Type: "textarea", Required: true},
		},
		New: func() Node { return &incidentAddNote{} },
	})
	r.Register(Definition{
		Type: "incident.task", Label: "Create task", Category: CategoryIncident,
		Desc: "Assign an analyst task", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "incident_id", Label: "Incident ID (expression; default: upstream incident)", Type: "expression"},
			{Key: "title", Label: "Task", Type: "text", Required: true},
		},
		New: func() Node { return &incidentTask{} },
	})

	// Notifications
	r.Register(Definition{
		Type: "notify.in_app", Label: "In-app notification", Category: CategoryNotify,
		Desc: "Notify platform users (stored, delivered in-app)", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "roles", Label: "Target roles (comma separated)", Type: "text", Default: "analyst,approver"},
			{Key: "title", Label: "Title", Type: "text", Required: true},
			{Key: "body", Label: "Body", Type: "textarea"},
		},
		New: func() Node { return &notifyInApp{} },
	})

	// ---- Approvals (engine pauses the run; see engine/approvals.go) ----
	r.Register(Definition{
		Type: "approval.gate", Label: "Approval gate", Category: CategoryApproval,
		Desc: "Pause until an authorized analyst approves (reject cancels the run)",
		Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "roles", Label: "Approver roles (comma separated)", Type: "text", Default: "approver,admin"},
			{Key: "ttl_hours", Label: "Expire after (hours)", Type: "number", Default: 4},
		},
		New: func() Node { return &approvalGate{} },
	})
	// Simulated response — by design these NEVER contact live systems.
	r.Register(Definition{
		Type: "response.block_ip", Label: "Block IP (simulated)", Category: CategoryResponse,
		Desc: "Firewall deny — SIMULATION ONLY, writes an audited action record", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "ip", Label: "IP", Type: "expression", Required: true},
			{Key: "device", Label: "Firewall", Type: "select", Options: []string{"pfSense HQ", "FortiGate DC-1"}, Default: "pfSense HQ"},
			{Key: "ttl", Label: "Rule TTL", Type: "select", Options: []string{"1h", "24h", "7d", "permanent"}, Default: "24h"},
		},
		New: func() Node { return &responseBlockIP{} },
	})
	r.Register(Definition{
		Type: "response.isolate_host", Label: "Isolate host (simulated)", Category: CategoryResponse,
		Desc: "Network containment — SIMULATION ONLY", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "asset", Label: "Asset", Type: "expression", Required: true}},
		New: func() Node { return &responseIsolateHost{} },
	})
}

// bindDeps returns a constructor that captures service deps per node type.
func bindDeps(typ string, deps *Deps) func() Node {
	constructors := map[string]func(*Deps) Node{
		"collect.alert_fetch": func(d *Deps) Node { return &collectAlertFetch{deps: d} },
		"incident.create":     func(d *Deps) Node { return &incidentCreate{deps: d} },
		"incident.update":     func(d *Deps) Node { return &incidentUpdate{deps: d} },
		"incident.add_note":   func(d *Deps) Node { return &incidentAddNote{deps: d} },
		"incident.task":       func(d *Deps) Node { return &incidentTask{deps: d} },
		"notify.in_app":       func(d *Deps) Node { return &notifyInApp{deps: d} },
		"response.block_ip":   func(d *Deps) Node { return &responseBlockIP{deps: d} },
		"response.isolate_host": func(d *Deps) Node { return &responseIsolateHost{deps: d} },
		"edr.isolate_host":    func(d *Deps) Node { return &edrIsolate{} },
		"edr.lift_isolation":  func(d *Deps) Node { return &edrLift{} },
	}
	if c, ok := constructors[typ]; ok && deps != nil {
		return func() Node { return c(deps) }
	}
	return func() Node {
		if c, ok := constructors[typ]; ok {
			// Deps nil (unit tests) — construct anyway; node errors at exec time.
			return c(&Deps{})
		}
		switch typ {
		case "trigger.manual":
			return &triggerManual{}
		case "trigger.alert":
			return &triggerAlert{}
		case "trigger.webhook":
			return &triggerWebhook{}
		case "util.log":
			return &utilLog{}
		case "util.delay":
			return &utilDelay{}
		case "util.set_var":
			return &utilSetVar{}
		case "condition.if":
			return &conditionIf{}
		case "condition.severity_gte":
			return &conditionSeverity{}
		case "condition.threshold":
			return &conditionThreshold{}
		case "transform.extract":
			return &transformExtract{}
		case "transform.build_json":
			return &transformBuildJSON{}
		case "transform.dedupe":
			return &transformDedupe{}
		case "intel.abuseipdb":
			return &intelLookup{provider: "abuseipdb", action: "lookup_ip", ipParam: "ip"}
		case "intel.virustotal":
			return &intelLookup{provider: "virustotal", action: "lookup"}
		case "intel.otx":
			return &intelLookup{provider: "otx", action: "lookup"}
		case "intel.threatfox":
			return &intelLookup{provider: "threatfox", action: "lookup"}
		case "intel.misp":
			return &intelLookup{provider: "misp", action: "lookup"}
		case "intel.mitre":
			return &intelMitre{}
		case "collect.siem_search":
			return &siemSearch{}
		case "collect.edr_alerts":
			return &edrAsset{}
		case "notify.slack":
			return &notifySlack{}
		case "notify.discord":
			return &notifyDiscord{}
		case "notify.email":
			return &notifyEmail{}
		case "approval.gate":
			return &approvalGate{}
		}
		return nil
	}
}

// ---- trigger implementations ----

type triggerManual struct{}

func (n *triggerManual) Execute(ec *ExecContext) (map[string]any, error) {
	ec.Logger.Info("manual run started")
	return map[string]any{"input": ec.Config["input"], "started": time.Now().UTC().Format(time.RFC3339)}, nil
}

type triggerAlert struct{}

func (n *triggerAlert) Execute(ec *ExecContext) (map[string]any, error) {
	ec.Logger.Info("alert trigger — severity %v passed filter", ec.Alert["severity"])
	return map[string]any{"alert": ec.Alert}, nil
}

type triggerWebhook struct{}

func (n *triggerWebhook) Execute(ec *ExecContext) (map[string]any, error) {
	ec.Logger.Info("webhook trigger — payload passthrough")
	return map[string]any{"payload": ec.Alert}, nil
}

// ---- utility implementations ----

type utilLog struct{}

func (n *utilLog) Execute(ec *ExecContext) (map[string]any, error) {
	level := cfgStr(ec.Config, "level")
	if level == "" {
		level = "info"
	}
	ec.Logger.Logf(level, "%s", cfgStr(ec.Config, "message"))
	return map[string]any{}, nil
}

type utilDelay struct{}

func (n *utilDelay) Execute(ec *ExecContext) (map[string]any, error) {
	secs := 5.0
	if f, ok := cfgFloat(ec.Config, "seconds"); ok {
		secs = f
	}
	if secs < 0 || secs > 3600 {
		return nil, fmt.Errorf("delay seconds out of range (0-3600)")
	}
	ec.Logger.Info("waiting %.0fs (cancellation-aware)", secs)
	select {
	case <-time.After(time.Duration(secs * float64(time.Second))):
		return map[string]any{"waited": secs}, nil
	case <-ec.Context.Done():
		return nil, fmt.Errorf("cancelled during delay")
	}
}

type utilSetVar struct{}

func (n *utilSetVar) Execute(ec *ExecContext) (map[string]any, error) {
	name := cfgStr(ec.Config, "name")
	if name == "" {
		return nil, fmt.Errorf("variable name required")
	}
	val := ec.Config["value"]
	ec.Vars[name] = val
	ec.Logger.Info("set var %s = %v", name, val)
	return map[string]any{"value": val}, nil
}

// helper used by transform nodes
func mustJSON(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
