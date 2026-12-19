---
id: FR-103
type: functional-requirement
title: Decide how goals react to the world without a message
status: draft
created: 2026-12-09
updated: 2026-12-15
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [functional-requirement, issue-294]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-018-goal-manager]]", "[[BB-016-engine-role]]"]
priority: Could
lane: platform
order:
goal: ["[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]"]
delivery:
delivery-checked:
---

# Decide how goals react to the world without a message

## Story

As the [[STK-001-core-maintainer|core maintainer]] I want **one recorded decision on whether and how goals react to the world without a message from a person**, so that **observation intake, reopening and standing concerns are built once, in dependency order, and never without a security review**.

Issue: [robotelos#294](https://github.com/robotelos/robotelos/issues/294). Today Robotelos acts only when a person writes. A reservation that the restaurant cancels an hour before dinner goes unnoticed, and the goal stays achieved. The designs for this were parked until the scenario "external state change" (S34) is scheduled. This story delivers a decision and slice issues. It delivers no code.

The decision record must settle six points:

1. **Horizon.** A goal may carry a time after which it stops mattering, derived by code from a typed input and never written by the model.
2. **Reopen.** Either an achieved goal becomes active again with its own event, or a new goal is linked to the old one.
3. **Authority of a [[DT-033-concern]].** Read-only by default, writes only inside a scope its owner approved beforehand, acting with the owner's delegated identity ([[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]]).
4. **Budgets for unattended work** ([[QR-021-bounded-unattended-work]]).
5. **Scheduling.** A schedule trigger is a durable wake, not a process timer.
6. **What stays out.** Continuous model loops, a judge model for completion, guards in the behavior tree before their measurement.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** the issue, **when** the owner decides to schedule S34, **then** an ADR is merged in robotelos that records the six points with their alternatives, and slice issues are filed in dependency order.
- **Given** the issue, **when** the owner decides to keep S34 parked, **then** the reason is recorded and no slice issue is filed.
- *(negative)* **Given** the ADR is not accepted, **then** no code for observation intake, reopening or concerns is merged.

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none. The scenario drafts [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]], [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]] and [[FR-106-book-on-a-schedule-through-a-standing-concern]] wait for this decision.

> [!note] Open points
> Owner decision open: schedule S34 now, or keep it parked (closing round Q2 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]). Not before [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] and token and call counting ([[RDM-005-token-and-model-call-counting-in-the-ledger]]). No decision record exists in this wiki until robotelos has the ADR.

## Implementation plan

Follows the plan contents of `_system/workflows/implement.md` step 3. The deliverable is documents in the robotelos repository, checked at `2e0c2d7`. The plan is a draft until the human approves it.

**Files.**

- New `docs/adr/00NN-*.md` (next free number) and its row in the ADR index of `docs/README.md`.
- `docs/architecture/robotelos-agent/DESIGN-FACT-CHANGE-ENDPOINT.md` (status PROPOSED, parked) and `PLANNING-IMPROVEMENTS-ROADMAP.md` section 5 (PI-13, PI-14): status per decision.
- `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-PRD.md` rule 3 (preferences and concerns, Target).
- `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md` (scenarios K and Q) and `docs/architecture/goal-planner-behavior-plan.md` (S34).
- `docs/architecture/work-and-evidence-implementation-tasks.md` (O01, O02, O03, G01, G02): which slices they become.

**Steps.**

1. Owner answers: schedule or park. If parked, record the reason in the roadmap document and stop.
2. Draft the ADR with the six points, each with its alternatives and consequences. List every reader of the status `ACHIEVED` that a reopen would touch (`runtime/dataplane/internal/goals/goal.go`, `engine/workitems.go`, `engine/submit.go`).
3. Security review of the two new surfaces: an authenticated external intake, and work that starts without a person. Tenant isolation and authority checks are named per surface.
4. Owner accepts the ADR.
5. File the slice issues in dependency order: pending outcomes (O01), observation intake (O02), provider stub with a cancellation event (O03), horizon and reopen, concern, schedule trigger, budgets.
6. Update the documents above.

**Tests.** None for this story. Each slice carries unit tests for the pure assessment in `runtime/dataplane/internal/goals`, PostgreSQL scenarios in `runtime/internal/scenarios` with row-level security refusals, and one deterministic E2E spec per scenario ([[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]], [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]], [[FR-106-book-on-a-schedule-through-a-standing-concern]]).

**Verification.** `make docs-lint` in robotelos. The ADR is merged, and the slice issues link it.

**Risks.**

- The goal lifecycle gets a reopen transition, and every reader of "achieved" must be checked.
- The word "concern" already has a meaning in the agent PRD ([[DT-033-concern]]).
- Budgets read model calls from the ledger, which does not count them yet ([[RDM-005-token-and-model-call-counting-in-the-ledger]]).

## History

> Captured from [robotelos#294](https://github.com/robotelos/robotelos/issues/294). Corrections to the issue text, checked against the repository at `2e0c2d7`:
> - Scenario S34 is not in `ROBOTELOS-AGENT-E2E-SCENARIOS.md`. It is listed in `docs/architecture/goal-planner-behavior-plan.md` and named as a trigger in the planning documents.
> - Scenario Q in `ROBOTELOS-AGENT-E2E-SCENARIOS.md` is a long-lived concern as context ("ask before destructive production changes"). The issue's Q1 and Q2 are new scenarios with another meaning of "concern".
> - The tracker cites roadmap gate G-7 for facts without validity. G-7 is the gate of "fill from history". Architecture section 12 item 15 is the right reference.
