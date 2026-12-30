---
id: BB-019
type: building-block
title: Task Planner
status: draft
created: 2026-12-08
updated: 2026-12-09
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]", "[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [building-block]
parent: "[[BB-016-engine-role]]"
drivers: ["[[QR-004-the-model-cannot-grant-authority]]", "[[QR-020-completion-only-on-evidence-of-the-full-objective]]", "[[QR-022-no-progress-detection-for-plan-revisions]]"]
decisions: ["[[DR-029-typed-ports-derivation-and-progressive-disclosure]]"]
uses: ["[[BB-020-behavior-tree]]"]
location: "runtime/dataplane/planning/taskplanner"
state: current
superseded-by:
---

# Task Planner

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Selects capabilities from an index, plans, derives over typed ports, validates and revises the plan.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
