package engine

import (
	"encoding/json"
	"testing"

	"soar/backend/internal/nodes"
)

func reg() *nodes.Registry { return nodes.NewRegistry(nodes.NewDeps(nil, nil, nil, nil)) }

func graph(t *testing.T, raw string) GraphInput {
	t.Helper()
	var in GraphInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("bad graph json: %v", err)
	}
	return in
}

const validParallel = `{
  "nodes": [
    {"key": "t", "type": "trigger.manual", "label": "T", "config": {}},
    {"key": "a", "type": "util.log", "label": "A", "config": {"message": "a"}},
    {"key": "b", "type": "util.log", "label": "B", "config": {"message": "b"}},
    {"key": "join", "type": "util.log", "label": "J", "config": {"message": "j"}},
    {"key": "cond", "type": "condition.severity_gte", "label": "C", "config": {"severity": "high"}},
    {"key": "yes", "type": "util.log", "label": "Y", "config": {"message": "y"}},
    {"key": "no", "type": "util.log", "label": "N", "config": {"message": "n"}}
  ],
  "edges": [
    {"source": "t", "target": "a"},
    {"source": "t", "target": "b"},
    {"source": "a", "target": "join"},
    {"source": "b", "target": "join"},
    {"source": "join", "target": "cond"},
    {"source": "cond", "target": "yes", "branch": "true"},
    {"source": "cond", "target": "no", "branch": "false"}
  ]
}`

func TestCompileValid(t *testing.T) {
	c, err := ValidateAndCompile(reg(), graph(t, validParallel))
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(c.Order) != 7 {
		t.Fatalf("order length %d", len(c.Order))
	}
	if c.Order[0] != "t" {
		t.Fatalf("trigger must be first, got %s", c.Order[0])
	}
	pos := map[string]int{}
	for i, k := range c.Order {
		pos[k] = i
	}
	// Parallel branch: a and b both before join; join before cond; cond before both branches.
	if pos["a"] >= pos["join"] || pos["b"] >= pos["join"] {
		t.Errorf("a/b must precede join: %v", c.Order)
	}
	if pos["cond"] >= pos["yes"] || pos["cond"] >= pos["no"] {
		t.Errorf("cond must precede branches: %v", c.Order)
	}
}

func TestCompileRejectsCycle(t *testing.T) {
	_, err := ValidateAndCompile(reg(), graph(t, `{
		"nodes": [
			{"key": "t", "type": "trigger.manual", "config": {}},
			{"key": "x", "type": "util.log", "config": {"message": "x"}},
			{"key": "y", "type": "util.log", "config": {"message": "y"}}
		],
		"edges": [
			{"source": "t", "target": "x"},
			{"source": "x", "target": "y"},
			{"source": "y", "target": "x"}
		]
	}`))
	if err == nil {
		t.Fatal("cycle accepted")
	}
}

func TestCompileRejectsMissingTriggerAndUnknownType(t *testing.T) {
	if _, err := ValidateAndCompile(reg(), graph(t, `{
		"nodes": [{"key": "x", "type": "util.log", "config": {"message": "x"}}], "edges": []
	}`)); err == nil {
		t.Fatal("missing trigger accepted")
	}
	if _, err := ValidateAndCompile(reg(), graph(t, `{
		"nodes": [
			{"key": "t", "type": "trigger.manual", "config": {}},
			{"key": "x", "type": "intel.notreal", "config": {"indicator": "x"}}
		],
		"edges": [{"source": "t", "target": "x"}]
	}`)); err == nil {
		t.Fatal("unknown/unregistered node type accepted")
	}
}

func TestCompileRejectsBranchEdgeOnSingleOutput(t *testing.T) {
	_, err := ValidateAndCompile(reg(), graph(t, `{
		"nodes": [
			{"key": "t", "type": "trigger.manual", "config": {}},
			{"key": "x", "type": "util.log", "config": {"message": "x"}}
		],
		"edges": [{"source": "t", "target": "x", "branch": "true"}]
	}`))
	if err == nil {
		t.Fatal("branch edge on single-output node accepted")
	}
}
