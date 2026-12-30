---
id: BB-002
type: building-block
title: Data plane
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[QR-003-tenant-isolation]]", "[[QR-004-the-model-cannot-grant-authority]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]"]
uses: ["[[BB-003-harness]]"]
location: "cmd/robotelos-data-plane, runtime/dataplane"
state: current
superseded-by:
---

# Data plane

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Admits and advances accepted customer work: the gateway and the engine, conversations, goals, plans and the Operation ledger.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
