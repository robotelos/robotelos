---
id: GOAL-010
type: goal
title: "Proactive fulfillment of ongoing responsibilities"
status: draft
created: 2026-12-15
updated: 2026-12-16
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]","[[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]]","[[FR-106-book-on-a-schedule-through-a-standing-concern]]","[[QR-021-bounded-unattended-work]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]","[[STK-004-tenant-administrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference event and schedule scenarios producing the expected authorized behavior, including cases where no action is appropriate"
baseline:
target:
horizon:
---

# Proactive fulfillment of ongoing responsibilities

## Objective

- **Purpose.** Agents can observe authorized events or schedules and start useful work without waiting for a new message. A Goal is finite; a Concern is a standing responsibility that may trigger several goals over time.
- **Advantage.** People and organizations can delegate repeated responsibilities instead of checking and prompting manually.
- **Metric.** Percentage of reference event and schedule scenarios producing the expected authorized behavior, including cases where no action is appropriate.

**Example.** A maintenance agent watches a repository for failed builds or security advisories. A relevant event starts an investigation goal; an irrelevant duplicate does not. Any change remains within granted authority.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]], [[STK-004-tenant-administrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define event and schedule scenarios, duplicate suppression, false triggers, budgets and revocation. No continuously running model loop is required. Existing decisions on concern activation remain open. Baseline, target and horizon remain open.
