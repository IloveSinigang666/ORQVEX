// Administrative maintenance: the activity-data reset behind the UI
// "Refresh data" button (Settings → Danger zone). Admin-only
// (settings.manage). Transactional data is wiped — alerts, incidents,
// executions, approvals, notifications, audit, connector calls, sessions —
// while users, roles, integrations (incl. the Aegis EDR link), vault
// credentials, webhook sources and playbook definitions are preserved.
// The seeder then re-populates the demo dataset because the alert/incident
// tables are empty.
package api

import (
	"net/http"
	"strings"

	"soar/backend/internal/seed"
)

var resetTables = []string{
	"alert_indicators", "alerts", "raw_events",
	"incident_alerts", "incident_notes", "incident_tasks", "incident_timeline", "evidence", "incidents",
	"node_executions", "executions", "approval_requests", "simulated_actions",
	"notifications", "connector_calls", "audit_logs", "sessions",
}

func (s *Server) handleResetData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var totalBefore int64
	for _, t := range resetTables {
		var n int64
		if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM "+t).Scan(&n); err != nil {
			s.log.Error("reset data count", "table", t, "err", err)
			errorJSON(w, http.StatusInternalServerError, "reset failed")
			return
		}
		totalBefore += n
	}

	if _, err := s.pool.Exec(ctx, "TRUNCATE "+strings.Join(resetTables, ", ")+" RESTART IDENTITY CASCADE"); err != nil {
		s.log.Error("reset data truncate", "err", err)
		errorJSON(w, http.StatusInternalServerError, "reset failed")
		return
	}

	// Re-seed: empty alert/incident sections are re-populated; users,
	// webhook sources, playbooks and integrations are untouched.
	_, reseedErr := seed.Run(ctx, s.pool, s.log, struct {
		AdminEmail, AdminPassword, IngestSecret string
	}{s.cfg.AdminEmail, s.cfg.AdminPassword, s.cfg.IngestSecret}, s.registry)
	if reseedErr != nil {
		s.log.Error("re-seed after reset", "err", reseedErr)
	}

	// Inserted after the truncate: the audit hash chain restarts with this
	// event as its first entry.
	claims, _ := authFromContext(r)
	_ = s.audit.Insert(ctx, actorUUID(claims), claims.Name, "system.reset_data",
		"activity data cleared ("+strings.Join(resetTables, ", ")+")", clientIP(r))

	var alertsNow int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&alertsNow)
	s.log.Info("activity data reset", "rows_before", totalBefore, "reseeded", reseedErr == nil, "alerts_now", alertsNow)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"rowsCleared": totalBefore,
		"reseeded":    reseedErr == nil,
		"alertsNow":   alertsNow,
	})
}
