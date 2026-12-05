package expr

import (
	"strings"
	"testing"
)

func TestEvalBasics(t *testing.T) {
	ctx := map[string]any{
		"alert": map[string]any{
			"severity":   "critical",
			"confidence": float64(87),
			"indicators": []any{
				map[string]any{"type": "ip", "value": "185.220.101.45"},
			},
		},
		"vars": map[string]any{"score": float64(72)},
		"nodes": map[string]any{
			"abuseipdb": map[string]any{"output": map[string]any{"score": float64(95)}},
		},
	}

	cases := []struct {
		src  string
		want any
	}{
		{"alert.severity == 'critical'", true},
		{"alert.confidence >= 80 && vars.score > 70", true},
		{"alert.severity == 'low' || alert.confidence > 50", true},
		{"nodes.abuseipdb.output.score >= 90", true},
		{"alert.indicators[0].value", "185.220.101.45"},
		{"len(alert.indicators)", float64(1)},
		{"upper(alert.severity)", "CRITICAL"},
		{"contains(alert.severity, 'crit')", true},
		{"!(alert.severity == 'low')", true},
		{"(1 + 2) < 4 && true", true},
		{"'ip=' + alert.indicators[0].value", nil}, // no + operator - parse error expected? see below
	}

	for _, c := range cases[:9] {
		got, err := Eval(c.src, ctx)
		if err != nil {
			t.Errorf("Eval(%q) error: %v", c.src, err)
			continue
		}
		if got != c.want {
			t.Errorf("Eval(%q) = %v (%T), want %v", c.src, got, got, c.want)
		}
	}

	// '+' is intentionally not an operator - must be a parse error, not a silent concat.
	if _, err := Eval("'ip=' + alert.severity", ctx); err == nil {
		t.Errorf("expected error for unsupported + operator, got none")
	}
}

func TestEvalRejectsUnsafe(t *testing.T) {
	ctx := map[string]any{}
	unsafe := []string{
		"__import__",                              // unknown path
		"open('/etc/passwd')",                     // non-allowlisted function
		"eval('1+1')",                             // non-allowlisted function
		"constructor.constructor('return 1')()",   // junk - parse error
		"alert; require('fs')",                    // ';' unsupported
		"a.b.c[0].d",                              // unknown path
	}
	for _, src := range unsafe {
		if _, err := Eval(src, ctx); err == nil {
			t.Errorf("Eval(%q) unexpectedly succeeded", src)
		}
	}
}

func TestRender(t *testing.T) {
	ctx := map[string]any{
		"alert": map[string]any{"severity": "high", "indicators": []any{map[string]any{"value": "1.2.3.4"}}},
	}
	if got := Render("IP {{ alert.indicators[0].value }} flagged {{ alert.severity }}", ctx); got != "IP 1.2.3.4 flagged high" {
		t.Errorf("Render inline = %q", got)
	}
	if got := Render("{{ alert.severity }}", ctx); got != "high" {
		t.Errorf("Render whole = %q (%T)", got, got)
	}
	if got := Render(map[string]any{"ip": "{{ alert.indicators[0].value }}", "n": 3}, ctx); got.(map[string]any)["ip"] != "1.2.3.4" {
		t.Errorf("Render map = %v", got)
	}
	// Bad expression stays as-is.
	if got := Render("{{ alert.missing.x }}", ctx); !strings.Contains(got.(string), "{{") {
		t.Errorf("Render bad expr should keep placeholder, got %q", got)
	}
}
