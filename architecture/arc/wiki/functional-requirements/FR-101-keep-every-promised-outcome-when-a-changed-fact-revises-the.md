---
id: FR-101
type: functional-requirement
title: Keep every promised outcome when a changed fact revises the plan
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [functional-requirement, issue-292]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-019-task-planner]]", "[[BB-016-engine-role]]", "[[BB-018-goal-manager]]"]
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Keep every promised outcome when a changed fact revises the plan

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a plan that is revised because something changed in the world to still deliver everything my goal promised**, so that **I am never told that my request was achieved when a part of it was quietly dropped**.

Issue: [robotelos#292](https://github.com/robotelos/robotelos/issues/292). Example: the person asks for a table at 19:00 and a taxi there. The restaurant takes the table back before the taxi is booked. Today the agent may plan again with the table only, book 20:00 and report the whole request as achieved. The flow is [[RS-005-keep-the-taxi-when-the-restaurant-cancels-the-table]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a plan with a table and a taxi that depends on it, the taxi waiting for approval, **when** the table is cancelled and the planner answers with the table only, **then** the planner is asked again and told that the taxi outcome is missing. **When** it then answers with table and taxi, **then** the goal is achieved with both outcomes proven.
- **Given** the same change, **when** the planner answers twice with the table only, **then** the [[DT-032-plan-revision]] is refused, the person is told that the change could not be planned, the taxi is not booked and the goal is not reported achieved.
- **Given** the same change, **when** the planner replaces the taxi with a step that serves the same declared purpose (a walk, purpose "transport"), **then** the revision is accepted.
- *(negative)* **Given** the same plan, **when** the person says "Forget the taxi, I will walk", **then** the taxi is dropped and no missing outcome is reported. Only the person may make the goal smaller.
- *(negative)* **Given** a changed fact that puts a step in question that already took effect, **then** its outcome is not demanded a second time.

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> The rule is the fact-change part of the larger revision model G02 in `docs/architecture/work-and-evidence-implementation-tasks.md`. The planner prompt change needs a measurement first ([[DR-030-measurement-and-the-small-model-benchmark-protocol]]). Quality bar: [[QR-020-completion-only-on-evidence-of-the-full-objective]].

## Implementation plan

Follows the plan contents of `_system/workflows/implement.md` step 3. Paths are in the robotelos repository, checked at `2e0c2d7`. The plan is a draft until the human approves it.

**Approach.** One deterministic comparison over declared contract data at revision time. No judge model, no new state.

**Files.**

- `runtime/dataplane/planning/taskplanner/revise.go` (`ReviseStale`), `proposal.go` (new code `CodeDroppedOutcome` next to `CodeKeptStep`), `plan.go` (`CapabilityDef.Serves`, read only), `render.go` (`PlanningInput.Pending`).
- `runtime/dataplane/engine/replan.go`: `changeScope` returns the invalidated steps that were never sent, and `replanning` passes them as `Pending`. `refuseReplan` is reused.
- `runtime/dataplane/prompts/files/planner.md`: the `Pending` list.

**Steps, test first.**

1. Red unit tests in `taskplanner/revise_test.go`: covered by the same capability, covered by a shared `Serves`, uncovered, already satisfied, the person's `REPLAN` exempt (`Revise` path), and the same digest whatever the order of steps.
2. Implement the coverage check in `ReviseStale`: every criterion of the old plan whose step the revision cancels needs a step of the revised plan with the same capability or a shared `Serves`. An uncovered criterion is a `ValidationError` issue with `CodeDroppedOutcome`, repaired within `MaxPlanningCalls`.
3. Red scenarios in `runtime/internal/scenarios/fact_changed_test.go` (PostgreSQL, `ScriptedModel` answers `TableThenTaxi`, `LaterTable`, a new answer with table and taxi, and one with `test.walk`): the first three criteria. Assert that no `goal.criteria_revised` event lacks the taxi criterion, and the provider counts.
4. Change `TestAFactThatChangesPutsWhatDependsOnItInQuestionAndPlansTheRest` in the same commit: today it asserts that the goal is achieved without the taxi.
5. Engine: pass `Pending`, refuse through `refuseReplan` when the repair budget is spent, stop the run at the invalidated step.
6. Telemetry: `robotelos.engine.replans` counts `outcome=rejected`, `kind` for the fact change. `Leaks` finds no fact name.
7. Measure the planner dataset (`runtime/internal/evalkit/testdata/planner.json`, baseline in `baselines/`) with a fact-change case before and after the prompt change. Adopt the prompt only without a regression.
8. Deterministic E2E: a spec for the cancelled table with the taxi kept.

**Verification.**

- `go test ./runtime/dataplane/planning/taskplanner ./runtime/dataplane/engine`
- `go test -tags=integration -count=1 ./runtime/internal/scenarios -run 'Fact|Replan|Revision'`
- `make check`

**Docs to update.** `DESIGN-DETERMINISTIC-PLANNING.md` (coverage rule), `work-and-evidence-implementation-tasks.md` G02 (its fact-change part is built here), `ROBOTELOS-AGENT-ARCHITECTURE.md` section 3.2, `ROBOTELOS-AGENT-PROGRESS.md`.

**Risks.**

- More revisions are refused and the run stops. This is intended.
- `Serves` is coarse: a capability without it can only be replaced by itself.
- `replan_test.go` must stay green (the person's own change).
- The walk in the third criterion is `test.walk`, offered only with the test capabilities.

## History

> Captured from [robotelos#292](https://github.com/robotelos/robotelos/issues/292). The issue's code references were checked at `2e0c2d7` and hold. One addition: the capability that shares the purpose "transport" with `taxi.book` (`capabilities/registry.go`) is `test.walk` (`capabilities/trip.go`), a test capability.
