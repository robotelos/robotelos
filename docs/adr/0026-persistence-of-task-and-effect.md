# ADR 0026: Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own

- **Status:** Accepted, 2026-11-25. The project owner delegated the decision to the architect (consolidation decision O6: "the architect decides", on evidence). The owner may reverse it; the conditions under which it must be revisited are listed in the decision.
- **Implemented:** yes for the decision itself (it is the state of the code). No for the read model and the gaps of decision 5; they are listed as tasks. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **See also:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29), decisions 4 and 9: goals are found, kept and erased by owner.
- **Scope:** Where the identities **Task** and **Effect** of `docs/PRD.md` section 3.1 live in the data database, and what serves the reads that customers, the UI, audit and retention need. Not the Goal (it has tables), not the engine's logic (ADR 0002), not the shape of a customer-facing read API.
- **Depends on:** ADR 0002 (one Operation ledger, fenced decisions), ADR 0004 (retention and erasure; **Proposed**, not accepted), ADR 0013 (data database), ADR 0020 (two strategies on one ledger).
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261113130000_goals_and_engine.sql`, `20261118120000_engine_waits.sql`, `20261118130000_engine_commands.sql`, `20261118140000_app_reads_goals.sql`, `20261119120000_engine_replan.sql`, `20261119140000_inspect_operations.sql`, `20261113120900_retention_purge.sql`; `runtime/dataplane/engine/{engine.go,types.go,provider_outcome.go,workitems.go}`; `runtime/dataplane/inspect/inspect.go`; `runtime/internal/retention/retention.go`; `runtime/internal/{tasks,effects}/doc.go` (removed 2026-11-27); `docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md` (verified fact 6). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The PRD names Task and Effect as identities with their own lifecycles, while [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) says one Operation ledger replaces all effect records. The two were never mapped onto each other.

**Options.**

- Own tables for tasks and effects
- Derive both from the plan and the ledger

**Decision.** Task and Effect get no tables. A task is a step of an admitted plan, with its state derived from the plan and the run's Operations. An effect is a capability Operation and its outcome. The identities stay distinct by key, not by table.

## Context

`docs/PRD.md` 3.1 says that a Goal, Task, AgentExecution, AgentOperation, external Effect, Conversation and customer-visible TaskResult "are distinct identities and lifecycles". ADR 0002 decision 3 says "One Operation ledger replaces the TypeScript Effect, AgentOperation, harness journal and tool-pipeline ledger". The two sentences were never mapped onto each other, and two empty packages (`runtime/internal/tasks`, `runtime/internal/effects`, a `doc.go` each) still announce owners for a Task lifecycle and an effect store that nothing implements.

What exists (VERIFIED):

| Identity | Stored as | Key |
|---|---|---|
| Goal | `robotelos_goals`, `robotelos_goal_events` (append only) | `goal_id` |
| AgentExecution | `robotelos_engine_runs` (one run, one to one with a goal today) | `run_id` |
| Plan | JSON in `robotelos_engine_runs.plan`; earlier revisions in `robotelos_engine_plan_revisions` | `run_id`, `plan_revision` |
| Task | **not stored**: a step of the plan; its state is computed from the Operations of the run by `behavior.Next(tree, outcomes)` after `Lower(plan)` | step key in the plan; `taskplanner.StepIdentity` |
| AgentOperation and Effect | one row in `robotelos_engine_operations` per `(run_id, op_key)`; `kind` is `model` or `capability` | `(run_id, op_key)`; `idempotency_key = run_id/op_key`; for a step of a capability (`c/...`) `conversation_id/op_key/<input digest>`, so that the same request in a later run of the conversation is one external operation (`engine.go`, `idemKeyFor`) |
| Fact (a result a later step or a criterion reads) | `robotelos_facts`, `source` = `run_id/op_key` | `(account_id, scope_kind, scope_id, key)` |
| Wait, obligation, command | `robotelos_engine_waits`, `robotelos_engine_commands` | `wait_id`; command id |

The Operation key of a capability step is `c/<first 8 characters of the step identity>/<step key>` (`engine.go`, `opKeyFor`), so a step that survives a plan revision finds its Operation and is not sent again, and a step that changed is a new Operation.

## Decision

1. **Task and Effect get no tables of their own.** A **Task** is a step of an admitted plan; its state is derived from the plan and the Operations of its run. An **Effect** is a capability Operation in the ledger together with its outcome. The identities stay distinct by key, not by table:

   | PRD identity | Identity in the data database |
   |---|---|
   | Task | `(run_id, step key)`, stable across plan revisions through the step identity |
   | Effect | `(run_id, op_key)` of an Operation with `kind = 'capability'`; the stable external identity is `idempotency_key` |
   | TaskResult | the recorded `result` of that Operation; what later steps and criteria read of it is in `robotelos_facts` with `source = run_id/op_key`; what the person sees is a conversation event |

2. **Effect states are the ledger's states.** `AUTHORIZED` (intent committed, nothing sent), `DISPATCHING` (marked in a fenced commit before the call), `SUCCEEDED`, `FAILED`, `UNKNOWN`. A provider's typed outcome maps into them: `APPLIED` with a valid result and an evidence reference becomes `SUCCEEDED`, `NOT_APPLIED` with a reason becomes `FAILED`, everything else is `UNKNOWN` (`provider_outcome.go`). The state names of `docs/PRD.md` 5.4 (`PLANNED`, `DISPATCHED`) are the older wording for `AUTHORIZED` and `DISPATCHING`.

3. **One derivation of Task state, in Go.** The state of a step is what the Behavior Tree computes from the committed Operations. Any read model of tasks calls the same pure functions (`behavior.Lower`, `behavior.Next`) on the same rows. It is not recomputed in SQL: the Operation key contains a hash that only Go computes, and a second rule in SQL would be a second source of truth.

4. **Reads are served by projections over these tables, never by a second store.** Today two exist: `inspect.Reader.Conversation` (counts of runs, goals and Operations by capability and state, for one conversation, as `robotelos_app` under row level security) and `engine.OpenWorkItems` (the open work of a conversation). A customer-facing list of tasks and effects, when a requirement names one, is a third reader of the same kind (TARGET, task T2).

5. **Four gaps are closed on the existing tables, not by new ones** (TARGET; tasks below):
   - a. *Retention.* ADR 0004 is **Proposed**; its decision 7 would require that the purge covers "the engine's executions, ledger and wakeups". The built purge does not: `retention.go` deletes the journal, members, pending approvals, agent turns, receipts and the home index, and `robotelos_retention` has no grant on any engine table. Goals, goal events, facts, runs, plan revisions, Operations, waits and commands of a purged conversation stay. **Closing this gap is not done now (owner ruling B3 of 2026-11-25).** The standing rule "schema changes are additive and forward-only; do not delete data" is in force and is stated in `db/AGENTS.md`; task T1 stays an owner gate until the owner agrees to it and ADR 0004 is accepted.
   - b. *What the application may read of an effect.* `robotelos_app` may select only `run_id, op_key, account_id, kind, capability, state` of an Operation: no input, result or error. A customer view of "what was done" needs a declared, redacted summary, not a wider grant.
   - c. *Evidence reference.* `ProviderOutcome.EvidenceReference` is required for an `APPLIED` outcome and is then dropped: nothing stores it. An effect cannot be traced to its receipt from the ledger alone.
   - d. *History of an effect.* The ledger holds the latest state and the attempt count of an Operation, one row updated in place. It does not hold each transition.

6. **Revisit this decision when one of these becomes true**, and then add the narrowest table that answers it, written in the engine's fenced transaction or built from the ledger, never as an independent authority (one exception: the [amendment of 2026-12-16](#amendment-2026-12-16)):
   - a requirement needs tasks or effects listed or filtered **across conversations** of an account (for example every `UNKNOWN` effect of the last 30 days) and the query over the ledger misses a measured latency target at the target volume;
   - a Task gains a lifecycle that one run does not cover: a delegated child task that outlives its parent's run, a task that several runs work on, or task-scoped facts (`robotelos_facts` already allows the scope kind `task`, unused);
   - an Effect gains a lifecycle that one Operation does not cover: compensation, reconciliation by a later run, or an external resource that several Operations create and change and that needs its own identity (PRD 5.3: "external resources have their own identities");
   - effect receipts must be kept under a different retention class than the conversation's content (ADR 0004 decision 2), which a row deleted with its conversation cannot do;
   - audit requires the transition history of gap d and a column on the Operation does not carry it.

## Evidence weighed

| Question | Finding | Weighs for |
|---|---|---|
| What must customers and the UI query and show? | No screen, API or document specifies a task list or an effect list. No TypeScript file reads goals or Operations (search of `*.ts`, `*.tsx`); the only readers are the inspection route (`gateway/inspect_route.go`) and the goal agent. What a person sees of a result is a conversation event in the journal | No tables: there is no query to design a table for |
| Tenant isolation | The engine tables force row level security; `robotelos_app` reads its own account's rows through `account_isolation` policies, and for Operations through a column grant. A new table needs the same policies, grants and pgTAP tests (`db/AGENTS.md`); a reader over existing tables inherits them | No tables |
| Retention and erasure (ADR 0004, Proposed) | The engine tables are outside the purge today (gap a). Task and effect rows would copy inputs and results, which can hold personal data, into two more stores that the purge, a redaction and an export would each have to cover | No tables |
| Audit | Intent before dispatch, `requested_digest`, `result_digest`, `attempt` and `dispatch_epoch` are on the Operation. Missing are the evidence reference and the transition history (gaps c, d). An Effect table that mirrors the Operation would not add either | Neither; fix the gaps |
| Projections | PRD 3.2: "projections serve reads. Projections do not become command authority" | Projection over the ledger |
| The engine's commit | ADR 0002 commits a decision, its Operations and wakeups in one fenced transaction. A task row is either one more write in every such transaction or an asynchronous copy that can lag. The Behavior Tree reads Operation outcomes only; a stored task status would be a second answer to "is this step done" | No tables |
| Plan revisions | A revision keeps, drops and adds steps; the Operation key already carries the step identity. Task rows would need their own reconciliation on every revision | No tables |
| Two strategies (ADR 0020) | A `react` run has no plan and no step; its effects are tool Operations (`m<k>/t<i>`, TARGET, ADR 0024). "Effect = capability Operation" covers both strategies with one definition; a task table covers one | No tables |
| Cost and risk of a second source of truth | The owner already took this position twice: `DESIGN-TASK-CONTRACT.md` fact 6 ("a view over those, not a new table, unless the first slice shows it must be one"), and ADR-MA-002 ("does not add a parallel Goal Manager, task store, effect ledger, or lifecycle"). Steps A to E of the task contract were built without a task table | No tables |
| What argues for tables | Cross-conversation queries, lifecycles longer than a run or an Operation, separate retention of receipts. None is a requirement today; each is a revisit condition | Tables later, on a named need |

## Alternatives considered

- **A `robotelos_tasks` table (one row per step) and a `robotelos_effects` table (one row per external effect), written by the engine.** Rejected now: no specified read needs them; they add writes to every fenced decision or lag behind it; they duplicate personal data outside the retention path; and they create a second status next to the one the tree derives. The lifecycles that would justify them are the revisit conditions.
- **Asynchronous projection tables built from the ledger by a projector.** Not chosen now. It keeps one authority, and it is the form to take if the first revisit condition (cross-conversation queries) becomes true. Today there is nothing to project for.
- **SQL views that unnest the plan JSON and join the Operations.** Rejected: the join key holds a hash computed in Go (`opKeyFor`), so the view would restate the rule of decision 3 in a second language. PostgreSQL views also run with their owner's rights unless declared `security_invoker` (PostgreSQL 15 and later; the stacks pin 17.6, the dev stack 16), which is one more thing to get right for no gain.
- **Keep the empty `tasks` and `effects` packages as future owners.** Rejected: they describe a design this ADR does not follow, and report A (finding B3) shows that such packages direct work into the wrong place.

## Consequences

- One authority for progress and effects. A reader cannot disagree with the engine about whether a step ran.
- `docs/PRD.md` 3.1 needs one mapping sentence (the table of decision 1), and 5.4 the state names of decision 2. Requested from the owner of that document.
- A customer-facing task or effect list costs a Go reader and a declared summary per capability, not a migration. It reads the plan JSON of a run, so it is per conversation or per run; an account-wide list is the first revisit condition.
- The retention gap is named instead of unstated. A purged conversation leaves engine rows; that would contradict decision 7 of ADR 0004 if that ADR were accepted, and it is Proposed. Nothing is purged from the engine tables until the owner opens the gate (T1).
- The words "Task" and "Effect" stay product vocabulary. In code and SQL the names are step and Operation.

## Verification

- Exists: `TestS1_*` and the scenario suite under `runtime/internal/scenarios` run goals to completion on PostgreSQL with no task or effect table; the engine oracle (`engine_oracle_test.go`) checks the ledger invariants after a run; `inspect_integration_test.go` reads the counts as `robotelos_app` and proves the account boundary.
- To add with the tasks below: (only if the owner opens T1) a pgTAP test that `robotelos_retention` deletes every engine row of a purged conversation and nothing of another; an integration test that the task reader returns for every step the state the engine acted on, across a plan revision and across a restart; a test that the reader as `robotelos_app` returns no input, result or error text.

## Implementation tasks (for the plans to reference; not implemented here)

| Id | Task | Where | Notes |
|---|---|---|---|
| T1 | **OWNER GATE, not to be started.** Purge the engine tables with their conversation | `db/migrations` (new migration: grants and policies for `robotelos_retention` on `robotelos_engine_operations`, `_waits`, `_commands`, `_plan_revisions`, `_runs`, `robotelos_goal_events`, `robotelos_goals`, `robotelos_facts` of scope `goal`), `runtime/internal/retention/retention.go` (`purgeOne`, in foreign-key order) | Not done now (owner ruling B3): it deletes data, the standing rule of `db/AGENTS.md` forbids that, and ADR 0004 is Proposed. The description stays so that the gate has a defined content. Would close gap a. pgTAP per `db/AGENTS.md`. Order of deletion: Operations, waits, commands, plan revisions, then runs, goal events, goals; facts by `scope_id`. Reminders and other capability-owned rows are their provider's to purge |
| T2 | A task and effect reader | `runtime/dataplane/inspect` (new function, same `Reader`): for one run, the steps of the plan with the state derived by `behavior.Lower` and `behavior.Next`, and the capability Operations with `capability`, `state`, `attempt` | Decision 3 and 4. Only when a requirement names the consumer. No new grant |
| T3 | A declared summary of an effect for the application role | Capability contract (`taskplanner.CapabilityDef`): which output fields are safe to show; written by the engine into a column of the Operation that `robotelos_app` may read | Closes gap b. Needs a design note first: which fields, redaction, relation to ADR 0004 decision 12 |
| T4 | Persist the evidence reference | `robotelos_engine_operations` (new nullable column `evidence_ref text`), `provider_outcome.go` and the record path | Closes gap c. Forward-only migration; the column holds a reference, never a payload |
| T5 | Decide the transition history | Design note | Gap d. Only if audit asks for it: an append-only `robotelos_engine_operation_events (run_id, op_key, seq, state, attempt, epoch, at)` written in the same transaction; not built without the requirement |
| T6 | Remove or re-document the empty packages | `runtime/internal/tasks/doc.go`, `runtime/internal/effects/doc.go` (both removed 2026-11-27) | Code change, with the removal of `execution/providers` and `execution/runs` (ADR 0022) |
| T7 | Mapping sentence in the PRD and the glossary | `docs/PRD.md` 3.1 and 5.4, `docs/architecture/README.md` | Documentation, other owners. **Done.** The mapping is in `docs/PRD.md` 3.1 and the glossary; 5.4 carries a dated note (2026-11-26) that names the ledger's states in place of `PLANNED` and `DISPATCHED` |

T4 is additive and may be built now. Migration order if the owner later opens T1: T4 first (additive column), then T1 (grants and policies), each its own migration in `db/migrations`; when the engine tables move to the data chain (ADR 0013, still open) both move with them.

## Open points

1. T3 needs an owner decision on what a customer may see of an effect (OPEN QUESTION; recommendation: declared output fields only, no free text of the provider).
2. Whether the purge of engine rows (T1) keeps a skeleton for a metadata retention class (ADR 0004 decision 2) is undecided there and therefore here.
3. The account-wide effect list (first revisit condition) has no requirement and no latency target; both are needed before a projection table is designed.
4. T1 deletes engine rows of an expired conversation. The owner's instruction of 2026-11-22 says "Do not delete data or add destructive cleanup/migration behavior". T1 is retention under ADR 0004 and not a migration that drops data, but it needs the owner's explicit agreement before it is built. **Ruled on 2026-11-25 (B3): not now.** T1 stays an owner gate; the rule is stated once in `db/AGENTS.md`; ADR 0004 stays Proposed.

## Amendment (2026-12-16)

The tables `robotelos_participation_calls` and `robotelos_participations` (robotelos/robotelos#533, migration `db/migrations/20261216200418_participation_store.sql`) are an exception from decision 6. An assistant in a running phone call has no engine run, so its records can neither be written in the engine's transaction nor be built from the ledger.

They are the authority for who owns the assistant's part in a call and for what was asked of the media server for it, and for nothing else. They never record an effect of a goal: that stays in the Operation ledger. Nothing uses them yet. A third table, `robotelos_participation_write_offs`, keeps who wrote an activation off by hand (migration `20261224120000_participation_write_offs.sql`); it is an audit record of an operator, not an effect. The rules are in [design-durable-participation.md](../architecture/design-durable-participation.md).
