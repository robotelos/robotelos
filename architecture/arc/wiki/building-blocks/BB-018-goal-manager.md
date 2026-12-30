---
id: BB-018
type: building-block
title: Goal Manager
status: draft
created: 2026-12-08
updated: 2026-12-09
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]", "[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [building-block]
parent: "[[BB-016-engine-role]]"
drivers: ["[[QR-020-completion-only-on-evidence-of-the-full-objective]]", "[[QR-022-no-progress-detection-for-plan-revisions]]"]
decisions: ["[[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]"]
uses: ["[[BB-019-task-planner]]"]
location: "runtime/dataplane/internal/goals"
state: current
superseded-by:
---

# Goal Manager

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Goal state, criteria and lifecycle; one goal per run today.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
