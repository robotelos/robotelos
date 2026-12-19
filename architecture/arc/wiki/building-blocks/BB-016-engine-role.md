---
id: BB-016
type: building-block
title: Engine role
status: draft
created: 2026-12-08
updated: 2026-12-09
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]", "[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [building-block]
parent: "[[BB-002-data-plane]]"
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[QR-004-the-model-cannot-grant-authority]]", "[[QR-020-completion-only-on-evidence-of-the-full-objective]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]"]
uses: ["[[BB-014-release-store]]", "[[BB-018-goal-manager]]", "[[BB-017-execution-providers]]"]
location: "runtime/dataplane/engine"
state: current
superseded-by:
---

# Engine role

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Claims a run with fence epoch and lease, computes one decision from committed state, commits it only if nothing changed, and dispatches Operations through providers. The trusted broker that holds credentials.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
