---
id: FR-100
type: functional-requirement
title: Cancel work that stopped
status: draft
created: 2026-12-09
updated: 2026-12-29
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [functional-requirement, issue-291]
stereotype: agile
level: story
parent: ["[[FR-099-reliable-goal-outcomes]]"]
building-blocks: ["[[BB-016-engine-role]]", "[[BB-018-goal-manager]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Cancel work that stopped

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to cancel work that stopped and waits for someone to look at it**, so that **I can always end what I started, and stopped work does not block new requests**.

Issue: [robotelos#291](https://github.com/robotelos/robotelos/issues/291). Today the person who started stopped work ([[DT-031-stopped-work]]) can cancel it. Stopped work still counts toward the limit of five open goals, except a search that found nothing and did nothing else. Five such stops refuse a new request until one is cancelled. The limit goes ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6, not built yet).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a dinner request whose reservation was refused with evidence that nothing was booked, with no other choice left and the work stopped, **when** the person says to cancel it, **then** the assistant asks first. After the person's yes the goal is abandoned once, the run ends as cancelled and the person is told once. Stopping keeps what was booked ([ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) decisions 2 and 3).
- **Given** work that stopped because nobody can tell whether the table was booked ([[DT-030-unknown-outcome]]), **when** the person cancels, **then** the outcome stays unknown, nothing is sent again, and the report says the table may have been booked.
- **Given** any number of pieces of stopped work, **when** the person makes a new request, **then** it is accepted. Stopped work does not block it.
- **Given** a process crash after the cancellation is recorded and before the person is told, **when** the engine restarts, **then** the report is posted once.
- *(negative)* **Given** stopped work, **when** the person asks for a change ("try 20:00") or a fact changes, **then** nothing is recorded for the stopped work. [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] changes this case.
- *(negative)* **Given** stopped work of another person in a shared conversation, **when** someone else asks to cancel it, **then** the request is refused, as for running work.
- *(negative)* **Given** one cancel message delivered twice, **then** one report is posted.

## Hierarchy

- **Parent:** [[FR-099-reliable-goal-outcomes]].
- **Children:** none.

> [!note] Open points
> What the person is told, and how the run ends, when the outcome stays unknown after the cancel is an open question (closing round Q3 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]).

## Implementation plan

Follows the plan contents of `_system/workflows/implement.md` step 3. Paths are in the robotelos repository, checked at `2e0c2d7`. The plan is a draft until the human approves it.

**Approach.** Reuse the existing abandon path. No new table, status or command.

**Files.**

- `runtime/dataplane/engine/workitems.go`: `resolveWork` drops paused items for every caller (line 119). Move that test into the callers' filters.
- `runtime/dataplane/engine/abandon.go`: `RequestAbandon` admits paused work and wakes the run. `settleAbandoned` handles an outcome that stays unknown.
- `runtime/dataplane/engine/changes.go`, `replan.go`, `suspend.go`: their filters already require `ACTIVE` or `SUSPENDED`, so they keep refusing paused work.
- `runtime/dataplane/goalagent/agent.go`: `resolveWork` (line 560) offers paused items for `interaction.ActCancelWork` only.

**Steps, test first.**

1. Red unit test in `runtime/dataplane/engine` (no database): table over the filter that `resolveWork` applies. Paused work is admitted for abandon and refused for replan and suspend, and named work stays bound to its run.
2. Red scenarios in `runtime/internal/scenarios/abandon_test.go` (PostgreSQL, `ScriptedModel`, the refusing restaurant fake of `provider_outcome_test.go`): the first three criteria and the three negative ones. Reuse `TestTheSixthRequestIsRefusedAndStartsNoRun` (`multigoal_test.go`) for the limit.
3. Change `resolveWork` and `RequestAbandon`. In the transaction that records the `ABANDON` command, set a paused run to `RUNNING` with `wake_at = now()`, as `recordTx` does for a late result (`engine.go:1002`).
4. Crash scenario: `engine.Hooks.AfterIntent` returns `ErrCrash` on the report Operation, then a second engine posts the report once.
5. Goal agent: paused candidates for the cancel act. Red test in `runtime/dataplane/goalagent`.
6. Telemetry: the counter `robotelos.engine.runs` counts `cancelled` once. Check `obstest.Observer.Leaks` for the request text.
7. Deterministic E2E: new spec in `runtime/internal/evalkit/e2e/testdata/specs/` (dinner refused, then "cancel it") with `runs_cancelled = 1` and no open work.

**Verification.**

- `go test ./runtime/dataplane/engine ./runtime/dataplane/goalagent`
- `go test -tags=integration -count=1 ./runtime/internal/scenarios -run 'Abandon|Paused|SixthRequest'`
- `make check`

**Docs to update.** `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md` section 12 item 11 (extend to goal_task), `ROBOTELOS-AGENT-CURRENT-STATE.md`, `ROBOTELOS-AGENT-PROGRESS.md` (proof row).

**Risks.**

- On the abandon path an effect whose lookup finds no evidence pauses the run again before any report (`settleEffect` in `abandon.go`). The second criterion needs a change there. The issue does not say so.
- `RequestAbandon` runs as the application role and its comment says it does not change a run. Check the role's rights on `robotelos_engine_runs`. The alternative is to let the claim in `RunOnce` take a paused run with a pending `ABANDON`.
- No E2E spec with a refusing restaurant exists yet. The `refuse` profile is in `faultkit/providerstub`.

## History

> Captured from [robotelos#291](https://github.com/robotelos/robotelos/issues/291). Corrections to the issue text, checked against the code at `2e0c2d7`:
> - The issue cites PRD section 3, invariant 3 for "a person must always be able to end work they started". Invariant 3 says that accepted work does not depend on a client connection. No PRD invariant states this right.
> - The abandon path does not end every paused run: an effect whose lookup finds no evidence pauses the run again before any report (`settleEffect`). The issue's second acceptance case needs a change there.
> - The run-ended counter is `robotelos.engine.runs`. `robotelos.run.ended` does not exist.
> - `engine.Hooks` has `AfterIntent` and `AfterDispatch` only, so the crash case is placed on the report Operation.
> - No E2E dinner spec with a refusing restaurant exists. The `refuse` profile is in `faultkit/providerstub`.
> - The comment of `RequestAbandon` says it does not change a run. The proposal changes that.
