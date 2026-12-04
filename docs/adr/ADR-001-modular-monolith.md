# ADR-001: Modular monolith over microservices

**Status:** Accepted

## Context
SOAR needs ingestion, a DAG engine, workers, connectors, incidents, approvals,
vault and reporting. The team is small; the deployment target is a single org.

## Decision
One Go binary (`soar-server`) with `internal/` packages as module boundaries.
Postgres for state, Redis Streams for the execution queue. Workers run in-process
(`--mode` split deferred) — DB leases already permit horizontal worker scaling.

## Consequences
- + Single deploy, single migration path, no service mesh
- + Module boundaries (`internal/`) keep packages independently testable
- - Worker scaling shares the API process (mitigated by lease design)
- - A real split later requires extracting `internal/engine` + `internal/integrations` first
