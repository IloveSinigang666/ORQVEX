# SOAR — Security Orchestration, Automation & Response Platform

## Status

- ✅ **Interactive mockup** — every page of the product spec, fully clickable (`frontend/`)
- ✅ **Phase 1 — Foundation** — Go backend + Postgres, live API for auth / alerts / incidents / audit
- ✅ **Phase 2 — Automation Engine** — DAG compiler, Redis Streams workers, safe expression
  evaluator, node registry, retries/timeouts/cancellation, lease-based crash recovery,
  cron scheduler. Gate passes (`backend/gate-test-phase2.ps1`).
- ✅ **Phase 3 — Visual Builder** — React Flow canvas wired to the server node registry:
  server-side validation, compile-on-save versioning, live engine runs, 1:1 export/import
  round-trip. Gate passes (`frontend/gate-test-phase3.mjs`).
- ✅ **Phase 4 — Integrations** — connector framework (rate limiting, response cache,
  circuit breakers, health monitoring), 9 connectors in fixture/live modes, credential
  vault with AES-256-GCM, indicator enrichment API. Gate passes (`backend/gate-test-phase4.ps1`).
- ✅ **Phase 5 — Response & Investigation** — approval gates pause/resume executions
  (RBAC decisions, TTL expiry + escalation), alert correlation, live reports.
  Gate passes (`backend/gate-test-phase5.ps1`).
- ✅ **Phase 6 — Hardening** — security headers middleware, STRIDE threat model,
  runbook + ADRs, production TLS deployment config, dependency-free load generator,
  Redis chaos test. Baseline: 400+ req/s webhook ingestion (p95 < 65ms),
  1,300+ req/s authenticated listing. Gate passes (`backend/gate-test-phase6.ps1`).

## Run the full stack

```bash
docker compose up -d                 # Postgres 16 (:5433) + Redis 7 (:6380)

cd backend
cp .env.example .env                 # then edit secrets (or keep dev defaults)
go run ./cmd/soar-server             # migrates, seeds, listens on :8080

cd ../frontend
npm install
npm run dev                          # → http://localhost:5173 (talks to the live API)
```

Sign in with the printed admin credentials (default seed: `admin@company.com`).

### Phase gates

**Phase 1** (`backend/gate-test.ps1`): HMAC webhook ingest → normalized dedup'd alert;
incident lifecycle; hash-chained audit with DB-level tamper rejection.

**Phase 2** (`backend/gate-test-phase2.ps1`):
1. 9-node playbook with **parallel branch** + **conditional routing** completes (skipped branch propagates)
2. Real side effects: incident opened, note attached, simulated firewall action recorded, SOC notified
3. Retry policy: failing node re-runs exactly 3× with exponential backoff + jitter
4. Cancellation mid-run
5. **Kill the worker mid-execution** → lease recovery finishes the run with **zero duplicate node effects** (interrupted node resumes at attempt+1)
6. Cron scheduler fires scheduled playbooks
7. **Alert-triggered fanout**: webhook ingestion auto-starts matching playbooks → incident + simulated containment chained automatically

## Engine architecture (Phase 2)

```
backend/internal/
├─ engine/      # ValidateAndCompile (Kahn cycles, port/branch checks) → compiled JSONB snapshot;
│               # executor: ready-set scheduler, fan-in joins, per-node timeout + retry
│               # (exponential backoff + jitter), cooperative cancellation, lease heartbeat,
│               # recovery sweep; Redis Streams consumer group; cron scheduler
├─ expr/        # safe expression language: Pratt parser, allowlisted funcs (len/upper/lower/
│               # contains/now), path access only — no eval, no arbitrary code
├─ nodes/       # registry + 22 node types across triggers/conditions/transforms/
│               # collection/incident/notify/simulated-response/utility
└─ playbooks/   # CRUD, versioned compilation, per-playbook run stats
```

Execution states: queued → running → completed | failed | cancelled | timed_out.
Node states: pending → running → succeeded | failed | skipped (branch-pruned) — every attempt
is its own `node_executions` row (idempotency key: execution + node + attempt).

Frontend pages live on the engine: Playbooks (real stats, toggle, run), Execution History
(2.5s polling, node timeline, per-node logs, cancel/retry), Alert Inbox ("Run playbook"
enqueues a real run), Settings → Audit log (chain verification).

### Phase 3 — the builder is server-backed

