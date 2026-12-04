# SOAR Operations Runbook

## Daily operations

### Start the stack
```bash
docker compose up -d                          # Postgres 5433, Redis 6380
cd backend && go run ./cmd/soar-server        # :8080 (migrates + seeds on boot)
cd frontend && npm run dev                    # :5173 (or --port 5180 if 5173 is taken)
```

### Verify health
```bash
curl http://localhost:8080/api/v1/health
docker compose ps                             # both containers "healthy"
```

### First-boot credentials
The server prints admin/analyst/approver credentials and the demo webhook HMAC
secret on first boot. They are also in `backend/.env` (dev only).

## Common procedures

### Send a test alert
```powershell
$body = '{"title":"Test alert","severity":"high","category":"intrusion","external_id":"t1","asset":{"hostname":"WS-1"},"src_ip":"1.2.3.4"}'
$t = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$h = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes("<HMAC_SECRET>"))
$sig = -join ($h.ComputeHash([Text.Encoding]::UTF8.GetBytes("$t.$body")) | ForEach-Object { $_.ToString("x2") })
Invoke-RestMethod -Method Post -Uri "http://localhost:8080/api/v1/ingest/webhook/demo" `
  -Headers @{ 'X-SOAR-Signature' = "t=$t,v1=$sig" } -ContentType 'application/json' -Body $body
```

### Approve a pending approval
UI: Tasks & Approvals → Approve (comment required on reject).
API: `POST /api/v1/approvals/{id}/decide {"decision":"approved","comment":"..."}`.

### Recover a stuck execution
Executions whose worker lease expired are requeued automatically every 30s.
Manual force: `UPDATE executions SET status='queued' WHERE id='...'` then the
next sweep re-enqueues it. (Prefer waiting for the sweep.)

### Rotate a credential
UI: Credential Vault → Rotate (auto-generates or accepts a new secret; audited).
Connectors pick up the new envelope on their next call (config cache ≤ 60s).

### Switch an integration between fixture and live
UI: Integrations → Configure → Mode. Live requires a linked vault credential;
without one, health reports `degraded`.

## Failure recovery

| Failure | Automatic behavior | Operator action |
|---|---|---|
| Worker killed mid-run | Lease expires (≤45s) → execution requeued → completed nodes never re-run | None |
| Redis down | Executions queue in Postgres; enqueue retries on next trigger | `docker compose restart redis` |
| Postgres restart | pgx pool reconnects; in-flight executions requeue via lease expiry | None |
| Approval TTL exceeded | Sweep marks expired, run fails, admin escalation notification | Re-run the playbook |

## Performance baselines (Phase 6 loadgen)

Run: `go run ./cmd/loadgen -n 500 -c 20 -hmac <secret>`
Reference (dev laptop, `-n 300 -c 10`): ingestion **407 req/s, p95 63ms, p99 78ms**;
listing **1,371 req/s, p95 10ms**. Investigate if ingestion p95 exceeds ~150ms or
throughput drops below ~150 req/s — that was the signature of the pre-Phase-6
synchronous-correlation bug (correlation + playbook fanout now run async, bounded
to 4 concurrent background jobs to protect the DB pool).

## Upgrade procedure
1. `docker compose down` (data volumes persist)
2. Deploy the new binary — embedded migrations apply on boot
3. `docker compose up -d`, verify `/api/v1/health` and `GET /audit/verify → valid:true`

## Data retention
Configured in Settings → Data retention (default 90d alerts/executions, 30d
raw events/notifications, 365d audit). Cleanup job runs nightly.
