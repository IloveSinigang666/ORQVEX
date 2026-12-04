package nodes

import (
	"encoding/json"
	"fmt"
	"strings"

	"soar/backend/internal/expr"
)

type transformExtract struct{}

func (n *transformExtract) Execute(ec *ExecContext) (map[string]any, error) {
	path := cfgStr(ec.Config, "path")
	if path == "" {
		return nil, fmt.Errorf("path required")
	}
	// Prefer an explicit source expression; otherwise search parent outputs.
	if src := cfgStr(ec.Config, "source"); src != "" {
		v, err := expr.Eval(src, ec.exprContext())
		if err != nil {
			return nil, err
		}
		return map[string]any{"value": v}, nil
	}
	for _, out := range ec.Inputs {
		if v := derefPath(out, path); v != nil {
			ec.Logger.Info("extracted %s", path)
			return map[string]any{"value": v}, nil
		}
	}
	// Also check the run alert directly.
	if a := firstAlertFrom(ec); a != nil {
		if v := derefPath(a, strings.TrimPrefix(path, "alert.")); v != nil {
			return map[string]any{"value": v}, nil
		}
	}
	return nil, fmt.Errorf("path %q not found in any input", path)
}

type transformBuildJSON struct{}

func (n *transformBuildJSON) Execute(ec *ExecContext) (map[string]any, error) {
	tmpl := cfgStr(ec.Config, "template")
	rendered := expr.Render(tmpl, ec.exprContext())
	switch r := rendered.(type) {
	case string:
		var out map[string]any
		if err := json.Unmarshal([]byte(r), &out); err != nil {
			return nil, fmt.Errorf("template did not produce valid JSON: %w", err)
		}
		ec.Logger.Info("built JSON payload (%d bytes)", len(r))
		return map[string]any{"json": out}, nil
	case map[string]any:
		return map[string]any{"json": r}, nil
	default:
		return nil, fmt.Errorf("template rendered to %T, expected object", rendered)
	}
}

type transformDedupe struct{}

func (n *transformDedupe) Execute(ec *ExecContext) (map[string]any, error) {
	src := cfgStr(ec.Config, "input")
	v, err := expr.Eval(src, ec.exprContext())
	if err != nil {
		return nil, fmt.Errorf("input expression error: %w", err)
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("input is %T, expected list", v)
	}
	keyPath := cfgStr(ec.Config, "key")
	seen := map[string]bool{}
	out := make([]any, 0, len(list))
	for _, item := range list {
		var key string
		if k := derefPath(item, keyPath); k != nil {
			key = fmt.Sprintf("%v", k)
		} else {
			key = fmt.Sprintf("%v", item)
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, item)
		}
	}
	ec.Logger.Info("deduped %d → %d items", len(list), len(out))
	return map[string]any{"unique": out}, nil
}

type collectAlertFetch struct{ deps *Deps }

func (n *collectAlertFetch) Execute(ec *ExecContext) (map[string]any, error) {
	var alertIDStr string
	if v := ec.Config["alert_id"]; v != nil && fmt.Sprintf("%v", v) != "" {
		alertIDStr = fmt.Sprintf("%v", v)
	} else if ec.Alert != nil {
		if id, ok := ec.Alert["id"].(string); ok {
			alertIDStr = id
		}
	}
	if alertIDStr == "" || n.deps == nil || n.deps.Alerts == nil {
		// No alert attached — pass through whatever the run carries.
		return map[string]any{"alert": ec.Alert}, nil
	}
	id, err := parseUUID(alertIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid alert id %q", alertIDStr)
	}
	alert, err := n.deps.Alerts.GetMap(ec.Context, id)
	if err != nil {
		return nil, fmt.Errorf("fetch alert: %w", err)
	}
	ec.Logger.Info("fetched alert %s from store", alertIDStr[:8])
	return map[string]any{"alert": alert}, nil
}