`GET /node-types` serves the registry so the palette can never drift from what the engine
executes; `POST /playbooks/validate` compiles without persisting (the Validate button and
issue panel show authoritative errors); `POST /playbooks` + `/versions` compile-on-save
(cycles, missing required fields and invalid branches are rejected before activation);
`GET /playbooks/{id}` hydrates the canvas. Export/Import round-trips the exact wire format.
The gate builds a phishing-analysis playbook entirely in the UI, saves, runs it on the
engine (incident created), and re-imports an identical graph.

### Phase 4 — connector framework

`internal/integrations` routes every external call through: enabled/mode checks → circuit
breaker (5 consecutive failures → 30s open) → per-integration token-bucket rate limit
(429s surface to callers) → response cache (TTL per connector, e.g. AbuseIPDB 12h) →
timeout → call log (`connector_calls`, redacted summaries).

9 connectors ship in **fixture mode** (deterministic, seeded by input — labeled in the UI):
AbuseIPDB, VirusTotal, OTX, ThreatFox, MISP, Wazuh SIEM search, CrowdStrike EDR, Slack,
SMTP. **Live mode** activates per integration (Configure dialog) once a credential is
stored in the **vault** (AES-256-GCM envelope encryption; master key outside the DB;
API returns masks only; rotation audited). Intel nodes (`intel.abuseipdb`, ...) and the
Alert Inbox "Enrich indicators" button consume the same framework — `POST /alerts/{id}/enrich`
merges verdicts onto indicators.

### Phase 5 — human approval gates

`approval.gate` nodes park an execution: status → `waiting_approval`, an approval request
row + approver notifications are created, and the stream message is acked. Decisions
(`POST /approvals/{id}/decide`, `approvals.decide` permission — analyst 403s) either
resume the run (approve → node succeeded → re-enqueued) or cancel it (reject, comment
required). TTL expiry (worker sweep) fails the run with an **escalation notification to
admins**. Ingestion now also **correlates** alerts sharing indicators within 7 days
(shared correlation ID + auto-link to the open case). Three live markdown reports
(automation / integration-health / executions) generate server-side.

### Phase 6 — hardening & production readiness

Every response carries conservative security headers (`X-Content-Type-Options`,
`X-Frame-Options`, `Referrer-Policy`, `CSP default-src 'none'`, `Cache-Control: no-store`),
mirrored at the TLS edge by the production deployment (`deploy/docker-compose.prod.yml`:
Caddy 2 terminates TLS with HSTS, serves the frontend bundle, and reverse-proxies the API;
Postgres and Redis are internal-only, password-protected, with healthchecks and persistent
volumes). `docs/threat-model.md` walks STRIDE across the platform with controls + gate
status; `docs/runbook.md` covers daily ops, failure recovery, and upgrade procedure;
`docs/adr/` records the four load-bearing decisions (modular monolith, safe expressions,
fixture-first connectors, lease-based recovery).

`cmd/loadgen` (dependency-free) benchmarks ingestion + listing with p50/p95/p99. It found
a real issue: alert correlation ran **synchronously in the ingestion path**, serializing
requests (~1 req/s). Correlation + playbook fanout now run async like the engine trigger,
bounded by a gate (max 4 concurrent background jobs) so a burst can never starve the
10-connection DB pool. Result: **407 req/s ingestion (p95 63ms, p99 78ms), 1,371 req/s
listing (p95 10ms)** at `-n 300 -c 10` on a dev laptop. The Phase 6 gate also re-runs every
seeded playbook (10/10 green in expected terminal/parked states), restarts Redis mid-queue
(workers reconnect, execution completes), verifies the audit chain, and regression-checks
the vault (0 plaintext credentials).

## Aegis EDR integration

The platform links to the **Aegis EDR** project (native Windows app + agent fleet) in
both directions — detections flow in, response actions flow out.

**Inbound — EDR detections → SOAR alerts**

- Ingest endpoint: `POST /api/v1/ingest/webhook/edr` (webhook source `edr`, managed under
  `GET/POST /api/v1/ingest/sources` + `POST /api/v1/ingest/sources/{id}/rotate`, secret
  shown once).
- Signature compatibility: SOAR verifies its own timestamped scheme
  (`X-SOAR-Signature: t=<unix>,v1=hex(HMAC(secret, t + "." + body))`) **and** the EDR's
  bare scheme (`X-Aegis-Signature: hex(HMAC(secret, body))`).
