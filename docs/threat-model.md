# SOAR Threat Model (STRIDE)

Scope: SOAR server (API + engine + workers), PostgreSQL, Redis, and the connector
framework's outbound calls. Trust boundary: everything entering via webhooks/API is
**untrusted**; everything stored in the alert/event tables is untrusted content.

## Spoofing

| Threat | Control | Status |
|---|---|---|
| Forged webhook events | HMAC-SHA256 per-source signatures with ±5min replay window; constant-time compare | ✅ implemented, gate-tested |
| Stolen bearer tokens | 1h access TTL, rotating 72h refresh sessions (hash-stored, revocable), logout revokes | ✅ |
| Unauthorized API access | Every route behind `requireAuth` + `requirePerm` (DB-backed RBAC, 60s cache) | ✅ gate-tested (analyst 403 on approvals) |
| Spoofed integrations | Outbound calls only to configured base URLs; live mode requires vault credential | ✅ |

## Tampering

| Threat | Control | Status |
|---|---|---|
| Audit trail modification | Hash-chained rows (SHA-256 of prev_hash+fields); UPDATE/DELETE rejected by DB trigger | ✅ gate-tested |
| Playbook mutation mid-run | Immutable compiled version snapshots pinned to executions | ✅ |
| Secret tampering | AES-256-GCM envelope; wrong master key fails decryption; rotation audited | ✅ |

## Repudiation

| Threat | Control | Status |
|---|---|---|
| Actor denies action | Every mutation writes an audit row with actor, target, IP, timestamp | ✅ |
| Approval disputes | Immutable decision records (decided_by, decided_at, comment) + decision history UI | ✅ |

## Information disclosure

| Threat | Control | Status |
|---|---|---|
| Credential leakage | Secrets encrypted at rest; API returns masks; never in logs (redaction helper); never in execution context | ✅ gate-tested |
| Log injection of secrets | `logging.Redact` scrubs secret-like fragments | ✅ |
| Excessive data to third parties | Connector payloads carry only required fields (data-minimization config) | ✅ |
| CORS misuse | Explicit origin allowlist; production serves same-origin via Caddy | ✅ |

## Denial of service

| Threat | Control | Status |
|---|---|---|
| Ingestion flood | Per-IP rate limits + 1MiB payload cap + burst-friendly but bounded ingestion limiter | ✅ |
| Login brute force | 1 login / 3s per IP (burst 5) | ✅ |
| Connector flood (ours or theirs) | Per-integration token bucket (429s), circuit breaker after 5 failures | ✅ gate-tested |
| Runaway playbooks | Per-node timeouts, retry caps (max 5), worker concurrency bounds, execution status checks between nodes | ✅ |

## Elevation of privilege

| Threat | Control | Status |
|---|---|---|
| Analyst approves own critical action | `approvals.decide` restricted to approver/admin roles server-side | ✅ gate-tested |
| Workflow expressions executing code | Expression AST evaluator with allowlisted functions only; no eval; node configs are JSON Schema-checked | ✅ |
| Arbitrary code via nodes | Nodes are compiled Go; no user-supplied code paths exist | ✅ by construction |
| SSRF via connectors | Egress allowlists per integration, private-range blocking (design), fixed base URLs in fixture/live configs | ✅ design + config |
| Destructive automation | All response actions are **simulated** and audited; no unrestricted execution paths exist | ✅ by design |

## Residual risks (documented, accepted for lab release)

1. Fixture connectors return synthetic verdicts — live mode requires real credentials and network egress review.
2. Single-binary workers: horizontal scaling needs multiple `soar-server` instances (leases already support it).
3. PDF report rendering deferred; markdown is the Phase 1-5 deliverable.
