# ADR-003: Fixture-first connector framework

**Status:** Accepted

## Context
Threat-intelligence and EDR/SIEM connectors need real API keys and network egress.
CI, demos and the development loop must not depend on either — and simulated data
must never be presented as real (development rule #1).

## Decision
Every connector implements a deterministic `Fixture(action, params)` returning data
seeded by the input hash, and an optional `ExecuteLive`. The `integrations.mode`
column (fixture|live) is per-integration, set from the UI, and surfaced as a
"FIXTURE DATA" badge. The framework (rate limit, cache, circuit breaker, call log)
behaves identically in both modes so the paths are exercised equally.

## Consequences
- + Full pipeline testable with zero credentials; CI needs no network
- + Switching to live is a config change, not a code change
- - Fixture verdicts must never be triaged as real (UI badge + docs mitigate)
