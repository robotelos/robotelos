# Learnings from Restate and Temporal for the Durable Engine

> Status: HISTORICAL (record) | 2026-11-25 | Background and proposal of 2026-11-13, cited by ADR 0002 and ADR 0003. The decision is ADR 0002; this file is its reasoning.

Status: background and proposal, 2026-11-13. We depend on neither and do not rebuild either. This document records which of their patterns fit the Robotelos
event stream, event log and durable engine (ADR 0002), and the Goal Manager, Task Planner and Behavior Tree that sit on top of it. It follows the same
form as `learnings-dbos-postgres.md` and `learnings-durable-streams.md`.

## Sources, licences, and what was read

| | Restate | Temporal |
|---|---|---|
| Repository | `restatedev/restate`, local clone at commit `954797e` (2026-10-16, not updated) | `temporalio/temporal`, shallow clone of `main`, 2026-11-13 |
| Language | Rust | Go |
| Licence | **Business Source License 1.1** (converts to Apache-2.0 four years after each release; the "Additional Use Grant" forbids a public Restate platform service). The service protocol `.proto` is MIT. | MIT |
| Consequence for us | **Do not copy source.** Ideas and patterns only. AGENTS.md asks us to check licences before copying; this is the check. | Copying is allowed with notice, but the code is tied to its persistence layer, so patterns are all we would use anyway. |

**Read:** Temporal `docs/architecture/` (history service, workflow lifecycle, CHASM, worker commands, speculative workflow task, workflow update, retry,
schedules, in-memory queue, the first part of each); `chasm/task.go`. Restate `wal-protocol/lib.rs` and the envelope in `v1.rs`, `deduplication_table`,
`leadership/fencing.rs`, `lock_table`, `InvocationStatus`, `service-protocol/.../protocol.proto` comments, and the file layout of the worker, vqueues and
storage-api crates.

**Second reading, same day (see "Deeper reading" below):** Restate `state_machine/mod.rs` (apply loop, `on_timer`, `on_invoker_effect`), the `lifecycle/`
handlers for suspend, pause, yield, resume and pinned deployment, `invoker-impl/invocation_state_machine.rs` (retry and pause decisions), the vqueue `Stage`
enum, and the doc comments of the vqueue scheduler and the `limiter` crate. Temporal `api/respondworkflowtaskcompleted/api.go` (lines 388 to 607),
`command_attr_validator.go` (first part), the frontend's nondeterminism handling, and the workflow-task attempt logic.

