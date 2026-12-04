// Package seed idempotently populates roles, permissions, demo users,
// a webhook source and a small set of synthetic lab alerts/incidents on
// first boot. Everything seeded is clearly labeled as synthetic demo data.
package seed

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"soar/backend/internal/alerts"
	"soar/backend/internal/nodes"
)

var rolePermissions = map[string][]string{
	"admin":    {"*"},
	"analyst":  {"alerts.read", "alerts.write", "alerts.assign", "incidents.read", "incidents.write", "incidents.close", "playbooks.read", "executions.read"},
	"approver": {"alerts.read", "incidents.read", "playbooks.read", "executions.read", "approvals.decide", "audit.read"},
	"viewer":   {"alerts.read", "incidents.read", "playbooks.read", "executions.read"},
}

// permissions referenced anywhere in the codebase (superset for future phases)
var allPermissions = []string{
	"alerts.read", "alerts.write", "alerts.assign",
	"incidents.read", "incidents.write", "incidents.close",
	"playbooks.read", "playbooks.edit", "playbooks.run",
	"executions.read", "executions.cancel",
	"approvals.decide",
	"integrations.manage", "vault.read", "vault.write",
	"settings.manage", "audit.read",
}

func expand(perms []string) []string {
	for _, p := range perms {
		if p == "*" {
			return allPermissions
		}
	}
	return perms
}

type Result struct {
	WebhookSecret string
	WebhookSource string
	APIKey        string
	AdminEmail    string
	AdminPassword string
}

