---
id: RS-003
type: runtime-scenario
title: Recover an Operation after a crash
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[BB-016-engine-role]]", to: "[[BB-016-engine-role]]", message: "lease expires, a new epoch claims the run"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-017-execution-providers]]", message: "Lookup by idempotency key for an Operation left DISPATCHING"}
  - {from: "[[BB-017-execution-providers]]", to: "[[BB-016-engine-role]]", message: "APPLIED, NOT_APPLIED or UNKNOWN"}
  - {from: "[[BB-016-engine-role]]", to: "[[STK-005-operator]]", message: "UNKNOWN stays visible until reconciled"}
realizes: ["[[FR-021-reconcile-an-ambiguous-effect-instead-of-retrying-it]]", "[[FR-020-resume-accepted-work-after-a-process-restart]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]"]
state: current
superseded-by:
---

# Recover an Operation after a crash

> follows [[arc42]] (section 6)

## Notes

A new epoch never re-sends a DISPATCHING Operation; re-dispatch happens only for a retry-safe capability with no provider record. MCP has no lookup: writing calls pause the run.
