---
id: FR-004
type: functional-requirement
title: Execute work durably with safe effects
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-002-data-plane]]", "[[BB-003-harness]]"]
priority: Must
lane: backbone
order:
goal: ["[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Execute work durably with safe effects

## Story

As a [[STK-005-operator|operator]] I want **to have accepted work survive failures and external effects reconciled, never duplicated**, so that **I can recover from any failure without double bookings or guessed outcomes**.

**PROBLEM / GOAL**

Processes crash and networks fail in the middle of an external call, such as a booking. Retrying blindly can book twice; giving up loses accepted work. The platform must know exactly what happened and recover without guessing.

Sources: PRD 5.2 and 5.4; acceptance outcome 6.

**Success metric(s).**

See [[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]: 0 duplicate or lost effects in the fault-injection suite (PRD acceptance outcome 6). The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-020-resume-accepted-work-after-a-process-restart]], [[FR-021-reconcile-an-ambiguous-effect-instead-of-retrying-it]], [[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]], [[FR-063-harden-provider-resilience-health-reporting-and-policy-based]], [[FR-090-the-owner-decides-what-a-shutdown-does-with-a-cancelled-disp]].

> [!note] Open points
> No success metric in the sources.

## History
