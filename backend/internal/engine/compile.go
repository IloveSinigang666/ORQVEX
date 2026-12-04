// Package engine: workflow compilation and DAG execution.
// Compile validates a node/edge graph against the node registry and produces
// the immutable JSONB snapshot the executor consumes. The engine only ever
// accepts DAGs — cycles are rejected at compile time, never discovered at runtime.
package engine

import (
	"encoding/json"
	"fmt"
	"sort"

	"soar/backend/internal/nodes"
)

type CompiledNode struct {
	Key    string          `json:"key"`
	Type   string          `json:"type"`
	Label  string          `json:"label"`
	Config json.RawMessage `json:"config"`
}

type CompiledEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Branch string `json:"branch,omitempty"` // 'true'/'false' for condition outputs
}

type CompiledGraph struct {
	VersionID string         `json:"versionId"`
	Nodes     []CompiledNode `json:"nodes"`
	Edges     []CompiledEdge `json:"edges"`
	Order     []string       `json:"order"` // topological order
}

// incoming returns edges pointing at key.
func (g *CompiledGraph) incoming(key string) []CompiledEdge {
	out := make([]CompiledEdge, 0)
	for _, e := range g.Edges {
		if e.Target == key {
			out = append(out, e)
		}
	}
	return out
}

func (g *CompiledGraph) nodeByKey(key string) CompiledNode {
	for _, n := range g.Nodes {
		if n.Key == key {
			return n
		}
	}
	return CompiledNode{}
}

func (g *CompiledGraph) keySet() map[string]bool {
	out := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		out[n.Key] = true
	}
	return out
}

// GraphInput is the wire format for create/version APIs and seeding.
type GraphInput struct {
	Nodes []struct {
		Key      string          `json:"key"`
		Type     string          `json:"type"`
		Label    string          `json:"label"`
		Config   json.RawMessage `json:"config"`
		Position struct {
			X float32 `json:"x"`
			Y float32 `json:"y"`
		} `json:"position"`
	} `json:"nodes"`
	Edges []struct {
		Source string  `json:"source"`
		Target string  `json:"target"`
		Branch *string `json:"branch"`
	} `json:"edges"`
}

// ValidateAndCompile checks the graph and returns the compiled snapshot plus
// the normalized nodes/edges for persistence.
func ValidateAndCompile(reg *nodes.Registry, in GraphInput) (*CompiledGraph, error) {
	if len(in.Nodes) == 0 {
		return nil, fmt.Errorf("graph has no nodes")
	}
	byKey := make(map[string]struct {
		typ string
		cn  *CompiledNode
	}, len(in.Nodes))
	compiled := &CompiledGraph{}

	triggerCount := 0
	seen := map[string]bool{}
	for _, n := range in.Nodes {
		if n.Key == "" || seen[n.Key] {
			return nil, fmt.Errorf("node key %q empty or duplicated", n.Key)
		}
		seen[n.Key] = true
		def := reg.Get(n.Type)
		if def == nil {
			return nil, fmt.Errorf("node %q: unknown node type %q", n.Key, n.Type)
		}
		if err := reg.ValidateConfig(n.Type, n.Config); err != nil {
			return nil, fmt.Errorf("node %q (%s): %w", n.Key, n.Type, err)
		}
		if def.Category == nodes.CategoryTrigger {
			triggerCount++
		}
		cn := &CompiledNode{Key: n.Key, Type: n.Type, Label: n.Label, Config: n.Config}
		if cn.Label == "" {
			cn.Label = def.Label
		}
		byKey[n.Key] = struct {
			typ string
			cn  *CompiledNode
		}{n.Type, cn}
		compiled.Nodes = append(compiled.Nodes, *cn)
	}
	if triggerCount == 0 {
		return nil, fmt.Errorf("no trigger node — the workflow can never start")
	}

	// Edges: endpoint existence, direction, cycle detection.
	adj := make(map[string][]string, len(in.Nodes))
	for _, e := range in.Edges {
		src, ok := byKey[e.Source]
		if !ok {
			return nil, fmt.Errorf("edge source %q does not exist", e.Source)
		}
		tgt, ok := byKey[e.Target]
		if !ok {
			return nil, fmt.Errorf("edge target %q does not exist", e.Target)
		}
		srcDef := reg.Get(src.typ)
		tgtDef := reg.Get(tgt.typ)
		if srcDef.Outputs == 0 {
			return nil, fmt.Errorf("node %q (%s) has no output port", e.Source, src.typ)
		}
		if tgtDef.Inputs == 0 {
			return nil, fmt.Errorf("node %q (%s) has no input port", e.Target, tgt.typ)
		}
		branch := ""
		if e.Branch != nil {
			branch = *e.Branch
		}
		if branch != "" && srcDef.Outputs < 2 {
			return nil, fmt.Errorf("edge %s→%s has branch %q but %s has a single output", e.Source, e.Target, branch, e.Source)
		}
		if branch == "" && srcDef.Outputs > 1 {
			return nil, fmt.Errorf("edge %s→%s must declare branch true/false (%s is conditional)", e.Source, e.Target, e.Source)
		}
		adj[e.Source] = append(adj[e.Source], e.Target)
		compiled.Edges = append(compiled.Edges, CompiledEdge{Source: e.Source, Target: e.Target, Branch: branch})
	}
	if err := detectCycle(adj); err != nil {
		return nil, err
	}

	compiled.Order = topoSort(nodeKeys(in), adj)
	return compiled, nil
}

func nodeKeys(in GraphInput) []string {
	keys := make([]string, 0, len(in.Nodes))
	for _, n := range in.Nodes {
		keys = append(keys, n.Key)
	}
	sort.Strings(keys)
	return keys
}

// detectCycle is Kahn's algorithm — leftover nodes mean a cycle.
func detectCycle(adj map[string][]string) error {
	indeg := make(map[string]int)
	for src, tgts := range adj {
		if _, ok := indeg[src]; !ok {
			indeg[src] = 0
		}
		for _, t := range tgts {
			indeg[t]++
		}
	}
	queue := make([]string, 0)
	for id, d := range indeg {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, t := range adj[id] {
			indeg[t]--
			if indeg[t] == 0 {
				queue = append(queue, t)
			}
		}
	}
	if visited != len(indeg) {
		cyclic := make([]string, 0)
		for id, d := range indeg {
			if d > 0 {
				cyclic = append(cyclic, id)
			}
		}
		return fmt.Errorf("cyclic dependency detected among nodes %v — the engine only accepts DAGs", cyclic)
	}
	return nil
}

func topoSort(keys []string, adj map[string][]string) []string {
	indeg := make(map[string]int, len(keys))
	for _, k := range keys {
		indeg[k] = 0
	}
	for _, tgts := range adj {
		for _, t := range tgts {
			indeg[t]++
		}
	}
	queue := make([]string, 0)
	for _, k := range keys { // deterministic: sorted keys
		if indeg[k] == 0 {
			queue = append(queue, k)
		}
	}
	order := make([]string, 0, len(keys))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		tgts := append([]string(nil), adj[id]...)
		sort.Strings(tgts)
		for _, t := range tgts {
			indeg[t]--
			if indeg[t] == 0 {
				queue = append(queue, t)
			}
		}
	}
	// Cycles were rejected earlier; any leftovers would be unreachable — append deterministically.
	if len(order) < len(keys) {
		inOrder := make(map[string]bool, len(order))
		for _, k := range order {
			inOrder[k] = true
		}
		for _, k := range keys {
			if !inOrder[k] {
				order = append(order, k)
			}
		}
	}
	return order
}
