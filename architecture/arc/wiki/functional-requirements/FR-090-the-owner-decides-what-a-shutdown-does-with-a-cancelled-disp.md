---
id: FR-090
type: functional-requirement
title: The owner decides what a shutdown does with a cancelled dispatch claim
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-217]
stereotype: agile
level: story
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The owner decides what a shutdown does with a cancelled dispatch claim

## Story

As a [[STK-005-operator|operator]] I want **a defined behaviour for a dispatch claim cancelled by shutdown**, so that **work is picked up again quickly and safely after a restart**.

Issue: [robotelos#217](https://github.com/robotelos/robotelos/issues/217).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the owner has chosen (a) or (b), When the decision is merged, Then ADR 0002 or a new ADR states the choice, the bound (for a) or the take-over delay (for b), and the outcome written for an unknown result. (documentation check)
- Given a dispatch that the harness accepted is cut short by shutdown, When another worker dispatches the same claim, Then the harness returns the original receipt and no second effect is recorded.
- Given a cut-short dispatch whose outcome is unknown, When its claim is taken over, Then the execution is recorded as `UNKNOWN`, not as succeeded or failed. (negative)
- Given option (a) is chosen, When shutdown cancels a dispatch, Then the release is written within the chosen bound although the request context is cancelled, and a failed release is logged with the claim identity.
- Given option (b) is chosen, When shutdown cancels a dispatch, Then the claim stays leased until its lease expires and no other worker takes it before. (negative)

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
