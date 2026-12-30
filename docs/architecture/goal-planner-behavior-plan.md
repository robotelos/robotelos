# Goal Manager, Task Planner and Behavior Tree in Go: review of the TypeScript runtime and a plan

> Status: HISTORICAL (superseded by docs/architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) | 2026-11-25 | The Go design of sections 5 and 8 is superseded: section 5.3 places the evaluator in the harness, and the Behavior Tree that exists is `runtime/internal/planning/behavior`. Still the reference for the scenario ids S1 to S50 (section 7), which `runtime/internal/catalog` uses. Path pinned by six migrations.

Status when written: proposal, 2026-11-13. Not an ADR yet. It builds on ADR 0002 (the engine owns progression), `learnings-restate-temporal.md` and an earlier architecture review (A to D, not published). Where this document and that review disagree, this one is newer.

The [work and evidence development plan](work-and-evidence-development-plan.md) proposes the next delivery order for external effects, observations and Goal assessment.

## 1. Summary

1. **The concepts are sound; the build order is the problem.** The Goal domain, the semantic plan proposal, the compiler and the pure evaluator are well thought out and mostly worth keeping as *semantics*. The TypeScript runtime built them bottom-up in many packages (about 44,000 lines of production code across goal, planner and tree packages and the worker) while the production composition that runs a Goal end to end did not exist. After about 340 commits touching `runtime-refactoring/` since 27 October, 6 of 50 catalog scenarios pass and Scenario 1 is still `IN_PROGRESS` (progress file, 2026-11-13).
2. **Go plan: scenario-first vertical slices.** One acceptance harness (real PostgreSQL, scripted model, fake capability provider, crash injection) runs the scenario catalog as a Go table test. Each slice ends with named scenarios passing through the real composition. No layer is merged without a scenario that uses it.
3. **Do not copy the code. Reuse three things:** the semantics (statuses, three-valued criteria, pinned impossibility rule, flat Goals), the scenario catalog as acceptance tests, and test cases extracted as JSON golden data.
4. **The engine from ADR 0002 comes first, in a small form.** Scenario 1 needs durable execution, so slice 1 includes an "engine-lite": an execution row with a fence epoch, an Operation ledger and wakeups, all committed in one PostgreSQL transaction.
5. **Restate/Temporal patterns can be reimplemented in Go** (section 2) and are used where they remove work: a Goal is a keyed entity, validators on wakeups, exact wait conditions, pure planner and evaluator steps that return directives.

## 2. Can the Restate patterns be reimplemented in Go?

Yes, as ideas. Patterns such as a durable journal, keyed single-writer state, an inbox for a busy key, suspension with a wait condition, fencing tokens and tasks with validators are general techniques; copyright and the BSL protect Restate's source, not the ideas. Rules that keep this clean (not legal advice; confirm with counsel before relying on it):

- Do not copy or translate Restate source, and do not copy its wire formats or type names; write from the descriptions in `learnings-restate-temporal.md`. Temporal is MIT-licensed and could be copied with notice, but its code is tied to its persistence, so it is also pattern-only here.
- Do not run or embed Restate. Robotelos keeps state in PostgreSQL (ADR 0002), so nothing here depends on Restate's runtime.
- Record in the commit or ADR which pattern was adapted and from where.

Not everything transfers: Restate and Temporal run user workflow code that must be deterministic. Robotelos's engine decides, and the model call is an Operation, so the replay machinery is much smaller.

## 3. The TypeScript implementation: what exists

Branch `codex/runtime-harness-development` of the earlier version, working tree of 2026-11-13 (it has uncommitted edits in the worker). Sizes are production TypeScript lines without tests.