**Still not read (so no claim is made about it):** Bifrost (Restate's replicated log; not relevant to a Postgres design), the body of the DRR scheduler
(structure and doc comments only), the Restate SDKs, Temporal's matching service, its worker-versioning internals beyond the call sites, child workflows,
and `chasm/lib/workflow`. Nothing was run.

## The shared shape (and why it confirms ADR 0002)

Both systems reduce to the same loop, which is the loop ADR 0002 already chose:

1. An input arrives (client command, timer, worker result, another execution).
2. One atomic transaction writes **new state, new log events and new tasks (wakeups/outbox rows)** together. Temporal says this outright
   ("State A -> State B + Tasks, and Events"; transfer and timer tasks are a transactional outbox). Restate does it with a replicated log whose
   records are applied by a deterministic state machine.
3. Tasks run after the commit and call out (Temporal: transfer task to Matching; Restate: invoker to the service). Results come back as new inputs.

Neither system lets the worker own progress. In both the server holds the journal and replays it to a stateless worker. That matches the decision to make
the Harness a bounded, rebuildable step. Their state lives outside Postgres (Restate: its own log and RocksDB; Temporal: Cassandra or its own SQL schema),
which is the reason ADR 0002 gave for not adopting them. Nothing read here changes that.

## What to take, by Robotelos component

Priority: **A** build into the engine slice, **B** design now, build with the Goal layer, **C** note only.

### Durable engine

| # | Pattern | Source | Robotelos form | Priority |
|---|---|---|---|---|
| E1 | **A task has a validator that runs before the executor.** The validator discards a task that is no longer relevant, for example a timer for a state the execution has already left. Tasks are retried until they succeed or the validator discards them. A validator may also give up after N attempts. | Temporal `chasm/task.go` (`TaskValidator`, `Attempt`) and the CHASM doc | Every `wakeups` row carries the `(epoch, progress_version)` or the Operation key it was created for. The handler first re-reads that and drops the row if it is stale. This replaces "check when somebody answers" for obligation expiry (queues-and-schedulers.md item 2). | A |
| E2 | **Pure tasks versus side-effect tasks.** A pure task runs inside the state transaction and does no I/O. A side-effect task runs after commit with a context and may call out, but changes state only through the same API an external caller uses. | Temporal CHASM | Matches ADR 0002 exactly: decisions are transactions; dispatch to the Broker or Harness is an effect and reports back as a fact. Name the two kinds in the code so a handler cannot do both. | A |
| E3 | **A callback token binds a stale result to the right node.** `ComponentRef` carries the execution key and path plus two versions: *initialVT* (when the node was created, so a deleted-and-recreated node at the same path is not hit) and *lastUpdateVT* (when the token was issued, so a callback cannot update a node that has moved on). Mismatch on either rejects it. | Temporal CHASM `ComponentRef` | Interaction answers, approvals, delegation results and Operation results carry `(execution, op_key, attempt, created_at_seq)`. Facts are still recorded (ADR 0002 decision 4), but the engine knows whether a fact answers the *current* wait or a superseded one. The creation stamp is the part we lack for Goals and Tasks that can be cancelled and re-planned under the same key. | A |
| E4 | **Suspend with the exact wait condition.** A suspension message carries `awaiting_on`, a tree of futures: leaves are completions, signals and named signals; inner nodes are combinators (`ALL_SUCCEEDED_OR_FIRST_FAILED`, `FIRST_COMPLETED`). The runtime wakes the invocation only when that tree is satisfiable. | Restate `protocol.proto` (`Future`, `SuspensionMessage`), `InvocationStatus::Suspended { awaiting_on }` | The Harness `Yield` carries a wait condition: all-of or any-of Interaction ids, Operation keys, a timer, a delegation. The engine evaluates it when `fact_seq` moves and starts a step only when it is true. This avoids a step per unrelated fact, and the same combinators express Behavior Tree parallel nodes (B1). | A |
| E5 | **Notification order is part of the journal.** The SDK expects replay to deliver notifications in the order it saw them the first time; an acknowledgement of a proposed `ctx.run` result is ordered relative to other notifications. | Restate `protocol.proto` (`ProposeRunCompletionAckMessage`) | Record the order in which facts were delivered to a step, not only the results. The chain hash `H(prev_chain, op_key, requested_digest, result_digest)` covers results; add fact-delivery order, or two replays of "model result before approval" and "approval before model result" can diverge. Check this against the Harness replay design before the first spike. | A |
| E6 | **A mismatch is a named error.** Restate defines `JOURNAL_MISMATCH = 570` and `PROTOCOL_VIOLATION = 571`; Temporal has nondeterminism errors. | both | We have `NONDETERMINISM`. Add a separate code for a protocol violation by the Harness, so an operator can tell a code change (fix the image) from a buggy harness. | B |
| E7 | **Per-attempt fencing token, on top of the leader epoch.** The leader mints a fresh token on every (re)invoke, the invoker echoes it on every effect, and an effect carrying any other token is dropped. Cleared on pause, abort or terminal effect. Separately, the dedup record is `(producer, epoch+sequence)` so older leader epochs are fenced. | Restate `fencing.rs`, `deduplication_table` | We have the epoch. The extra idea is a token per *dispatch attempt* so that a straggler from attempt 1 cannot land after attempt 2 inside the same epoch (pause and resume, or an `UNKNOWN` that is re-dispatched). Our Operation attempt number may already do this; confirm in the ledger design instead of adding a second counter. | B |
| E8 | **Execution status includes `Inboxed` and `Paused`.** Restate's statuses: `Scheduled`, `Inboxed` (queued behind a key lock), `Invoked`, `Suspended`, `Paused`, `Completed`. | Restate `InvocationStatus` | `Inboxed` is the state of a Goal command waiting for the single active decision loop (G1). `Paused` is "stopped on purpose, resumable by an operator", which an agent needs when a harness image is broken and failing the execution would lose the work. Verified in the second reading: Restate enters `Paused` on a manual request, on an SDK-requested error behaviour, or when retries run out and the configured `OnMaxAttempts` is `Pause` (the alternative is `Kill`). See D3. | B |
| E9 | **One owner for retries.** Retries happen in one place per layer. Handler-side retries do at most one extra attempt because "retry behavior multiplies between server and client". Errors are classified retryable or not; a different policy for resource exhaustion. | Temporal `retry.md` | ADR 0002 notes that retry ownership is named differently in three TypeScript documents. Write one table: layer, retry owner, policy. Reuse the classification already planned in `learnings-dbos-postgres.md`. | A |
| E10 | **Speculative work with zero writes.** A speculative workflow task is never persisted and is discarded if anything goes wrong; used so a rejected update leaves no trace. Its timeout lives in an in-memory queue, and the timeout checks it is still the same task. | Temporal `speculative-workflow-task.md`, `in-memory-queue.md` | We already roll back rejected commands. Consider the same for Planner proposals (E10 = "plan, validate, discard cheaply"): do not write an event for a proposal until it is admitted. Low cost, no new machinery. | C |
| E11 | **Best-effort commands to the worker.** Server-to-worker commands (cancel) go through a dedicated control queue, are retried a bounded number of times and then dropped; the durable record is the state change, not the command. | Temporal `worker-commands.md` | `Cancel` on the Harness stream is the same: the cancel *request* is a fact in Postgres, and the message to the Harness is best-effort. Already implied by ADR 0002; state it in the contract. | C |

### Event stream and event log

| # | Pattern | Source | Robotelos form | Priority |
|---|---|---|---|---|
| L1 | **The log is sufficient to rebuild the state row.** Temporal: "the sequence of History Events alone is sufficient to recover all other relevant information", yet the summary (mutable state) is persisted because recomputing is slow. A history event is valid only if the mutable state points at it. | Temporal `history-service.md` | Keep the execution row and the log, and test they agree: a property test that folds the events and compares to the row, and use the fold as the repair path. We already have `progress_version`; make it the pointer to the last applied event. | A |
| L2 | **Do not make the internal log the public API.** Temporal exposes History Events publicly and then has to keep the internal event model stable, and its own docs call out the confusion with "events" in the event-driven sense. | Temporal `history-service.md` | Keep two logs apart, as we already do: the **conversation/protocol events** (customer-visible, versioned, in `protocol`) and the **Operation ledger** (internal, free to change). Do not export ledger rows as protocol events. | A |
| L3 | **History can branch.** A reset or conflict creates a tree of histories, not one line. | Temporal | The `forked_from {conversation_id, seq}` item already in the durable-streams backlog covers "regenerate"; the same mechanism serves "re-run this Task from step k". | B |
| L4 | **Checkpoint queue positions, not every task.** Each shard persists the ack level of each queue periodically, a compromise between re-processing on reload and write load. | Temporal `history-service.md` | Not needed. Postgres row leases (the turn queue) give per-task state and a crash costs one lease interval. Revisit only if the `wakeups` write rate becomes a measured problem. | C |
| L5 | **Per-key dedup producers.** Restate's dedup record is a table of `(producer id, sequence)`. | Restate | We use `command_id` plus a payload digest, which is stronger for client retries (see `learnings-durable-streams.md`). Nothing to add. | C |

### Goal Manager

| # | Pattern | Source | Robotelos form | Priority |
|---|---|---|---|---|
| G1 | **One active writer per key, with an inbox.** Restate has a lock table (a lock is held by an invocation or a state mutation) and an inbox for entries waiting for the lock. Temporal keys an execution by `(namespace, BusinessID, RunID)`: the BusinessID is the user's name and survives resets, the RunID is one run. | Restate `lock_table`, `Inboxed`; Temporal CHASM `ExecutionKey` | A **Goal** is the keyed entity: one decision loop at a time, commands to it queue as inbox events. Use `goal_id` as the stable key and a `run_id` per planning run, so "re-plan" starts a new run under the same Goal without losing identity. Row lock plus epoch gives the single writer; no lock table needed. | A |
| G2 | **A typed component tree, one persisted node each.** An execution is a tree of components. A component's fields are persisted as separate nodes; the guidance is "use a separate field for data that changes at a different frequency, is large, or is read only in certain operations". Each node carries the version at which it was created and last changed. The root reaching a terminal state closes the execution and frees the key. | Temporal CHASM | Model Goal (root), Task (child), TaskAttempt/AgentExecution (leaf) as rows with `created_seq` and `updated_seq`. A Behavior Tree instance is a subtree whose node state is a row each, so a tick updates only the nodes that changed. Closing rule: a Goal is closed when its root reaches a terminal state, and only then is its key reusable. | B |
| G3 | **Lifecycle is a small closed set.** `Running`, `Completed`, `Failed`; terminal states are final. | Temporal CHASM | Keep Goal and Task states small (the TypeScript review counted four notions of Task as a defect). Add `BLOCKED` and evidence-based achievement from the Goal Manager design as sub-status, not as extra terminal states. | B |
| G4 | **A scheduler is a component tree, not a cron loop.** Scheduler root with a **Generator** (buffers due actions, keeps a high-water mark `LastProcessedTime`, advances it even while paused so future-action times stay correct), an **Invoker** (executes buffered starts and owns retry), and one **Backfiller** per request. The catch-up window drops actions that are too late. Only the Invoker makes outside calls. | Temporal `schedules.md` | The Goal-on-a-schedule design in `queues-and-schedulers.md` (a `robotelos_schedules` row that enqueues a job) gains three details: a high-water mark per schedule, a catch-up window, and a deterministic start key `(schedule_id, nominal_time)` so a retried Generator cannot start a Goal run twice. Keep it as rows and jobs; the tree is only the model. | B |

### Task Planner and Behavior Tree

Neither project has a planner or a behavior tree, so there is nothing to copy. What carries over is the contract around them:

| # | Pattern | Source | Robotelos form | Priority |
|---|---|---|---|---|
| P1 | **Worker proposes, server records.** Temporal workers return *commands* (`ScheduleActivityTask`, `StartTimer`, `CompleteWorkflowExecution`); the server validates each, appends an event for each, and creates the tasks. A command that fails validation fails the workflow task, not the data. Restate's `ProposeRunCompletion` is the same shape for a side-effect result. | Temporal `history-service.md`, Restate `protocol.proto` | The Planner returns a typed proposal; the engine admits it and writes the Tasks (ADR 0001: planner output is untrusted until admitted). The Behavior Tree tick returns *commands* (start Task, wait, complete Goal) in the same way. Each admitted command appends exactly one event. | A |
| P2 | **A pure evaluator is replayed, not stored.** Because workflow code is deterministic, history is enough to reconstruct it. | both | The Behavior Tree evaluator is pure and versioned (pinned artifact). Persist node state (G2) plus the artifact digest; on replay, divergence from recorded commands is `NONDETERMINISM` for the tree, handled like E6. Pin the artifact per Goal run so a change in the compiler cannot change a running tree. | A |
| P3 | **Parallel nodes use the same combinators as waits.** | Restate `Future` tree | Express `Parallel(success_threshold)` as the E4 combinator tree rather than a second mechanism. | B |

## Deeper reading (second pass): what the internals add or correct

Each item says what was read. File and line references are to the local clones.

**D1. Temporal buffers events that arrive while a decision is in flight, and fails a decision made on stale facts.**
`respondworkflowtaskcompleted/api.go:394-402,538-606`. Events that arrive while a workflow task is running are *buffered*, not appended to history. When the
worker completes, `HasBufferedEvents()` is checked. If the worker's commands cannot stand with new events pending (for example `CompleteWorkflowExecution`),
the task fails with `UNHANDLED_COMMAND` and a new task is forced so the worker sees them; otherwise the buffered events are flushed after the decision's
events. Consequence: **history order equals the order the worker observed**, so replay sees the same order. This is the same race ADR 0002 decision 4
solves with `fact_seq` (discard the decision, re-evaluate). It also answers E5: record facts delivered to a step in *delivery order*, and put facts that
arrive during a step behind that step's decision events. It is not enough to hash results.

**D2. The server validates every worker command and has typed failure causes with a "terminate" flag.**
`command_attr_validator.go` and `api.go:403-440`. Each command type has its own validator that returns a specific cause (`BAD_SCHEDULE_ACTIVITY_ATTRIBUTES`,
`BAD_START_TIMER_ATTRIBUTES`, and so on). Per-workflow limits apply to pending activities, children, signals and cancels, to blob and memo sizes, and to the
size of one completion. A failure cause can carry `terminateWorkflow` (for example a completion that is too large): the execution is terminated instead of
retried forever. Apply to the Harness `Emit` and `Yield` messages and to Planner proposals: one validator per message kind, a closed set of rejection
causes, and per-execution limits on pending Operations, Interactions and delegations.

**D3. A broken worker pauses or retries the task; it does not fail the execution.**
Temporal: nondeterminism is detected by the SDK, not the server. The frontend only logs it and counts it
(`workflow_handler.go:1366-1373`); the *workflow task* fails and is retried, and fixing and redeploying the code lets the execution continue. After the
first failure, later failures of the same task are not written to history at all (`api.go:538-541`: attempt greater than 1 returns an error and lets the
task time out). Restate: when retries run out, `OnMaxAttempts` decides between `Pause` and `Kill`
(`invocation_state_machine.rs:535-616`); a paused invocation keeps its journal and resumes when an operator calls resume, and an SDK can request `Pause`,
`Fail` or a retry interval explicitly. **ADR 0002 currently says divergence on replay fails the execution (`NONDETERMINISM`).** Recommend changing that:
`NONDETERMINISM` and a bad harness image move the execution to `PAUSED` with a reason, after a bounded number of attempts, and the operator fixes the image
and resumes; failing is a separate, explicit decision (and a policy per capability or Goal). A paused-vs-failed choice matters more for agents than for
workflows because a half-done execution may already have changed the outside world.

**D4. Suspend has a built-in lost-wakeup check.**
`state_machine/mod.rs:2650-2705` and `lifecycle/suspend.rs`. When the invoker reports a suspension, the state machine first resolves the awaited future against
the notifications already stored; if it is already satisfiable it *resumes* instead of suspending. This is the same fix as our `fact_seq` re-read but
applied at the suspend point: when the engine commits a `WAITING` transition it must evaluate the wait condition against the facts at that moment, in the same
transaction. Make that an explicit step of the `Yield` handler, with a test where the fact arrives between the harness yielding and the engine committing.

**D5. The apply function is pure with respect to the outside world; effects are collected as actions and run only by the leader after commit.**
`state_machine/mod.rs:256-290,311-382`. `apply(txn, command, action_collector, leader)` writes to storage and pushes `Action`s (register a timer, forward a
notification, abort an invocation). Followers apply the same command without running the actions. A timer is a row in the timer table written in the same
transaction (`put_timer`) *and* an action that arms the in-memory timer service; when it fires, the handler **deletes the timer row first**, then applies the
consequence (`on_timer`, line 2421), and a timer for an unknown invocation is logged and ignored (`on_neo_invoke_timer`, line 2487). That is E1 and E2
with concrete code shape: our engine step should return `(db writes, []Action)`, and a test harness can run it without any I/O.

**D6. Effects from a task that is no longer current are dropped by status, not only by token.**
`state_machine/mod.rs:2584-2592`. An invoker effect for an invocation that is not in `Invoked` status is ignored and an abort is sent back to the invoker.
Together with the fencing token (E7) this is two guards: the *token* says "wrong attempt", the *status* says "the execution is no longer running". We should
check both, and send a cancel to the Harness when we drop a result.

**D7. Retries have two paths by length.**
`invocation_state_machine.rs:577-609`. A short retry interval is a timer inside the invoker, holding its slot. A retry interval above a threshold
(`invocation_yield_threshold`) returns the invocation to the scheduler (`RetryViaScheduler`), releasing its capacity. For agents, where backoffs can be
minutes, the equivalent is: never hold a Harness actor or a concurrency slot while waiting for a backoff; the wait is a `wakeups` row.

**D8. Queued, running, suspended, paused and finished are stages of one queue entry.**
`vqueue_table/tables.rs:37-58`: `Inbox`, `Running`, `Suspended`, `Paused`, `Finished`; "paused entries can be resumed by moving them back to `Inbox`";
`Finished` entries may be purged immediately or later. A key lock is released and re-acquired as an entry moves between stages. This is a neat way to keep
the scheduler's view and the execution status in one place; consider it for `robotelos_jobs` instead of having a job table and a separate status.

**D9. Fairness and limits are hierarchical with wildcard rules.**
`limiter` crate docs: a three-level key (scope, level 1, level 2), rules such as `SCOPE/* = 100` or `SCOPE/*/L2 = 10`, values restricted to
`[a-zA-Z0-9_.-]` up to 36 bytes. The scheduler is named DRR and has a round-robin fairness test (`drr.rs:1214`); I did not read its algorithm. For us this
maps to account, agent version and capability, and answers the "busy account starves others" open point in `queues-and-schedulers.md`. Design the rule
table (account, agent, capability, limit) early; the claim query can stay simple until measured.

**D10. Temporal can refuse a worker build and routes by deployment.**
`api.go:410-417` (`VerifyBinaryChecksum`: a namespace can mark a binary as bad and its completions are rejected), and the deployment and versioning
references at lines 523-528 and 580-582 (versioning behaviour, a "deployment transition" that keeps a pending task). Matches our "image digest pinned per
execution". Add an operator-controlled deny list of image digests whose results the engine will refuse. I did not read how versioning pins or migrates
running executions.

**D11. Updates a worker ignores are rejected by the server so they are not redelivered forever** (`api.go:474-484`), and a *paused* workflow gets no new
task scheduled (`api.go:569-575`). Same principle: every message the engine delivers to the Harness needs an explicit accept or reject outcome, and a
`PAUSED` execution must not be woken by `fact_seq` movement.

**Corrections to the first version of this document:**
- E6 and ADR 0002: see D3. The first version only asked for a separate error code.
- E5: the first version suggested hashing fact-delivery order. D1 shows the simpler rule: events arriving during a step are buffered and appended after
  the step's decision events.
- E8: `Paused` is now confirmed (D3).
- The claim that Temporal's nondeterminism handling is on the server was a guess in the first version; it is in the SDK (D3).

## What not to take

- **Shards, ack-level checkpoints, Ringpop membership, Cassandra-shaped single-row mutable state** (Temporal), and **a replicated log with RocksDB state machines**
  (Restate). They solve scale-out for a system that has no transactional database. Postgres is our log and our state.
- **Workflow-as-code replay inside the worker.** Both run user code and rely on its determinism. Our Harness is rebuilt from the recorded transcript and
  the engine decides; a model call is the nondeterministic part and it is recorded as an Operation.
- **Using either as the engine.** Restate is BSL; both keep state outside Postgres, so engine state and Robotelos state could not commit together (ADR 0002).
  Temporal remains a possible adapter behind the engine port if measured evidence asks for it, as the ADR already says.
- **Temporal's public event history as the customer API** (see L2).

## Where Temporal's design is similar to a choice we already made

- Sticky task queues (the worker keeps the workflow cached and the server sends only the new events; if the cache is evicted the worker re-fetches the
  history) are the same optimisation as our `(last_op_key, chain)` match on resume. Temporal's doc records a failure mode of that optimisation: a
  speculative event missing from a re-fetched history produced a `premature end of stream` and a spurious failed task. Our resume path should be tested
  for "the harness cache is gone and it asks for the full transcript".
- Transient workflow tasks (retries are not written to history until the task finally completes) keep the log free of retry noise. Our ledger counts
  attempts on the Operation row; do not append one event per retry to the protocol stream.

## Suggested next steps

1. **Fold E1, E2, E3, E4, E5 into the engine slice design** (the `wakeups` table, the Harness `Yield` message, the Operation ledger). They change the shape
   of tables and messages, so they are cheapest before the first migration.
2. **Write the retry-ownership table (E9)** and the log/row agreement test (L1) as part of the ledger work.
3. **Before any Goal code:** decide G1 (Goal key and run id) and G2 (node rows with creation and update stamps); both set the table layout.
4. **Spike (one day):** the E5 question. Replay a transcript twice with facts delivered in different orders and check the chain detects it.
5. Add a `THIRD_PARTY_NOTICES` note only if code is ever copied from Temporal. Nothing from Restate may be copied.