- Payload compatibility: the EDR's `{kind, at, data:[detection…]}` envelope fans out —
  one normalized alert per detection, sharing the raw event for forensics (max 100/batch).
  Field aliases cover EDR naming (`sev`→severity, `hostname`→asset, `ts`→timestamp,
  `mitre`→label); IOCs are deep-scanned out of `evidence`.
- Configured on the EDR side as an outbound webhook (kind `detections`) pointing at the
  ingest URL with the source secret. Re-runs of `frontend/edr-bridge-test.mjs` read the
  secret from the EDR webhook row (single source of truth — no rotation drift).

**Outbound — SOAR playbooks → EDR response actions**

- `aegis-edr` connector (`connectors.go`): `list_endpoints`, `isolate_host`,
  `lift_isolation`. Fixture mode is deterministic; live mode calls the EDR's own API —
  actions are **proposal-only**, approved in the EDR console (the EDR keeps its
  approve-first policy).
- Environment-specific config lives on the Integrations page (Configure → mode, **Base
  URL** of the EDR API, linked **vault credential** in `email:password` form; JWT cached
  50 min). `PATCH /api/v1/integrations/{key}` accepts `baseUrl` + `credentialId`.
- Builder nodes: **`edr.isolate_host`** and **`edr.lift_isolation`** (Response category).
- Seeded playbook **EDR Containment - Aegis Bridge**: high/critical EDR detection →
  severity gate → propose isolation → in-app notification (below-threshold runs log and
  stop). Reacts automatically to webhook-ingested alerts.

Bridge verification scripts: `frontend/edr-bridge-test.mjs` (ingest wire format,
signature rejection, dedup, normalization — 13 checks) and
`frontend/edr-bridge-phase-b.mjs` (connector config, vault link, builder catalog,
playbook run — 13 checks).

### Outbound notifications: email, Discord and channels

- **Playbooks → Configure** (pencil button on every playbook row, card and table
  view) opens the Workflow Builder with that playbook loaded. Edit freely, **Save**
  creates a new version — auto-triggers use the latest version immediately.
- **`notify.email`** sends real email in live mode: set the SMTP host/port on the
  integration's **Base URL** (`host[:port]`; 587 STARTTLS, 465 implicit TLS), link a
  vault credential `username:password` (the username doubles as the **From** unless
  the node sets one). Fixture mode simulates delivery. Send results are never cached.
- **`notify.discord`** posts embeds through the Discord integration (Base URL = the
  Discord webhook URL).
- **Alert notification channels** (Settings → Notifications): every *non-deduped*
  ingested alert at/above a channel's minimum severity is pushed automatically —
  Discord embed, Slack text or generic JSON. Add channels, toggle, delete and
  test-fire from the UI; dispatch is best-effort and never slows ingestion.

## Frontend design system

The UI is a premium desktop-style console rendered as a **floating shell** (92vw × 92dvh,
max 1600 × 1000, 16px radius) with a stationary sidebar/topbar and independently scrolling
content. Dialogs, drawers and the command palette portal into the shell so overlays never
escape the window.

- **Tokens** live in `frontend/src/index.css` (light/dark). Surfaces are opaque; glass is
  reserved for shell, header, sidebar, popovers and modals, with opaque fallbacks under
  `@supports`.
- **Semantic colour** always pairs with a text label (severity, status, deltas) — never
  colour alone.
- **Type & density**: Inter for UI, IBM Plex Mono for technical IDs, 44–48px table rows,
  KPI figures at 30–32px.
- **Accessibility**: visible focus rings, `aria-sort` on sortable headers, labelled icon
  buttons, focus-managed dialogs/drawers, and `prefers-reduced-motion` support.
- Shared primitives: `src/components/ui.tsx` (badges, KPI cards, page headers, modal/drawer)
  and `src/components/DataTable.tsx`; shell chrome in `src/components/shell/`.
- Screenshots: `docs/screenshots/redesign-*.png` (light + dark).

## Interactive mockup reference

The mockup remains the design source of truth for pages not yet engine-backed
(Overview metrics, Analytics).
Screenshots in `docs/screenshots/` — mockup era plus `phase1`–`phase6` live captures.

Reusable mockup prompt for other projects: `docs/MOCKUP-PROMPT.md`.
