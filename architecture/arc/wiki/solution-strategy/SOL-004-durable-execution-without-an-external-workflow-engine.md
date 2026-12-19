---
id: SOL-004
type: solution-strategy
title: Durable execution without an external workflow engine
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-017-control-plane-background-work-stays-on-postgresql-rows-no-ri]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]", "[[DR-001-runtime-harness-execution-hosts-and-durability]]"]
state: current
superseded-by:
---

# Durable execution without an external workflow engine

> follows [[arc42]] (section 4)

**In short.** Robotelos does not use an external workflow engine such as Temporal. Its own engine writes each step to PostgreSQL before acting, so recovery after a crash, retries and "did this already happen?" are answered from one place that the team controls and can test.

## Strategy

- The engine owns progression and records every step in one [[DT-021-operation-ledger|Operation ledger]] in PostgreSQL; no DBOS, Restate or Temporal → replay, retry and recovery semantics are Robotelos's own and testable ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]).
- Temporal stays possible behind the engine port, only if measured evidence requires it.
- Control plane background work also stays on PostgreSQL rows, no queue framework ([[DR-017-control-plane-background-work-stays-on-postgresql-rows-no-ri]]).
- Task and Effect are derived from the plan and the ledger, no tables of their own → one source of truth ([[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]).
