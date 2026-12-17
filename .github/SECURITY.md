# Security Policy

## Supported versions

SOAR is under active development. Only the latest commit on the default
branch is supported — please update before reporting an issue.

## Reporting a vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Use GitHub's private vulnerability reporting instead:

1. Open the **Security** tab of this repository.
2. Click **Report a vulnerability** (private advisory).
3. Include a description, reproduction steps, and your assessment of impact
   and severity.

You can expect an initial response within 72 hours.

## Scope

| Component    | Path        | Notes                                                                 |
| ------------ | ----------- | --------------------------------------------------------------------- |
| API server   | `backend/`  | Auth, RBAC, append-only audit chain, integration credential vault      |
| Endpoint svc | `service/`  | Windows service, named-pipe control channel, DPAPI local vault         |
| Desktop app  | `frontend/` | React + Tauri shell                                                    |
| Deployment   | `deploy/`   | Caddy TLS termination, Postgres/Redis isolation                        |

Out of scope:

- The seeded demo accounts and fixture-mode integrations — they are
  intentionally non-production and documented as such.
- Issues requiring a deliberately weakened local deployment (e.g. `sslmode=disable`
  in the development docker-compose).

## Security-relevant documentation

- `docs/threat-model.md`
- `docs/adr/ADR-002-safe-expressions.md` (playbook expression sandboxing)
- `docs/adr/ADR-003-fixture-first-connectors.md`
- `docs/adr/ADR-004-lease-based-recovery.md`
