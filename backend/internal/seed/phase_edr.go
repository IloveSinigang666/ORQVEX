// EDR bridge seed: the containment playbook that reacts to detections
// ingested from the Aegis EDR webhook.
package seed

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/internal/engine"
	"soar/backend/internal/nodes"
	"soar/backend/internal/playbooks"
)

func seedPhaseEDR(ctx context.Context, pool *pgxpool.Pool, log interface{ Info(string, ...any) }, reg *nodes.Registry) error {
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM playbooks WHERE name = 'EDR Containment - Aegis Bridge'`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	pbSvc := playbooks.NewService(pool, reg)
	graph := engine.GraphInput{
		Nodes: []gNode{
			node("t", "trigger.alert", "EDR detection", `{"severity":"high"}`, 40, 240),
			node("fetch", "collect.alert_fetch", "Fetch alert", `{}`, 300, 240),
			node("sev", "condition.severity_gte", "High or above", `{"severity":"high"}`, 560, 240),
			node("edr", "edr.isolate_host", "Propose EDR isolation", `{"host":"{{ alert.asset.hostname }}","reason":"SOAR: {{ alert.title }} ({{ alert.sourceRef }})"}`, 820, 120),
			// Placeholder recipient: replace with your own email (and set the
			// smtp-email integration to live with your SMTP credential).
			node("mail", "notify.email", "Email alert", `{"to":"your-email@example.com","subject":"SOAR: {{ alert.title }} on {{ alert.asset.hostname }}","body":"Detection: {{ alert.title }}\nAsset: {{ alert.asset.hostname }}\nSeverity: {{ alert.severity }}\nDetection ID: {{ alert.sourceRef }}\n\n{{ alert.description }}\n\nContainment has been proposed on the Aegis EDR (pending console approval)."}`, 1080, 120),
			node("notify", "notify.in_app", "Notify analysts", `{"roles":"analyst,approver","title":"EDR containment proposed","body":"{{ alert.title }} on {{ alert.asset.hostname }} - approve or reject in the EDR console."}`, 1340, 120),
			node("log", "util.log", "Below threshold", `{"level":"info","message":"Detection below high severity - containment not proposed."}`, 820, 380),
		},
		Edges: []gEdge{
			edge("t", "fetch"),
			edge("fetch", "sev"),
			edgeB("sev", "edr", "true"),
			edge("edr", "mail"),
			edge("mail", "notify"),
			edgeB("sev", "log", "false"),
		},
	}

	sum, err := pbSvc.Create(ctx, "EDR Containment - Aegis Bridge",
		"High/critical detection from the Aegis EDR webhook: propose host isolation on the EDR (approved in the EDR console), then email + in-app notification. Set your own recipient on the email node and configure the smtp-email integration to live.",
		"Endpoint", graph, nil)
	if err != nil {
		return fmt.Errorf("seed edr bridge playbook: %w", err)
	}
	log.Info("seeded playbook", "name", sum.Name)
	return nil
}
