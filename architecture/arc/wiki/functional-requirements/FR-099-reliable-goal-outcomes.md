---
id: FR-099
type: functional-requirement
title: Reliable goal outcomes
status: draft
created: 2026-12-09
updated: 2026-12-29
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [functional-requirement, issue-295]
stereotype: agile
level: feature
parent: ["[[FR-003-have-goals-pursued-through-planned-tasks]]"]
building-blocks: ["[[BB-018-goal-manager]]", "[[BB-019-task-planner]]", "[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-009-agents-reliably-achieve-desired-outcomes]]"]
delivery:
delivery-checked:
---

# Reliable goal outcomes

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **"achieved" to mean that everything I asked for was delivered, and work that stopped to stay mine to end or change**, so that **I can trust the report and never lose a conversation to work nobody can touch**.

Tracker: [robotelos#295](https://github.com/robotelos/robotelos/issues/295).

**PROBLEM / GOAL**

A review of the goal path found it sound inside a running plan and weak at three edges: work that stopped, revisions that shrink the goal, and anything that happens after a goal was achieved.

| Gap | Story |
|---|---|
| [[DT-031-stopped-work]] could not be cancelled. The starter can cancel it today. The limit of five open goals goes ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6) | [[FR-100-cancel-work-that-stopped]] |
| A [[DT-032-plan-revision]] after a changed fact can drop a promised outcome, and the goal is still reported achieved | [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]] |
| Work stopped on a refusal could not be revised, so "then try 20:00" started a second goal. Today the starter can change it if the refusal came with evidence that nothing was done | [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] |
| Nothing reacts after achievement or without a message | [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], drafts [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]], [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]], [[FR-106-book-on-a-schedule-through-a-standing-concern]] |

**Success metric(s).**

[[QR-020-completion-only-on-evidence-of-the-full-objective]] and [[QR-022-no-progress-detection-for-plan-revisions]] hold in the scenario suite. [[QR-021-bounded-unattended-work]] applies once work can start without a person.

**Scope.** in: the four gaps above · out, as the review decided: goal deadline and budget columns now (the goal path is bounded by fixed limits), continuation prompts and stagnation probes, checking evidence again before achievement, follow-ups about achieved work ([[FR-036-a-repeated-request-in-one-conversation-does-not-create-a-sec]], [[FR-097-a-cancelled-table-can-be-booked-again-with-the-same-request]]), a separate Goal Supervisor ([[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]]).

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** [[FR-100-cancel-work-that-stopped]], [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]], [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]], [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]], [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]], [[FR-106-book-on-a-schedule-through-a-standing-concern]].

> [!note] Open points
> Order and dependencies are on the roadmap: [[RDM-001-abandon-of-paused-goal-work]] to [[RDM-006-decision-on-reacting-to-external-state-changes]]. Two owner decisions are open, see the closing round of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]].
