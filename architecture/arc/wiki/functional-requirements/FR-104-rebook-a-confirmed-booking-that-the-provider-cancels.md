---
id: FR-104
type: functional-requirement
title: Rebook a confirmed booking that the provider cancels
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: ["[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]"]
tags: [functional-requirement, issue-294]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-018-goal-manager]]", "[[BB-016-engine-role]]", "[[BB-015-gateway-role]]"]
priority: Could
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Rebook a confirmed booking that the provider cancels

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a table that the restaurant cancels after my goal was achieved to be booked again while the dinner still lies ahead**, so that **I do not arrive at a restaurant that gave my table away**.

Draft of a slice of [robotelos#294](https://github.com/robotelos/robotelos/issues/294). Nothing here is decided: it waits for [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], and its terms (horizon, reopen, [[DT-033-concern]]) may change with that decision.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a confirmed table and an achieved goal, **when** the provider's cancellation arrives before the goal's horizon, **then** the goal is reopened, the planner is told that the table is no longer valid, one new reservation is made, the goal is achieved again and the person is told once. (S34a)
- *(negative)* **Given** the same goal, **when** the cancellation arrives after the horizon, **then** the goal is not reopened and no model is called. (S34b)
- *(negative)* **Given** the same cancellation delivered twice, **then** one new reservation is made. (S34c)
- *(negative)* **Given** the cancellation delivered for another account, **then** nothing changes in either account. (S34c)

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> The horizon and the choice between reopening and a linked new goal are points 1 and 2 of [[FR-103-decide-how-goals-react-to-the-world-without-a-message]]. A rebooking must respect [[FR-097-a-cancelled-table-can-be-booked-again-with-the-same-request]]. Isolation: [[QR-003-tenant-isolation]].

## History

> Captured from [robotelos#294](https://github.com/robotelos/robotelos/issues/294), scenarios S34a to S34c.
