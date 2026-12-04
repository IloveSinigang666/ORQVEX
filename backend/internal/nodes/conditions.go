package nodes

import (
	"encoding/json"
	"fmt"
	"strings"

	"soar/backend/internal/expr"
)

// All condition nodes return {"branch": "true"|"false"} — the engine reads
// the `branch` key to activate the matching outgoing edges.

type conditionIf struct{}

func (n *conditionIf) Execute(ec *ExecContext) (map[string]any, error) {
	src := cfgStr(ec.Config, "expression")
	if src == "" {
		return nil, fmt.Errorf("condition expression is empty")
	}
	ctx := ec.exprContext()
	result, err := expr.EvalBool(src, ctx)
	if err != nil {
		return nil, fmt.Errorf("expression error: %w", err)
	}
	ec.Logger.Info("condition %q → %v", src, result)
	return map[string]any{"branch": boolBranch(result), "expression": src}, nil
}

type conditionSeverity struct{}

func (n *conditionSeverity) Execute(ec *ExecContext) (map[string]any, error) {
	minSev := cfgStr(ec.Config, "severity")
	if SeverityRank[minSev] == 0 {
		return nil, fmt.Errorf("invalid minimum severity %q", minSev)
	}
	alert := firstAlertFrom(ec)
	if alert == nil {
		return nil, fmt.Errorf("no alert in run context")
	}
	sev, _ := alert["severity"].(string)
	match := SeverityRank[sev] >= SeverityRank[minSev]
	ec.Logger.Info("alert severity %s ≥ %s → %v", sev, minSev, match)
	return map[string]any{"branch": boolBranch(match), "alertSeverity": sev}, nil
}

type conditionThreshold struct{}

func (n *conditionThreshold) Execute(ec *ExecContext) (map[string]any, error) {
	valSrc := cfgStr(ec.Config, "value")
	v, err := expr.Eval(valSrc, ec.exprContext())
	if err != nil {
		return nil, fmt.Errorf("value expression error: %w", err)
	}
	threshold, ok := cfgFloat(ec.Config, "threshold")
	if !ok {
		return nil, fmt.Errorf("threshold must be numeric")
	}
	vf, vok := toFloat64(v)
	if !vok {
		return nil, fmt.Errorf("value expression produced non-number (%T)", v)
	}
	op := cfgStr(ec.Config, "op")
	if op == "" {
		op = ">="
	}
	var match bool
	switch op {
	case ">=":
		match = vf >= threshold
	case ">":
		match = vf > threshold
	case "<=":
		match = vf <= threshold
	case "<":
		match = vf < threshold
	case "==":
		match = vf == threshold
	default:
		return nil, fmt.Errorf("invalid operator %q", op)
	}
	ec.Logger.Info("%v %s %v → %v", vf, op, threshold, match)
	return map[string]any{"branch": boolBranch(match), "value": vf}, nil
}

func boolBranch(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func toFloat64(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

// exprContext builds the expression root: alert, vars, nodes, execution.
func (ec *ExecContext) exprContext() map[string]any {
	nodesOut := map[string]any{}
	for key, out := range ec.Inputs {
		nodesOut[key] = map[string]any{"output": out}
	}
	return map[string]any{
		"alert":     firstAlertFrom(ec),
		"vars":      ec.Vars,
		"nodes":     nodesOut,
		"execution": map[string]any{"id": ec.ExecutionID.String(), "attempt": ec.Attempt},
	}
}

// derefPath walks a dot path inside a nested map ("alert.asset.hostname").
func derefPath(v any, path string) any {
	cur := v
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[part]
		if !ok {
			return nil
		}
	}
	return cur
}
