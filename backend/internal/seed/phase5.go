// Phase 5 seed: the approval-gated endpoint isolation playbook.
package seed

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/internal/engine"
	"soar/backend/internal/nodes"
	"soar/backend/internal/playbooks"
)

type gNode = struct {
	Key      string          `json:"key"`
	Type     string          `json:"type"`
	Label    string          `json:"label"`
	Config   json.RawMessage `json:"config"`
	Position struct {
		X float32 `json:"x"`
		Y float32 `json:"y"`
	} `json:"position"`
}

type gEdge = struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Branch *string `json:"branch"`
}

func node(key, typ, label string, cfg string, x, y float32) gNode {
	n := gNode{Key: key, Type: typ, Label: label, Config: json.RawMessage(cfg)}
	n.Position.X = x
	n.Position.Y = y
	return n
}

func edge(s, t string) gEdge      { return gEdge{Source: s, Target: t} }
func edgeB(s, t, b string) gEdge  { return gEdge{Source: s, Target: t, Branch: &b} }

func seedPhase5(ctx context.Context, pool *pgxpool.Pool, log interface{ Info(string, ...any) }, reg *nodes.Registry) error {
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM playbooks WHERE name = 'Endpoint Isolation - Approval Required'`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	pbSvc := playbooks.NewService(pool, reg)
	graph := engine.GraphInput{
		Nodes: []gNode{
			node("t", "trigger.alert", "Critical EDR alert", `{"severity":"critical"}`, 40, 240),
			node("fetch", "collect.alert_fetch", "Fetch alert", `{}`, 300, 240),
			node("inc", "incident.create", "Open case", `{"title":"Endpoint isolation pending - {{ alert.title }}","severity":"critical","priority":"P1","link_alert":"yes"}`, 560, 240),
			node("gate", "approval.gate", "Approve isolation", `{"roles":"approver,admin","ttl_hours":4}`, 820, 240),
			node("note", "incident.add_note", "Record decision", `{"body":"Isolation APPROVED - simulated containment executed."}`, 1080, 120),
			node("resp", "response.isolate_host", "Isolate host", `{"asset":"{{ alert.asset.hostname }}"}`, 1340, 120),
		},
		Edges: []gEdge{
			edge("t", "fetch"),
			edge("fetch", "inc"),
			edge("inc", "gate"),
			edge("gate", "note"),
			edge("note", "resp"),
		},
	}

	sum, err := pbSvc.Create(ctx, "Endpoint Isolation - Approval Required",
		"Critical EDR alert: open a P1 case, pause for an authorized approval, then execute simulated network containment.",
		"Endpoint", graph, nil)
	if err != nil {
		return fmt.Errorf("seed approval playbook: %w", err)
	}
	log.Info("seeded playbook", "name", sum.Name)
	return nil
}
