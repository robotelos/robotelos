---
id: FR-102
type: functional-requirement
title: Revise stopped work instead of starting a second goal
status: draft
created: 2026-12-09
updated: 2026-12-29
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [functional-requirement, issue-293]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-016-engine-role]]", "[[BB-019-task-planner]]", "[[BB-018-goal-manager]]"]
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Revise stopped work instead of starting a second goal

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **my answer to a refusal ("then try 20:00") to change the work that stopped**, so that **one dinner stays one goal, and the planner knows what was already refused**.

Issue: [robotelos#293](https://github.com/robotelos/robotelos/issues/293). Before robotelos#293 the answer started a second, unrelated goal, and the first stayed active with its [[DT-031-stopped-work]]. Today the starter's answer changes the stopped goal if the work is revisable (see below). The flow is [[RS-006-revise-the-same-goal-after-a-refusal]].

Work is revisable when it stopped because a step was refused with evidence that nothing was done, or because the plan finished without meeting the goal's criteria. Work that stopped for an [[DT-030-unknown-outcome]] or an internal fault is not revisable. It still needs a person to look at it.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a dinner request where the restaurant refuses 19:00 with evidence and the work stopped as revisable, **when** the person says "then try 20:00", **then** the plan of the same goal is revised once, 20:00 is booked once, the goal is achieved and the owner holds one goal for this dinner.
- **Given** the same refusal, **when** the planner's revision proposes 19:00 again, **then** the planner is asked again and told that it repeats a refused step. **When** it still repeats it, **then** the person is told that the change could not be planned, and nothing is sent.
- **Given** a plan that finished without meeting the goal's criteria, **then** the stop report gives the business reason, not an internal error, and the work is revisable.
- **Given** a process crash after the stopped work is resumed and before the planner is called, **when** the engine restarts, **then** the planner is called once and one table is booked.
- *(negative)* **Given** work stopped with an unknown reservation, **when** the person says "try 20:00", **then** no revision is recorded and the words become new work, as today. No second booking is placed over an unknown one.
- *(negative)* **Given** revisable stopped work of another person, **when** someone else asks for a change, **then** the request is refused.
- *(negative)* **Given** revisable work that has used its two revisions, **when** the person asks again, **then** the change is refused and the person is told.

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> Built today for the person who started the work (robotelos#293). Earlier question: may the person resume a run that stopped after a refusal with evidence (closing round Q1 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]])? Needs [[FR-100-cancel-work-that-stopped]] and [[FR-030-the-next-fallback-choice-runs-only-after-a-refusal-with-evid]] first ([[RDM-004-revision-of-stopped-work-with-the-no-progress-check]]). Quality bar: [[QR-022-no-progress-detection-for-plan-revisions]]. A refusal never starts a revision by itself: the planner may not invent 20:00.

## Implementation plan

Follows the plan contents of `_system/workflows/implement.md` step 3. Paths are in the robotelos repository, checked at `2e0c2d7`. The plan is a draft. No code before the owner decision.

**Approach.** Classify a stop by its existing reason code, let the starter's change resume a revisable stop, and reject a revision that repeats a refused step.

**Files.**

- `runtime/dataplane/engine/stop.go`, `engine.go` (`step`, the `stop` calls at lines 531 and 543 to 553): the classification, and a stop code of its own for `criteria_unsatisfied`, today reported with `stopInternal`.
- `runtime/dataplane/engine/replan.go`, `changes.go`, `workitems.go`: `RequestReplan` targets revisable paused work of its starter and sets it `RUNNING` in the same transaction.
- `db/migrations/`: one additive column on `robotelos_engine_runs` for the flag, unless the design reuses `pause_reason`.
- `runtime/dataplane/planning/taskplanner/render.go` (`PlanningInput.Refused`), `revise.go`, `proposal.go` (`CodeRepeatsRefusal`), `approval.go` (`StepIdentity`, read only).
- `runtime/dataplane/goalagent/agent.go`: an amendment offers revisable paused work (lines 299 and 560). Today `ErrNothingToChange` turns the words into a new request (lines 316 to 318).
- `runtime/dataplane/prompts/files/planner.md`: the `Refused` list.

**Steps, test first.**

1. Red unit table in `engine`: stop codes to revisable or not. Revisable: `operation_failed` with every failed step `NOT_APPLIED`, and `criteria_unsatisfied`. Not: `unknown_outcome`, `report_failed`, internal faults.
2. Red unit tests in `taskplanner`: `CodeRepeatsRefusal` for a step with the identity of a refused one, none for the same capability with another input.
3. Land the no-progress check first if the work is split (issue: "the check first").
4. Red scenarios in `runtime/internal/scenarios` (PostgreSQL, `ScriptedModel`, a restaurant fake that refuses 19:00 and confirms 20:00, as `pickyRestaurant` in `provider_outcome_test.go`): all criteria.
5. Crash scenario: `engine.Hooks.AfterIntent` returns `ErrCrash` on the planning Operation. Assert one planning Operation and one booking after restart.
6. Engine and goal agent changes. The revision counts toward `MaxPlanRevisions` (2).
7. Telemetry: `robotelos.engine.replans` with `kind` replan and `outcome=applied` after a refusal, and stop reports counted by revisable class with closed values.
8. Deterministic E2E: spec "table at 19:00, refused, then 20:00", judged by one booking at 20:00 and one goal.

**Verification.**

- `go test ./runtime/dataplane/engine ./runtime/dataplane/planning/taskplanner ./runtime/dataplane/goalagent`
- `go test -tags=integration -count=1 ./runtime/internal/scenarios -run 'Refus|Replan|Paused|Stopped'`
- `make check`

**Docs to update.** An amendment to `docs/adr/0002-engine-owned-progression-and-operation-ledger.md` or a short ADR (resume rule for business stops, stop codes), `ROBOTELOS-AGENT-ARCHITECTURE.md` section 3.2, `ROBOTELOS-AGENT-CURRENT-STATE.md`, `ROBOTELOS-AGENT-PROGRESS.md`.

**Risks.**

- A resumed run plans on old facts. Kept steps stay kept, as in every revision.
- `BLOCKED` already has a meaning in `DESIGN-TASK-CONTRACT.md` and must not be reused for this state.
- "Refused with evidence" is only reliable once robotelos#46 is built ([[FR-030-the-next-fallback-choice-runs-only-after-a-refusal-with-evid]]).
- `engine.Hooks` has two points only, both keyed by Operation, so the crash case is placed on the planning Operation.

## History

> Captured from [robotelos#293](https://github.com/robotelos/robotelos/issues/293). Corrections to the issue text, checked against the code at `2e0c2d7`:
> - ADR 0002 decision 2 defines the pause for a replay that diverges and for a harness protocol violation, resumed or failed by an operator. It says nothing about a stop after a refusal. That pause is engine code (`engine.pause`). The owner decision therefore sets a new rule for business stops and does not only extend an existing one.
> - `engine.Hooks` has `AfterIntent` and `AfterDispatch` only, so the crash case is placed on the planning Operation.
> - The new-request fallback in the goal agent is at `agent.go:316-318`.