| Area | Location | Files / lines | Tests |
|---|---|---|---|
| Goal domain | `packages/domain/src/goal` | 9 / 4,010 (`aggregate.ts` alone 2,455) | 27 files |
| Goal graph, delegation | `packages/domain/src/goal-graph`, `goal-delegation` | 9 / 2,182 | 14 files |
| Goal Manager commands | `packages/application/src/goal-manager`, `goal` | 23 / 5,223 | 13 files |
| Goal persistence | `packages/infrastructure/supabase/src/goal-manager`, `behavior-tick`, `apps/web/lib/goal-manager`, SQL | 12 / 1,570 plus SQL | pgTAP |
| Task planner | `packages/task-planner` | 53 / 11,351 | 61 files |
| Behavior tree | `packages/behavior-tree` | 56 / 6,781 (compiler, evaluator, parallel-eligibility 470, all-join 363) | 28 files |
| Worker (request planning, DBOS, Mastra) | `apps/agent-runtime/src/worker` | 63 / 12,581 | 49 files |
| E2E | `apps/agent-runtime/src/e2e`, `packages/scenario-tests`, `apps/e2e` | tests only | |
| Schema | `apps/web/supabase/schemas` | 208 SQL files | |

Not read for this review: the six Goal command services in detail, the delegation reducer, the DBOS workflows, the SQL schema bodies, `turn-failover`, `runtime-profile`. Findings about them rest on the earlier archived review and on file sizes.

### What the pieces do (verified in code)

- **Goal** (`goal/aggregate.ts`): statuses `PROPOSED, ACTIVE, BLOCKED, SUSPENDED, ACHIEVED, FAILED, ABANDONED, MERGED`; priority; mode `EXPLORATORY | TRANSACTIONAL`; objective; typed criteria (stable keys, up to 32); constraints; a pinned impossibility rule; a block record; `definitionRevision` and `revision`; 14 event types. Criteria evaluate three-valued (`TRUE/FALSE/UNKNOWN`) over a qualified snapshot to `OPEN`, `ALL_TRUE_EVIDENCE_PENDING` or `SATISFIED` (`evaluate.ts`). Decision log (4 Nov): a failed criterion means "not achieved yet", only a pinned impossibility rule proven by qualified evidence yields `FAILED`, and exhausted technical retries yield `BLOCKED` plus a notification, never `FAILED`.
- **Task planner** (`semantic-plan.ts`, `plan-proposal.ts`): the model returns a `semantic-v1` proposal: intent (`QUESTION | ACTION | GOAL | CONTINUATION | CANCEL`), goal statement and success criteria, tasks (hierarchy with parents and dependencies), steps with dependencies and typed input bindings, prioritized alternatives, a desired outcome, assumptions and open questions. Code validates cycles, bounds, bindings and path availability (many separate analyzer passes).
- **Behavior tree** (`compiled-behavior.ts`, `evaluation-contracts.ts`): a compiler turns an admitted plan into an artifact (schema v4: tree, `nodeToStep`, contract/schema/policy pins, two digests). The evaluator is pure: it takes the artifact, committed node outcomes and projections of capability, decision and wait state, and returns a status, an active path, directives (`PREEMPT_NODE`, `REQUEST_DECISION`, `REGISTER_WAIT`) and `START_CAPABILITY` intents.

## 4. Review

### 4.1 Sound, worth keeping as semantics

- Evidence-based Goal achievement; `BLOCKED` distinct from `FAILED` and `SUSPENDED`; the pinned impossibility rule; three-valued logic where `UNKNOWN` never becomes `FALSE`.
- Flat Goals; decomposition as a Task tree; delegation as task delegation (decision O2/O3).
- The model proposes, code validates, trusted code compiles; the evaluator is a pure function that returns intents and never performs I/O. This shape is the best part of the design and fits Go well.
- Deterministic, digest-pinned artifacts (RFC 8785 canonical JSON plus SHA-256), plan revisions, pinned capability contracts.
- The scenario catalog (50 scenarios) is a good statement of required behavior.

### 4.2 Why the end-to-end work takes so long (evidence)

