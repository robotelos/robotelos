---
id: FR-152
type: functional-requirement
title: "Learn what a cancellation affects and decide what to undo"
status: draft
local-authoring: true
created: 2026-12-29
updated: 2026-12-30
sources: ["[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: ["[[DR-051-a-graph-of-the-things-that-capabilities-return]]","[[FR-128-manage-independent-activities-while-conversing]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Learn what a cancellation affects and decide what to undo

## Story

As a [[STK-002-customer-or-represented-party]] I want **to be told what else hangs on something that was cancelled**, so that **I do not pay for a taxi to a dinner that no longer takes place**.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a restaurant cancels a table and a taxi was booked for it later, in another request or conversation, then one message says that the table is gone and names the taxi.
- Given the table and the taxi were asked for in one request, then the message names the taxi as well, and only the table is offered for a new booking.
- Given the person does not want a new table, then they are asked whether the taxi is to be cancelled too.
- Given the person wants the taxi cancelled, then this is a goal of its own that waits for a yes, and the finished goal is not opened again.
- Given the person says no or does not answer, then nothing that hangs on the table is cancelled.
- Given two bookings that nothing relates, then a cancellation of one does not name the other, also when their times are close.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

## Realization and evidence

- **Decisions:** [[DR-051-a-graph-of-the-things-that-capabilities-return]]; decisions 7, 14 and 15 of [ADR 0059](https://github.com/robotelos/robotelos/blob/main/docs/adr/0059-a-graph-of-the-things-capabilities-return.md).
- **Built:** the first criterion, in `local` and `dev` only (scenarios TC1 to TC10), and the second one everywhere (scenarios RD1 to RD9). The question about the taxi and its cancellation, against a simulated taxi service in `local` and `dev` only (scenarios WW1 to WW7; sections 3.61, 3.72 and 3.76 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md)).
- **Not built:** a cancellation of a ride at a real service, a cancellation that the person asks for in words, and moving the taxi when the new table is at another time.

> [!note] Taking back earlier steps while a plan still runs is not covered; it is not designed.
