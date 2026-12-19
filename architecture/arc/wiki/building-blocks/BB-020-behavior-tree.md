---
id: BB-020
type: building-block
title: Behavior Tree
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-016-engine-role]]"
drivers: []
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]"]
uses: ["[[BB-021-semantic-capability-layer]]"]
location: "runtime/dataplane/internal/planning/behavior"
state: current
superseded-by:
---

# Behavior Tree

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Executable behavior lowered from the plan (Sequence, Fallback, Await, AwaitInput, Capability), recomputed on every step. No condition or guard nodes.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
