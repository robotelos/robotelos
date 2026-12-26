---
id: FR-003
type: functional-requirement
title: Have goals pursued through planned tasks
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: backbone
order:
goal: ["[[GOAL-007-planner-quality-proven-with-small-models]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-011-reliable-and-cost-efficient-agent-intelligence]]"]
delivery:
delivery-checked:
---

# Have goals pursued through planned tasks

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to tell an agent what I want and have it planned and carried out as tasks**, so that **the agent does what I asked, asks when something is missing, and never does work twice**.

**PROBLEM / GOAL**

A customer states what they want in their own words. The platform has to turn that into concrete, checked tasks, ask when something is missing, and never create the same work twice, even when the request is repeated.

Sources: PRD 5.3; acceptance outcome 4.

**Success metric(s).**

See [[GOAL-007-planner-quality-proven-with-small-models]]: PRD acceptance outcome 4 is demonstrated, and the small-model benchmark shows no regression on any protected slice. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-017-activate-a-goal-only-by-an-authorized-decision]], [[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]], [[FR-019-approve-the-exact-effect-before-it-happens]], [[FR-024-an-open-question-is-told-even-when-its-report-cannot-be-writ]], [[FR-025-a-reply-that-asks-for-a-value-names-the-values-already-kept]], [[FR-026-an-answer-s-time-is-taken-only-when-the-answer-s-words-show]], [[FR-027-a-day-given-in-one-message-and-a-time-in-another-make-one-re]], [[FR-028-a-person-s-correction-of-a-value-already-given-is-taken-not]], [[FR-029-failed-fallback-runs-are-reported-by-class]], [[FR-030-the-next-fallback-choice-runs-only-after-a-refusal-with-evid]], [[FR-031-the-first-choice-of-a-fallback-is-the-one-the-person-named-f]], [[FR-032-four-step-and-longer-plans-are-measured-before-the-step-limi]], [[FR-033-a-refused-step-stops-only-the-steps-that-depend-on-it]], [[FR-034-next-improvements-task-list]], [[FR-036-a-repeated-request-in-one-conversation-does-not-create-a-sec]], [[FR-050-a-placeholder-in-a-prompt-is-filled-in-before-the-model-read]], [[FR-054-a-number-that-is-not-a-time-must-not-prove-a-time]], [[FR-055-the-time-check-understands-more-than-english-markers]], [[FR-097-a-cancelled-table-can-be-booked-again-with-the-same-request]], [[FR-099-reliable-goal-outcomes]].

> [!note] Open points
> No success metric in the sources.

## History