1. **Bottom-up layers before a vertical slice.** The progress file of 2026-11-13 states that no production source composes `createConversationWorkCoordinator` (only scenario fixtures do), that 11 scenario tests fail because in-memory expectations ("completed") meet durable admission ("admitted"), and that "no full authenticated production Goal → Task Planner → Behavior Tree → durable execution → capability-result E2E has passed". The earlier review recorded the same pattern (G1, G4, G11). Layers exist; the path through them does not.
2. **Progress is measured in work items, not behavior.** Item names such as `G33a3c2b2b1b2` and 26 status sections in a 644-line progress file show a decomposition far below the unit of value. The count that matters (6 of 50) moved slowly.
3. **Too many seams per behavior.** One scenario crosses Supabase (auth, RPC, RLS), a service-role client, DBOS workflows and sweepers, Mastra agents, Zod contracts, PL/pgSQL validators duplicating TypeScript rules (G16), and 208 schema files. Each seam needs its own fake, its own contract file and its own test.
4. **Moving requirements.** Five rounds of decisions; the goal hierarchy was reversed twice (G20); consent, budgets, charging gates, financial reservation and service entitlement were specified and partly built before the first flow worked.
5. **Over-built surface.** Goal graph and goal delegation (about 2,200 lines, 7,000 lines of tests), parallel eligibility and all-join in the tree (833 lines), plan-proposal envelope (G27). Tested, but exercised by no scenario.
6. **Ownership of progress was undecided** for most of the period (G4, G5), which ADR 0002 has since settled for Go.
7. **Test infrastructure cost.** Live Supabase, local Auth and Node version constraints (the earlier review found runs on the wrong Node version) make each E2E expensive.

Causes 1, 3 and 6 are design and process choices that the Go work can avoid. Causes 2 and 4 are process and need a rule (section 8).

### 4.3 Simplify or drop

| TypeScript | In Go |
|---|---|
| `aggregate.ts` 2,455 lines of Zod plus functions | Plain Go structs; one `Decide(state, command) ([]Event, error)` and one `Apply(state, event)`; validation in constructors |
| Six Goal command services each with a contracts file | One command handler: authorize, load, decide, commit state, event, receipt and wakeups in one transaction |
| Goal graph, goal delegation reducer, attention ranking | Not ported until a scenario needs them |
| Two persisted artifacts (plan and compiled tree with `nodeToStep`, two digests, 900 lines of validators) | Persist the PlanRevision only; lower to a tree by a pure, versioned function; compare digests of the recomputed result |
| Parallel eligibility, all-join, retry and timeout decorators | Retries belong to the engine; parallelism later via the wait-condition combinator (section 6) |
| Task hierarchy with regions and many analyzer passes | Steps with dependencies and alternatives first; add task parents when a scenario needs them |
| DBOS plus 25 sweepers over SQL outboxes | One `wakeups` table, claimed with `SKIP LOCKED`, validated on execution |
| Supabase service-role clients, PL/pgSQL validators | Forced RLS with narrow roles (already in Robotelos), rules only in Go |

## 5. Target design in Go

Package names follow `docs/architecture/project-structure.md`.

### 5.1 Goal Manager (`runtime/internal/goals`)

