# ADR-004: DB leases for execution recovery

**Status:** Accepted

## Context
Workers execute multi-node playbooks. A killed worker must not lose executions
nor duplicate completed node effects. Options: Redis visibility timeouts,
stream PEL/XAUTOCLAIM, or DB leases.

## Decision
`executions.lease_expires_at` (45s TTL, 10s heartbeat). A 30s sweep requeues
expired-lease runs. Node attempts are rows keyed (execution, node, attempt);
recovery marks interrupted attempts `failed` and resumes at attempt+1. Succeeded
nodes are never re-run — completed work is idempotent by construction.

## Consequences
- + Postgres is the single source of truth (works even if Redis is rebuilt)
- + No duplicate side effects (gate-tested with a real kill)
- - Up to 45s delay on recovery (acceptable for SOC automation)
- - Requires the sweep to run on at least one live instance
