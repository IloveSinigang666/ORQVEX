// Package api wires HTTP routes to services. Routing uses the stdlib mux
// (Go 1.22+ method + wildcard patterns) — no third-party router.
package api

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"soar/backend/internal/alerts"
	"soar/backend/internal/audit"
	"soar/backend/internal/auth"
	"soar/backend/internal/config"
	"soar/backend/internal/engine"
	"soar/backend/internal/incidents"
	"soar/backend/internal/integrations"
	"soar/backend/internal/nodes"
	"soar/backend/internal/notify"
	"soar/backend/internal/playbooks"
)

type Server struct {
	cfg        config.Config
	log        *slog.Logger
	pool       *pgxpool.Pool
	authSvc    *auth.Service
	perms      *auth.Permissions
	audit      *audit.Store
	alerts     *alerts.Service
	incidents  *incidents.Service
	playbooks    *playbooks.Service
	registry     *nodes.Registry
	engine       *engine.Engine
	worker       *engine.Worker
	integrations *integrations.Service
	fw           *integrations.Framework
	notify       *notify.Service
	loginRL      *rateLimiter
	ingestRL     *rateLimiter
}

func NewServer(cfg config.Config, log *slog.Logger, pool *pgxpool.Pool, authSvc *auth.Service,
	perms *auth.Permissions, aud *audit.Store, alertsSvc *alerts.Service, incSvc *incidents.Service,
	pbSvc *playbooks.Service, reg *nodes.Registry, eng *engine.Engine, wrk *engine.Worker,
	intSvc *integrations.Service, fw *integrations.Framework, ntfy *notify.Service) *Server {
	return &Server{
		cfg:          cfg,
		log:          log,
		pool:         pool,
		authSvc:      authSvc,
		perms:        perms,
		audit:        aud,
		alerts:       alertsSvc,
		incidents:    incSvc,
		playbooks:    pbSvc,
		registry:     reg,
		engine:       eng,
		worker:       wrk,
		integrations: intSvc,
		fw:           fw,
		notify:       ntfy,
		loginRL:      newRateLimiter(1.0/3.0, 5), // 1 login / 3s, burst 5
		ingestRL:     newRateLimiter(50.0, 100),  // ingestion burst-friendly
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)

	// Auth
	mux.HandleFunc("POST /api/v1/auth/login", s.loginRL.limit(s.handleLogin))
	mux.HandleFunc("POST /api/v1/auth/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireAuth(s.handleMe))

	// Users (names for assignment dropdowns)
	mux.HandleFunc("GET /api/v1/users", s.requireAuth(s.handleListUsers))

	// Ingestion (HMAC webhook — signature verified in handler)
	mux.HandleFunc("POST /api/v1/ingest/webhook/{source}", s.ingestRL.limit(s.handleWebhookIngest))
	mux.HandleFunc("GET /api/v1/ingest/sources", s.requirePerm("integrations.manage", s.handleListWebhookSources))
	mux.HandleFunc("POST /api/v1/ingest/sources", s.requirePerm("integrations.manage", s.handleCreateWebhookSource))
	mux.HandleFunc("POST /api/v1/ingest/sources/{id}/rotate", s.requirePerm("integrations.manage", s.handleRotateWebhookSource))

	// Alerts
	mux.HandleFunc("POST /api/v1/alerts", s.requirePerm("alerts.write", s.handleManualIngest))
	mux.HandleFunc("POST /api/v1/alerts/import", s.requirePerm("alerts.write", s.handleImportAlerts))
	mux.HandleFunc("GET /api/v1/alerts", s.requirePerm("alerts.read", s.handleListAlerts))
	mux.HandleFunc("GET /api/v1/alerts/{id}", s.requirePerm("alerts.read", s.handleGetAlert))
	mux.HandleFunc("POST /api/v1/alerts/{id}/assign", s.requirePerm("alerts.assign", s.handleAssignAlert))
	mux.HandleFunc("POST /api/v1/alerts/{id}/status", s.requirePerm("alerts.write", s.handleAlertStatus))

	// Incidents
	mux.HandleFunc("GET /api/v1/incidents", s.requirePerm("incidents.read", s.handleListIncidents))
	mux.HandleFunc("POST /api/v1/incidents", s.requirePerm("incidents.write", s.handleCreateIncident))
	mux.HandleFunc("GET /api/v1/incidents/{id}", s.requirePerm("incidents.read", s.handleGetIncident))
	mux.HandleFunc("PATCH /api/v1/incidents/{id}", s.requirePerm("incidents.write", s.handleUpdateIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/notes", s.requirePerm("incidents.write", s.handleAddNote))
	mux.HandleFunc("POST /api/v1/incidents/{id}/tasks", s.requirePerm("incidents.write", s.handleAddTask))
	mux.HandleFunc("PATCH /api/v1/incidents/{id}/tasks/{taskID}", s.requirePerm("incidents.write", s.handleUpdateTask))
	mux.HandleFunc("POST /api/v1/incidents/{id}/evidence", s.requirePerm("incidents.write", s.handleAddEvidence))
	mux.HandleFunc("POST /api/v1/incidents/{id}/alerts", s.requirePerm("incidents.write", s.handleLinkAlert))
	mux.HandleFunc("GET /api/v1/incidents/{id}/report", s.requirePerm("incidents.read", s.handleIncidentReport))

	// Playbooks & versions
	mux.HandleFunc("GET /api/v1/node-types", s.requirePerm("playbooks.read", s.handleListNodeTypes))
	mux.HandleFunc("POST /api/v1/playbooks/validate", s.requirePerm("playbooks.read", s.handleValidateGraph))
	mux.HandleFunc("GET /api/v1/playbooks", s.requirePerm("playbooks.read", s.handleListPlaybooks))
	mux.HandleFunc("POST /api/v1/playbooks", s.requirePerm("playbooks.edit", s.handleCreatePlaybook))
	mux.HandleFunc("GET /api/v1/playbooks/{id}", s.requirePerm("playbooks.read", s.handleGetPlaybook))
	mux.HandleFunc("PATCH /api/v1/playbooks/{id}", s.requirePerm("playbooks.edit", s.handleUpdatePlaybook))
	mux.HandleFunc("POST /api/v1/playbooks/{id}/versions", s.requirePerm("playbooks.edit", s.handleAddPlaybookVersion))
	mux.HandleFunc("POST /api/v1/playbooks/{id}/run", s.requirePerm("playbooks.run", s.handleRunPlaybook))

	// Executions
	mux.HandleFunc("GET /api/v1/executions", s.requirePerm("executions.read", s.handleListExecutions))
	mux.HandleFunc("GET /api/v1/executions/{id}", s.requirePerm("executions.read", s.handleGetExecution))
	mux.HandleFunc("POST /api/v1/executions/{id}/cancel", s.requirePerm("executions.cancel", s.handleCancelExecution))
	mux.HandleFunc("POST /api/v1/executions/{id}/retry", s.requirePerm("playbooks.run", s.handleRetryExecution))

	// Notifications & scheduler
	mux.HandleFunc("GET /api/v1/notifications", s.requireAuth(s.handleListNotifications))
	mux.HandleFunc("GET /api/v1/jobs", s.requirePerm("playbooks.read", s.handleListJobs))
	mux.HandleFunc("POST /api/v1/jobs", s.requirePerm("playbooks.edit", s.handleCreateJob))
	mux.HandleFunc("PATCH /api/v1/jobs/{id}", s.requirePerm("playbooks.edit", s.handleUpdateJob))

	// Integrations & vault (Phase 4)
	mux.HandleFunc("GET /api/v1/integrations", s.requirePerm("integrations.manage", s.handleListIntegrations))
	mux.HandleFunc("POST /api/v1/integrations/{key}/test", s.requirePerm("integrations.manage", s.handleTestIntegration))
	mux.HandleFunc("PATCH /api/v1/integrations/{key}", s.requirePerm("integrations.manage", s.handleUpdateIntegration))
	mux.HandleFunc("GET /api/v1/integrations/{key}/usage", s.requirePerm("integrations.manage", s.handleIntegrationUsage))
	mux.HandleFunc("GET /api/v1/credentials", s.requirePerm("vault.read", s.handleListCredentials))
	mux.HandleFunc("POST /api/v1/credentials", s.requirePerm("vault.write", s.handleCreateCredential))
	mux.HandleFunc("POST /api/v1/credentials/{id}/rotate", s.requirePerm("vault.write", s.handleRotateCredential))
	mux.HandleFunc("POST /api/v1/alerts/{id}/enrich", s.requirePerm("alerts.write", s.handleEnrichAlert))
	mux.HandleFunc("GET /api/v1/approvals", s.requirePerm("approvals.decide", s.handleListApprovals))
	mux.HandleFunc("POST /api/v1/approvals/{id}/decide", s.requirePerm("approvals.decide", s.handleDecideApproval))
	mux.HandleFunc("GET /api/v1/reports/{report}", s.requirePerm("incidents.read", s.handleGenerateReport))

	// Audit
	mux.HandleFunc("GET /api/v1/audit", s.requirePerm("audit.read", s.handleListAudit))
	mux.HandleFunc("GET /api/v1/audit/verify", s.requirePerm("audit.read", s.handleVerifyAudit))
	mux.HandleFunc("POST /api/v1/admin/reset-data", s.requirePerm("settings.manage", s.handleResetData))
	mux.HandleFunc("GET /api/v1/notification-channels", s.requirePerm("settings.manage", s.handleListChannels))
	mux.HandleFunc("POST /api/v1/notification-channels", s.requirePerm("settings.manage", s.handleCreateChannel))
	mux.HandleFunc("PATCH /api/v1/notification-channels/{id}", s.requirePerm("settings.manage", s.handleChannelEnabled))
	mux.HandleFunc("DELETE /api/v1/notification-channels/{id}", s.requirePerm("settings.manage", s.handleDeleteChannel))
	mux.HandleFunc("POST /api/v1/notification-channels/{id}/test", s.requirePerm("settings.manage", s.handleTestChannel))

	return recoverer(s.log, requestLogger(s.log, securityHeaders(cors(s.cfg.CORSOrigins, mux))))
}

// requireAuth authenticates the request (claims land in context).
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return s.authSvc.Middleware(http.HandlerFunc(next)).ServeHTTP
}

// requirePerm authenticates AND enforces a permission.
func (s *Server) requirePerm(perm string, next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(s.authSvc.RequirePerm(s.perms, perm, next))
}