- **State:** `Goal` as in section 3 without the graph fields. Tables: `robotelos_goals` (current row, `revision`, `definition_revision`), `robotelos_goal_events` (append-only, class/month placement as in ADR 0004), `robotelos_goal_receipts` (idempotency), plus the shared `wakeups` table.
- **Goal as a keyed entity** (Restate's virtual-object pattern): user commands (refine, relax, suspend, resume, abandon, change priority or mode) are short transactions serialized by a row lock on the Goal and guarded by `expected_revision`. Long work is not done under that lock: planning and execution run as engine Executions fenced by epoch (ADR 0002 decision 4).
- **Fact-driven re-evaluation:** a new fact that matches a Goal upserts one coalesced wakeup per Goal. The wakeup carries the `(revision, fact_seq)` it was created for and is dropped if stale (validator pattern). Re-evaluation is `Evaluate(criteria, snapshot)`, pure.
- **Facts:** `robotelos_facts(scope_kind, scope_id, key, value, provenance, qualified_until, ...)`. Keep the TypeScript scopes as values of `scope_kind` (account, principal, goal, task, resource, interaction), not as separate tables.
- **BLOCKED/FAILED rules** exactly as decided on 4 November.
- **A revision the person did not ask for cannot drop a promised outcome** (issue 292, built): after a changed fact the revised plan must cover every outcome the goal promised and has not durably reached; otherwise the run pauses with a report and the goal stays `ACTIVE`. Only the person may drop part of a goal (`REPLAN`).
- **Output:** a flat list of Tasks per Goal (created from admitted plans), Goal events for the conversation timeline through the existing protocol types, notification intents in the same transaction.

### 5.2 Task Planner (`runtime/internal/planning`)

Pipeline, each stage a pure function except the model call:

```text
Interpreter (rules first, model on doubt)  ->  Planner (model Operation m<k>)  ->  Proposal
   -> Validate (pure)  ->  Admit (authority, policy pins, capability grants)  ->  Compile (pure)  ->  PlanRevision
```

- The model call is an Operation of an Execution (key `m<k>`), so replay and crash recovery come from ADR 0002 and the planner needs no workflow of its own. Its output is untrusted until `Admit`.
- **Proposal v1 subset:** intent, goal statement and criteria, steps (key, capability reference, `dependsOn`, typed input bindings), prioritized alternative sets, desired outcome, assumptions, open questions. Task parents/regions and decomposition templates come in a later slice. The JSON Schema for the model's structured output is generated from the Go types so the contract exists once.
- **Validation** reuses the TypeScript analyses as test data, not code: cycles, bounds, binding availability on every alternative path, capability existence and version, grant coverage.
- **Repair loop:** a failed validation goes back to the model with functional information only (decision E3), at most N attempts (profile knob), each attempt an Operation.
- **Compile** is deterministic; the digest uses one canonical JSON encoder in Go with golden vectors (finding G24).

### 5.3 Behavior Tree (`runtime/internal/planning/behavior`, evaluator in `harness/internal/behavior`, removed 2026-11-27)

- **Persist the PlanRevision** (DAG, alternatives, capability contract pins, desired outcome, digest, `lowering_version`). Lower to the three fixed patterns when the engine loads it: step region `SEQUENCE(MEMORY)[preconditions, CAPABILITY, post-verifications]`, alternative set `FALLBACK(MEMORY)` by priority, and reactive guards (`ensure-state`, `monitored`, `outcome.guard`). Keep old lowering versions while executions use them. (Not built: there is one version and no plan stores it; a change that would read a stored plan differently must add both first, robotelos/robotelos#1012.)
- **Evaluator:** `Next(tree, outcomes, snapshots) Decision` where `Decision{Status, ActivePath, Directives, Intents}`. Node kinds in v1: `Sequence`, `Fallback`, `Condition`, `Capability`, `Decision`, `Await`. `Delegate` and `Parallel` later.
- **Drain before switch:** when a reactive guard flips while an Operation of the active leaf is `AUTHORIZED`, `DISPATCHING` or `UNKNOWN`, the result is `RUNNING` with a drain directive and no other path starts (a deliberate difference from the TypeScript evaluator, see C section 7).
- **Intents become Operations** with stable keys derived from `(plan_revision, node_key)`, so a re-evaluation after a crash commits the same Operation, not a second one.

### 5.4 How it runs on the engine

One Execution per Goal run (`goal_id`, `run_id`). A step of the engine loop: load facts and outcomes, call `Next`, commit the resulting intents as Operations and `Yield` with an exact wait condition (all/any of Operation keys, Interactions, timer). Facts that arrive during a step are appended after its decision events. This is the loop of ADR 0002 and the Restate/Temporal patterns E1 to E5 and D1 to D5; the Goal layer adds no second scheduler.

## 6. Where the Restate and Temporal patterns are used

| Pattern | Used for |
|---|---|
| Keyed entity, single writer, inbox (virtual object) | A Goal: short serialized commands plus fenced long work. Commands that arrive while an execution holds the Goal's decision epoch become rows in the Goal's own queue instead of timing out |
| Workflow shape: one run per key and signal handlers | A Goal run: start once per `run_id`; approval, cancel and new facts are signals; re-planning is a new run under the same Goal |
| Wakeup validator | Goal re-evaluation, approval expiry, retry backoff, Goal schedules |
| Exact wait condition (future tree) | `Yield` of a run; `Parallel` nodes as the same all/any combinator |
| Pure step returning directives | Planner validation and compilation, evaluator `Next`, Goal `Decide` |
| Typed rejection causes and a terminal "pause, not fail" | Planner repair failures, nondeterminism of the harness, bad image digest |
| Scheduler as generator plus invoker with high-water mark | Goals on a schedule (slice 7) |
| Callback token with a creation stamp | Delegated Task results (scenarios 38, 41), late approvals (30) |

## 7. Acceptance harness and scenarios

### 7.1 Harness (slice 0)

A Go test package `runtime/internal/scenarios` with:

- real PostgreSQL (the existing Testcontainers setup), the real migrations, the real stores and the real engine loop;
- a scripted model (a queue of proposals and interpreter answers, plus a recorded real-model mode later), a fake capability provider with injectable outcomes (`SUCCESS`, `FAILURE`, `UNKNOWN`, late and duplicate results), a fake clock, and fault injection (kill the engine between commit and dispatch, cut the database, replay a wakeup);
- a table of scenarios `{ID, Slice, Steps, Assertions}` where assertions read the timeline and the Operation ledger. The scenario ID list is imported from the TypeScript catalog and starts all `PENDING`; the table is the progress measure.

### 7.2 The 50 scenarios group into eight mechanisms

| Mechanism | Scenarios (TypeScript catalog IDs) |
|---|---|
| Walking skeleton: message to achieved Goal | S1, S28, S31, S32, S39 |
| Goal lifecycle and definition changes | S2, S3, S4, S5, S6, S9, S12, S13, S33, S49 |
| Plan invalidation and replan | S7, S8, S10, S11, S14, S47 |
| Approval, consent, input requirements | S18 to S27, S29, S42, S43, S44, S48 |
| Alternatives and reactive fallback | S22, S30, S34, S35, S50 |
| Uncertain results, compensation, delegation | S36, S37, S38, S40, S41 |
| Budget, deadline, escalation, blocked and failed | S16, S17, S23, S45, S46 |
| Relations and follow-ups | S15 (and the derived-from case of S45) |

Some are likely to shrink or merge once the mechanism exists; the table lets us see that early.

## 8. Plan

Rules that apply to every slice (they address the causes in 4.2):

1. **A slice is done when its scenarios pass in the harness** through the real composition: no in-memory substitute for a store, no stub for the engine. Unit tests with in-memory fakes are fine for pure functions.
2. **No work-item IDs below the slice.** The scenario table and the slice checklist are the only progress records. Update one document per slice, at the end.
3. **No layer without a caller.** A package merges when a scenario in the same or the previous slice exercises it.
4. **Rules live in Go.** SQL holds keys, constraints, RLS and transactions only.
5. **Decisions that are still open are made at the start of the slice that needs them** (section 10), not before.
6. **Golden corpora:** extract cases from the TypeScript tests (proposals, expected validation codes, compiled shapes, evaluator traces) as JSON files in `testdata/`. Reviewing a diff against the corpus is how the port is checked.

| Slice | Scope | Scenarios | Main new code |
|---|---|---|---|
| 0 | Harness, scenario table, fixtures, golden extraction tool | all `PENDING` | `scenarios` package; fake model, provider, clock; fault injection |
| 1 | Walking skeleton with **engine-lite**: execution row and epoch claim, Operation ledger, wakeups; Goal create/activate/achieve; facts; proposal v1 subset, validate, compile; evaluator with Sequence and Capability; rules-only interpreter | S1, S28, S31, S32, S39 plus a crash-recovery variant | `goals`, `facts`, `planning`, `behavior`, `engine` (ADR 0002) |
| 2 | Goal lifecycle: refine, relax, suspend, resume, abandon, priority, mode; receipts and revision checks; independence of Goals; invalidation of affected plan regions | S2 to S6, S9, S12, S13, S33, S49, S8, S14, S47 | commands, invalidation (pure), plan revisions |
| 3 | Interactions: approvals bound to a fingerprint, consent, input requirements, recheck at dispatch | S18 to S27, S29, S42 to S44, S48, S10, S11 | `Await` leaf, obligations (the protocol already has them), policy pins |
| 4 | Alternatives, reactive guards, drain-before-switch, local replan | S7, S22, S30, S34, S35, S50 | `Fallback`, `Condition`, guards, bounded repair |
| 5 | `UNKNOWN` reconciliation, compensation, task delegation with epochs, late and duplicate results | S36 to S38, S40, S41 | reconciler job, `Delegate`, callback tokens |
| 6 | Budget, deadline, escalation ladder, `BLOCKED` and `FAILED` with notification, follow-up Goals | S16, S17, S23, S45, S46 | rules, notification intents |
| 7 | Schedules, parallel nodes, decomposition templates, model-plan review | extra | scheduler, `Parallel`, templates |

Order is by dependency, not by calendar. Slice 1 is the one that decides whether the approach works; it should end with a demo against a real model on one capability. I have no basis for week estimates: they depend on how much of the engine of ADR 0002 already exists (it does not yet), and the TypeScript history shows that estimates for this area have been wrong. Review the plan after slice 1.

## 9. What not to do

- Do not port the aggregate file, the command-contract files, the goal graph or delegation reducer, the plan-proposal envelope, parallel eligibility or all-join.
- Do not build a persisted second artifact for the tree.
- Do not add consent, budget, charging or entitlement gates before slice 3; until then the admission step is a single policy interface with an allow-all test implementation that records what it was asked.
- Do not write PL/pgSQL validators.
- Do not start a slice before the previous slice's scenarios pass.

## 10. Decisions needed

1. **Is the scenario catalog the contract?** Seven scenarios were already marked for rewording (S7, S13, S22, S30, S38, S45, S50); take the revised wording, and drop any the product no longer wants.
2. **Parallel actions in v1?** The TypeScript decision log says yes (OPEN-15/16); this plan says slice 7. If a priority scenario needs it, slice 4.
3. **Interpreter:** rules first, model on doubt (decided in TypeScript). Which rules ship in slice 1? Suggest only "no-work" and "question" detection; everything else goes to the planner.
4. **Task hierarchy depth:** flat steps first, or Task parents from slice 1? Suggest flat; add parents with S7/S22.
5. **Model:** which provider and structured-output mechanism for slice 1, and the recorded-replay policy for CI.
6. **Engine-lite scope:** confirm that slice 1 builds the ADR 0002 engine core (execution, epoch, ledger, wakeups) rather than waiting for a separate engine slice.
7. **Tenancy of facts and Goals:** account-scoped with RLS like conversations; partitioning key for Goals follows ADR 0003 (own colocation group by `goal_id`).
8. **Reuse of the TypeScript e2e and pgTAP tests:** extract data only, or also keep the Supabase-based suite running in parallel during the port?

## 11. Risks

- **The engine-lite grows.** Mitigation: it implements only what slice 1 needs; the rest of ADR 0002 lands in later slices with their scenarios.
- **Model variance** makes scenario tests flaky. Mitigation: scripted model in CI; recorded real-model runs as a separate nightly suite.
- **Semantics lost in translation.** Mitigation: golden corpora, plus reading the TypeScript tests of each area before its slice.
- **Scope pressure** to port the gates early. Mitigation: section 9.

## 12. Status: the first scenario (2026-11-13)

Built and passing against real PostgreSQL (`go test -tags integration ./runtime/internal/scenarios/`): S1 (a request becomes an achieved Goal), three crash variants of S1, S39 (duplicate submission is one run), S31 (a thank-you creates nothing) and a refused-plan scenario. The path is the real one: a `submit_message` on the protocol server, the goal agent, a run, the engine loop, a scripted model, a fake capability provider, and a message back into the conversation timeline.

What exists, and what each piece is for:

| Package | Contents | Used by |
|---|---|---|
| `runtime/internal/goals` | Goal aggregate (propose, activate, achieve), three-valued criteria evaluation, SQL store taking the caller's transaction | engine |
| `runtime/internal/planning/taskplanner` | strict proposal decoding, validation with issue codes and paths, admission against a policy, deterministic compile with a plan digest | engine |
| `runtime/internal/planning/behavior` | lowering a plan to a Sequence of step regions with a Capability leaf, pure `Next` | engine |
| `runtime/internal/engine` | runs, claim with fence epoch and lease, decisions fenced by `(epoch, progress_version, fact_seq)`, the Operation ledger (`AUTHORIZED` before send), `UNKNOWN` resolved by provider evidence, pause instead of fail | goal agent, scenarios |
| `runtime/internal/goalagent` | protocol agent with rules-only interpretation, and the `conversation.post` reporter | scenarios |
| `db/migrations/20261113130000_goals_and_engine.sql` | goals, goal events, facts, runs, operations, role `robotelos_engine`, row level security | all |

Deviations from this plan, made while building:

- The evaluator lives in `runtime/internal/planning/behavior`, not in the harness: the engine owns sequencing (ADR 0002), so the harness has no use for it yet.
- One `wake_at` column on the run replaces a `wakeups` table. It is the coalesced wakeup; a separate table returns when timers need one.
- The tables carry the `engine_` prefix because the earlier scaffold owns `robotelos_executions` and `robotelos_dispatch_outbox`.
- The model call is an Operation `m1` in the same ledger, as planned; a crash while it is in flight asks the model again (retry-safe), a crash while a capability is in flight asks the provider for evidence.

How the TypeScript lessons were applied: the scenario came before the layers (the packages above exist because the scenario needed them, and nothing else was built); the test uses the real composition with fakes only at the edges; there are no work-item IDs, only scenarios; validation rules are in Go and SQL holds keys, checks and security; and the crash tests were checked by mutation (disabling the evidence lookup makes the "resolved by evidence" scenario fail).

Known limits, on purpose: one capability step at a time; no repair loop (a refused plan pauses the run); no timers, waits, interactions or approvals; the digest is not RFC 8785; the engine polls instead of being woken by a notification; the lease is not renewed during a step; the scripted model is the only model. The next slice (plan section 8, slice 2) adds the Goal lifecycle commands.

## 13. The interaction layer: not every turn is work (2026-11-13)

Source: `docs/robotelos-target/21-interaction-and-multi-agent-coordination.md` in the earlier version (sections 2, 3 and 8) and the `interaction-v1` contract in document 06 section 2.10. The rule there: `ConversationTurn != Goal != Task != PlanRevision`. The path is *finalized turn, contextual routing, optional interpretation, validated commands, optional work admission*; a social reply, a question, silence or an answer to an existing obligation need no Goal, Task or run.

Built in `runtime/internal/interaction` and used by the goal agent:

| Stage | What it does | Model call |
|---|---|---|
| `Route` | exact whole-turn matches only ("thanks", "ok", "hi", "bye", "good morning", an empty turn); everything else is left to the interpreter. A look-alike such as "hire a plumber" or "thanks, and also book a table" is not caught | none |
| `Interpreter` | one bounded inference over the turn text, at most six earlier messages (500 characters each) and capability ids for orientation; strict decoding of `interaction-v1` (no unknown fields, no trailing data); one retry for a transient failure or an unusable answer; the model has no tools and cannot plan | one |
| `Decide` | the only place that says whether a turn creates work: only a `REQUEST_WORK` act does. A request for work is answered with fixed words, so a model's hint cannot claim that something was done; for small talk and questions the cleaned hint is shown | none |
| goal agent | only `Work` calls `engine.Submit`; `SILENT` and `WAIT` return a silent turn, which the protocol server now supports (`AgentTurn.Silent`: the turn completes and nothing is written) | none |

Scenarios that pass (`runtime/internal/scenarios/interaction_test.go`): small talk and a question are answered with no run, Goal, Operation, fact, planner call or capability call; a thank-you costs no model call at all; a greeting look-alike is routed to the interpreter and becomes work; a thank-you with a request attached gives both; a silent turn writes nothing; two model failures in a row surface as a failed outcome and create nothing (the TypeScript runtime stored such a turn as a final "please rephrase"); one failure is absorbed by the retry. Unit tests cover the router, strict decoding, `Decide` and the interpreter's bounds, and mutating `Decide` so that small talk creates work fails both the unit and the scenario tests.

Choices worth recording:

- The planner receives the user's own words, never the interpreter's `objective`: a second intent string that can disagree with the turn is not accepted (document 21, section 3). The objective is kept for logs.
- A response hint is presentation text, bounded and cleaned. It is trusted only where nothing depends on it: it is ignored whenever work is accepted. It can still be wrong for a question; grounding answers in data comes with a capability that reads data.
- A failed interpretation is a failed turn, not an answer and not work. Whether a failed turn should instead retry later through the turn queue is a product question (open below).

Still to build in this layer, each with the scenario that needs it: answers to a presented approval, input or decision (routed by focus and version before any model); references to existing work ("cancel that", "status"); date and candidate-set answers; `CAPABILITY_REQUEST` for a deterministic one-step plan without a planner model call; clarification when intent is unclear (`NEEDS_INPUT`); several acts of work in one turn; multi-party addressing for `SILENT`; a recorded real-model evaluation set for the interpreter (the document asks for deterministic scripted scenarios first, then real runs).

Open decisions for this layer:

1. Should a failed interpretation retry later (the turn stays queued) or be shown at once as now?
2. Which phrases belong in the router? The list is short on purpose; a longer one needs the evaluation set to show it does not misfire.
3. Which model and which structured-output mechanism run the interpreter in production, and what is its latency budget on the voice path (document 21 section 7 keeps media timing out of durable work)?

A design review of this layer (context, confidence, verification, decision record, evaluation) and the research behind it are in `interaction-reliability.md`; it supersedes the "still to build" list above where they differ.

The target conversation model (model-written replies, progress messages, several replies per message, interrupt and cancel) is in `conversation-model.md`; it replaces the fixed reply texts built here.

## 14. Status: invalid capability input over the live protocol (2026-11-20)

The planner now treats a supplied value that violates a capability input contract as an invalid slot. It asks for correction before admitting a Goal. The clarification contract carries `reason: INVALID`; the narrator receives the constraint (for example, integer from 0 to 60) and asks whether a supported value is acceptable. The planner prompt explicitly forbids silently clamping a requested value to a nearby supported value.

Compared with the earlier version on `codex/runtime-harness-development`, this carries over the code-owned invalid-slot status and capability constraint in the clarification path. The Go implementation validates against its own capability schema and conversation protocol.

The live acceptance spec is `runtime/internal/e2e/testdata/live-invalid-input/invalid-hold-duration.json`. It drives “Wait exactly 61 seconds” through the real WebSocket conversation protocol, data plane, engine, PostgreSQL test schema, Ollama planner and narrator. Against `qwen3:8b`, it passes: the agent names the 60-second maximum, asks for consent, and inspection shows no Goal or `test.hold` Operation. The first run exposed that the model silently changed 61 to 60 and the engine dispatched it; the spec was tightened to catch that behavior.

`TestTheProtocolHarnessWithScriptedModels` remains deterministic protocol-integration coverage for wiring and state assertions. It uses scripted model outputs; the live-model spec is the evidence for model behavior. This is one planner/interactions scenario; the Goal lifecycle, broader planner behaviors and Behavior Tree scenarios remain to be implemented and evaluated.
