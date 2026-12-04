# ADR-002: Safe expression evaluator instead of a scripting engine

**Status:** Accepted

## Context
Playbooks need conditional logic and config templating (`{{ nodes.x.output.y }}`).
Embedding a scripting language (JS/Lua/expr-lang) risks arbitrary code execution —
explicitly out of scope for a system that triggers consequential actions.

## Decision
A hand-written Pratt parser (`internal/expr`) supporting paths, literals,
comparisons, boolean logic and an allowlist of five functions (len, upper,
lower, contains, now). No eval. Node configs are JSON, validated against
registry field definitions; strings are templated through the same evaluator.

## Consequences
- + Provably non-Turing-complete; no I/O; no injection surface
- + Deterministic and fully unit-testable (including hostile-input tests)
- - Less expressive than a real language (accepted: complex logic belongs in nodes)
