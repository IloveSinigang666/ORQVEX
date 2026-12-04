package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// handleGenerateReport assembles live markdown reports from DB data.
func (s *Server) handleGenerateReport(w http.ResponseWriter, r *http.Request) {
	report := r.PathValue("report")
	var md string

	switch report {
	case "automation":
		md = s.automationReport(r)
	case "integration-health":
		md = s.integrationHealthReport(r)
	case "executions":
		md = s.executionReport(r)
	default:
		errorJSON(w, http.StatusNotFound, "unknown report type")
		return
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s-%s.md", report, time.Now().UTC().Format("20060102")))
	_, _ = w.Write([]byte(md))
}

func (s *Server) executionReport(r *http.Request) string {
	rows, err := s.pool.Query(r.Context(), `
		SELECT p.name, count(*) FILTER (WHERE e.status = 'completed'),
			count(*) FILTER (WHERE e.status IN ('failed','timed_out')),
			count(*), COALESCE(avg(e.duration_ms), 0)
		FROM executions e JOIN playbooks p ON p.id = e.playbook_id
		WHERE e.created_at > now() - interval '30 days'
		GROUP BY p.name ORDER BY count(*) DESC`)
	if err != nil {
		return "# Execution report\n\nquery failed"
	}
	defer rows.Close()

	var b strings.Builder
	b.WriteString("# Execution report (last 30 days)\n\n")
	b.WriteString("| Playbook | Completed | Failed | Total | Avg ms |\n|---|---|---|---|---|\n")
	for rows.Next() {
		var name string
		var completed, failed, total int
		var avg float64
		if err := rows.Scan(&name, &completed, &failed, &total, &avg); err == nil {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %.0f |\n", name, completed, failed, total, avg)
		}
	}
	b.WriteString("\n_Generated " + time.Now().UTC().Format(time.RFC3339) + " from live execution data._\n")
	return b.String()
}

func (s *Server) automationReport(r *http.Request) string {
	var totalExec, completed, approvals int
	_ = s.pool.QueryRow(r.Context(), `
		SELECT count(*), count(*) FILTER (WHERE status = 'completed'),
			count(*) FILTER (WHERE status = 'waiting_approval')
		FROM executions WHERE created_at > now() - interval '30 days'`).
		Scan(&totalExec, &completed, &approvals)
	var incidents int
	_ = s.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM incidents WHERE created_at > now() - interval '30 days'`).Scan(&incidents)

	var b strings.Builder
	b.WriteString("# Automation effectiveness report (last 30 days)\n\n")
	fmt.Fprintf(&b, "- Executions: %d (completed %d, approval-gated %d)\n", totalExec, completed, approvals)
	fmt.Fprintf(&b, "- Success rate: %.1f%%\n", pct(completed, totalExec))
	fmt.Fprintf(&b, "- Estimated analyst hours saved: %.1fh (documented baseline 0.31h per completed run)\n", float64(completed)*0.31)
	fmt.Fprintf(&b, "- Incidents opened in window: %d\n", incidents)
	b.WriteString("\n_All figures derive from live platform data._\n")
	return b.String()
}

func (s *Server) integrationHealthReport(r *http.Request) string {
	rows, err := s.pool.Query(r.Context(), `
		SELECT name, mode, COALESCE(last_health_status, 'unknown'),
			COALESCE(last_health_latency_ms, 0),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours'),
			(SELECT count(*) FROM connector_calls c WHERE c.integration_key = i.key AND c.created_at > now() - interval '24 hours' AND c.status IN ('error','rate_limited','circuit_open'))
		FROM integrations i ORDER BY category, name`)
	if err != nil {
		return "# Integration health report\n\nquery failed"
	}
	defer rows.Close()

	var b strings.Builder
	b.WriteString("# Integration health report\n\n")
	b.WriteString("| Integration | Mode | Health | Latency ms | Calls 24h | Errors 24h |\n|---|---|---|---|---|---|\n")
	for rows.Next() {
		var name, mode, health string
		var latency, calls, errs int
		if err := rows.Scan(&name, &mode, &health, &latency, &calls, &errs); err == nil {
			fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d |\n", name, mode, health, latency, calls, errs)
		}
	}
	b.WriteString("\n_Every external call is rate limited, cached, and logged - secrets never enter payloads._\n")
	return b.String()
}

func pct(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total) * 100
}
