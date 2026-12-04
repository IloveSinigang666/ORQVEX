package nodes

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// parseUUID shared helper.
func parseUUID(s string) (uuid.UUID, error) { return uuid.Parse(strings.TrimSpace(s)) }

// resolveIncidentID: accept "{{ nodes.x.output.incident.id }}" style results
// (config templating already reduced them to concrete values).
func resolveIncidentID(ec *ExecContext) (uuid.UUID, error) {
	v := ec.Config["incident_id"]
	if v == nil {
		return uuid.Nil, fmt.Errorf("incident_id required")
	}
	// Nested incident object passthrough.
	if m, ok := v.(map[string]any); ok {
		if id, ok := m["id"].(string); ok {
			return parseUUID(id)
		}
	}
	return parseUUID(fmt.Sprintf("%v", v))
}

// fallbackIncidentID: if config incident_id missing, take from parent outputs.
func fallbackIncidentID(ec *ExecContext) (uuid.UUID, bool) {
	for _, out := range ec.Inputs {
		if m, ok := out.(map[string]any); ok {
			if inc, ok := m["incident"].(map[string]any); ok {
				if id, ok := inc["id"].(string); ok {
					if u, err := parseUUID(id); err == nil {
						return u, true
					}
				}
			}
		}
	}
	return uuid.Nil, false
}

// ---- incident nodes (real DB writes) ----

type incidentCreate struct{ deps *Deps }

func (n *incidentCreate) Execute(ec *ExecContext) (map[string]any, error) {
	title := cfgStr(ec.Config, "title")
	if title == "" {
		return nil, fmt.Errorf("incident title required")
	}
	severity := cfgStr(ec.Config, "severity")
	if severity == "" {
		severity = "high"
	}
	priority := cfgStr(ec.Config, "priority")
	if priority == "" {
		switch severity {
		case "critical":
			priority = "P1"
		case "high":
			priority = "P2"
		case "medium":
			priority = "P3"
		default:
			priority = "P4"
		}
	}
	var alertID *uuid.UUID
	if a := firstAlertFrom(ec); a != nil {
		if idStr, ok := a["id"].(string); ok {
			if u, err := parseUUID(idStr); err == nil {
				alertID = &u
			}
		}
	}
	if n.deps == nil || n.deps.Incidents == nil {
		return nil, fmt.Errorf("incident service unavailable (missing deps)")
	}
	id, ref, err := n.deps.Incidents.CreateFromNode(ec.Context, title, severity, priority, alertID)
	if err != nil {
		return nil, fmt.Errorf("create incident: %w", err)
	}
	ec.Logger.Info("incident %s created (severity %s, priority %s)", ref, severity, priority)
	return map[string]any{"incident": map[string]any{"id": id.String(), "ref": ref, "title": title, "severity": severity}}, nil
}

type incidentUpdate struct{ deps *Deps }

func (n *incidentUpdate) Execute(ec *ExecContext) (map[string]any, error) {
	incID, err := resolveIncidentID(ec)
	if err != nil {
		if alt, ok := fallbackIncidentID(ec); ok {
			incID = alt
		} else {
			return nil, err
		}
	}
	status := cfgStr(ec.Config, "status")
	if n.deps == nil || n.deps.Incidents == nil {
		return nil, fmt.Errorf("incident service unavailable")
	}
	if err := n.deps.Incidents.UpdateStatus(ec.Context, incID, status); err != nil {
		return nil, err
	}
	ec.Logger.Info("incident status → %s", status)
	return map[string]any{"incident": map[string]any{"id": incID.String(), "status": status}}, nil
}

type incidentAddNote struct{ deps *Deps }

func (n *incidentAddNote) Execute(ec *ExecContext) (map[string]any, error) {
	incID, err := resolveIncidentID(ec)
	if err != nil {
		if alt, ok := fallbackIncidentID(ec); ok {
			incID = alt
		} else {
			return nil, err
		}
	}
	body := cfgStr(ec.Config, "body")
	if body == "" {
		return nil, fmt.Errorf("note body required")
	}
	if n.deps == nil || n.deps.Incidents == nil {
		return nil, fmt.Errorf("incident service unavailable")
	}
	if err := n.deps.Incidents.AddNote(ec.Context, incID, body); err != nil {
		return nil, err
	}
	ec.Logger.Info("note appended to incident")
	return map[string]any{"note": map[string]any{"incidentId": incID.String()}}, nil
}

