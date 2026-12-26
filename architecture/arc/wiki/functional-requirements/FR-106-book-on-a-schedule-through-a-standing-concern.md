---
id: FR-106
type: functional-requirement
title: Book on a schedule through a standing concern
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

# Book on a schedule through a standing concern

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a standing wish on a schedule, such as "every Friday at 10:00, book our table for two at 19:00"**, so that **a weekly routine happens without my writing each time, and never more often than I allowed**.

Draft of a slice of [robotelos#294](https://github.com/robotelos/robotelos/issues/294). Nothing here is decided: it waits for [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], and its terms (horizon, reopen, [[DT-033-concern]]) may change with that decision.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a schedule concern "Friday 10:00, book a table for two at 19:00" with a write scope its owner approved beforehand, **when** Friday 10:00 comes, **then** one run starts and books the table. (Q2)
- **Given** an engine restart around the scheduled time, **then** still exactly one run starts for that Friday. (Q2)
- *(negative)* **Given** the concern has reached its firing limit for the period, **when** its trigger fires again, **then** no run starts. (Q2)

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> Scheduling as a durable wake is point 5 of [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], the firing limit point 4 ([[QR-021-bounded-unattended-work]]). What the owner is told when the limit holds a run back is not in the issue.

## History

> Captured from [robotelos#294](https://github.com/robotelos/robotelos/issues/294), scenario Q2.
