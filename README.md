# SOAR - Security Orchestration, Automation & Response Platform

![SOAR Overview dashboard](docs/screenshots/dashboard.png)

SOAR is a security automation platform. Alerts arrive from SIEM, EDR and webhook
sources, playbooks triage and respond to them automatically, and analysts keep
control through approval gates, role based access and a tamper proof audit log.

## Highlights

- **Ingest.** Webhook, SIEM and EDR alerts are normalized, deduplicated and
  correlated into incidents.
- **Automate.** A playbook engine with parallel branches, conditions, retries,
  timeouts, cron schedules and crash recovery.
- **Build visually.** Drag and drop playbooks in a builder that compiles and
  validates everything server side.
- **Approve.** Risky actions pause for human approval. Analysts cannot approve,
  expired requests escalate to admins.
- **Integrate.** 9 connectors in fixture or live mode: AbuseIPDB, VirusTotal,
  OTX, ThreatFox, MISP, Wazuh SIEM, CrowdStrike EDR, Slack and SMTP. Pairs with
  the Aegis EDR project for detection in and containment out.
- **Protect credentials.** A vault encrypts secrets at rest with AES-256-GCM,
  the API only returns masks and rotation is audited.
- **Prove it.** An append-only, hash-chained audit log with database level
  tamper rejection.
- **Desktop app.** A Tauri shell for Windows, or use the web UI in a browser.

## Download

```bash
git clone https://github.com/IloveSinigang666/ORQVEX.git
cd ORQVEX
```

Or press the green **Code** button on GitHub and pick **Download ZIP**.

Requirements: Docker, Go 1.26 or newer, Node 22 or newer.

No prebuilt binaries are published yet. To build the Windows desktop
installer from source, run `npm run desktop:build` inside `frontend`
(needs the Rust toolchain).

## Quick start

```bash
docker compose up -d                 # Postgres 16 (:5433) + Redis 7 (:6380)

cd backend
cp .env.example .env                 # then edit secrets (or keep dev defaults)
go run ./cmd/soar-server             # migrates, seeds, listens on :8080

cd ../frontend
npm install
npm run dev                          # http://localhost:5173
```

Sign in with the seeded admin account (`admin@company.com`). The password is
printed to the server log on first boot, or set `SOAR_ADMIN_PASSWORD` in
`backend/.env`.

## Tech stack

- **Backend.** Go, Postgres 16, Redis Streams.
- **Frontend.** React 19, Vite, React Flow, Tailwind.
- **Desktop.** Tauri 2 (Windows installer).
- **Endpoint.** Go Windows service with named pipes and a DPAPI vault.
- **Deploy.** Docker Compose with Caddy TLS termination.

## Repository layout

```
backend/   Go API server, automation engine, connector framework
service/   Windows endpoint service
frontend/  React web app and Tauri desktop shell
deploy/    production compose and Caddy TLS config
docs/      threat model, runbook and architecture decision records
```

## Testing

```bash
cd backend  && go test ./...
cd service  && go test ./internal/...
cd frontend && npm run build
```

Gate scripts (`backend/gate-test*.ps1`, `frontend/gate-test-phase3.mjs`,
`frontend/edr-bridge-test.mjs`) run end-to-end checks against a live stack.

## Docs

- `docs/threat-model.md` - STRIDE model with controls
- `docs/runbook.md` - operations, recovery and upgrades
- `docs/adr/` - architecture decision records

## License

[MIT](LICENSE)