type incidentTask struct{ deps *Deps }

func (n *incidentTask) Execute(ec *ExecContext) (map[string]any, error) {
	incID, err := resolveIncidentID(ec)
	if err != nil {
		if alt, ok := fallbackIncidentID(ec); ok {
			incID = alt
		} else {
			return nil, err
		}
	}
	title := cfgStr(ec.Config, "title")
	if title == "" {
		return nil, fmt.Errorf("task title required")
	}
	if n.deps == nil || n.deps.Incidents == nil {
		return nil, fmt.Errorf("incident service unavailable")
	}
	if err := n.deps.Incidents.AddTask(ec.Context, incID, title); err != nil {
		return nil, err
	}
	ec.Logger.Info("task created: %s", title)
	return map[string]any{"task": map[string]any{"incidentId": incID.String(), "title": title}}, nil
}

// ---- notifications ----

type notifyInApp struct{ deps *Deps }

func (n *notifyInApp) Execute(ec *ExecContext) (map[string]any, error) {
	title := cfgStr(ec.Config, "title")
	body := cfgStr(ec.Config, "body")
	roles := cfgStr(ec.Config, "roles")
	if title == "" {
		return nil, fmt.Errorf("notification title required")
	}
	if n.deps == nil || n.deps.Pool == nil {
		return nil, fmt.Errorf("notification service unavailable")
	}
	for _, role := range strings.Split(roles, ",") {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		if _, err := n.deps.Pool.Exec(ec.Context, `
			INSERT INTO notifications (role_target, title, body, kind)
			VALUES ($1, $2, $3, 'execution')`, role, title, body); err != nil {
			return nil, fmt.Errorf("insert notification: %w", err)
		}
	}
	ec.Logger.Info("in-app notification queued for roles [%s]", roles)
	return map[string]any{"delivered": true}, nil
}

// ---- simulated response (never touches live systems) ----

type responseBlockIP struct{ deps *Deps }

func (n *responseBlockIP) Execute(ec *ExecContext) (map[string]any, error) {
	ip := cfgStr(ec.Config, "ip")
	if ip == "" {
		return nil, fmt.Errorf("ip required")
	}
	device := cfgStr(ec.Config, "device")
	ttl := cfgStr(ec.Config, "ttl")
	params := map[string]any{"ip": ip, "device": device, "ttl": ttl, "simulated": true}
	return recordSimulatedAction(ec, n.deps, "block_ip", params, "firewall deny for %s on %s (TTL %s)", ip, device, ttl)
}

type responseIsolateHost struct{ deps *Deps }

func (n *responseIsolateHost) Execute(ec *ExecContext) (map[string]any, error) {
	asset := cfgStr(ec.Config, "asset")
	if asset == "" {
		return nil, fmt.Errorf("asset required")
	}
	params := map[string]any{"asset": asset, "simulated": true}
	return recordSimulatedAction(ec, n.deps, "isolate_host", params, "network containment for %s", asset)
}

func recordSimulatedAction(ec *ExecContext, deps *Deps, action string, params map[string]any, msg string, args ...any) (map[string]any, error) {
	ec.Logger.Warn("SIMULATION MODE — no live system contacted")
	if deps != nil && deps.Pool != nil {
		paramsJSON, _ := jsonMarshal(params)
		if _, err := deps.Pool.Exec(ec.Context, `
			INSERT INTO simulated_actions (execution_id, node_key, action, params)
			VALUES ($1, $2, $3, $4)`, ec.ExecutionID, ec.RunKey, action, paramsJSON); err != nil {
			return nil, fmt.Errorf("record simulated action: %w", err)
		}
	}
	if deps != nil && deps.Audit != nil {
		deps.Audit.Record(ec.Context, "response.simulated", action+" ("+ec.ExecutionID.String()+")")
	}
	ec.Logger.Info(msg, args...)
	return map[string]any{"action": map[string]any{
		"type": action, "params": params, "simulated": true,
		"recordedAt": time.Now().UTC().Format(time.RFC3339),
	}}, nil
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
