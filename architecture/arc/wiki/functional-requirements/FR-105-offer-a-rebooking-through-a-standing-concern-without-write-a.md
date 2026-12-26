---
id: FR-105
type: functional-requirement
title: Offer a rebooking through a standing concern without write authority
status: draft
created: 2026-12-09
updated: 2026-12-15
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: ["[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]"]
tags: [functional-requirement, issue-294]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-016-engine-role]]", "[[BB-018-goal-manager]]"]
priority: Could
lane: platform
order:
goal: ["[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]"]
delivery:
delivery-checked:
---

# Offer a rebooking through a standing concern without write authority

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to leave a standing wish such as "if a booking of mine is cancelled, tell me and offer to rebook"**, so that **I hear about a cancellation at once and still decide myself whether anything is booked**.

Draft of a slice of [robotelos#294](https://github.com/robotelos/robotelos/issues/294). Nothing here is decided: it waits for [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], and its terms (horizon, reopen, [[DT-033-concern]]) may change with that decision.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a concern "if a booking of mine is cancelled, offer to rebook" with no approved write scope, **when** a booking of its owner is cancelled, **then** a goal starts that asks the owner. (Q1)
- *(negative)* **Given** that goal, **when** the owner has not said yes, **then** nothing is booked. (Q1)
- **Given** that goal, **when** the owner says yes, **then** one table is booked.

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> The third criterion is implied by Q1 ("does not book until the owner says yes") and is not spelled out in the issue. Authority of a concern is point 3 of [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], see [[QR-004-the-model-cannot-grant-authority]]. Bounds: [[QR-021-bounded-unattended-work]].

## History

> Captured from [robotelos#294](https://github.com/robotelos/robotelos/issues/294), scenario Q1.