// Run seeds baseline data if the database is empty. Returns connection
// secrets for the operator (printed once by main).
func Run(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, cfgSeed struct {
	AdminEmail, AdminPassword, IngestSecret string
}, registry *nodes.Registry) (Result, error) {
	res := Result{AdminEmail: cfgSeed.AdminEmail, AdminPassword: cfgSeed.AdminPassword}

	// ---- roles & permissions ----
	for role := range rolePermissions {
		_, err := pool.Exec(ctx, `INSERT INTO roles (name) VALUES ($1) ON CONFLICT DO NOTHING`, role)
		if err != nil {
			return res, err
		}
	}
	for _, perm := range allPermissions {
		_, err := pool.Exec(ctx, `INSERT INTO permissions (name) VALUES ($1) ON CONFLICT DO NOTHING`, perm)
		if err != nil {
			return res, err
		}
	}
	for role, perms := range rolePermissions {
		for _, perm := range expand(perms) {
			_, err := pool.Exec(ctx, `
				INSERT INTO role_permissions (role_id, permission_id)
				SELECT r.id, p.id FROM roles r, permissions p
				WHERE r.name = $1 AND p.name = $2
				ON CONFLICT DO NOTHING`, role, perm)
			if err != nil {
				return res, err
			}
		}
	}

	// ---- users ----
	seedUser := func(email, name, password, role string) error {
		var count int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE lower(email) = lower($1)`, email).Scan(&count)
		if err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), 10)
		if err != nil {
			return err
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO users (email, name, password_hash, role_id)
			SELECT $1, $2, $3, r.id FROM roles r WHERE r.name = $4`,
			email, name, string(hash), role)
		if err != nil {
			return err
		}
		log.Info("seeded user", "email", email, "role", role)
		return nil
	}
	users := []struct{ email, name, password, role string }{
		{cfgSeed.AdminEmail, "Administrator", cfgSeed.AdminPassword, "admin"},
		{"maya.chen@company.com", "Maya Chen", "soar-analyst-demo", "analyst"},
		{"derek.okafor@company.com", "Derek Okafor", "soar-analyst-demo", "analyst"},
		{"sarah.lindqvist@company.com", "Sarah Lindqvist", "soar-approver-demo", "approver"},
	}
	for _, u := range users {
		if err := seedUser(u.email, u.name, u.password, u.role); err != nil {
			return res, err
		}
	}

	// ---- webhook source ----
	var sourceCount int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM webhook_sources`).Scan(&sourceCount)
	if err != nil {
		return res, err
	}
	res.WebhookSource = "demo"
	res.WebhookSecret = cfgSeed.IngestSecret
	if sourceCount == 0 {
		_, err = pool.Exec(ctx, `INSERT INTO webhook_sources (name, secret) VALUES ('demo', $1)`, cfgSeed.IngestSecret)
		if err != nil {
			return res, err
		}
		log.Info("seeded webhook source", "source", "demo")
	} else {
		// Report the existing secret so operators can always test.
		err = pool.QueryRow(ctx, `SELECT secret FROM webhook_sources WHERE name = 'demo'`).Scan(&res.WebhookSecret)
		if err != nil {
			return res, err
		}
	}

	// ---- synthetic demo alerts + one incident (lab data only) ----
	var alertCount int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&alertCount)
	if err != nil {
		return res, err
	}
	if alertCount == 0 {
		if err := seedDemoAlerts(ctx, pool, log); err != nil {
			return res, err
		}
		log.Info("seeded synthetic demo alerts (authorized lab data only)")
	}

	// ---- Phase 2: playbooks + scheduled jobs ----
	if err := seedPhase2(ctx, pool, log, registry); err != nil {
		return res, err
	}
	// ---- Phase 5: approval-gated playbook ----
	if err := seedPhase5(ctx, pool, log, registry); err != nil {
		return res, err
	}
	if err := seedPhaseEDR(ctx, pool, log, registry); err != nil {
		return res, err
	}
	return res, nil
}

func seedDemoAlerts(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	svc := alerts.NewService(pool, time.Minute) // wide window: no demo self-dedup

	synthetic := []string{
		`{"title":"Repeated authentication failures on VPN gateway","description":"47 failed authentications for svc_backup from 185.220.101.45 within 10 minutes. Pattern consistent with password spraying (T1110.003).","severity":"critical","confidence":86,"category":"auth_anomaly","external_id":"waz-991001","timestamp":"` + recent(-160) + `","asset":{"hostname":"VPN-GW-01","ip":"10.4.1.1","os":"Linux 5.15","owner":"IT Ops"},"src_ip":"185.220.101.45","user":"svc_backup","tags":["mitre:T1110","brute-force"]}`,
		`{"title":"C2 beaconing pattern detected","description":"Periodic HTTPS callbacks every 300s from WS-FIN-2041 to cdn-metrics[.]com. JA3 fingerprint matches known implant family.","severity":"critical","confidence":92,"category":"intrusion","external_id":"cs-552901","timestamp":"` + recent(-95) + `","asset":{"hostname":"WS-FIN-2041","ip":"10.4.2.41","os":"Windows 11 23H2","owner":"Finance"},"domain":"cdn-metrics.com","dst_ip":"45.133.1.87","tags":["mitre:T1071","c2"]}`,
		`{"title":"Phishing email reported by user","description":"User-reported message impersonating the invoice portal with credential-harvesting link. Header analysis shows spoofed display name. AUTHORIZED LAB TEST MESSAGE.","severity":"high","confidence":78,"category":"phishing","external_id":"ml-77104","timestamp":"` + recent(-70) + `","asset":{"hostname":"WS-HR-0087","ip":"10.4.3.87","os":"Windows 11 23H2","owner":"HR"},"url":"https://invoice-desk.top/auth","email":"billing@invoice-desk.top","tags":["mitre:T1566","test-data"]}`,
		`{"title":"Suspicious binary execution","description":"EDR flagged unsigned binary writing to scheduled task locations. Dropped from user temp directory on LT-ENG-117.","severity":"high","confidence":81,"category":"malware","external_id":"s1-33112","timestamp":"` + recent(-45) + `","asset":{"hostname":"LT-ENG-117","ip":"10.4.4.117","os":"Windows 11 23H2","owner":"Engineering"},"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","tags":["mitre:T1053"]}`,
		`{"title":"Impossible travel sign-in","description":"Sign-in for a.admin from two geographies within 14 minutes. Conditional access reported new device fingerprint. MFA challenge failed 3 times.","severity":"high","confidence":74,"category":"auth_anomaly","external_id":"waz-991148","timestamp":"` + recent(-30) + `","asset":{"hostname":"SRV-DC01","ip":"10.4.1.10","os":"Windows Server 2022","owner":"IT Ops"},"src_ip":"91.240.118.222","user":"a.admin","tags":["mitre:T1078"]}`,
		`{"title":"Port scan from internal host","description":"Single-source scan of 128 packets across ports 22,80,443,3389 from a finance subnet workstation. Below triage threshold.","severity":"low","confidence":55,"category":"intrusion","external_id":"spl-44021","timestamp":"` + recent(-20) + `","asset":{"hostname":"WS-FIN-2041","ip":"10.4.2.41","os":"Windows 11 23H2","owner":"Finance"},"src_ip":"10.4.2.41","tags":["recon"]}`,
		`{"title":"Data staged on file server","description":"Large archive copied to removable media outside business hours. DLP policy exfil-lab matched on SRV-FILE-01. Synthetic lab event.","severity":"medium","confidence":63,"category":"policy","external_id":"spl-44088","timestamp":"` + recent(-12) + `","asset":{"hostname":"SRV-FILE-01","ip":"10.4.1.30","os":"Windows Server 2022","owner":"IT Ops"},"user":"finance_app","tags":["dlp","staging"]}`,
		`{"title":"New CVE affecting asset fleet","description":"CVSS 9.1 advisory affects SRV-EXCH02; exploit observed in the wild. Patch available from vendor. Vulnerability intel check (lab).","severity":"medium","confidence":70,"category":"vulnerability","external_id":"vuln-9002","timestamp":"` + recent(-5) + `","asset":{"hostname":"SRV-EXCH02","ip":"10.4.1.22","os":"Windows Server 2022","owner":"IT Ops"},"tags":["cve","patching"]}`,
	}

	var firstAlertID string
	for _, raw := range synthetic {
		res, err := svc.Ingest(ctx, nil, "demo", "webhook", "127.0.0.1", true, []byte(raw))
		if err != nil {
			return fmt.Errorf("seed demo alert: %w", err)
		}
		if firstAlertID == "" {
			firstAlertID = res.Alert.ID
		}
	}

	// One demo incident with linked alert + timeline, so the workspace isn't empty.
	_, err := pool.Exec(ctx, `
		WITH inc AS (
			INSERT INTO incidents (ref, title, severity, priority, status, created_by)
			VALUES ('INC-' || to_char(now(), 'YYYY') || '-' || lpad(nextval('incident_ref_seq')::text, 4, '0'),
				'Credential stuffing against VPN gateway', 'critical', 'P1', 'investigating', NULL)
			RETURNING id
		)
		INSERT INTO incident_timeline (incident_id, kind, text)
		SELECT id, 'auto', 'Seeded demo case — credential stuffing investigation (synthetic lab data).' FROM inc
		RETURNING (SELECT id FROM inc)`)
	if err != nil {
		return err
	}

	// Link the first synthetic alert to the seeded incident.
	if firstAlertID != "" {
		_, _ = pool.Exec(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id)
			SELECT i.id, $1 FROM incidents i WHERE i.status <> 'closed' LIMIT 1
			ON CONFLICT DO NOTHING`, firstAlertID)
	}
	return nil
}

// recent returns an RFC3339 timestamp n minutes ago.
func recent(minutesAgo int) string {
	return time.Now().UTC().Add(time.Duration(minutesAgo) * time.Minute).Format("2006-01-02T15:04:05Z07:00")
}
