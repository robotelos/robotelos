# ADR 0002: Engine-owned progression and a single Operation ledger

- **Status:** Accepted by the project owner on 2026-11-11. Supersedes ADR 0001 in part
  (durable progression and the three distinct durability records; see "What stays from
  ADR 0001" for the rest).
- **Implemented:** partly (2026-11-25). Built: the engine and the Operation ledger (`runtime/dataplane/engine`; tables `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`) and the outcome `UNKNOWN`. Not built: the bidirectional Harness stream (`harness.proto` has `Start` and `Inspect` only); its message set is taken up by ADR 0021.
- **Date:** 2026-11-11
- **Scope:** Robotelos Go durable execution contract, before the engine is built
- **Evidence:** an independent architecture review (A to D, not published), and
  research on durable engines, streams, AX, Agent Substrate and kagent.

## In short

**Problem.** The earlier TypeScript system had five records describing the progress of the same run (a workflow journal, a tick ledger, an outbox, a harness journal and an operation record), and three documents named the owner of retries differently. Recovery after a crash depended on which of them was right.

**Options.**

- Keep the harness as owner of progression, with three separate durability records
- Use Temporal or Restate as the workflow engine
- Use DBOS Go
- Let a Robotelos engine own progression, with one ledger in PostgreSQL

**Decision.** A Robotelos engine owns progression. It claims a run with a fence epoch, decides the next step and commits state, intents and wake-ups in one PostgreSQL transaction. The harness only runs a bounded step and keeps no authoritative state. One Operation ledger replaces all earlier progress records. Temporal and Restate were rejected because their state lives outside PostgreSQL, so no step could commit atomically with Robotelos data; DBOS was excluded by the owner.

## Context

ADR 0001 (accepted direction, engine choice open) says the Harness owns one AgentRun's
durable progression (recorded operations, waits and signals, replay, checkpoints,
cancellation boundaries, output receipts) and keeps the Runtime, harness and
capability-effect durability records distinct.

The TypeScript implementation shows the cost of several owners of progress: a DBOS
journal, a tick ledger, an outbox, a harness journal and a domain operation record all
describe the same run, and retry ownership is named differently in three documents. The
harness journal there is in-memory and unfenced. A harness runs in an untrusted,
suspendable, restorable actor, so state it owns cannot be committed atomically with
Postgres state or fenced by a Postgres-issued epoch.

The project owner also excluded DBOS and Supabase and prefers plain PostgreSQL.

## Decision

1. **The Robotelos engine owns progression** of an Execution: claim with a fence epoch,
   decide the next step, commit state, intents and wakeups in one Postgres transaction.
2. **The Harness runs a bounded step and holds no authoritative state.** After a restore it
   is rebuilt from the recorded transcript in Postgres. Its image digest is pinned per
   execution. Divergence on replay (`NONDETERMINISM`) does not fail the execution: after a
   bounded number of attempts it moves to `PAUSED` with a reason, keeping its transcript and
   ledger, and an operator resumes it once the image is fixed or fails it explicitly. A
   `PAUSED` execution is not woken by `fact_seq` movement; facts are still recorded. The same
   applies to a Harness protocol violation, under a separate reason code. *(Amended 2026-11-13;
   see the amendment note.)*
3. **One Operation ledger** replaces the TypeScript Effect, AgentOperation, harness
   journal and tool-pipeline ledger. Model calls and capability calls share one table with
   per-kind state subsets. Same stable key with a different input is a conflict; intent is
   committed before the effect.
4. **Decisions are fenced by epoch and bound to the facts they read; facts are not fenced.**
   A provider result is recorded against the Operation's own attempt even if the epoch has
   moved on. A change of an Operation's state by the engine (`UNKNOWN`, retry, give up,
   cancel) applies only if the Operation still has the state and attempt the decision was made
   on, and a dispatch only if it is still `AUTHORIZED`; otherwise the decision is stale and is
   made again from a fresh read. Recording a result stays unfenced by epoch and is guarded by
   the attempt and the state only.
   Every Execution has `fact_seq`. Any transaction that records a fact for an
   execution (Operation result, Interaction answer, cancel request, routed observation)
   increments `fact_seq` and upserts a wakeup in the same transaction. The engine reads
   `(epoch, progress_version, fact_seq)` together with the facts it evaluates, and a decision
   commit locks the execution row and requires all three unchanged; on a `fact_seq` mismatch
   the decision is discarded and re-evaluated. Facts never wait for decisions; decisions
   always see every committed fact. A fenced commit looks up its idempotency receipt first,
   so a stale epoch retrying a commit it already made gets `ALREADY_COMMITTED`, not
   `STALE_EPOCH`. A new epoch never re-dispatches a `DISPATCHING` Operation; after a
   deadline it becomes `UNKNOWN`. *(Amended after round-two review: the TypeScript tick
   commit stores `snapshot_digest` but only checks fence and `progress_version`, so a
   decision could commit on superseded facts.)*
