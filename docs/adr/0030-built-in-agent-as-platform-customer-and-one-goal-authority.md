# ADR 0030: The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects

- **Status:** Accepted. Recorded in `ROBOTELOS-AGENT-ADRS.md` as ADR-MA-001, ADR-MA-002 and ADR-MA-008, each "accepted direction" or "accepted product invariant" (mission constraint, `docs/PRD.md`, ADR 0002). Recorded as a numbered ADR on 2026-11-25 without a change of content.
- **Implemented:** yes for decisions 2 and 3 in the engine as it stands; partly for decision 1 (the assistant's capabilities are compiled into the engine build and offered per deployment, not yet per release: ADR 0019). Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25 (this record)
- **Scope:** Three rules that bind every design of Robotelos Agent (the built-in assistant) and of the `goal_task` strategy. Not how the assistant is built. **Note (2026-11-27):** the assistant starts as a `react` agent ([ADR 0033](0033-robotelos-assistant-starts-as-a-react-agent.md)); the three rules apply to it.
- **Depends on:** ADR 0002, `docs/PRD.md` section 3.
- **Carries:** ADR-MA-001, ADR-MA-002, ADR-MA-008. The ids remain valid as aliases.
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261118140000_app_reads_goals.sql` (the application role may only read goals), `db/migrations/20261113130000_goals_and_engine.sql` (`robotelos_goal_events`, append only for the engine role), `db/migrations/20261119120000_engine_replan.sql` (`robotelos_engine_plan_revisions`), `runtime/dataplane/engine/engine.go` (`opKeyFor`), `runtime/dataplane/capabilities/agentauthoring/provider.go` (the assistant's authoring capability calls the Control API with a delegation for the person, ADR 0029), `runtime/dataplane/capabilities/platform/`.

## In short

**Problem.** A platform with a built-in assistant can make it privileged or one agent among others, and a system with a planner can have one or several owners of goals and effects. These early choices had no record.

**Options.**

- A private assistant framework or direct admin tools
- Agent-local goals or a second planner service
- The assistant as a platform customer, the engine as the only goal authority

**Decision.** The built-in assistant uses the same APIs, runtime, authorization and ledger as customer agents, with no privileged path. The engine is the only authority over goals, and revising a goal keeps the effects already done.

## Context

Robotelos ships an assistant that helps people build and run agents. Such an assistant can be built as a privileged part of the platform or as one more agent on it. And a system with a planner can let several components own goals, tasks and effects, or one. These choices were made early and are relied on by every later design; they had no numbered record.

## Decision

1. **Robotelos Agent is a platform customer (ADR-MA-001).** The built-in assistant is built with the same agent specification, APIs, runtime, authorization, approvals, Broker, ledger and protocol that customer agents use. Explicit policy may grant it capabilities; there is no privileged execution path. What it does for a person it does with that person's authority (ADR 0029).

2. **The engine is the only Goal authority (ADR-MA-002).** Robotelos Agent proposes and presents work through the existing Goal engine and its durable execution model. Nothing adds a parallel Goal Manager, task store, effect ledger or lifecycle. (ADR 0026 applies the same rule to Task and Effect.)

3. **A Goal revision preserves prior effects (ADR-MA-008).** A revision changes future planning. It does not erase or reinterpret effects, results or evidence that are already committed. Cancellation and compensation are explicit operations under shared policy.

## Alternatives considered

- **A private assistant framework, a separate engine, or direct administration tools for the assistant.** Rejected: using the platform for its own assistant proves the public architecture only if the assistant has no other path.
- **Agent-local goals and checkpoints, or a second planner service that owns the lifecycle.** Rejected: competing authorities would split accepted responsibility, recovery and the status the customer sees.
- **Rebuild a Goal as if prior effects had not occurred, or compensate silently on revision.** Rejected: facts in the outside world cannot be rolled back by editing an objective.

## Consequences

- A public abstraction must exist before the assistant can use it. Where the assistant needs something customers cannot have yet (its capabilities are compiled in, ADR 0019), that is a named gap, not a design.
- The assistant's policy is visible and auditable like any agent's.
- The history a person sees distinguishes prior effects, the current plan and unresolved outcomes; replanning reads the existing evidence.

## Verification

- Decision 2: the application role has `SELECT` on `robotelos_goals` and no write; the engine role writes goals and appends goal events (pgTAP and the grants in the migrations above).
- Decision 3: the Operation key of a step is derived from what the step does, not from the plan revision (`opKeyFor`), so a step that survives a revision finds its Operation and is not sent again; earlier plans are kept in `robotelos_engine_plan_revisions`. Scenario tests of revision under `runtime/internal/scenarios` and `runtime/dataplane/planning/taskplanner/revise_test.go`.
- Decision 1: the authoring capability reaches the Control API only with a delegation for the run's subject (ADR 0029, proofs there). An architecture test that the assistant's packages use no path a customer agent cannot use does not exist.

## Open points

1. An architecture test for decision 1 (which imports and which database roles the assistant's code may use). Not written.
2. Compensation as an explicit operation (decision 3) is not designed.
