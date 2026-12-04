// Phase 2 seed: real playbook graphs (compiled via the engine compiler),
// scheduled jobs, and a dedicated recovery-test playbook.
package seed

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"

	"soar/backend/internal/engine"
	"soar/backend/internal/nodes"
	"soar/backend/internal/playbooks"
)

func seedPhase2(ctx context.Context, pool *pgxpool.Pool, log interface{ Info(string, ...any) }, reg *nodes.Registry) error {
	var playbooksCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM playbooks`).Scan(&playbooksCount); err != nil {
		return err
	}
	if playbooksCount > 0 {
		return nil
	}

	pbSvc := playbooks.NewService(pool, reg)
	cronParser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

	// ---- Critical SIEM Alert Triage: parallel branch + condition + real writes ----
	triage := engine.GraphInput{
		Nodes: []struct {
			Key      string          `json:"key"`
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Config   json.RawMessage `json:"config"`
			Position struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			} `json:"position"`
		}{
			{Key: "t", Type: "trigger.alert", Label: "Alert created", Config: json.RawMessage(`{"severity":"high"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{40, 260}},
			{Key: "fetch", Type: "collect.alert_fetch", Label: "Fetch alert", Config: json.RawMessage(`{}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{300, 260}},
			{Key: "extract", Type: "transform.extract", Label: "Extract asset", Config: json.RawMessage(`{"path":"alert.asset.hostname"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{580, 420}},
			{Key: "sev", Type: "condition.severity_gte", Label: "Critical?", Config: json.RawMessage(`{"severity":"critical"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{580, 220}},
			{Key: "inc", Type: "incident.create", Label: "Open case", Config: json.RawMessage(`{"title":"Critical alert triage - {{ alert.title }}","severity":"critical","link_alert":"yes"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{880, 120}},
			{Key: "note", Type: "incident.add_note", Label: "Triage note", Config: json.RawMessage(`{"body":"Auto-triaged by playbook: severity critical, run {{ execution.id }}."}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{1160, 120}},
			{Key: "resp", Type: "response.block_ip", Label: "Block source IP", Config: json.RawMessage(`{"ip":"{{ alert.indicators[0].value }}","device":"pfSense HQ","ttl":"24h"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{1440, 120}},
			{Key: "notify", Type: "notify.in_app", Label: "Notify SOC", Config: json.RawMessage(`{"roles":"analyst,approver","title":"Critical alert triaged","body":"Case opened and simulated containment applied ({{ alert.title }})."}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{1720, 120}},
			{Key: "log", Type: "util.log", Label: "Log sub-critical", Config: json.RawMessage(`{"level":"info","message":"Alert {{ alert.title }} below critical threshold - no case opened"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{880, 400}},
		},
		Edges: []struct {
			Source string  `json:"source"`
			Target string  `json:"target"`
			Branch *string `json:"branch"`
		}{
			{Source: "t", Target: "fetch"},
			{Source: "fetch", Target: "sev"},
			{Source: "fetch", Target: "extract"},
			{Source: "sev", Target: "inc", Branch: strPtr("true")},
			{Source: "inc", Target: "note"},
			{Source: "note", Target: "resp"},
			{Source: "resp", Target: "notify"},
			{Source: "sev", Target: "log", Branch: strPtr("false")},
		},
	}
	triageSum, err := pbSvc.Create(ctx, "Critical SIEM Alert Triage",
		"Auto-triage for critical SIEM alerts: fetch context, open a case, attach a triage note, apply simulated containment, notify SOC.",
		"Triage", triage, nil)
	if err != nil {
		return fmt.Errorf("seed triage playbook: %w", err)
	}
	log.Info("seeded playbook", "name", triageSum.Name)

	// ---- Recovery test playbook (long delays so the gate can kill mid-run) ----
	recovery := engine.GraphInput{
		Nodes: []struct {
			Key      string          `json:"key"`
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Config   json.RawMessage `json:"config"`
			Position struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			} `json:"position"`
		}{
			{Key: "t", Type: "trigger.manual", Label: "Manual run", Config: json.RawMessage(`{}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{40, 200}},
			{Key: "d1", Type: "util.delay", Label: "Delay 6s", Config: json.RawMessage(`{"seconds":6,"timeoutMs":30000,"retry":{"attempts":1}}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{300, 200}},
			{Key: "d2", Type: "util.delay", Label: "Delay 6s", Config: json.RawMessage(`{"seconds":6,"timeoutMs":30000,"retry":{"attempts":1}}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{560, 200}},
			{Key: "log", Type: "util.log", Label: "Checkpoint", Config: json.RawMessage(`{"level":"info","message":"recovery playbook reached final node - execution {{ execution.id }}"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{820, 200}},
		},
		Edges: []struct {
			Source string  `json:"source"`
			Target string  `json:"target"`
			Branch *string `json:"branch"`
		}{
			{Source: "t", Target: "d1"},
			{Source: "d1", Target: "d2"},
			{Source: "d2", Target: "log"},
		},
	}
	recoverySum, err := pbSvc.Create(ctx, "Worker Recovery Drill",
		"Long-running drill used by the Phase 2 gate: kill the worker mid-run and verify lease recovery completes without duplicate node effects.",
		"Engineering", recovery, nil)
	if err != nil {
		return fmt.Errorf("seed recovery playbook: %w", err)
	}
	log.Info("seeded playbook", "name", recoverySum.Name)

	// ---- TI feed sync (scheduled, fixture work) ----
	tiSync := engine.GraphInput{
		Nodes: []struct {
			Key      string          `json:"key"`
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Config   json.RawMessage `json:"config"`
			Position struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			} `json:"position"`
		}{
			{Key: "t", Type: "trigger.manual", Label: "Scheduler tick", Config: json.RawMessage(`{}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{40, 160}},
			{Key: "log", Type: "util.log", Label: "Sync summary", Config: json.RawMessage(`{"level":"info","message":"TI feed synchronization ran (fixture mode) - connectors land in Phase 4"}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{300, 160}},
		},
		Edges: []struct {
			Source string  `json:"source"`
			Target string  `json:"target"`
			Branch *string `json:"branch"`
		}{
			{Source: "t", Target: "log"},
		},
	}
	tiSum, err := pbSvc.Create(ctx, "Threat Intelligence Feed Synchronization",
		"Scheduled TI feed sync. Phase 2 runs fixture work; real MISP/ThreatFox connectors arrive in Phase 4.",
		"Intelligence", tiSync, nil)
	if err != nil {
		return fmt.Errorf("seed ti-sync playbook: %w", err)
	}
	log.Info("seeded playbook", "name", tiSum.Name)

	if _, err := cronParser.Parse("0 */6 * * *"); err != nil {
		return fmt.Errorf("bad seed cron: %w", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO scheduled_jobs (name, playbook_id, cron)
		VALUES ('TI feed sync - MISP', $1, '0 */6 * * *')
		ON CONFLICT (name) DO NOTHING`, tiSum.ID)
	if err != nil {
		return err
	}

	// ---- Retry-policy demo playbook: fails, retries twice, then succeeds ----
	retry := engine.GraphInput{
		Nodes: []struct {
			Key      string          `json:"key"`
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Config   json.RawMessage `json:"config"`
			Position struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			} `json:"position"`
		}{
			{Key: "t", Type: "trigger.manual", Label: "Manual run", Config: json.RawMessage(`{}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{40, 160}},
			{Key: "extract", Type: "transform.extract", Label: "Extract missing path", Config: json.RawMessage(`{"path":"does.not.exist","retry":{"attempts":3,"backoffMs":200},"timeoutMs":5000}`), Position: struct {
				X float32 `json:"x"`
				Y float32 `json:"y"`
			}{300, 160}},
		},
		Edges: []struct {
			Source string  `json:"source"`
			Target string  `json:"target"`
			Branch *string `json:"branch"`
		}{
			{Source: "t", Target: "extract"},
		},
	}
	retrySum, err := pbSvc.Create(ctx, "Retry Policy Demo",
		"Deliberately failing node (missing path) with 3 attempts at 200ms backoff - demonstrates retry policy and failure handling.",
		"Engineering", retry, nil)
	if err != nil {
		return fmt.Errorf("seed retry playbook: %w", err)
	}
	log.Info("seeded playbook", "name", retrySum.Name)

	_ = uuid.Nil
	return nil
}

func strPtr(s string) *string { return &s }