5. **The Broker is the single door for effects outside the sandbox.** A bring-your-own-code
   image routes egress through a Broker-owned endpoint or is denied by network policy.
6. **Operation keys are declared by the harness and stable under replay**: `m<k>` for the
   k-th model call of the execution and `m<k>/t<i>` for the i-th tool call in that recorded
   model response; waits and delegations are keyed under their parent. The ledger stores
   `requested_digest` (what the harness asked; the replay match) and `effective_digest` (what
   was authorized and dispatched); they differ only after an approver edit.
7. **`UNKNOWN` resolves by evidence, not to a state called reconciled.** `UNKNOWN ->
   SUCCEEDED` (reconciled as applied), `UNKNOWN -> AUTHORIZED` (reconciled as not applied
   and the capability is retry-safe: a new dispatch attempt under the same idempotency key),
   or `UNKNOWN -> FAILED` (not applied, no retry). The Execution shows `WAITING` with
   `wait_reason = RECONCILIATION` while an `UNKNOWN` write is open and cannot complete.
8. **A step runs until the harness needs something the engine must wait for** (an
   Interaction, a timer, a delegation, an in-flight or unknown Operation) or a budget is
   reached. Each Operation stores `chain = H(prev_chain, op_key, requested_digest,
   result_digest)`; on resume the harness reports `(last_op_key, chain)` and the engine sends
   only later Operations when it matches.

## What stays from ADR 0001

Runtime and Harness remain separate deployables. Execution Host (Substrate first) stays
behind the host adapter. The Agent SDK stays free of database, engine and Substrate
dependencies. Substrate does not own Robotelos execution or effect identity.

## Consequences

- The Harness contract is one bidirectional stream opened by the engine for the claimed
  `(execution, epoch)` over the already-verified tunnel. Harness messages: `Invoke`, `Model`,
  `Emit`, `Yield`. Engine messages: results and `Cancel`. This gives fencing by
  construction, needs no new network path from the actor to the control plane (a Substrate
  actor token binds to the actor, not to an epoch, so a separate callback API could not be
  fenced), and puts Broker dispatch in `dataplane`. Existing transport code is reused; the
  message set is new. A harness-initiated variant for outbound-only hosts is a host
  capability. *(Amended after round-two review.)*
- No external durable engine is adopted. The engine sits behind a port so Temporal can be
  added later as an adapter if measured evidence requires it.
- Resume cost grows with transcript length; compaction as a recorded step may be needed.
- The existing `0001_durable_dispatch.sql` outbox must be dispositioned against the Operation
  ledger.

## Alternatives considered

- **Keep ADR 0001** (harness-owned progression, three distinct records). Rejected for the
  reasons in Context; revisit if a spike shows the harness can commit and fence against
  Postgres directly with acceptable cost.
- **Temporal or Restate as the engine.** State lives outside Postgres, so no atomic commit
  with Robotelos state; an outbox and idempotent starts are still needed.
- **DBOS Go.** Closest fit, excluded by the project owner.

## Open questions

Whether model calls and effects need different retention; how long loops are compacted;
whether a long-lived stream survives idle periods in the Substrate tunnel (spike S4; source
reading says traffic keeps it alive and a silent stream may be cut after about 5 minutes, so
the stream uses keepalives and re-opens on close; live test open); the write budget per Operation (target in C section 16). River is not needed:
a thin `wakeups` table is the whole requirement (spike S1 confirms).

## Amendment note

Decisions 4, 6, 7 and 8 and the Harness-contract consequence were amended on 2026-11-11
after a deeper code-level review (not published), before any
implementation. The principal change is that decisions are bound to the facts they were
computed from, which the earlier text did not state.

Decision 2 was amended on 2026-11-13 at the project owner's request, after reading Temporal
and Restate (`docs/architecture/learnings-restate-temporal.md`, D3). In both, a diverging or
broken worker leads to a retried or paused task, not a failed execution; Restate chooses
between `Pause` and `Kill` when retries run out. For agents the choice matters more, because
a half-finished execution may already have changed the outside world. Failing remains
available as an explicit operator or policy decision. Not yet specified: the attempt bound,
the reason codes, the `PAUSED` row in the execution state machine, and the resume command;
these belong to the engine slice design.

Compaction of watch readings was added on 2026-12-20, accepted by the project owner (epic
robotelos/robotelos#592, M7, R7; `runtime/dataplane/engine/compact.go`). The Operation ledger
is append-only, with one exception. When a run parks between two readings, these readings of a
watch step are deleted: the settled ones (SUCCEEDED or FAILED) that lie below the tail a
decision can read (the latest max(confirm, frozenAfter, failure limit) + 1 cycles) and that are
not the watch's baseline. A reading in doubt is never deleted. The engine has no DELETE on the
ledger and deletes only through `robotelos_compact_watch`. So the inspect history of a long
watch shows the baseline and the tail, and `shared_from` may name a lead that was compacted.
This answers the open question "how long loops are compacted" for watch steps; model calls and
other effects keep the full ledger.
