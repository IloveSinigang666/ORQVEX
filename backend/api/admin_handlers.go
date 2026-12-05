// Administrative maintenance: the activity-data reset behind the UI
// "Refresh data" button (Settings → Danger zone). Admin-only
// (settings.manage). Transactional data is wiped - alerts, incidents,
// executions, approvals, notifications, audit, connector calls, sessions -
// while users, roles, integrations (incl. the Aegis EDR link), vault
// credentials, webhook sources and playbook definitions are preserved.
// The seeder then re-populates the demo dataset because the alert/incident
// tables are empty.
package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"soar/backend/seed"
)

var resetTables = []string{
	"alert_indicators", "alerts", "raw_events",
	"incident_alerts", "incident_notes", "incident_tasks", "incident_timeline", "evidence", "incidents",
	"node_executions", "executions", "approval_requests", "simulated_actions",
	"notifications", "connector_calls", "audit_logs", "sessions",
}

func (s *Server) handleResetData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Optional body {"includeDemo": bool} - default true preserves the
	// historical behavior (demo dataset re-created after the wipe). The
	// desktop sample-data toggle sends false for a clean install state.
	includeDemo := true
	var body struct {
		IncludeDemo *bool `json:"includeDemo"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil && body.IncludeDemo != nil {
			includeDemo = *body.IncludeDemo
		}
	}

	var totalBefore int64
	for _, t := range resetTables {
		n, err := s.q.CountTable(ctx, t)
		if err != nil {
			s.log.Error("reset data count", "table", t, "err", err)
			errorJSON(w, http.StatusInternalServerError, "reset failed")
			return
		}
		totalBefore += n
	}

	if err := s.q.TruncateActivityTables(ctx, resetTables); err != nil {
		s.log.Error("reset data truncate", "err", err)
		errorJSON(w, http.StatusInternalServerError, "reset failed")
		return
	}

	// Re-seed: empty alert/incident sections are re-populated; users,
	// webhook sources, playbooks and integrations are untouched. Skipped
	// when the caller asked for a clean (no sample data) state.
	var reseedErr error
	if includeDemo {
		_, reseedErr = seed.Run(ctx, s.q, s.log, seed.Config{
			AdminEmail: s.cfg.AdminEmail, AdminPassword: s.cfg.AdminPassword, IngestSecret: s.cfg.IngestSecret,
			SampleData:       true,
			IngestSourceName: "demo",
		}, s.registry)
		if reseedErr != nil {
			s.log.Error("re-seed after reset", "err", reseedErr)
		}
	}

	// Inserted after the truncate: the audit hash chain restarts with this
	// event as its first entry.
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(ctx, actorUUID(claims), claims.Name, "system.reset_data",
		"activity data cleared ("+strings.Join(resetTables, ", ")+")", clientIP(r))

	alertsNow, _ := s.q.CountTable(ctx, "alerts")
	s.log.Info("activity data reset", "rows_before", totalBefore, "reseeded", includeDemo && reseedErr == nil, "alerts_now", alertsNow)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"rowsCleared": totalBefore,
		"reseeded":    includeDemo && reseedErr == nil,
		"alertsNow":   alertsNow,
	})
}
