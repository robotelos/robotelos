# Robotelos ADRs and ADR index (robotelos main, 2026-12-08)

Concatenation of docs/adr/*.md and the ADR table of docs/README.md, copied for capture.

## ADR table from docs/README.md

| [0001](adr/0001-runtime-harness-host-and-durability.md) | Runtime, Harness, execution hosts; the durability part is superseded by 0002 | Accepted | partly |
| [0002](adr/0002-engine-owned-progression-and-operation-ledger.md) | Engine-owned progression, one Operation ledger, fencing | Accepted | partly |
| [0003](adr/0003-scale-out-with-partitioning-replicas-and-citus.md) | Scale out with partitioning, read replicas and Citus | Proposed | partly |
| [0004](adr/0004-retention-erasure-and-gdpr.md) | Retention, erasure and GDPR | Proposed | partly |
| [0005](adr/0005-aws-secrets-and-credential-encryption.md) | Secrets and credential encryption on AWS | Proposed | no |
| [0006](adr/0006-opentelemetry-api-in-core-packages.md) | The OpenTelemetry API is allowed in the core packages | Accepted | yes |
| [0007](adr/0007-web-architecture-and-identity.md) | Web architecture and identity; the web hosting part is superseded by 0012 | Proposed | partly |
| [0008](adr/0008-license-strategy.md) | Apache-2.0 for the whole repository | Accepted | yes |
| [0009](adr/0009-genkit-for-model-access-tools-and-skills.md) | Genkit Go for model access; tools, MCP and skills through it are not built (see 0020, 0024) | Accepted for model access | partly |
| [0010](adr/0010-delivery-layer-for-the-protocol.md) | Keep the in-house delivery layer for the conversation protocol | Accepted | yes |
| [0011](adr/0011-two-servers-control-and-data-plane.md) | Two servers: control plane and data plane, each with roles | Accepted | yes |
| [0012](adr/0012-react-web-and-go-backend.md) | Next.js web application with a protobuf-first Go Control API | Accepted | partly |
| [0013](adr/0013-separate-control-plane-and-data-plane-databases.md) | Separate control and data databases; compiled flat release; distribution by pull | Accepted | partly |
| [0014](adr/0014-shared-runtime-pools-no-workload-per-agent.md) | Shared runtime pools, no workload per agent | Accepted | partly |
| [0015](adr/0015-fleet-sync-watch-manifest-and-observation-streams.md) | Fleet sync by watch, manifest and observation | Accepted | partly |
| [0016](adr/0016-openbao-as-portable-secrets-backend.md) | OpenBao as a portable secrets and key backend | Proposed | partly |
| [0017](adr/0017-control-plane-background-work-on-postgres-rows.md) | Control plane background work stays on PostgreSQL rows | Accepted | partly |
| [0018](adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md) | Agent rollouts and promotions as desired-state resources | Accepted | partly |
| [0019](adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) | Capabilities as control-plane resources and the release capability list (`goal_task` only) | Accepted | no |
| [0019](adr/0019-personal-profile-avatars.md) | Personal profile avatars | Accepted | yes |
| [0020](adr/0020-two-execution-strategies-goal-task-and-react.md) | Two execution strategies, `goal_task` and `react`, separate and comparable | Accepted | partly |
| [0020](adr/0020-delete-personal-account.md) | Self-service deletion of a personal account | Accepted | yes |
| [0021](adr/0021-in-process-step-executor-and-the-harness-message-set.md) | The in-process step executor and the harness message set | Accepted | no |
| [0022](adr/0022-execution-providers-sandboxes-and-webassembly.md) | Execution providers, sandboxes and WebAssembly | Accepted | partly |
| [0023](adr/0023-agent-visibility-addressing-and-tenant-isolation.md) | Agent visibility, addressing and tenant isolation on the data plane | Accepted | partly |
| [0024](adr/0024-react-on-the-operation-ledger.md) | ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling, trace shape (decisions 5 and 9 accepted and 10 added in the fix round) | Accepted | no |
| [0025](adr/0025-delegated-credentials-for-mcp-servers.md) | Delegated credentials for MCP servers (broker) | Proposed | no |
| [0026](adr/0026-persistence-of-task-and-effect.md) | Persistence of Task and Effect: derived from the plan and the ledger, no tables of their own | Accepted | yes |
| [0027](adr/0027-typed-ports-derivation-and-progressive-disclosure.md) | Typed ports, derivation and progressive disclosure | Accepted | yes |
| [0028](adr/0028-measurement-and-the-small-model-benchmark-protocol.md) | Measurement and the small-model benchmark protocol | Accepted | partly |
| [0029](adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) | Delegated identity for engine calls to the Control API; claim-based Control API tokens | Accepted | partly |
| [0030](adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md) | The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects | Accepted | yes |
| [0031](adr/0031-version-retention-and-purge.md) | Version retention: unused old versions are purged by a housekeeping job (one open detail) | Accepted as direction | no |
| [0032](adr/0032-connection-rollout-and-versioned-credentials.md) | MCP connection changes roll out on the connection, with versioned credentials (design open) | Accepted as direction | no |
| [0033](adr/0033-monorepo-application-boundaries.md) | Monorepo application and module boundaries | Accepted | partly |
| [0034](adr/0034-fleet-agent-and-operator-ownership.md) | Fleet agent and Kubernetes operator ownership | Accepted | partly |
| [0033](adr/0033-robotelos-assistant-starts-as-a-react-agent.md) | The Robotelos Assistant starts as a `react` agent; a `goal_task` version later | Accepted | no |
| [0034](adr/0034-provided-agents.md) | Provided agents: one account's agent offered to every account (deferred, design open) | Accepted as direction | no |
| [0035](adr/0035-fine-grained-authorization.md) | Fine-grained authorization: extend the native model, task grants, no relationship store now | Proposed | no |
| [0036](adr/0036-party-access-to-agents.md) | Party access to agents: token exchange, audiences, tool classes, party connections (amends 0029 for them), limits, erasure | Accepted as direction | no |
| [0037](adr/0037-release-versioning-and-publishing.md) | Release versioning and publishing: version from the git tag, GoReleaser, GHCR images and OCI charts, snapshots, signing (all decisions agreed by the owner on 2026-12-03) | Accepted | partly (R1 to R3 built; R4 to R8 not) |
| [0038](adr/0038-voice-heard-state-and-turn-detection.md) | Voice barge-in: marker of what was heard (V3b: event `robotelos.heard`, command `mark_heard`, bind rule; accepted by the owner 2026-12-06 and 2026-12-07) and turn detection (V3c, Proposed) | V3b Accepted, V3c Proposed | no |
| [0039](adr/0039-web-console-distribution.md) | Web console distribution: keep the Next.js server, no static export, Go-served SPA only on stated triggers (issue #174) | Proposed | no |
| [0040](adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md) | Test-call audio is recorded only at the simulated caller and never stored in the product (limits, `--environment local` until a DPIA exists) | Accepted | no |



<!-- file: docs/adr/0001-runtime-harness-host-and-durability.md -->

# ADR 0001: Runtime, Harness, execution hosts, and durability

- **Status:** Accepted direction. Partly superseded by [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md): the Harness no longer owns durable progression, and the durability records merge into one Operation ledger. The choice of a durable engine, left open here, was settled by ADR 0002: no external durable engine is adopted. Everything else here stands.
- **Implemented:** partly (2026-11-25). The Runtime, Harness and host boundary exists as a prototype: `harness/` with `Start` and `Inspect` (`api/proto/robotelos/harness/v1/harness.proto`) and `hosts.ExecutionHost` with the Substrate adapter (`runtime/dataplane/internal/execution/hosts`). The durability part is superseded by ADR 0002, which adopts no external durable engine.
- **Date:** 2026-11-10
- **Scope:** Robotelos Go architecture and first durable Substrate slice

## Context

The Robotelos target separates customer work, one-run execution mechanics, durable
replay, capability effects, and physical hosting. The earlier version target's first
deployment is a shared Node.js worker with DBOS. Robotelos Go deliberately explores
a Go implementation with Agent Substrate as its first execution host. That
changes the host and language choices; it does not transfer Robotelos's domain or
durability authority to Substrate.

The current Go scaffold has separate Harness and Runtime process entry points,
an in-memory harness, and an in-memory dispatch path. Its former
`execution.Provider` interface managed
Substrate actor hosting, which is the `ExecutionHost` concept in the Robotelos
target. The names and boundaries need to be explicit before the API grows.

## Decisions

### Runtime and Harness are separate responsibilities and deployables

- **Runtime** owns authenticated commands, Goal/Task/run admission, policy,
  agent/version registry, provider selection, coordination, and authorized
  projections. Goal Manager and planning/admission logic start as Runtime
  packages and workers; they are not copied into each customer sandbox.
- **Agent SDK** is the agent-authoring contract: immutable definition metadata,
  typed inputs/outputs, and a scoped `AgentContext`. It has no database, engine,
  Substrate, or credential dependency.
- **Harness** owns one logical AgentRun's durable progression: recorded
  operations, waits/signals, replay, checkpoints, cancellation boundaries, and
  output receipts. It runs with the pinned agent inside an execution host and
  calls Runtime/Capability ports.
- **Execution Host** supplies compute and isolation. The initial concrete
  implementation is Substrate. Shared workers, containers, WASI, and
  customer-managed hosts can implement the same host contract later.
- The Web UI lives in `ui/` of this repository and talks to the Control API; it uses public Runtime
  APIs and projections. It never imports Go `internal` packages or accesses a
  sandbox or execution journal directly.

Runtime and Harness may run in one process for local development, but preserve
these interfaces and state owners. Production deployments can scale them
independently. A per-run sandbox is a placement decision, not a reason to put
Runtime control-plane services in the sandbox.

### Goal Manager, Task Planner, and Behavior Tree

- The account-scoped Goal Manager is owned by Runtime. It manages Goals and
  Task requests across runs and channels.
- TaskPlanner behavior is pinned/configured by AgentVersion. It may use a model
  through a bounded durable activity, but its proposal is untrusted until
  Runtime validates and admits it. Planner code cannot grant authority.
- Semantic plans are accepted before compilation. Trusted deterministic code
  compiles them into an immutable, versioned Behavior Tree artifact. The pure
  evaluator is separate from TaskPlanner and performs no model, storage,
  network, or capability calls. A durable run evaluates the pinned artifact
  against qualified observations and turns selected intents into durable work.
- These components begin as packages in the Runtime/Harness modules. Separate
  processes are justified by independent security, capacity, or release needs,
  not by the number of named responsibilities.

### Three durability records remain distinct

1. **Domain state and event/outbox:** Runtime command handling validates
   identity, authority, expected aggregate version, and idempotency. It commits
   canonical state, command receipt, domain facts, and outbox intent atomically.
   CQRS projectors build effect-free read models. Full event sourcing is
   optional per aggregate; a transactional state store plus retained events and
   outbox is valid.
2. **Execution journal:** The selected durable engine records step results,
   waits/signals, timers, checkpoints, and replay position. It does not own
   Goal/Task truth. The Harness owns execution semantics; the engine/provider
   stores and recovers them. Do not create a second mutable journal for the same
   lifecycle.
3. **Effect ledger:** Capability/effect handling owns stable business effect
   identity, authorization, provider idempotency, receipts, and
   `UNKNOWN`/reconciliation state. A Harness retry cannot mint a new effect key
   to bypass uncertainty.

Substrate actor memory and snapshots are hosting optimizations. A replacement
actor must recover from Robotelos-owned durable state. The sandbox receives a
version-pinned run envelope and short-lived, scoped authority; all external
effects pass through the capability broker. It receives no database
credentials, master secrets, or unrestricted egress.

### Isolation and provider portability

- Default the Substrate proof to one actor per active AgentRun, matching the
  execution identity and simplifying resource isolation. A tenant-dedicated
  long-lived environment is an optional profile for customer-specific network,
  residency, or compliance needs. It does not replace tenant authorization.
- Hosts implement the same logical start/resume, wake/signal, stop, status, and
  capacity contract. Provider-specific capabilities such as checkpoint export,
  inbound attachment, or cancellation guarantees are negotiated and tested;
  they are never implied by a common interface.
- Portability means common semantics and conformance tests. Native, WASI, and
  remote builds may be different artifacts with different host capabilities.
- Provider loss is hosting evidence, not proof of a failed business operation.
  Attempts may change; AgentRun and Effect identities remain stable.

### Go repository/module direction

Keep the repository a monorepo with intentional Go module boundaries:

- `api/`: public versioned Runtime/Harness wire contracts and generated code.
- `agent-sdk/`: public agent definition and context contracts.
- `execution-sdk/`: curated engine-facing ExecutionProvider extension contract. **Withdrawn by the
  architecture review (no consumer; merged into the host concept).** `agent-sdk` is pending the
  agent authoring-model decision (review D section 7, item 1).
- `runtime/`: Runtime command(s), domain/application packages, CQRS adapters,
  host selection, and the durable-engine integration.
- `harness/`: Harness implementation and its deployable runner(s).
- `client-go/`: deferred until the Runtime client protocol is stable; generated
  gRPC clients are available from `api` in the meantime.
- Future `cli/` and `mcp-server/` modules are added when they have their own
  dependency and release boundaries.

Use root `go.work` to develop sibling modules together. The TypeScript Web app
is not a Go module. A durability adapter remains in Runtime unless the selected
engine is itself a separately deployed product service. Module, package,
binary, and deployment boundaries are related but are not one-to-one.

## Consequences

- There is no backward compatibility obligation for the current Go scaffold;
  names and wire contracts may be replaced before the first stable release.
- The current Substrate lifecycle interface is renamed `ExecutionHost` and no
  longer accepts unused reason/template strings.
- The current in-memory Harness is a protocol prototype, not the production
  durable Harness. No real external write is enabled until the effect ledger
  and reconciliation contract are implemented.
- The earlier version Node/DBOS baseline remains documented. Go/Substrate results must be
  recorded as an explicit implementation divergence, not represented as the
  earlier version production default.
- Engine selection is not made by this ADR. Compare supported Go engines and a
  Robotelos-owned PostgreSQL implementation against the same crash/recovery
  contract before committing to an adapter.

## First proof and acceptance

Use one deterministic, side-effect-free operation first:

1. Commit a run/plan pin, idempotency receipt, domain event, and dispatch outbox.
2. Drain the outbox and start the Harness in a Substrate actor through
   `ExecutionHost`.
3. Record the operation result in the engine journal and return validated
   evidence to a Runtime command handler.
4. Kill or replace the actor after a committed step; rehydrate the same run and
   prove that the operation is not repeated and the CQRS projection converges.
5. Separately inject a lost response around dispatch. Confirm stable identity
   and `UNKNOWN` behavior; do not call it exactly-once execution.

The proof passes only when domain events, execution-journal records, and host
observations are distinguishable in logs and storage, and the runbook identifies
which component owns each.

## References

- `docs/PRD.md`
- `features/durable-substrate-slice.md`
- Robotelos earlier version target docs 02, 06, 08, 09, 10, 12, 13, 20, 22, and 23.


<!-- file: docs/adr/0002-engine-owned-progression-and-operation-ledger.md -->

# ADR 0002: Engine-owned progression and a single Operation ledger

- **Status:** Accepted by the project owner on 2026-11-11. Supersedes ADR 0001 in part
  (durable progression and the three distinct durability records; see "What stays from
  ADR 0001" for the rest).
- **Implemented:** partly (2026-11-25). Built: the engine and the Operation ledger (`runtime/dataplane/engine`; tables `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`) and the outcome `UNKNOWN`. Not built: the bidirectional Harness stream (`harness.proto` has `Start` and `Inspect` only); its message set is taken up by ADR 0021.
- **Date:** 2026-11-11
- **Scope:** Robotelos Go durable execution contract, before the engine is built
- **Evidence:** an independent architecture review (A to D, not published), and
  research on durable engines, streams, AX, Agent Substrate and kagent.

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


<!-- file: docs/adr/0003-scale-out-with-partitioning-replicas-and-citus.md -->

# ADR 0003: Scale out with table partitioning, read replicas and Citus

- **Status:** Proposed. The strategy (partitioning, read replicas, Citus) was set by the project owner on 2026-11-13; the details below are to be validated by the spikes at the end before this is accepted.
- **Implemented:** partly (2026-11-25). Built: the journal is partitioned (migration `20261113120700_retention_classes_and_event_partitions.sql`). Not built: read replicas and Citus; the spikes were not run.
- **Date:** 2026-11-13
- **Scope:** Data layout and access rules for the conversation journal, the turn queue and the engine (ADR 0002). Not the engine's logic.
- **Evidence:** `db/migrations/*` as of 2026-11-13, `runtime/dataplane/conversations/postgres/store.go`, `docs/architecture/rls-multitenancy.md`, `queues-and-schedulers.md`, `learnings-restate-temporal.md`. Citus behaviour below is from general knowledge and is **not verified against a running Citus cluster**; items marked *verify* are spike questions.

## Context

Robotelos is to serve the telephony core of Deutsche Telekom and every other customer channel (web, app, WhatsApp, Apple Business Chat). The PRD names no numbers. "Thousands of users" as concurrent users fits a single well-tuned PostgreSQL primary; the real driver is a customer base in the millions, bursty channel traffic, retention duties and the requirement that one very large tenant must not bound the system. The strategy must therefore not depend on `account_id` spreading load, because the largest tenant is the hot one.

The current schema is already shaped for sharding by conversation: `conversation_id` leads the primary key of events, members, receipts and approvals, every foreign key points at `robotelos_conversations`, and the turn queue is unique on `(conversation_id, trigger_event_id, kind)`. Isolation is by `account_id` with row level security (`current_setting('robotelos.account_id')`).

## Decision

1. **Distribution key: `conversation_id`, not `account_id`.** All tables that commit atomically with the log are distributed by it and colocated: conversations, events, members, receipts, approvals, agent turns, and the engine's executions, Operation ledger and wakeups (an execution is placed with the conversation that started it and carries its `conversation_id`). `account_id` stays on every row as the isolation column (RLS) and as the first column of tenant-scoped indexes. Small global tables (accounts, agent versions, capability definitions) are reference tables.
2. **Every hot-path transaction touches one shard.** Every statement in the commit path (command, receipt lookup, event append, `ClaimTurn`, `CompleteTurn`, engine decision commit) filters by `conversation_id` so Citus routes it to one worker. ADR 0002's atomic commit then holds unchanged, because all its rows are colocated. A test fails any hot-path statement that would be a multi-shard query.
3. **No distributed transactions across conversations.** Work that spans keys (a Goal and its Tasks running in different conversations, a delegation, a result routed to a parent) is an idempotent message: written as a wakeup/outbox row in the source shard's transaction and applied in the target shard's own transaction under a stable message key. A **Goal** gets its own key (`goal_id`) and its own colocation group, so Goal-and-Task state changes atomically within the Goal; its link to executions is by message.
4. **Time partitioning for retention, with an immutable partition key. (Under revision: see ADR 0004 decision 11. Two findings from reading the code on 2026-11-13: command receipts cannot be partitioned by the conversation's month, because a `create_conversation` receipt is looked up before the conversation exists and a partitioned unique key cannot enforce uniqueness across months, so receipts get a short TTL instead; and a partition by creation month is only droppable if conversation segments have a capped lifetime and the retention class is part of the key. The text below is the earlier proposal. `partition_month` is not yet migrated.)** Events, ledger rows and receipts are range-partitioned by a column `partition_month` set once when the conversation is created and copied onto every row of that conversation. PostgreSQL requires the partition key in every unique constraint, so primary keys become `(conversation_id, seq, partition_month)` and equivalents; because the value never changes for a conversation, uniqueness and lookups keep their meaning. Retention drops whole partitions of closed conversations; a long-lived conversation stays in its original partition and is archived or trimmed row-wise. Queue tables (turns, wakeups) are not time partitioned: finished rows are deleted or moved by a sweep.
5. **Read replicas serve readers, never decisions.** Subscribers and history reads may use a replica. These stay on the primary: command receipts, claims and leases, fencing and `fact_seq` reads, the engine's decision commit, and anything that decides. Replica reads follow three rules: a cursor ahead of the replica's head means *wait and retry*, never an error and never a regression; `up_to_date` is relative to the serving node and so means only "caught up on this replica"; a client that wrote and then reads waits on the returned `seq` and falls back to the primary after a bound (this is what `AwaitEcho` already needs). Every Citus worker has its own standby.
6. **Wake-ups: keep the poll, replace the transport when measured.** `LISTEN/NOTIFY` is per node and takes a global lock at commit, so it does not scale across workers as a notification bus. It stays as a per-shard hint. A hint bus (NATS JetStream or similar) is added when the poll rate or latency demands it; the hint stays lossy and the database poll remains the guarantee. This revises the earlier statement that `NOTIFY` is sufficient.
7. **Queues claim per shard.** Workers are assigned shards (or loop over them) and run the existing `FOR UPDATE SKIP LOCKED` claim against one shard at a time. Fairness across accounts is a per-account limit applied at claim time (`queues-and-schedulers.md`, open points; Restate's hierarchical limiter is a reference, D9). The cross-account worker role must exist on every node.
8. **Payload discipline for telephony.** Only durable turns, decisions and Operations reach the log. Audio frames, partial transcripts and token deltas stay in the media or session layer and never in Postgres. Payloads above a size threshold go to object storage with a digest and pointer in the row. The engine commit must not sit inside a real-time audio loop.
9. **Channels map onto the same commands.** The channel's own message id becomes the `command_id` so redelivery from WhatsApp, Apple Business Chat or a retry from the app is idempotent; order within a conversation is `seq`. Whether one customer across several channels is one conversation or linked conversations is open (see below) because it decides the distribution key's granularity.

## Required schema changes (not yet made)

- `robotelos_agent_turns.turn_id text PRIMARY KEY` must include the distribution column (for example `(conversation_id, turn_id)`); Citus rejects unique constraints that omit it.
- Add `partition_month` and re-key events, ledger and receipts as in decision 4. `robotelos_command_receipts` is keyed `(sender, conversation_id, command_id)`: keep, add the partition column.
- `robotelos_conversation_homes` and the engine tables: confirm each is keyed by or colocated with `conversation_id`.
- Foreign keys only between colocated tables and on the distribution column; the existing ones already are.
- The migration runner must call `create_distributed_table` / `create_reference_table` after DDL, and the pgTAP and integration suites must run against a Citus cluster in CI, not only plain Postgres. Local development stays on plain Postgres with the same DDL (the Citus step is a no-op there).

## Sequencing

Make the schema and the access rules Citus-ready **now** (decisions 1, 2, 3, 4 and the schema changes). It is cheap and expensive to retrofit. Run on a single Postgres primary first, add replicas next, and move to Citus when a measured limit or the Telekom rollout requires it. This is a recommendation, not a decision of the owner.

## Consequences

- Throughput scales by adding workers and rebalancing shards online. A hot tenant spreads across shards because the key is the conversation.
- Cross-conversation work becomes asynchronous by construction; a Goal's progress is eventually consistent across its Tasks' conversations. This must be visible in the Goal model (G1, G2 in `learnings-restate-temporal.md`).
- Operational cost rises: coordinator and workers with HA standbys, coordinated restore points for backup across shards, a hint bus later, and RLS plus connection pooling behaviour to prove.
- Reading from replicas costs freshness; the rules in decision 5 keep it a latency matter, never a correctness one.

## Alternatives considered

- **Shard by `account_id`.** Natural for isolation, but one Telekom tenant would sit on one shard. Rejected.
- **A different engine or log** (Temporal, Restate, Kafka, a distributed SQL database). See the discussion of 2026-11-13 and ADR 0002: each gives up the atomic commit or the tenant data model. Revisit if a spike below fails.
- **Application-level sharding of plain Postgres.** Same layout as Citus, with the router, rebalancing and DDL propagation written by us. Not chosen while Citus meets the spikes.

## Open questions and spikes

1. **Targets, to be added to the PRD:** concurrent conversations; commands and events per second at peak and per tenant; p99 commit latency; payload sizes; retention per channel; RPO and RTO; regions. Without them the shard count and node sizes cannot be chosen.
2. **RLS on Citus (*verify*):** policies on distributed tables, and whether `SET LOCAL robotelos.account_id` reaches the worker in a routed transaction (the `citus.propagate_set_commands` setting is the candidate), also through a pooler in transaction mode.
3. **Single-shard commit path (*verify*):** the advisory lock in `Create` (`pg_advisory_xact_lock`), the claim statement, and the store's multi-statement transaction all execute on one worker with no coordinator round trip beyond routing; measure the added latency.
4. **Replica-read rules (decision 5):** test a cursor ahead of a lagging replica, a subscriber failing over between replicas with different lag, and `AwaitEcho` on a replica.
5. **Partition key (decision 4):** confirm the primary keys, foreign keys and the `ON CONFLICT` receipts work with `partition_month` on a distributed, partitioned table, and measure partition drop for retention.
6. **Shard count and rebalancing:** choose a generous initial shard count (it is awkward to change) and test an online rebalance under write load with the chaos suite.
7. **Customer identity across channels:** one conversation per customer, or per channel with links? This sets the distribution key's granularity and the Goal model's reach.
8. **Amazon RDS as the starting platform (project owner, 2026-11-13).** To my knowledge RDS for PostgreSQL does not offer the Citus extension; a web search of AWS's extension lists did not show it either, but that is absence of evidence, not a check. Verify with `SHOW rds.extensions;` on the target engine version. What RDS does give: native declarative partitioning (and `pg_partman`, *verify* per version), read replicas, Multi-AZ, PITR. So decisions 4 and 5 and the Citus-ready schema (1 to 3) are usable on RDS from day one; the sharding step (Citus) is not. Paths when sharding is needed: (a) self-managed Citus on EC2 or Kubernetes, which we then operate; (b) **Aurora PostgreSQL Limitless Database**, AWS's sharding layer, with different rules: its documentation lists that shared tables cannot be partitioned, not all extensions and SQL commands work through the sharding layer, only one shard group per cluster, specific engine versions and I/O-Optimized storage, and that applications usually need data-model changes (see its requirements page); this conflicts with decision 4 and with our advisory-lock and `LISTEN` use until tested; (c) application-level sharding of several RDS instances with a router by `conversation_id`, using the same layout. Because the colocation discipline is identical in all three, build the schema Citus-ready and treat the sharding engine as a late, swappable choice. Also check Aurora regional availability and the data-residency position for the Telekom workload.
9. **Licensing and platform (Citus itself):** Citus is an open-source extension under the AGPL-3.0 (*verify* with legal for Apache-2.0 distribution and Telekom procurement) and the managed offerings differ by cloud; confirm availability in the sovereign or private cloud the telephony core will run on.
10. **Hint bus:** the poll rate at which `NOTIFY` per shard stops being enough.


<!-- file: docs/adr/0004-retention-erasure-and-gdpr.md -->

# ADR 0004: Retention, erasure and GDPR

- **Status:** Proposed, 2026-11-13. Partly built: retention classes, segment columns, the class-and-month partitioned journal (migration `20261113120700`), idle close, expiry purge with tombstones, and receipt and turn sweeps (`runtime/cmd/retention`, migration `20261113120900`). Segment rollover is built for the explicit-successor design (`conversation_ended` error with the successor id; `ConversationContent.predecessor` and `successor`; `protocol/server/segments.go`). The Go client SDK follows the successor (`protocol/client/robotelos`, `client.Successor`). Not built: other SDKs and channel adapters following it, a thread view across segments, encryption and key destruction, subject erasure and export, partition drops. Raised by the project owner while preparing the partitioning in ADR 0003. Not legal advice: the legal bases, retention periods and the Telekom-specific duties below must be confirmed by the data protection officer and counsel before this is accepted.
- **Implemented:** partly (2026-11-25), as the status line above lists. Verified by existence: `runtime/cmd/retention`, migrations `20261113120700` and `20261113120900`.
- **Scope:** How stored data is deleted automatically, the unit of deletion, how a data subject's data is erased or exported, and what the storage design must provide so that this is possible.
- **Evidence:** `db/migrations/*` (2026-11-13), ADR 0002 (chain digests, append-only ledger), ADR 0003 (partitioning, replicas), `queues-and-schedulers.md` (retention sweeps). Statements about GDPR articles are from general knowledge.

## Context

The journal is append-only with contiguous `seq`, and the application role can insert and read events but never update or delete them. That is right for integrity and replay, and it is the opposite of what storage limitation (Art. 5(1)(e)) and erasure (Art. 17) need. Conversations carry free text, names, phone numbers and attachments. The engine adds more copies: transcripts, Operation ledger rows, model requests, payloads in object storage, replicas, backups, and hints on a bus.

Deutsche Telekom would be the controller and Robotelos its processor (Art. 28), so Robotelos must make the controller's retention and erasure decisions executable and provable. Telephony adds telecommunications-secrecy rules and sector retention duties (billing and traffic data) that can require keeping some data longer than conversation content and deleting other data sooner.

## Decision

1. **The unit of retention is the conversation, never the single event.** Events are not given a TTL: deleting one would break the contiguous `seq`, the replay of an execution and the chain digests. A conversation moves `ACTIVE -> CLOSED` (explicitly or after an idle timeout) `-> EXPIRED` (when `retention_until` passes) `-> PURGED`. `retention_until` is `closed_at` plus the period of the conversation's **retention class**.
2. **Retention is policy per account and class, set by the controller.** A class is a small fixed set (for example `content-30d`, `content-1y`, `metadata-10y`), chosen by account, channel and conversation type at creation and recorded on the conversation. Content and metadata have **separate classes**: the skeleton of an event (conversation, `seq`, type, timestamps, participant ids as pseudonyms) may be kept for a legal duty while the payload is deleted earlier. A **legal hold** flag blocks expiry and is itself audited.
3. **Content is stored encrypted under a per-conversation data key.** The event payload (`event`) is stored as ciphertext with a `key_id`; a data key is wrapped by a master key in a KMS (envelope encryption). Deleting a conversation's content, and making it unreadable in **every copy including backups, replicas and PITR**, is destroying its data key (crypto-shredding). Row deletion then reclaims space later and is not what makes the data unreadable. This is the practical answer to "deleted data lives on in backups"; confirm with the DPO that it satisfies the supervisory authority's expectation.
4. **Digests and chains are computed over ciphertext (or over a digest that survives key destruction), never over plaintext.** A hash of guessable personal data can itself be personal data, and a chain over plaintext cannot be verified after erasure. ADR 0002's `requested_digest`, `result_digest` and `chain` follow this rule, so an erased conversation's skeleton still verifies.
5. **Erasure of one data subject inside a live or shared conversation is a redaction, not a delete.** A privileged operation replaces the payloads of the subject's events with a tombstone (type, `seq` and time stay), writes an audited `redaction` record without personal data, and never changes `seq`. It runs under a separate database role (`robotelos_retention`) that is the only one with `UPDATE`/`DELETE` on journal tables; `robotelos_app` stays append-only.
6. **A subject index makes access, export and erasure possible.** A table maps a pseudonymous `subject_id` (supplied by the account, for example a customer id; no phone numbers or names) to the conversations they took part in. Art. 15/20 export and Art. 17 erasure are **durable jobs** that read this index, fan out per conversation (and so per shard), and record a receipt; the job is complete only when every store has confirmed.
7. **Every copy follows the same lifecycle.** The purge job covers the journal, members, pending approvals, agent turns, the engine's executions, ledger and wakeups, payloads in object storage, search or analytics projections, caches, and the model-provider side (a sub-processor under the controller's contract, with its own retention). Replicas follow by replication; backups by decision 3 or, where crypto-shredding is not used, by a short backup retention plus re-applying deletions after a restore. The hint bus carries ids only, never content.
8. **Short-lived operational data has its own short TTL**, independent of the conversation: command receipts (the idempotency window, for example 30 days; a retry later than that is a new command), finished agent turns, finished wakeups and dispatch rows. They hold responses and so may contain personal data. This replaces the unbounded growth of the receipts table.
9. **A purged conversation leaves a tombstone** in a table that holds only the id, account, purge time, reason and the job receipt, so reads answer "gone", an id is never reused, and the controller can prove deletion (Art. 5(2)) without keeping the data. Tombstones have their own long retention.
10. **Deletion runs as scheduled jobs, per shard, in bounded batches** (`queues-and-schedulers.md`: `robotelos_jobs` with `run_at`, claimed with `SKIP LOCKED`). An expiry sweep claims conversations with `retention_until < now()` and `legal_hold = false`, destroys the key, deletes rows in batches (or marks them for partition drop), and writes the tombstone, all idempotent and resumable after a crash. Failures retry and alert; a conversation that cannot be purged is visible on an operator list.
11. **Partitioning follows retention (changes ADR 0003 decision 4).** Dropping a partition is the cheap bulk delete, but it works only if every row in it has expired. A partition by *creation month* is pinned by any long-lived conversation, and accounts with different retention classes expire at different times. Therefore: (a) cap the lifetime of a conversation segment (for example 12 months; a longer customer thread is a chain of linked segments), so a partition by creation month becomes fully expired after `cap + longest class`; (b) put the retention class in the partition key (list partition by class, sub-partition by month), so each partition has one expiry date; (c) until volume demands it, purge by batched `DELETE` plus key destruction, and keep the key shape ready. Recommended: (a) and (b), with (c) first.
12. **Data minimisation and security by design (Art. 25, 32).** Only durable turns, decisions and Operations are stored; no audio frames, partial transcripts or token deltas. Payloads carry no personal data in ids, event types or `state_key`. Tenant isolation by row level security stays; access to decrypt is per service role through the KMS and is logged. Data stays in the contracted EU region, including replicas and backups.
13. **Records the controller needs from us (Art. 28, 30, 35).** Machine-readable retention policy per account, the erasure and export job log, the sub-processor list (cloud, KMS, model providers), and input for a data protection impact assessment; the telephony recording and AI-assistance cases will need one.

## Consequences

- The journal stays append-only for the application and for replay; erasure becomes a key operation plus a controlled redaction path, both audited.
- Event payloads become `bytea`: no SQL-side inspection of event JSON (current code reads columns such as `event_type` and `state_key`, not JSON fields), and a KMS call or a cached key on each read and write. Per-conversation data keys are cached with a short TTL; measure the added latency.
- Retention class, `retention_until`, `legal_hold`, key id and status columns are added to the conversation row; the partition key changes as in decision 11.
- Shared conversations need a rule for whose retention governs when participants belong to different controllers or subjects; open below.

## Alternatives considered

- **TTL per event.** Simple, but breaks `seq` contiguity, replay and chains. Rejected.
- **Plain row deletion with no encryption.** Leaves data in backups and replicas until they age out; every erasure becomes a data-engineering project. Acceptable only with a documented short backup retention; weaker.
- **Per-subject keys instead of per-conversation.** Gives subject-level erasure cleanly but needs a key per participant and per-event key selection, and shared conversations make it unclear which key encrypts a message. Per-conversation keys plus redaction (decision 5) is simpler; revisit if redaction volume is high.
- **Never store personal data in the journal** (pointers to the customer's own systems only). Strongest for GDPR, but the product is the conversation; useful for specific fields (account numbers, identifiers) and should be applied there.

## Open questions

1. **Policy numbers from the controller and counsel:** retention per class and channel; the legal basis and period for call and chat content, and for AI-processed content; which metadata falls under sector retention duties; legal-hold process.
2. **Shared conversations:** several subjects, or an employee and a customer, in one conversation. Who may demand erasure, and what exactly is redacted?
3. **Conversation segments:** is a 12-month cap acceptable for customer threads, and how are segments linked without a long-lived row that pins data? (Same question as customer identity across channels, ADR 0003.)
4. **KMS and key handling on AWS:** use KMS envelope encryption with a key per account and a data key per conversation; confirm quotas and latency, and the key-deletion waiting period (KMS enforces a minimum, which delays "immediate" shredding; a Robotelos-side wrapped data key that is deleted at once may be required).
5. **Backups and PITR on RDS:** retention window of snapshots and PITR, and whether crypto-shredding alone is accepted by the DPO.
6. **Digest design:** which digests survive erasure (ciphertext digest, or a keyed MAC), and how the chain is verified after redaction.
7. **Model providers and tools:** each is a sub-processor; confirm zero-retention terms, and how a deletion request reaches them.
8. **Spikes:** (a) a purge job at target volume per shard, including the partition-drop path; (b) the cost of per-conversation encryption on the commit path; (c) an erasure job end to end across journal, ledger, object storage and replicas, with proof that nothing readable remains, backups included.


<!-- file: docs/adr/0005-aws-secrets-and-credential-encryption.md -->

# ADR 0005: Secrets and credential encryption on AWS

- **Status:** Proposed. Drafted 2026-11-13 for the owner's decision to deploy Robotelos on AWS. Not accepted until the open questions below are answered and the spikes in ADR 0004 (decision 4) and this ADR (section "Spikes") have run against a real AWS account.
- **Implemented:** no (2026-11-25). No AWS KMS or Secrets Manager client exists in the Go code. The key backends that exist are a file and OpenBao Transit behind `signingkeys.Provider` (`runtime/controlplane/internal/signingkeys`); see ADR 0016.
- **Date:** 2026-11-13
- **Scope:** How the platform stores, encrypts, delivers and rotates secrets: tenant effect credentials and OAuth tokens, platform bootstrap secrets, database access, and workload identity. Not the Broker's policy logic (ADR 0002), not end-user authentication (separate ADR, see open questions).
- **Evidence:** `AGENTS.md` (the Broker holds effect credentials; never commit credentials); `docs/architecture/deployment-units.md` (the `engine` unit holds the Broker's credentials, the `gateway` never does); `docs/adr/0004-retention-erasure-and-gdpr.md` (decision 4, KMS envelope encryption per account and per conversation); an earlier architecture review (not published), section 9 (secrets stay out of actors); `runtime/internal/platform/config/config.go` and `runtime/dataplane/internal/execution/hosts/substrate/dial.go` (file-based Substrate credentials, re-read per call); `deploy/gateway/README.md` (static token file, for development and small installations). Precedent in the earlier version repository (not a binding decision): `.supabase-stack/supabase/schemas/26-z-credential-secrets.sql` (why credentials left the database), `packages/infrastructure/crypto/src/kms-data-key-provider.ts`, `sst.config.ts` (Secrets Manager and KMS grants), `tooling/secrets/pull-env.mjs`, `infra/identity/README.md`.
- **Limits of this draft:** AWS behaviour below is from general knowledge and is **not verified in a running account**. Items marked *verify* are spike questions.

## Context

Robotelos stores and uses credentials of two kinds. **Tenant credentials** (an API key or OAuth token a customer gives us so an agent can act for them) are the most sensitive data the platform holds: whoever can decrypt them can act as the customer. **Platform secrets** are the database URLs, the Substrate token and client certificate, provider keys and the ingress client credentials.

ADR 0002 and the target architecture put the Broker, the single door for effects, in the `engine` unit. Only the engine may hold tenant credentials. The `gateway` verifies identity and never holds effect credentials. Sandboxed harnesses and Substrate actors receive no master secrets. Today the code reads secrets from files named by environment variables, which fits this model, but nothing yet provides encryption at rest, rotation or a production identity source.

The owner has decided to deploy on AWS. The earlier version project already runs on AWS (ECS Fargate, GitLab CI with OIDC, Secrets Manager with a customer-managed KMS key). It moved tenant credentials out of its database because credentials stored in Supabase Vault were decryptable by anyone who could read the database. The same reasoning applies here.

Two facts are still open and shape the details: whether the workloads run on **EKS or ECS** (Substrate's integration uses Kubernetes service-account tokens and `podidentity`, which points to EKS), and whether PostgreSQL is **Amazon RDS or self-managed** (ADR 0003 names RDS as the starting platform).

## Decision

1. **Three classes, three stores.**
   - *Tenant credentials and OAuth tokens:* ciphertext in PostgreSQL, encrypted in the application with envelope encryption. The key authority is AWS KMS. Plaintext exists only inside the engine's Broker, for the duration of one call.
   - *Platform bootstrap secrets:* AWS Secrets Manager, encrypted with a customer-managed KMS key (CMK), one secret per value, named `/robotelos/<environment>/<NAME>`.
   - *Non-rotating configuration* (hostnames, feature flags, public certificate ARNs): committed only if non-secret, otherwise AWS Systems Manager Parameter Store as SecureString. Never in images or tracked files.
2. **Envelope encryption, one CMK per environment.** Each environment (production, staging, development-in-AWS if any) has one CMK. The Broker generates a data key per account and per conversation with `GenerateDataKey`, stores it wrapped by the CMK, and encrypts the payload with the plaintext data key. The wrapped key is stored next to the ciphertext. *Verify:* one CMK per account instead, against KMS cost and quota. ADR 0004 decision 4 proposes a key per account; the granularity is settled by the spike, but the envelope structure is the same either way.
3. **Bind ciphertext to its row with encryption context.** Every `GenerateDataKey` and `Decrypt` call passes the `account_id` and the `conversation_id` (or the credential id) as KMS encryption context. A ciphertext copied to another row then fails to decrypt.
4. **Crypto-shredding by deleting the wrapped key.** Erasing a conversation or account (ADR 0004) deletes its wrapped data keys. The CMK itself is never scheduled for deletion, because KMS's deletion waiting period would delay shredding. Backups keep ciphertext that can no longer be decrypted.
5. **Data keys are short-lived and in memory only.** The engine caches a plaintext data key for a short time-to-live (value set by the spike), never writes it to disk, a log, a database or an event, and zeroes it when the cache entry expires.
6. **Only the engine decrypts tenant credentials.** Key policy and IAM grant `kms:Decrypt` and `kms:GenerateDataKey` only to the engine's role. The gateway's role has no access to the CMK or to tenant-credential secrets. Harnesses and actors have no AWS identity at all.
7. **Workload identity, no long-lived AWS keys.** On EKS, pods use EKS Pod Identity or IRSA. On ECS, tasks use task roles. No access keys are created for workloads, and none is stored in a secret.
8. **Delivery through files.** Secrets reach processes as files, following the existing `*_FILE` pattern, so a rotated value is picked up without a restart (the Substrate token is already re-read on every call). On EKS, External Secrets Operator syncs from Secrets Manager into Kubernetes secrets that are mounted as files. On ECS, the task definition's `secrets` field resolves the value at start.
9. **Database access without static passwords where possible.** On RDS for PostgreSQL, the roles `robotelos_app` and `robotelos_worker` use IAM database authentication: short-lived tokens generated per connection. *Verify* the token lifetime and the connection-pool behaviour under load. On self-managed PostgreSQL, Secrets Manager rotation runs the password change. Either way, the DSN never appears in a committed file.
10. **Keys and secrets rotate.** The CMK rotates annually (automatic). Secrets Manager rotates Substrate tokens and provider keys on a schedule owned by the platform team. Each rotation is a tested runbook with rollback, modelled on the earlier version's signing-key rotation, and states what it breaks (a symmetric signing key forces every session out; a token swap does not).
11. **Development without AWS.** The Broker depends on a small key-provider interface, defined where it is consumed, with two implementations: AWS KMS, and a local development provider that uses a key file under `.robotelos/` (gitignored) and refuses to start when the configuration says production. The interface is a real test seam (ADR 0002's crash and idempotency tests need a provider they control), not a speculative abstraction.
12. **Deploy identity is separate from runtime identity.** Infrastructure and IAM policy changes, including KMS key policy, are applied by a human with admin credentials, not by the CI deploy role, following the earlier version's pattern in `infra/identity/README.md`. A permissions boundary caps the deploy role. The deploy role cannot decrypt tenant credentials.
13. **Guard against committed secrets.** A check in `make check` fails when a credential-shaped value appears in a tracked file, ported from the earlier version's `check-no-secrets-in-tracked-files.mjs`. It runs in CI, not as an optional hook.

## Not chosen

- **OpenBao or HashiCorp Vault on AWS.** Both would give transit encryption and dynamic database credentials, which this decision now gets from KMS, RDS IAM authentication and Secrets Manager. They add a cluster to run, unseal and back up. OpenBao is MPL-2.0; Vault is under the Business Source License, which conflicts with the Apache-2.0 intent. Revisit if the platform must run on-premises or on several clouds.
- **Database-resident keys (Supabase Vault style).** Rejected for the reason in section Context.
- **Secrets in git (SOPS or similar) for runtime tenant data.** Acceptable for configuration. Not for tenant credentials, which change at runtime.
- **Parameter Store only.** No rotation for RDS credentials and weaker audit than Secrets Manager. Used for non-rotating configuration only.

## Consequences

- The key authority is AWS. The key-provider interface (decision 11) limits the lock-in to one implementation.
- KMS calls add latency and cost on tenant-credential access. The data-key cache (decision 5) limits how often they happen. *Verify* quotas and latency at target volume.
- Shredding depends on deleting wrapped keys correctly. A test must prove that a shredded credential cannot be recovered from the database, the cache or the backup.
- A compromised engine can decrypt tenant credentials while it runs. Limiting the engine's blast radius and auditing its KMS calls (CloudTrail) are the mitigations, and both need alarms.
- Rotation runbooks are operational work that has to be rehearsed, not written once.

## Spikes before acceptance

1. **Key granularity:** one CMK per environment with wrapped keys per account and conversation (proposed) against one CMK per account. Measure KMS request cost, quota headroom and the latency of a cold data-key fetch.
2. **Shredding:** delete a conversation's wrapped keys and prove that its events and credentials are unreadable from the database, the cache and a restored backup (ADR 0004 spike c).
3. **Cache TTL:** choose the data-key time-to-live from measured latency and an acceptable window of exposure.
4. **Database auth on RDS:** IAM token lifetime, connection reconnection under the gateway's pool, and behaviour during a failover.
5. **Delivery:** the file-mounted rotation of a Substrate token on the chosen platform (EKS with External Secrets Operator, or ECS).

## Open questions

1. **EKS or ECS?** Decides decisions 7 and 8. Substrate's integration suggests EKS.
2. **RDS or self-managed PostgreSQL?** Decides decision 9. ADR 0003 names RDS as the starting platform.
3. **Production end-user authentication.** The static bearer-token file (`deploy/gateway/README.md`) is acceptable only for development and small installations. Production needs an identity provider. That needs its own ADR, and it affects which secrets exist at all.
4. **Telekom requirements:** mandatory resource tags (the earlier version project uses `dtit:sec:*` tags), key residency in the EU region, and who approves key policy changes.
5. **Region and KMS replication:** whether a second region needs multi-Region keys, and what that means for shredding.


<!-- file: docs/adr/0006-opentelemetry-api-in-core-packages.md -->

# ADR 0006: The OpenTelemetry API is allowed in the core packages

- **Status:** Accepted, 2026-11-13 (project owner: "build it", after the recommendation in `docs/architecture/observability.md`).
- **Implemented:** yes (2026-11-25). `protocol/server` imports the OpenTelemetry API (for example `commands.go`). The package `runtime/internal/telemetry` named below does not exist: the SDK setup is `otelsetup`, the helpers are `runtime/internal/obs`.
- **Date:** 2026-11-13
- **Scope:** The rule that `protocol`, `protocol/server` and `protocol/client` use only the standard library.

## Context

Until now the core packages were standard-library-only, and third-party code lived in the transport bindings. Robotelos emits logs, metrics and traces through OpenTelemetry (`docs/architecture/observability.md`). Spans must follow the call stack through the server, and metrics are recorded inside the command, turn and stream code, which is core code.

## Decision

1. The core packages may import the OpenTelemetry **API** (`go.opentelemetry.io/otel`, `otel/metric`, `otel/trace`, `otel/attribute`). The API is small, stable, built for libraries, and does nothing until a process installs an SDK.
2. They never import the **SDK** or an exporter. Only `runtime/cmd/*` processes, through `runtime/internal/telemetry`, install the SDK.
3. Instruments and attribute names live in one package, `protocol/telemetry`, so names exist once and a test can check the allowed attribute keys.
4. Everything else about the core stays: no other third-party imports.

## Consequences

- A user of the SDK who does not use OpenTelemetry pays almost nothing and sees no new configuration.
- A hand-written `Observer` interface was considered and rejected: it would re-implement spans and metrics and drift from the semantic conventions.
- `go.mod` lists the OTel API modules as direct requirements. The SDK modules are required by the runtime binaries only.


<!-- file: docs/adr/0007-web-architecture-and-identity.md -->

# ADR 0007: Web architecture and identity

- **Status:** Proposed, 2026-11-13. The shape (Go control API, embedded React app, identity through standard OIDC) follows the project owner's direction; the choice of a default identity provider (decision 4) and the open questions at the end are not settled.
- **Implemented:** partly (2026-11-25). The embedded React app is superseded by ADR 0012. Identity by tokens of an OIDC provider is built (`protocol/server/auth`, service `Accounts`). Decision 4 (a default identity provider) and the open questions were not checked.
- **Date:** 2026-11-13
- **Scope:** How the product's web surface (accounts, members, invitations, API keys, agent definitions, the user interface) is built in the open-source repository, and how users are identified. Not the conversation protocol (see the protocol proposal) and not the execution engine (ADR 0002).
- **Evidence:** a read-only survey of the earlier version (2026-11-13), the project's own `auth` package, and public pages read through a fetch agent: Better Auth and the starter kit's documentation, the Zitadel licence FAQ, the `supabase/auth` and `netlify/gotrue` repositories. Items marked *unverified* come from memory or from material that was not read.

## Context

Robotelos is to be open source under Apache-2.0. The current web UI is a Next.js application built on a commercial starter kit and on the Supabase platform. The survey found the coupling to be deep: 859 files import `supabase-js`, 517 files use `auth.uid()` (row level security in SQL), 214 files are Next server actions, 180 call `.rpc(`, 614 migrations exist, and 140 files reference `auth.users` with 279 foreign keys. The kit's code cannot go into an open repository, and a licence that costs money is a barrier for contributors and self-hosters. Everything therefore has to be rebuilt or migrated step by step.

The Go platform already has what a multi-tenant product needs underneath: accounts as the tenant, row level security keyed on `robotelos.account_id`, a JWT/JWKS authenticator (`protocol/server/auth`), and a gateway that refuses to run on a role that bypasses the policies.

Well-known Go platforms share one shape: a Go server as the core, a statically built single-page app served by the same binary or a thin Go server, identity either built in or delegated through OIDC, and a tenant boundary (namespace, organisation, project) enforced by the API. Examples, partly from memory: Temporal (SvelteKit UI served by a Go `ui-server`, namespaces), Grafana (Go with a React app, organisations), Argo CD (Go with a React app, Dex, RBAC), Kubernetes (namespaces, RBAC, OIDC). None of them renders its application on a Node server.

## Decision

1. **A Go `control` role with the web app embedded.** `control` offers a versioned, resource-oriented REST API (`/v1/accounts/{id}/…`) with a generated OpenAPI description, and serves the user interface as static files with `go:embed`, so a self-hoster runs one binary. No server-side rendering of the application. A marketing site stays outside this repository (Hugo today).
2. **The user interface is a React single-page app** built with Vite, TanStack Router and Query, shadcn/ui (MIT) and Tailwind, in this repository. Its API client is generated from the OpenAPI description. **No code from the commercial starter kit, in any form, enters the open repository.**
3. **Robotelos does not store credentials.** Users sign in with an identity provider; Robotelos accepts only what the provider asserts, as an OIDC login for the web app and as a JWT checked against the provider's JWKS for programs and the gateway. Robotelos stays an OIDC relying party, as the PRD requires (the runtime is not an identity source, PRD 5.2).
4. **The identity contract is provider-neutral, with reference providers.** Robotelos is written so that any compliant provider works, and this is proven by tests, not claimed (see "What the contract needs"). Reference providers, to be run against the same conformance test:
   - **`supabase/auth` as a stand-alone service.** MIT, written in Go, active. It keeps today's users, password hashes, MFA factors and OAuth links usable because it is the same code, so it gives the smoothest migration from the earlier version. Recommended as the quick-start default *(open decision 1)*.
   - **Keycloak** (Apache-2.0, Java): the usual enterprise choice; per-customer realms map to per-customer single sign-on.
   - **Zitadel** (Go): native organisations and a close fit to the account model, but AGPL-3.0 since version 3 (see below).
   Better Auth (MIT, TypeScript) is also acceptable as a provider, but not in the open core, because it needs a second language runtime.
5. **Accounts, memberships and roles are Robotelos's own data** in `control`'s tables, under row level security, whatever the provider. The provider says who the person is; Robotelos decides which accounts they belong to and with which role. Authorization starts as a role table checked by API middleware (subject, verb, resource, account); a policy engine (Casbin, OpenFGA) is added only when that stops being enough.
6. **Open core boundary.** Billing, the marketing site, a content system and anything only the hosted offering needs live in a separate, private repository.
7. **Migration is incremental.** Both systems run side by side behind a reverse proxy that routes by path. Order: inventory of features (keep, rebuild, drop), then `control` with accounts and members and no user interface, then the first screens of the new app (login, account switcher, one real feature), then area by area, with Supabase and Next.js switched off last. Users keep their UUIDs, so existing foreign keys remain valid during the move.

## What the contract needs (what must be built so Keycloak, Zitadel and others plug in)

Today `auth.JWT` reads three flat string claims. To be provider-neutral:

1. **OIDC discovery.** Configure an issuer URL; the JWKS location comes from `/.well-known/openid-configuration`. Several issuers at once (for example one Keycloak realm per customer), each mapped to an account or to a claim rule.
2. **Configurable claim mapping,** including nested paths and arrays (Keycloak `realm_access.roles`, Zitadel `urn:zitadel:iam:org:id`, Entra `tid`), for the participant id, display name, account and roles. Mapping lives in configuration, not in code.
3. **A pluggable account resolver.** Either the account comes from a claim, or the token carries only the subject and `control` looks up the memberships and takes the account from the request or the active selection. The second is the default, because an account switch should not require a new token.
4. **Algorithms.** RS256 and ES256 exist; add EdDSA (Better Auth's default) with the standard library.
5. **The web login** is an authorization-code flow with PKCE against any configured provider, with the session kept in an httpOnly cookie by `control`. Logout and, where offered, back-channel logout.
6. **Provisioning.** Create the user and membership on first login from the claims; for enterprises, SCIM later.
7. **Machine identities** (API keys, service accounts) are issued and revoked by Robotelos itself and do not depend on a provider.
8. **A conformance test** that starts each reference provider in a container (Testcontainers), signs a user in, and checks claim mapping, account resolution, expiry and refusal. A provider is "supported" only when it passes.
9. **A recipe per provider** (for example the Keycloak protocol mapper, the Supabase custom access token hook) in the documentation.

## What can be taken from `supabase/auth`, and Netlify GoTrue

- **`supabase/auth`** is MIT-licensed (copyright Supabase; its README says it is based on Netlify's GoTrue). It has email and password, magic link, one-time codes, phone, 18 OAuth providers, SAML, MFA with TOTP and WebAuthn, anonymous sign-in, asymmetric JWT keys, an admin API, rate limiting, CAPTCHA and OpenTelemetry. It runs stand-alone with its own migrations and `GOTRUE_*` settings. Its README says it is not meant to be used as a Go library and promises no stable Go API; it has about 150 dependencies and a different stack from ours (chi, pop, logrus).
  - Code may be copied under MIT if the copyright and permission notice are kept (the repository already has `LICENSES/MIT.txt` for REUSE). **Copying the service wholesale is not advised:** every upstream security fix would be ours to carry. Run it as a separate process and depend only on its HTTP API and its tokens. Copy at most small, self-contained pieces, with attribution.
  - It is single-tenant per instance (its inherited multi-instance mode is declared unsupported), which is fine here because tenants live in Robotelos's tables.
  - Risks: releases seen were release candidates (*a stable release was not confirmed*), and single-vendor control.
- **Netlify GoTrue** (`netlify/gotrue`) is not suitable: no releases, its README describes MySQL, and `supabase/auth` is its maintained descendant. *The archived flag was not confirmed.*

## Why not the alternatives

| Option | Reason against, for the open core |
|---|---|
| Better Auth | Good library, MIT, JWT and organisation plugins; needs a Node service next to a Go platform, and gives no migration path for existing password hashes and factors. |
| Zitadel as the only provider | Go and multi-tenant, but AGPL-3.0 since v3 (licence FAQ): modifying it brings obligations that do not match an Apache-2.0 distribution that bundles it. Used unmodified as a separate service and reached only through OIDC, it does not change Robotelos's licence, *but this is an engineering reading, not legal advice.* It was also reported to use a TypeScript login interface in v3 *(unverified)*. Supported as a provider, not required. |
| Keycloak only | Heavy to run, Java; fine as one provider, wrong as the only one. |
| Own credential handling in Go | Possible with `go-oidc`, `go-webauthn`, `pquerna/otp` and Argon2id, but security-critical code Robotelos would own for no gain over a maintained provider. Kept as a fallback if all providers fail the conformance test. |
| Next.js plus Better Auth plus the starter kit's Better Auth module | Replaces the stack with another proprietary kit and keeps Node in the core. |

## Consequences

- The open core has one deployable (`control`) with the interface inside, plus the gateway and engine roles, and no JavaScript server at runtime.
- Authentication becomes configuration plus a contract test, not code Robotelos must secure itself.
- A migration cannot be time-boxed before the feature inventory exists.
- Row level security written for `auth.uid()` moves, area by area, to the identity set per transaction by the server (as the gateway already does).

## Open decisions and spikes

1. **Default quick-start provider:** `supabase/auth` (smoothest migration, light) or Zitadel (native organisations) or Keycloak (enterprise acceptance).
2. **Does one person belong to several accounts?** (The starter kit's teams say yes.) It fixes the membership table and the account switch.
3. **Where the active account lives:** in the token (custom claim through the provider's hook) or in `control` per session.
4. **Spike:** run `supabase/auth` stand-alone against a copy of the `auth` schema; check that existing users sign in, which migrations it needs, which schema and roles it assumes, and whether a JWKS endpoint exists. *Not yet verified: schema name, extensions, hook behaviour, JWKS, stable releases.*
5. **Spike:** the conformance test against Keycloak and Zitadel containers.
6. **Legal:** the starter kit's licence terms (what may be reused or published), and the AGPL reading above.


<!-- file: docs/adr/0008-license-strategy.md -->

# ADR 0008: License strategy

- **Status:** Accepted, 2026-11-23. Apache-2.0 for the whole repository. The contribution and trademark questions below are open.
- **Implemented:** yes (2026-11-25). `LICENSE` is Apache-2.0; `REUSE.toml` and `.github/workflows/license.yml` exist. The contribution and trademark questions are open.
- **Date:** 2026-11-23
- **Scope:** Under which license the repository's own code is published, what contributors grant, and what the build and CI must enforce. Not the licenses of dependencies (checked by `scripts/dependency-licenses.ps1`) and not the web architecture (ADR 0007, ADR 0012).
- **Evidence:** the repository (`LICENSE`, `REUSE.toml`, `CONTRIBUTING.md`, `AGENTS.md`, `internal/architecture`) and the dependency inventory from go-licenses (all permissive). That the CNCF accepts projects under Apache-2.0 is **from memory**; read the CNCF project and licensing policy before applying.

## Context

An earlier version of this ADR compared Apache-2.0 with source-available licenses (FSL, BSL) and AGPL. The project chose to stay open source in the OSI sense and to keep the path to the Cloud Native Computing Foundation open, which rules out a field-of-use restriction.

## Decision

1. **The whole repository is licensed under Apache-2.0**: the protocol, the SDKs, the harness contract, the runtime, the deployment material and the Console. There is no second license for any directory.
2. **Every file carries or is covered by that license.** Go and proto files carry an SPDX header; `REUSE.toml` covers the rest. The `source headers` and `reuse lint` checks enforce this.
3. **Nothing under another license is shipped in the repository.** Third-party code is allowed only under a permissive license, with its notice kept. A `NOTICE` or `THIRD_PARTY_NOTICES` file is added when the first such code is copied in. Code under a commercial or source-available license is not copied in. The user interface was once derived from a commercial starter kit; its files were rewritten independently and checked against the kit's baseline, see `docs/architecture/ui-independence.md`.
4. **Dependencies must be permissive.** The allowed list is in `scripts/dependency-licenses.ps1`; adding a license to it needs a recorded decision with a reason.

## Consequences

- Anyone, including a cloud provider, may run Robotelos as a paid service or embed it in a product, with no obligation to the project. This is accepted. A hosted offering competes on operation, support and integration, not on a license.
- The project can apply to the CNCF. Joining normally changes who owns the name and how contributions are signed off (see the open decisions).
- ADR 0007's statement that Robotelos is open source under Apache-2.0 holds.

## Open decisions

1. **How contributors sign off:** the Developer Certificate of Origin (a `Signed-off-by` line, with an automated check) or a contributor license agreement. CNCF projects commonly use the DCO; confirm against the CNCF policy. Decide before the first external contribution is accepted, and add the choice to `CONTRIBUTING.md`.
2. **Trademark and name:** who holds the name and logo, and the short usage policy. The license does not cover marks. Joining a foundation usually moves the marks to it.
3. **Contributions made so far:** all commits are by the project owner and tools they used, so no outside grant is missing. Record this before the first release.
4. **Review of the license choice and of any notice obligations** by a lawyer, before publishing.


<!-- file: docs/adr/0009-genkit-for-model-access-tools-and-skills.md -->

# ADR 0009: Genkit Go provides model access, tool calling, MCP and skills, under the engine

- **Status:** Accepted for model access, 2026-11-16 (adapter built in `runtime/dataplane/models`, Ollama first). The project owner decided not to re-implement model access, multiple providers, tool calling or skills, and asked for a spike; the spike passed (below). Tools, MCP and skills are still not built.
- **Implemented:** partly (2026-11-25). Built: model access (`runtime/dataplane/models`). Not built: tools, MCP and skills through Genkit. How the `react` strategy uses this ADR (the engine owns the loop; MCP calls and skills) is decided in ADR 0020 and ADR 0024; read them before building on decisions 1 and 6.
- **Date:** 2026-11-14
- **Scope:** How Robotelos calls language models and how agent steps use tools, MCP servers and skills. It does not change ADR 0002.

## Context

Robotelos calls models in several places: the interaction interpreter, the task planner, and agent steps that may use tools and skills. The project does not want to write provider clients, a multi-provider abstraction, a tool-calling loop or skill loading.

ADR 0002 stays authoritative: the engine owns progression, fencing, authorization, approvals and the operation ledger, and a model only proposes. A framework that owns the agent loop or its own durable session would compete with that. An earlier review (not published) found that Genkit, ADK and the other frameworks approve a tool call and resume at least once, and none binds an approval to an effect digest or models an `UNKNOWN` outcome. Those stay ours.

Two Go options were compared (search summaries, 2026-11-14):

| | Genkit Go | ADK Go |
|---|---|---|
| Models | Anthropic, Google, Vertex, OpenAI, Bedrock, Ollama, OpenAI-compatible plugins | Gemini-first; no Anthropic adapter found |
| Tools, MCP | Typed tools, interrupts, MCP client and server | Tools, workflow and A2A agents |
| Skills | `SKILL.md` middleware | `SkillToolset`, experimental |
| State | Usable as a library without its sessions | Runner and sessions assume they own the loop; the Go session store found was in-memory |

## Spike

A scratch module (outside the repository) used Genkit Go v1.14.0 against a fake Anthropic API. Ten tests passed:

- Structured output: a native `output_config` JSON schema is sent from a Go type; schema violations and non-JSON text are errors.
- With `WithReturnToolRequests(true)` Genkit returns tool requests without running the tool; a result handed back appears as a `tool_result`.
- The skills middleware puts a catalog and a `use_skill` tool into the request.
- A `WrapModel` middleware sees each request, response and token usage.
- Claude parameters pass through as the Anthropic SDK's own struct.
- `otelgenai` emits `chat <model>` spans with `gen_ai.*` attributes to our tracer provider.
- Parallel calls work; provider errors can be classified with `errors.As` (SDK error with HTTP status, Genkit status).
- The production import set is 36 modules, no gRPC or cloud SDKs; all licenses read as Apache-2.0, MIT, BSD-3-Clause or ISC. It builds for linux/amd64, linux/arm64 and wasip1.

Not tested: real Claude behaviour, a `use_skill` round trip, the MCP client, interrupt resume, and the repository's `scripts/dependency-licenses.ps1` (the tool failed in the scratch directory).

## Decision

1. **Genkit Go is the model, tool, MCP and skills layer.** Pin the version. The module is `github.com/firebase/genkit/go`, Apache-2.0.
2. **The engine stays in charge.** Genkit is used for one model step at a time (`Generate`). Robotelos does not use Genkit flows, its Agents API or its sessions for durability or progression.
3. **Tool calls run on our side.** Tools are declared to the model and `WithReturnToolRequests(true)` returns the requests. The engine authorizes each call, records the Operation before dispatch, dispatches it with a stable idempotency key, and resumes the model with the recorded result. A model never executes a tool.
4. **One adapter package** in `runtime/internal` implements the consumer-defined seams (`engine.Model`, `interaction.Model`) and keeps Genkit types out of domain and application packages. It returns the raw JSON and a call record (prompt version, model id, parameters, usage, latency) for the decision record.
5. **The interpreter gets no tools, MCP or skills.** Only agent steps do.
6. **Skills are tenant-registered and authorized.** The adapter always sets `SkillPaths` or `SkillFS` explicitly; the default scan of `skills` and `.agents/skills` in the working directory is never used. Skill text is instruction text and is treated as untrusted configuration.
7. **Retries are owned once.** The SDK retries (3 attempts observed for a 529); the adapter sets the SDK's retries to zero or accounts for them, so the engine's retry policy is the only one.
8. **Process-wide setup lives in `main`.** `genkit.Init` installs a signal handler and `tracing.SetInstrumentation` is global; both are done once per process in the command entry point, and the OpenTelemetry SDK stays in `runtime/internal/telemetry` (ADR 0006).
9. **ADK is not adopted.** An agent author may use ADK or Genkit inside their own agent; the platform hosts it behind the protocol and keeps durability and approvals around its tool calls.

## Consequences

- No provider clients, tool loop or skill loader to write or maintain. Provider breadth (Vertex, Bedrock, OpenAI, Ollama) is a plugin away.
- Claude has no token probabilities in the Anthropic SDK, so the reliability design (`docs/architecture/interaction-reliability.md`) relies on agreement across samples, not probabilities.
- Genkit's release pace (v1.14 within about a year of 1.0, some APIs deprecated) is a risk: pin the version, keep a conformance test on the adapter, and review upgrades.
- A new third-party dependency tree enters `runtime`. `scripts/dependency-licenses.ps1` must pass before merge, and any license outside the allowed list is a decision recorded there.

## Before building

1. Run the license script with the adapter in the repository.
2. One real Claude run (key provided by the owner, never committed): structured output, a tool exchange, and one skill round trip.
3. Try the MCP client and the interrupt resume only if a scenario needs them.
4. Add the adapter conformance test and a scenario that drives the engine through a tool request and its recorded result.

## Findings while building the adapter (2026-11-16)

- **The license script passes** with Genkit v1.14.0 and its Ollama plugin in the module (all Apache-2.0, MIT, BSD or ISC).
- **Genkit v1.14.0 cannot constrain an answer to a JSON schema on Ollama.** The Ollama plugin sends `format: "json"` only, and the OpenAI-compatible plugin pointed at Ollama sends `response_format: json_object` plus the schema as text in the prompt. On `qwen3:8b` that cost a lot: the interpreter went from 28 of 28 exact with no unusable answer (schema enforced by Ollama) to 20 to 22 of 28 with five to six unusable answers, and the held-out set from 25 to 16 of 27 with nine unusable. The adapter therefore puts the schema into the chat request in its HTTP transport (`schemaTransport`, tested against a fake server) and leaves everything else to Genkit. Through this path the measurement equals the one with a hand-written client (dev 84 of 84, held 69 of 81, `robotelos-eval` against the baseline reports no regression); a call takes about 100 ms longer. When the plugin can pass a schema itself, the transport goes.
- Thinking is switched off per call (`think: false`), temperature is set per model, and the adapter makes one attempt per call: the SDK's own retries are not in play for the local plugin, and the caller owns the retry policy (decision 7).
- `genkit.Init` installs a handler for interrupt signals, so `models.Open` is called once, in an entry point.
- Not yet done from the list above: a real Claude run (needs the owner's key), tools, skills, the planner model (it needs its prompt and proposal schema first).


<!-- file: docs/adr/0010-delivery-layer-for-the-protocol.md -->

# ADR 0010: Delivery layer for the Robotelos Conversation Protocol

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Written 2026-11-14 as a draft; the decision it proposed (keep the in-house delivery layer, option A; reject option C; revisit option B on a measured need) is what was built.
- **Implemented:** yes, for decisions 1, 2 and 5. Decisions 3 and 4 are rules for a later change and need no code. See "Amendments" at the end.
- **Date:** 2026-11-14
- **Scope:** How committed events and ephemeral frames reach connected clients in MCoP v1; the
  transports and fan-out between server replicas. Not the journal, the command model or the
  execution model (ADR 0002).
- **Evidence:** `docs/architecture/protocol-v1-proposal.md` (sections 7, 12, 13), `docs/architecture/protocol-slices.md`,
  `protocol/server/session.go`, `protocol/transport/*`, `runtime/dataplane/conversations/postgres/bus.go`
  and `store.go`, and the Centrifugo documentation (configuration, transports overview, channels,
  proxy, subscription tokens, FAQ). The Centrifugo pages were read through a summarizing fetch; some
  option details are marked unverified below.

## Context

MCoP needs to push two kinds of data to connected participants:

- **Committed facts** (messages, obligations, outcomes). They are durable, ordered per conversation,
  and must be replayable after a reconnect. The journal in Postgres is the source of truth (proposal
  section 7, INV-05, INV-07).
- **Ephemeral frames** (typing, token deltas, presence). They have no cursor, are never replayed, and
  never establish a fact (INV-12).

Three things are already built or specified:

1. **Client transports.** In-memory, HTTP + SSE (`POST /v1/rpc`, `GET /v1/stream`), WebSocket and
   gRPC bidirectional streams, all passing the same end-to-end suite. Pushes are batched frames with
   per-frame cursors, and a slow consumer resumes from its checkpoint (`protocol/server/session.go`).
2. **Multi-node fan-out in Postgres.** `runtime/dataplane/conversations/postgres/bus.go` implements an
   interest-based `LISTEN/NOTIFY` bus for ephemeral frames: 64 shards, a process listens to a shard
   only while it watches a conversation on it, and sends are coalesced every 10 ms. `store.go` sends
   `NOTIFY` after a commit to wake waiters in other processes. Presence (listeners) is also in Postgres
   (`presence.go`).
3. **Centrifugo** is an open-source real-time server with WebSocket, SSE, HTTP streaming, WebTransport
   and unidirectional gRPC transports, namespaces with per-namespace options, history and recovery
   (offset and epoch), proxy hooks to the backend for connect, subscribe, publish, rpc and refresh, and
   subscription tokens. Its official multi-tenancy guidance is one installation per tenant. Its
   per-connection limits are configurable (queue size 1 MB, 128 subscriptions per client by default).

The question is whether to keep building the delivery layer in-house on top of the Postgres bus, or to
put Centrifugo under MCoP for connections and fan-out.

## Options

### A. Keep the in-house delivery layer (status quo)

Our own WebSocket, SSE and gRPC bindings, the Postgres bus for ephemeral and wake-up traffic, and our
own reconnect and resume logic in `client/follow.go` and `client/reliable.go`.

- Keeps the MCoP message layer (`op`, `id`, `ok`, typed errors, `initialize` with capabilities) as the
  wire protocol.
- No new service to operate, no new configuration surface.
- We own connection handling, heartbeats, auth expiry, backpressure and any future transport
  (WebTransport, unidirectional clients). Each of these is real work.

### B. Centrifugo as the connection and fan-out layer under MCoP

Clients connect to Centrifugo. The backend publishes a notification `conv:<id>` with the new sequence
number after each commit (no history, since the journal lives in Postgres). Clients fetch the events
through MCoP `read_after` over HTTP. Ephemeral frames use a separate namespace with history off.
Commands go through an `rpc` proxy, with client publish disabled so the server stays the authority.
Membership checks run in the subscribe proxy. The participant inbox is a user-limited channel
`inbox#<participant_id>`.

- Gains: mature connection handling, heartbeats, reconnect, WebTransport and unidirectional transports,
  and a monitoring surface, without building them.
- Costs: a second service to deploy, configure and secure; the MCoP envelope and `initialize`
  capability negotiation no longer ride on the wire (they would move into RPC payloads); clients need
  Centrifugo SDKs or a compatible protocol; proxy error codes must map to MCoP errors (codes 400 to
  1999); no unsubscribe or disconnect proxy event, so the backend does not learn when a client leaves
  (presence has to cover that); subscription tokens skip the subscribe proxy, so they must not be used
  for authorization.
- Two delivery truths: a notification can arrive before or without the events. This is acceptable only
  because clients always reconcile through `read_after`.

### C. Centrifugo as the protocol

MCoP's commands, receipts and obligations are expressed as Centrifugo operations and channel
publications, without an MCoP envelope.

Rejected. Centrifugo has no command receipts, no idempotency keys and no notion of obligations or
outcomes. Those would be rebuilt in proxies, and the server would no longer be the sole authority for
ordering and authorship (INV-17).

## Decision

1. **Keep the MCoP protocol and journal as they are** (option C is rejected).
2. **Keep option A for now.** The Postgres bus already covers multi-node fan-out for both ephemeral frames
   and commit wake-ups, and the transports are built and tested.
3. **Revisit option B when a measured need appears**, for example: more concurrent connections than the
   in-house transports handle comfortably, a browser requirement for WebTransport or unidirectional
   clients, or an operational need for a connection gateway. Each of these needs a measurement or a
   requirement in the protocol slice backlog first.
4. **Do not encode tenants in channel names.** If Centrifugo is used later, isolation is per installation
   (its own recommendation). This applies to option B only.
5. **Leave the existing bindings in place** and do not add a Centrifugo adapter until option B is
   accepted.

## Consequences

- No new dependency or service now.
- Licences, checked on 2026-11-14 via the GitHub API: Centrifugo (server) is Apache-2.0, and Centrifuge
  (Go library) is MIT. Both are on the allowed list in `AGENTS.md`. Option B must not depend on Centrifugo
  PRO features (for example `caps`, `labels`, `state` and `cache_empty` proxies, `server_tags_filter`), which the
  docs mark as PRO-only and which would bring a commercial licence into the stack.
- Connection limits, heartbeat intervals and WebTransport remain our work until option B is accepted.
- The Postgres bus stays on the critical path for multi-node fan-out, so its load and the 7,900-byte
  `NOTIFY` payload limit remain relevant. Commit notifications carry only the sequence number, which
  keeps payloads small.

## Open questions

- Expected number of concurrent connections per node and per deployment. Without this, option B cannot be
  justified or ruled out.
- Whether a browser client needs WebTransport or a unidirectional stream before the MCoP client SDKs
  exist.
- Whether Centrifugo's per-connection limits (1 MB queue, 128 subscriptions) would be hit by a participant in
  many conversations.
- The exact semantics of subscription-token channel binding and of the `channel_regex` option. The docs
  were summarized, not read verbatim.

## Verification notes

- Centrifugo facts come from pages read through a summarizing fetch. The configuration page was truncated,
  and the channels page was cut at `delta_publish`. Options after those points are unverified.
- The Robotelos bus description is taken from the code comments and the integration tests. I have not run the
  integration tests in this draft.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** The transports are in `protocol/transport/` (`websocket`, `httpsse`, `grpcbind`, `lane`); the feed, fan-out and subscriptions are in `protocol/server/feed.go`, `subscription.go` and `ephemeral.go`; the PostgreSQL bus and the listener are in `runtime/dataplane/conversations/postgres/bus.go` and `listener.go`. `docs/architecture/realtime-delivery-design.md` records steps F2 to F4 as built on 2026-11-17 with a measurement (`docs/architecture/benchmarks.md`).
- **No Centrifugo dependency exists** (decision 5): `go.mod` has no such module.
- **Still open, unchanged:** every item under "Open questions" (expected connections per node, a browser need for WebTransport, Centrifugo's limits). None blocks the accepted decision; each is a precondition of revisiting option B (decision 3).
- **Correction.** "Both are on the allowed list in `AGENTS.md`" under Consequences: the allowed licence list is in `scripts/dependency-licenses.ps1`; `AGENTS.md` points to it.


<!-- file: docs/adr/0011-two-servers-control-and-data-plane.md -->

# ADR 0011: Two servers, the control plane and the data plane

- **Status:** Accepted (decided with the product owner on 2026-11-16)
- **Implemented:** yes (2026-11-25). `runtime/controlplane/cmd/controlplane` and `runtime/dataplane/cmd/dataplane` with roles. The default role of decision 2 is `dispatch` (`runtime/dataplane/roles.go`), the renamed earlier worker; the role `engine` is the engine of ADR 0002.
- **Date:** 2026-11-16
- **Scope:** Which server processes Robotelos ships and how they are named. Not the product model of
  control plane and data plane (PRD section 5), and not the trust split of the Broker (ADR 0002).
- **Evidence:** `docs/architecture/deployment-units.md` (the proposal of 2026-11-12), `runtime/cmd/*`,
  `deploy/gateway/Dockerfile`, `.github/workflows/ci.yml`, `protocol/cmd/robotelos-protocol-server`, and the
  rule in `internal/architecture` that `protocol` must not import `runtime`.

## Context

Five server-like programs exist today: `runtime/controlplane/cmd/controlplane` (the command and query API for
executions), `runtime/dataplane/cmd/dataplane` (the dispatch outbox worker for the Substrate host),
`runtime/cmd/gateway` (the conversation protocol over WebSocket, gRPC and SSE on PostgreSQL),
`protocol/cmd/robotelos-protocol-server` (the same protocol libraries on an in-memory store with a mock
agent, for development; removed 2026-11-17), and the jobs `migrate` and `retention`.

The deployment-units proposal named four units (`control`, `gateway`, `engine`, `harness`), with the
gateway separate because it scales with open connections and the engine with active executions. That
is one more server than the product vocabulary has: the PRD speaks of a control plane and a data
plane, and operators are asked to run two things, not four. The development server duplicates the
gateway's composition without a database and is not a deployment unit, yet the quick start points at
it.

## Decision

1. **Two servers.** The **control plane** server holds definitions, versions, deployments, policy,
   admission, identity and principals. The **data plane** server advances work and serves the
   connections: it hosts the conversation gateway and the engine.
2. **One data plane binary with roles.** `runtime/dataplane/cmd/dataplane` runs the roles named in
   `ROBOTELOS_DATAPLANE_ROLES` (`gateway`, `engine`, comma separated). A deployment that must scale
   on open connections runs the same image with `gateway`, one that must scale on executions with
   `engine`; one process may run both. The default is the earlier outbox
   worker, which keeps the behaviour from before roles existed: the role `dispatch`. This text first
   named it `engine`, its name before the engine of ADR 0002 (corrected 2026-11-26 against
   `runtime/dataplane/roles.go`).
   Roles talk to each other through the database and versioned contracts, never through in-process
   shortcuts, so that a split stays possible (the rule of the proposal, kept).
3. **`runtime/cmd/gateway` goes away** once the data plane runs the gateway role with the same
   configuration (`ROBOTELOS_GATEWAY_*` keeps its names for now) and the image and manifests run it.
4. **The development server goes away.** Done 2026-11-17: `robotelos dev up` (PostgreSQL in Docker, migrations, the gateway
   with the mock agent) is the local environment, and the quick start, the examples and `robotelos-chat` use it, so the data
   plane needs no development mode. `protocol/cmd/robotelos-protocol-server` was removed. What is lost is a start without
   Docker; `apps/console` keeps an embedded server for that.
5. **Not servers:** `harness` stays a separate binary and image because it runs elsewhere under a
   different trust level; `migrate` and `retention` are jobs; `robotelos` is the operator's CLI.
   Added 2026-11-27: the management MCP server (`runtime/cmd/mcp`) is also not one of the two servers. It is an
   adapter in front of the Control API with its own trust level: third-party clients such as Claude connect to it.
   It runs as its own pod, holds no database credential and no key of the platform, only its certificate and the CA
   of the Control API, and forwards the caller's token, so the control plane still decides what a caller may do.

## The control plane server

Decided with the product owner on 2026-11-16 and built on 2026-11-16, after
the earlier version migration branch was merged.

That branch added a command called `webapi`: an `net/http` server with grpc-gateway v2 that serves the
**Control API** (`api/proto/robotelos/controlplane/v1/accounts.proto`, REST under `/api/v1/`), the OIDC
browser login with session cookies, and `IssueConversationToken`, which signs the JWT that the
conversation gateway accepts. It ran as its own database role (`robotelos_web`). It did not touch the older
`runtime/controlplane/cmd/controlplane`, the gRPC command and query API for executions (`runtimev1`).

That command is gone. `runtime/controlplane/cmd/controlplane` is the one control plane program and runs roles, as the
data plane program does (the shared code is `runtime/internal/platform/roles`; the server is
`runtime/controlplane/internal/server`):

| Role | Serves | Configuration | Database role |
|---|---|---|---|
| `accounts` | the Control API under `/api/v1/`, the OIDC browser login with session cookies, conversation tokens, removal of expired sessions | `ROBOTELOS_WEB_*` | `robotelos_web`, through `ROBOTELOS_WEB_DATABASE_URL` |
| `executions` | the Runtime gRPC command and query API, and the liveness endpoint (liveness only without a database) | `ROBOTELOS_DATABASE_URL`, `ROBOTELOS_HTTP_ADDR`, `ROBOTELOS_RUNTIME_GRPC_ADDR`, `ROBOTELOS_SUBSTRATE_*` | the role in `ROBOTELOS_DATABASE_URL` |

- The roles are listed in `ROBOTELOS_CONTROLPLANE_ROLES`, comma separated. An unknown, empty or repeated
  entry is a configuration error (exit status 2), as in the data plane.
- **The default is `executions`**, which is what the program did before roles existed, so
  `deploy/runtime` does not change. `accounts` has required settings (OIDC, database), so it is asked
  for by name.
- **No variable is renamed.** `ROBOTELOS_WEB_*` stays for `accounts`. Renaming is a separate, breaking
  change and is not decided here.
- **Each role keeps its own database role and its own pool.** Only the program is shared. Two roles in
  one process must listen on different HTTP addresses (`ROBOTELOS_WEB_HTTP_ADDR`, default `:8090`, and
  `ROBOTELOS_HTTP_ADDR`, default `:8080`); the same address is a configuration error.
- As in the data plane, all configuration is checked before the first role starts, and a role that
  fails or ends early stops the others.

The image `deploy/gateway` runs `/dataplane` with `ROBOTELOS_DATAPLANE_ROLES=gateway`, and
The `ui/README.md` setup needs the Control API with `ROBOTELOS_CONTROLPLANE_ROLES=accounts`.

## Consequences

- Two things to run and name in documentation, images and alerts. The proposal's reasons to split
  (scaling, trust, failure, release cadence) are still the test for splitting a role out later.
- `deploy/gateway` becomes a data plane deployment with `ROBOTELOS_DATAPLANE_ROLES=gateway`; the site
  documentation and the CI line that tests the gateway package follow.
- The gateway and the engine share one binary and one release, so a change to either releases both.
  That is the price of two servers and is accepted.
- The environment variables keep their `ROBOTELOS_GATEWAY_*` and `ROBOTELOS_SUBSTRATE_*` names in this
  step; renaming them is a separate, breaking change and is not decided here.

## Not decided

- Whether the Broker becomes a third unit for trust reasons (open in the proposal, unchanged).
- Whether the management API and the identity issuer stay in one control plane process. Both are
  roles of one program now, so a split stays a deployment choice (`ROBOTELOS_CONTROLPLANE_ROLES`).
- The prefix of the environment variables (`ROBOTELOS_WEB_*`, `ROBOTELOS_GATEWAY_*`): a separate, breaking
  change.


<!-- file: docs/adr/0012-react-web-and-go-backend.md -->

# ADR 0012: Next.js web application with Go Control API

- **Status:** Accepted direction, amended 2026-11-16
- **Implemented:** partly (2026-11-25). Built: the Next.js application under `ui/` and the protobuf Control API services under `api/proto/robotelos/controlplane/v1`. Where the pages stand: `docs/architecture/web-ui-status.md`.
- **Scope:** The Robotelos web surface and its Go backend.
- **Supersedes:** ADR 0007's embedded React/Vite UI decision. Its identity and
  account-ownership principles remain in force unless this ADR changes them.

## Context

The web application is React + Next.js. Its data and domain backend is Go
Control APIs backed by direct PostgreSQL with Robotelos-owned row-level security.
The web application depends on no hosted backend-as-a-service.

The product is an Apache-2.0 open-source Robotelos core. A commercial starter
kit's published paid-kit license says that its Download Files and Derivatives
may not be published under an open-source license. Derivative status is not
removed by renaming or restructuring. Therefore the repository holds no paid
starter-kit source, assets, or generated derivatives. It is built from the
Robotelos-owned requirements, domain decisions, API contracts, and independently
authored product code. A separately licensed MIT
component of the kit vendor may be considered only after verifying the exact files and
license being used.

## Decision

1. **Next.js remains the web application** under `ui/`. React pages,
   layouts, server components, and server actions own routing, rendering,
   presentation, and page-specific composition. They do not own canonical
   product rules, tenant authorization, or PostgreSQL transactions.
2. **Go Control APIs are UI agnostic and protobuf-first.** Define product
   services and messages in versioned Protocol Buffer schemas. Implement each
   operation once in Go gRPC services; generate native gRPC clients and a
   REST/JSON gateway with `grpc-gateway` HTTP annotations. The CLI and MCP use
   the same Control API contract and Go operations as the web application.
   REST resource paths describe domain resources (for example
   `/api/v1/agents` and `/api/v1/prompts/{id}`), never pages.
3. **Next.js is a web adapter, not another product backend.** It may use
   server-side API clients or server actions to forward the opaque session and
   compose page data, but each data operation and mutation delegates
   to the Go Control API. Do not add page-shaped Go routes such as
   `/dashboard-page` or `/chat-page/send`.
4. **PostgreSQL is accessed directly by Go services.** Tenant-owned tables use
   Robotelos RLS policies. Authenticated request identity and selected account
   are bound transaction-locally by trusted Go middleware. The application DB
   role cannot bypass RLS. No browser-facing Supabase client or Supabase data
   API is introduced.
5. **Identity stays provider-neutral.** The Go Auth edge validates the web
   OIDC Authorization Code + PKCE flow and owns opaque server-side browser
   sessions. Next.js owns the sign-in presentation and forwards the session
   only server-side. Native clients use supported API bearer credentials. All
   transports resolve to a verified Robotelos principal; the external identity
   provider does not replace Robotelos account, membership, or policy data.
6. **Pages are built by coherent user journey.** Each page and capability
   speaks the Go Control API. Legacy TypeScript APIs are not compatibility
   targets.
7. **The application code is independently authored Robotelos code.** It
   does not conceal or redistribute paid-kit source or derivatives.
   Third-party license notices remain intact for any dependency or separately
   licensed component used.

## Consequences

- `ui/` remains a Next.js deployment. Its server-side components and
  actions call Go APIs; the browser does not connect to PostgreSQL or Supabase.
- Protobuf/gRPC is the API source of truth. The REST/JSON gateway and OpenAPI
  document are generated from those definitions. Do not hand-maintain a second
  REST handler or OpenAPI schema for the same operation.
- Go APIs need a stable browser and automation authentication boundary. The
  REST gateway validates the opaque Go session through the common authn layer;
  the CLI uses OIDC device authorization and service principals use scoped
  bearer credentials. Both resolve to the same Go principal and authorization
  rules.
- RLS context must not come from client-supplied tenant claims alone. Go
  resolves the authenticated subject's account membership, then sets the
  transaction-local account context.
- Each page reaches the data through a protobuf-defined Go operation. The
  layout and API rules are in the next section; the shared operations are in
  [`multi-surface-operations.md`](../architecture/multi-surface-operations.md).

## Layout and API rules

```text
ui/                              React + Next.js application
  app/                           routes, layouts, server components/actions
  lib/control-api/               generated or generated-schema API client
api/proto/robotelos/controlplane/v1/ protobuf Control API and HTTP annotations
api/robotelos/controlplane/v1/       generated Go protobuf/gRPC/gateway code
runtime/                          Go application operations and gRPC services
  internal/controlplane/          domain operations, authz, repositories
db/migrations/                    Robotelos-owned PostgreSQL schema and RLS
cli/                              Go CLI calling the public Control API
mcp/                              MCP adapter calling the same API/operations
deploy/                           API, UI, PostgreSQL and IdP deployment config
```

`ui/` is the only web application. A page is written against the shared
component library of `ui/`; no product page exists in a second shell.

One operation, one implementation:

```text
Next.js server -- REST/JSON --+
                              | generated grpc-gateway
CLI ----------- native gRPC --+-- Go gRPC service -- application operation
MCP ----------- gRPC client --+                         |
                                                        +-- PostgreSQL/RLS
```

- The protobuf service is the API contract and the Go service method is the
  single transport-facing implementation. The gateway translates annotated HTTP
  requests to that method; it is not a second business implementation.
  OpenAPI and TypeScript client types are generated from the annotated schema
  for the Next.js server; the CLI and MCP use generated Go gRPC clients. No
  production adapter bypasses the API authentication and authorization path.
- HTTP mappings are resource oriented and tenant paths include their account
  parent: `GET /api/v1/accounts/{account_id}/agents` (`ListAgents`),
  `GET /api/v1/accounts/{account_id}/agents/{agent_id}` (`GetAgent`),
  `POST /api/v1/accounts/{account_id}/agents` (`CreateAgent`),
  `GET /api/v1/accounts/{account_id}/prompts` (`ListPrompts`),
  `GET /api/v1/accounts/{account_id}/prompts/{prompt_id}` (`GetPrompt`),
  `GET /api/v1/accounts/{account_id}/skills` (`ListSkills`).
- Use protobuf pagination (`page_size`, `page_token`), explicit update masks,
  typed enums and structured error details. A request's `account_id` selects a
  requested scope; it never grants access: effective access derives from the
  authenticated principal and persisted membership. Generated JSON/protobuf
  encoding rules are part of the contract and have tests. Pagination tokens are
  bound to the principal, account, filters and ordering; replay under a
  different scope is rejected.
- Gateway requests reach the internal gRPC listener in production. Generated
  in-process handlers are allowed only when they run equivalent authentication
  middleware. A common interceptor normalizes validated web sessions, OIDC API
  bearer credentials and service credentials into a Robotelos principal.
  Application operations enforce account membership, role and permission,
  service-account scopes and resource ownership; PostgreSQL RLS is the second
  tenant boundary. Next.js server actions enforce same-site and CSRF/origin
  checks for cookie-authenticated mutations. No page-specific behavior enters
  Control API methods.
- Authorization uses Robotelos's own persisted account roles and permissions.
  Casbin is considered only if policy composition or custom policy
  administration becomes a demonstrated need. Argo CD's Kubernetes Project
  model is not Robotelos's account model.
- Native gRPC and the generated REST gateway may share one public listener
  (Argo CD uses `cmux`); whether to do so depends on the ingress and TLS
  termination. Health checks, OIDC callbacks, static/UI routes and other
  non-protobuf endpoints remain explicit HTTP handlers with their own auth
  middleware.

## References

- [ADR 0007: Web architecture and identity](0007-web-architecture-and-identity.md)
- [PostgreSQL RLS multi-tenancy](../architecture/rls-multitenancy.md)
- [Protocol slices](../architecture/protocol-slices.md)


<!-- file: docs/adr/0013-separate-control-plane-and-data-plane-databases.md -->

# ADR 0013: Separate control plane and data plane databases, with a compiled flat release

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-16 on the project owner's direction (split by workload; the data plane keeps a flat configuration of an agent). **Amended 2026-11-18:** distribution is by pull, by the fleet agent, not by push from a control plane role (decision 5); the decisions, consequences and alternatives below say so.
- **Implemented:** partly. Decisions 1, 3, 4, 5 and 9 are built for agents and releases; the conversation and engine tables are not in the data chain yet, and decisions 6 (staleness policy), 7 (account erasure as an event) and 8 are open or unverified. See "Amendments" at the end.
- **Date:** 2026-11-16
- **Scope:** Which PostgreSQL databases exist, who owns which tables, and how agent configuration travels from the control plane to the data plane. Not the engine's logic (ADR 0002), not the shape of the Control API (ADR 0012).
- **Depends on:** ADR 0011 (two servers), ADR 0012, ADR 0002, 0003, 0004 and 0005.
- **Evidence:** `db/README.md`, `db/migrations/*` on `main` and on `feat/goal-manager`, ADR 0011 (database roles per process role), ADR 0003 (colocation by `conversation_id`), and the earlier version's documents `runtime-control-plane-isolation-plan.md` and ADR-0060. Behaviour of Citus or RDS is not verified here.

## Context

Today both servers use one database and one migration chain. ADR 0011 separates them by process and by PostgreSQL role (`robotelos_web` for the control plane `accounts` role; `robotelos_app`, `robotelos_worker`, `robotelos_engine` for the data plane). The control plane is about to gain agent definitions, immutable releases, environments, deployments and runtime-pool intents (see the hybrid control plane PRD).

The two sides have very different workloads:

| | Control plane | Data plane |
|---|---|---|
| Writes | rare: edits, publishes, promotions | constant: journal events, ledger, wakeups, turns |
| Reads | configuration, cacheable | hot path, per conversation |
| Scaling | one primary and a replica | partitioning, replicas, possibly Citus (ADR 0003) |
| Notification | few | `LISTEN/NOTIFY` per shard (ADR 0003 decision 6) |
| Retention | keep history and audit | short, per class; partition drops; erasure (ADR 0004) |
| If it is down | publishing and admin stop | users are disconnected |

ADR 0002 requires that the engine commits a decision, its Operations and wakeups in one transaction with the facts it read. That holds only for tables in one database, and ADR 0003 colocates them by `conversation_id`. The control plane tables are keyed by account and are not part of that atomic commit.

An agent definition is naturally a graph (agent, versions, prompts, skills, model, tools, each with versions). That form suits editing and validation. At run time the engine and harness need one self-contained document.

## Decision

1. **Two logical databases.** The **control database** holds the control plane's data. The **data database** holds the conversation journal, the engine and everything ADR 0003 colocates with it. No query or foreign key crosses between them. Both may run on one PostgreSQL instance in development and small installations, but the separation is enforced from the first migration.

2. **Ownership.**

   | Control database | Data database |
   |---|---|
   | accounts, memberships, invitations, sessions | conversations, journal, receipts, members, approvals |
   | agents, drafts, versions, dependency versions (prompts, skills, models, tools) | engine runs, Operation ledger, facts, goals, wakeups, turns |
   | environments, environment bindings | **compiled releases** (flat, immutable) |
   | deployments (desired), deployment history, promotions, approvals, evaluation results | **active release pointers** per (account, agent, environment) |
   | fleets and registrations, runtime pool intents | observed pool and fleet status as reported (a projection back to the control database is a separate path, see 8) |
   | control audit events, control outbox | retention classes and policy rows used by `retention` |

3. **No foreign key across the boundary; pin by value.** An engine run stores `release_id`, the release `digest` and the `schema_version` of the flat release. It holds no reference to a control database row. The release, in compiled form, is in the data database, so a run never needs the control database to continue, resume or replay.

4. **The flat release is the compiled artifact.** Publish (in the control plane) is the only operation that reads the normalized graph. It resolves every dependency, validates, canonicalizes and hashes, and produces one self-contained document. That document is both the immutable release and the data plane's runtime configuration.

   - **Who compiles:** the publish operation (control plane `releases` role), once. The fleet agent's activation adapter copies it verbatim; the deployment reconciler moves only the desired pointer. Nothing downstream recompiles.
   - It carries `schema_version`, the digest, the source version ID, and the IDs of every resolved dependency version (provenance).
   - It carries secret *references* only, never values (ADR 0005).
   - Anything that differs per environment (endpoints, credentials, quotas) is outside the digest, in the environment binding, so one digest can be promoted unchanged.
   - Large parts (long skills, documents) may be stored by digest in object storage, with a pointer in the document.
   - A data plane that does not understand the `schema_version` refuses the release; it never guesses.
   - The table is append-only, keyed `(account_id, release_id, digest)`, with row level security on `account_id`. Immutable, so the cache key never needs invalidation. Only the active pointer changes.

5. **Distribution is pull, by the fleet agent.** The fleet agent dials out to the coordinator (ADR 0011, 0015), receives the snapshot of what its fleet must serve, verifies each compiled release against its digest, and writes it into **its own fleet's data database** through its activation adapter (`releasestore.Writer`) with a dedicated login role, `robotelos_release_writer`. That role may insert releases and move pointers forward and nothing else; it cannot read conversations or touch engine tables. There is no control plane role that reads the outbox and pushes into data databases: the outbox feeds the reconciler, which advances each fleet's revision, and the fleet pulls from there.
   - Insert of a release is idempotent on `(account_id, release_id, digest)`. A different digest for an existing key is an error and an alert.
   - A pointer update carries a monotonic `generation` and is applied only if higher, by the table and not only by the code. A reordered or duplicated delivery is harmless.
   - **Why pull.** The control plane holds no credential and no route for any fleet's data database, and a fleet behind a firewall works with an outbound connection only. The same agent already carries the fleet's other desired state. The engine and the gateway still hold no control plane credential: the agent is a separate program.
   - **What it costs.** The agent holds a login to its data database, so a compromised agent can write releases there; the role's grants limit it to adding releases and moving pointers, a release must hash to its digest, and the pointer cannot move back. A fleet's data database is only as fresh as its agent's connection (decision 6).
   - **Push is the alternative, not built.** A control plane role that pushes would suit a data database that lives in the same network as the control plane and needs no agent. See the alternatives.

6. **Admission reads local data.** Starting a run reads the active pointer and the compiled release from the data database. If the pointer is stale, admission follows a policy per environment (serve last known release, or refuse). A revocation (disable, tenant offboarding) must be an explicit pointer state that the engine checks, and its propagation delay is a documented, measured limit. Control plane downtime does not stop running or new executions of already distributed releases.

7. **Identity without a foreign key.** Accounts live in the control database. The data database stores `account_id` on every row with row level security (`robotelos.account_id`), as today. The gateway trusts the JWT issued by the control plane `accounts` role and needs no account lookup. Account deletion and erasure (ADR 0004) is an explicit event processed by each database, not a cascade.

8. **Status flows back as data, not as a join.** The data plane reports what it observed (release loaded, pool capacity, errors) as events. The control plane stores them in its own status tables, keyed by the generation they refer to. Status never changes a desired spec.

9. **Two migration chains, two role sets.**
   - `db/control/migrations` and `db/data/migrations` (or equivalent), each with its own checksummed runner invocation, its own owner role and its own pgTAP suite. Both follow the existing rules in `db/README.md` (forward only, never edit an applied file, run twice safely).
   - The existing migrations are the data database. The control `accounts` tables on `feat/goal-manager` move to the control database.
   - Roles: `robotelos_web` and the new control roles (deployments, releases) belong to the control database. `robotelos_app`, `robotelos_worker`, `robotelos_engine`, `robotelos_retention` and the release writer role (`robotelos_release_writer`, used by the fleet agent) belong to the data database. Any new table with `account_id` needs a policy in either database; the pgTAP suite fails otherwise.

10. **Fleets.** A fleet that must run independently of a central data plane gets its own data database (its own conversations, engine and compiled releases). It receives releases through its fleet agent, which writes them into that database. A fleet that is only compute behind `ExecutionHost` does not need a data database of its own. Which one a fleet is, is decided in the fleet ADR; this ADR only makes the first option possible.

## Consequences

- The engine, the gateway and `retention` scale and are backed up independently of publishing and administration.
- "Control plane down" has a precise, testable meaning: new releases and edits are unavailable; existing releases keep running.
- The run to release link is a value check, not a constraint. A bug in the activation adapter can leave a pointer without a release, so the pointer write checks the release exists in the same transaction, and a reconciliation job compares both sides.
- Account lifecycle, quotas and policy that span both databases become explicit events with idempotency keys.
- More operations work: two databases to migrate, back up and monitor. On one instance in development this stays cheap.
- Publishing has a compile step with its own tests: same inputs give the same digest, and one golden document per `schema_version`.

## Alternatives considered

- **One database, split by roles only (today).** Simplest, and acceptable for a first slice. It couples the workloads, ties migrations together and prevents sharding the data plane without carrying the control tables. Not chosen as the target.
- **Control tables as reference tables in a Citus cluster.** Keeps foreign keys and one cluster, but couples control plane availability and upgrades to the data cluster and does not suit the fleet case. Revisit if the data database moves to Citus and the split is later judged too costly.
- **Push by a control plane distributor** (the first version of decision 5). A control plane role reads the outbox and writes into each data database. It needs a route and a credential into every data database, which is hard for fleets behind firewalls and gives the control plane the keys to every fleet's data. Not chosen. It may still suit a central data database next to the control plane, where no agent runs; that would be one more writer of the same tables with the same role and the same rules.
- **Resolve the graph at run time (the earlier version today).** Needs the control database on the hot path and a large first read. The compiled release removes both.

## Open questions and spikes

1. ~~Push by distributor, or pull by the data plane?~~ Settled 2026-11-18: pull by the fleet agent. Open: whether a central data database next to the control plane also gets a push writer, or an agent of its own.
2. Revocation latency target and the pointer state that expresses it.
3. Where large release parts live (database column, object store) and the size above which they move.
4. ~~Whether the control outbox and the release distributor are one role or two.~~ There is no distributor role: the reconciler consumes the outbox and the `fleets` role serves the coordinator.
5. Staleness policy defaults per environment.
6. Spike: write a compiled release and a pointer with `robotelos_engine`-independent roles, and prove with pgTAP that the writer role cannot read or write anything else. Done: `db/tests/data/release-store.test.sql`.
7. Spike: replay an execution on a data database restored from backup with the control database unavailable.
8. Migration of the `accounts` tables from the single chain into the control chain, without losing the checksum history on existing databases.

## Implementation note (2026-11-17), superseded in part by the note of 2026-11-18

The control plane proof of concept ([control-plane-poc.md](../architecture/control-plane-poc.md)) uses **one physical database**: the
control tables are in `db/migrations` beside the accounts tables, under the same row level security, with foreign keys only among
control tables and to `accounts`. No control table references the conversation or engine tables and none of them reads a control table,
so decision 1 (two logical databases) is not contradicted and the split stays a move of files and roles. Decisions 3 to 6 are not
implemented yet: there is no `compiled_releases` or `serving_releases` in a data database, and fleets receive compiled releases in their
snapshot (`fleetsync`), which carries the same pinned-by-digest guarantee. Distribution is by pull, as decision 5 now says (the note of 2026-11-18 below). The compile step (decision 4) is implemented as described, in `controlplane/releases`.

## Implementation note (2026-11-18): the data database exists

Decisions 3 to 6 are implemented for releases, as a proof of concept. `db/data/migrations/` is a chain of its own (pgTAP tests in
`db/tests/data/`): `compiled_releases` is append only and re-hashes its text against its digest, and `serving_releases` pins a release
by id and digest and moves forward only, with revocation at the generation it revokes. `releasestore.Writer` implements `fleet.Runtime`
as the fleet agent's activation adapter (role `robotelos_release_writer`), and `releasestore.Reader.Admit` reads the pointer and the
release from the data database alone. The end-to-end test `TestAnAgentIsCreatedThroughThePlatformAPIAndPromotedFromDevToProd` creates
an agent through the Platform API (control database), promotes it from dev through stg to prod with an approval, and checks that each
fleet's separate data database holds the same compiled text and the right pointers, that the control database holds no data plane
table, and that admission still works with every control database connection closed.

The release store is the public package `releasestore`, so the fleet-agent binary uses it: `ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE` (a
file holding a `postgres://` URL whose login acts as `robotelos_release_writer`) makes the agent activate releases in a data database in
place of a directory. A second test, `TestKindJourneyAcrossANonprodAndAProdCluster`, runs the same journey with two kind clusters and
two such agent binaries, one per cluster and data database.

Still open: the conversation
and engine tables are not in the data chain yet; and the staleness policy (decision 6) and revocation latency are not measured.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** Three migration chains with their own pgTAP suites: `db/migrations` (conversations and engine), `db/control/migrations`, `db/data/migrations` (`db/README.md`, "Three chains"). The compile step is `runtime/controlplane/releases/compile.go`. The release store is the top-level package `releasestore` (`Writer.Activate`, `Reader`), on `compiled_releases` and `serving_releases` of the data chain (`20261118090000_release_store.sql`, `20261118210000_serving_releases.sql`, `20261118230000_pointer_epoch.sql`). Distribution is by pull through the fleet agent (`fleet/agent.go`).
- **Not implemented.** The conversation journal and the engine tables are still in `db/migrations`, not in the data chain (the note of 2026-11-18 says so and it still holds). The staleness policy and the revocation latency of decision 6 are not measured. Account deletion as an explicit event per database (decision 7) is not built. Decision 8 (status back as data) was not re-verified here. Spike 7 (replay with the control database unavailable) is not recorded as done.
- **Added by later decisions, recorded elsewhere.** What varies per agent or release is read at run time from the release store, never from process configuration (requirement R-DYN, ADR 0023). The data chain gains a `serving_connections` table for the `react` strategy (ADR 0024, TARGET). Agent visibility travels with the serving pointer, not with the release (ADR 0023, TARGET).
- **Open details that stay open:** open questions 1 (second half), 2, 3, 5, 7 and 8 above.

Note (2026-11-29): on the local kind installation the data plane chart runs the conversation gateway on a development
database of its own that holds **both** `db/migrations` and `db/control/migrations`, because the gateway requires the
newest migration of each. This is a stopgap, not the data database of this decision: the control tables in it stay
empty, and the conversation tables still have to move into the data chain.

Note (2026-11-29, release store on the kind installation): with `releaseStore.dev` the fleet agent of both kind
clusters publishes into `robotelos_data`, a database of its own on the same development PostgreSQL, which holds the data
chain alone ([deploy/helm/README.md](../../deploy/helm/README.md), "Releases and canary rollouts"). Its limits: the
database has no volume, and after it restarts the agent must be restarted: until then nothing is published again and the
control plane keeps showing the earlier rollouts as `Ready` (observed 2026-11-29). The fleet reports a canary's split as
applied, but the gateway does not read releases yet, so no conversation is served by a candidate. A separate database deviates from decision 3 of
[ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md), under which the gateway reads the release store in
the database its application roles already connect to. Revisit it when the gateway reads releases: the control and data
chains share migration version numbers, so they cannot be applied to one database as they are.

History note (2026-11-26, TARGET, not built): [ADR 0031](0031-version-retention-and-purge.md) narrows "keep history and audit" of the control database: unused old versions may be purged, leaving a tombstone. It needs a record of last use, which spans both databases; no query or foreign key crosses them, and unknown usage counts as used.


<!-- file: docs/adr/0014-shared-runtime-pools-no-workload-per-agent.md -->

# ADR 0014: Shared runtime pools, no workload per agent

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-16; direction agreed with the project owner in discussion.
- **Implemented:** partly. Decisions 1, 2 and 5 are built (pools as infrastructure intent, configuration as the compiled release). Decision 3 (delegation as an engine operation) and decision 4 (dedicated pools restricted to accounts or agents) are not built. See "Amendments" at the end.
- **Date:** 2026-11-16
- **Scope:** Whether Robotelos creates a Kubernetes workload (and a ConfigMap) per agent, or runs agents on shared runtime pools. Not the choice between Kubernetes and Agent Substrate as the pool backend (open; "PRD section 18" here means `docs/architecture/hybrid-control-plane-prd.md`, not `docs/PRD.md`).
- **Depends on:** ADR 0001, 0002, 0013 and `docs/PRD.md` section 5.3.

## Context

One alternative is a binary per agent, configured through ConfigMaps, with Robotelos creating and reconciling a Kubernetes resource per agent as Argo CD does for applications. Robotelos agents can delegate to sub-agents: a delegation is a child execution with its own pinned release, an attenuated grant, a budget and a deadline. Progress is owned by the engine, and the harness is a stateless bounded step (ADR 0002).

## Decision

1. **No workload per agent.** Agents run on shared runtime pools. A pool is defined by a runtime profile (image, capacity, placement), not by an agent.
2. **Configuration is the compiled release** in the data database (ADR 0013), not a ConfigMap. A publish writes no Kubernetes object.
3. **Delegation is an engine operation.** The engine records the child run (release id, digest, attenuated grant) in the same transaction as the parent's decision. Any harness instance may run it. The parent waits through a durable wait.
4. **A dedicated pool is a placement profile, not a different model.** For regulated accounts, customer-supplied images or noisy agents, a pool may be restricted to named accounts or agents. It uses the same `AgentRuntimePool`, the same release distribution and the same pinning.
5. **Changing a configuration-only release never touches Kubernetes.** A release that pins an image requires that image to be available in the target pool, and this is part of `Applied`.

## Consequences

- Sub-agents need no extra infrastructure, discovery or scaling rules.
- Thousands of mostly idle agents cost no workloads.
- Isolation inside a shared pool must be defined (process, sandbox or actor) and tested; this ADR does not define it.
- Whether the pool backend is Kubernetes Deployments, Substrate WorkerPools or both is decided separately, and must reconcile with ADR 0001's one actor per run default.

## Not verified

No measurement of pod count, cold start or ConfigMap limits was done here; the statements come from the ADRs and general Kubernetes behaviour. The earlier version runs agents on a shared runtime today.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** A pool is infrastructure intent: table `runtime_pool_intents` (`db/control/migrations/20261117100001_control_plane_resources.sql`), the `PutRuntimePool`, `GetRuntimePool`, `ListRuntimePools` and `DeleteRuntimePool` RPCs of the `Fleets` service (`api/proto/robotelos/controlplane/v1/platform.proto`), `fleet.Pool` (`fleet/types.go`) and the `AgentRuntimePool` custom resource (`operator/api/v1alpha1/types.go`). An agent's configuration is the compiled release (ADR 0013); no code path was found that creates a workload or a ConfigMap per agent.
- **Not implemented.** Decision 3: the engine records no child run; a search of `runtime/dataplane/engine` for a child or parent run finds none. Decision 4: no pool is restricted to named accounts or agents. The isolation inside a shared pool (named under Consequences) is still undefined.
- **Narrowed by a later decision.** Agent runs in a sandbox sit behind an `agent.run` capability as a child run with a durable wait, on Substrate through `hosts.ExecutionHost` (ADR 0022, TARGET). That is the first user of decision 3.
- **Open details that stay open:** the pool backend (Kubernetes Deployments, Substrate WorkerPools or both) and its fit with ADR 0001's one actor per run; nothing under "Not verified" has been measured since.


<!-- file: docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md -->

# ADR 0015: Fleet sync by watch, manifest and observation, and a synced-or-not view

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-17; direction agreed with the project owner in discussion (no autonomous mode; no log streams; a dashboard of what is deployed and synced and what is not yet up to date).
- **Implemented:** partly. The watch, snapshot, status and observation streams and the PostgreSQL notification are built; the measurements at many fleets (open questions 1 to 4) are not done. See "Amendments" at the end.
- **Date:** 2026-11-17
- **Scope:** How desired state reaches a fleet and how a fleet's observed state reaches the control plane, and how desired and observed state are compared into a synced or out-of-date view for a dashboard. The stream shapes and what is authoritative. Not log or terminal access: that is out of scope. Not the content of a release (ADR 0013), not pools (ADR 0014), not the conversation protocol.
- **Depends on:** ADR 0011, 0013, 0014 and `docs/architecture/control-plane-poc.md`.
- **Evidence:** `runtime/controlplane/fleetsync` (coordinator, `GRPCServer`; named `fleetsync` below), `fleet` (agent, `Control`), `api/proto/robotelos/fleet/v1/fleet.proto`, the PoC measurements, the Robotelos Conversation Protocol SDK (`protocol/`, ADR 0010), and the argocd-agent architecture and sync-protocol documents (read, not its code).

> **Update 2026-11-18 (architecture review R8, experiment E5):** decisions 9 and 10 changed in their carrier. The WebSocket and HTTP+SSE fallbacks (`fleetlink` envelope, `fleetsync/http.go`) were replaced by the grpc-gateway mapping of `FleetSync` and `FleetWatch` on HTTP/1.1 (`fleetsync/gateway.go`, `fleetlink/gateway.go`), which gave the same answers in the same contract test, kept the certificate rule under TLS passthrough, and carries `Watch` as a stream of JSON lines. `Observe` has no HTTP/1.1 mapping; over HTTP the agent uses the unary reports, which carry an epoch and a sequence (`ReportStatusRequest.epoch`, `.seq`) so that they have the stream's order, removal and liveness, and which end in the same writer. Transitions of what a fleet reports are kept as `fleet_events`, apart from the audit trail (90 days). `WaitRevision` remains for now. The text below describes the original design.

## Context

A fleet agent dials the coordinator, long-polls `WaitRevision`, fetches a whole `Snapshot` when the revision changes, and reports release status and pool status. This works and is tested (outage, restart, stale and corrupt snapshots, mutual TLS), and it has four limits:

1. **Polling in the coordinator.** `WaitRevision` looks in the database every 200 ms for each waiting fleet. The cost grows with the number of fleets, not with the number of changes. Not measured at scale.
2. **Whole snapshot per revision.** A fleet re-receives every compiled release on any change. Releases are immutable and addressed by digest, so almost all of those bytes are already on the agent.
3. **Status is sampled and partial.** Pool status is read every `ObserveEvery` (10 s) and sent when it changed, and release status is sent when a snapshot is applied. Nothing compares, per agent and environment, what is desired with what a fleet runs, so a user cannot see what is deployed and synced and what is not yet up to date.
4. **No view.** There is a `deployment status` call for one agent and environment, but no fleet-wide dashboard in the manner of Argo CD's application list.

The conversation protocol solves a similar problem with an ordered journal, a cursor, a materialised view, resume from the cursor and a re-snapshot when the cursor is too old. The same kind of protocol fits parts of this problem and does not fit others.

## Decision

1. **Desired state stays level based and PostgreSQL stays authoritative.** The agent reconciles to the whole desired state of its revision. A stream only tells it sooner; a lost, duplicated or reordered notification cannot make it wrong. No stream is an authority and no event log is the source of truth. A fleet that loses access to an account loses its items because they are no longer in the manifest, never because a removal event arrived.

2. **Watch replaces polling (slice 1).** A server-streaming `Watch(after_revision)` sends the fleet's revision when it changes, plus a periodic bookmark. The coordinator is woken by `LISTEN/NOTIFY` on the revision bump: one listening connection per coordinator process, not one query loop per fleet. A timer re-reads the revision at a low rate (default 30 s) so that a missed notification costs latency, never correctness. `WaitRevision` stays until `Watch` passes the same tests, then is removed. Revision semantics do not change.

3. **Manifest plus content-addressed releases (slice 2).** The snapshot becomes a manifest: for each key its generation, digest and size, and the pool intents. A release is fetched with `GetRelease(digest)` only when the agent does not hold it, verified against its digest, and cached without expiry because it is immutable. The coordinator serves a digest only if it is in the requesting fleet's current manifest; a digest alone grants nothing. A delta is the difference of two manifests, computed by the agent; there is no delta RPC and no second path to keep consistent. Add a delta only if measurement shows the manifest itself is too large.

4. **Upstream observation stream (slice 3).** The agent opens `Observe`, a stream it initiates. It sends a `Hello` with an epoch, then the full state of the world, then upserts and deletes of observed objects with a sequence number. The control plane keeps the latest state per object in a table keyed by fleet, kind and name (not the history), accepts an event only if its `(epoch, sequence)` is newer, and on a new epoch replaces the fleet's set, so an object that disappeared while disconnected disappears. Objects are small and generic (`kind`, `name`, `phase`, conditions, a small attribute map); the Kubernetes mapping stays in the agent's adapter. Kinds: `release` (the generation and digest a fleet has activated for a key), `pool` (desired and ready replicas, conditions) and a `workload` summary per pool (rollout phase, ready and desired replicas). Individual pods, events and logs are not observed. The fleet has a `last_seen` time; state from a fleet that is not connected is shown as of that time and, after a limit, as Unknown, never as current. Pool status and release status move onto this stream over time; the existing report calls stay until it covers them.

5. **Sync state is computed, not stored as a verdict (slice 4).** For each combination of account, agent, environment and fleet, the control plane compares the desired generation and digest with the observed ones, and keeps two separate answers as Argo CD does:
   - **Sync:** `Synced` (observed equals desired), `OutOfSync` (the fleet has an older or different release, or none), `Unknown` (the fleet has not been seen within the limit, or has not reported). A fleet whose accepted revision is behind its desired revision is out of sync by that lag, which is shown.
   - **Health:** the existing vocabulary, from observation: Progressing, Applied, Ready, Degraded. A synced release can be unhealthy and an out-of-date one healthy; the two are never merged.
   - **Read model.** The Platform API serves the comparison as lists and counts (by environment, fleet, sync and health), and a watch of changes for a UI, behind the same authorisation as the deployment status. The CLI gets the same view (`robotelos status`, `robotelos fleet status`). A dashboard is a consumer of this API. The console's Management tab (a proof of concept) computes the same comparison in the client (`platform.Compare` and `Client.Overview`) from `GetDeploymentStatus`, and polls; moving it to the server and to the watch is this slice.
   - **Who sees what.** An account's members see their own agents' sync and health per environment and a health summary of the pools serving them (ready of desired replicas). Pools are shared (ADR 0014): the per-pool view with its conditions, and the per-fleet view with revision lag and `last_seen`, are for platform administrators. A pool dedicated to one account may be shown to that account's owners. Every comparison is derived from data the viewer is already allowed to read; nothing observed about another account's agents is shown.

6. **Security carries over.** Each stream is authenticated like a call: the bearer credential, and when required the bound client certificate. A streaming call re-checks the credential at an interval, so revoking a fleet closes its streams within that interval (target 30 s, to be measured). No stream carries secrets, only references (ADR 0005), and nothing observed contains conversation content.

7. **Out of scope.** No autonomous mode (a fleet never authors desired state; everything an agent sends upstream is observation). No log streaming, terminal or on-demand queries to a cluster, and no proxy of the Kubernetes API. These would need their own decision, because pools are shared and logs would carry several accounts' data.

8. **Order and tests.** The slices run in the order 1 to 4, each test first, against real PostgreSQL, with the existing e2e, load and kind suites extended: a notification dropped on purpose, a reconnect with an old revision, an agent restart in the middle of a stream, two coordinator replicas, a revoked credential, a digest from another account, an epoch change, a flood of observation events, a release deployed and a fleet that has not applied it yet (OutOfSync, then Synced), a fleet that disappears (Unknown), and a member who must not see another account's agents or the shared pools' detail.

## Transports (decision of 2026-11-18)

Fleet agents use **gRPC** today and nothing else. The conversation protocol has three transports (WebSocket, gRPC, HTTP+SSE); this ADR gives fleet sync the same set, with gRPC as the first choice.

9. **gRPC is primary; WebSocket and HTTP+SSE are fallbacks for networks where gRPC does not work** (a proxy or middlebox that blocks or breaks HTTP/2, or a path that only passes HTTP/1.1). The agent decides by itself, in the order gRPC, WebSocket, HTTP+SSE (`ROBOTELOS_FLEET_TRANSPORT=auto`, the default when a fallback URL is set), or is told one (`grpc`, `ws`, `sse`). It moves to the next transport when the current one is unavailable, never when it is refused: an authentication or authorisation failure is a real answer and is not retried elsewhere. It tries the preferred transport again after a while, so a fleet does not stay on a fallback for ever.
10. **One set of operations, three carriers.** The fallbacks carry exactly the operations of `FleetSync` (and, later, of `Watch` and `Observe`), with the generated protobuf messages encoded as JSON, in one small envelope: `{"id", "op", "body"}` answered by `{"id", "ok", "body"}` or `{"id", "ok": false, "error": {"code", "message"}}`, where `code` is the gRPC status code name. The coordinator runs the same handler code for every transport, so authentication, tenancy and behaviour are identical, and one contract test runs against all three. WebSocket (`/v1/fleet/ws`): one envelope per text frame, several requests in flight. HTTP+SSE: `POST /v1/fleet/rpc` carries one envelope (a long poll for `WaitRevision`), and `GET /v1/fleet/events` is a server-sent stream of revision changes.
11. **Authentication does not change.** Every request carries the fleet's bearer credential. When certificates are required, the fallback endpoints require a verified client certificate on the connection that names the same fleet (the rule of mutual TLS), and fail closed without one. A proxy that terminates TLS therefore cannot carry certificate-bound fleets; those fleets stay on gRPC with TLS passthrough or on an endpoint that terminates TLS in the coordinator. A trusted forwarded-certificate header is not supported.
12. **What is reused from the conversation gateway, and what is not.** Reused: the shape (WebSocket text frames, an SSE stream with a POST per request, keep-alive and a maximum stream age so that proxies do not hold a stream for ever), the library (`coder/websocket`), the discovery idea and the Postgres bus pattern for revision wake-ups (decision 2). Not reused: the handlers and clients of `protocol/transport`, because they are bound to the conversation server, principal and envelope (`*server.Server`, `server.Principal`, `protocol.Envelope`) and importing them would put the conversation server into the fleet agent. The fleet fallbacks are small and separate (`fleetlink` for the client, `fleetsync` for the server). Extracting one generic binding layer for both protocols is possible later; it would change the conversation gateway and is not part of this decision.
13. **Not routed through the conversation gateway.** The fleet endpoints are served by the control plane's `fleets` role, on its own listener. The conversation gateway is data plane, and fleet sync must not depend on it (ADR 0011 and 0013).

Open: how many concurrent fleet connections one coordinator should carry (the same unmeasured question as ADR 0010), whether `Observe` is carried over WebSocket and HTTP+SSE in the first version (the first version carries `FleetSync` only), and whether the SSE stream replaces the long poll once `Watch` exists.

### Implementation note (2026-11-18): the fallbacks exist

Decisions 9 to 12 are implemented for the four `FleetSync` operations; `Watch` and `Observe` do not exist yet, so they are not carried.

- **Server.** `Coordinator.HTTPHandler` (`fleetsync/http.go`) serves `/v1/fleet/ws`, `/v1/fleet/rpc` and `/v1/fleet/events` and runs the gRPC handlers for every operation. The `fleets` role serves it on `ROBOTELOS_FLEET_HTTP_ADDR` (off by default; TLS is required beyond loopback; HTTP/1.1 only), with the same server certificate and client CA as gRPC. Every request authenticates again, so revoking a credential takes effect at the next request, also on an open WebSocket.
- **Client.** The package `fleetlink` has the envelope, `WebSocketClient`, `SSEClient` (a POST per operation and an event stream for `WaitRevision` that the server keeps alive with comment lines) and `Auto`, which implements the generated client interface and fails over. The fleet agent binary uses it: `ROBOTELOS_FLEET_TRANSPORT` (`auto`, `grpc`, `ws` or `sse`; `auto` when `ROBOTELOS_FLEET_URL` is set) and `ROBOTELOS_FLEET_URL`. It logs a warning when it changes transport.
- **Failover rule.** Only `Unavailable` and `DeadlineExceeded` (a transport that does not work, found by a one-millisecond probe call before first use) move the agent on. A refusal (`Unauthenticated`, `PermissionDenied`) is returned as it is. The agent retries the preferred transport after five minutes.
- **Tests.** One contract test runs against gRPC, WebSocket and HTTP+SSE with the real coordinator and PostgreSQL: snapshot, idle and woken waits, reports, an unknown credential, another fleet's certificate, no certificate, a certificate of another CA. Real agents, with gRPC pointed at an address that accepts and never answers, keep deploying releases into a data database over WebSocket, and over HTTP+SSE when WebSocket is off; an agent moves to WebSocket when gRPC breaks while it runs. In the two-cluster kind journey the prod fleet's agent binary runs over WebSocket. Making the certificate check a no-op on the fallbacks fails the contract test.
- **Not done.** `Observe` and `Watch` over the fallbacks, a measured connection count, and the extraction of one generic binding layer shared with the conversation gateway.

### Implementation note (2026-11-18): slices 1 and 3 exist, with measurements

- **Watch instead of polling (slice 1).** A trigger on `fleet_revisions` sends `<fleet id>:<revision>` in the transaction that bumps a revision. The coordinator holds one `LISTEN` connection for the whole process (`StartNotifications`, started by the `fleets` role) and wakes only the waiting fleet it concerns; a waiting fleet reads its revision on a slow safety interval (15 s) and every poll interval while the listener is down, so a lost notification costs latency and never correctness. `WaitRevision` uses it on every transport. `FleetWatch.Watch` is the same wait as a gRPC stream (with bookmarks); an agent uses it in place of the long poll when its transport has one, and falls back to the long poll otherwise.
- **Observation stream (slice 3).** `FleetObserve.Observe`: hello with an epoch, the state of the world, then changes with rising sequence numbers, heartbeats, acknowledgements. The coordinator keeps the latest state of each object (`fleet_observed_objects`), applies a change only if its sequence is newer in the same epoch, replaces the whole set on a new epoch, ends a superseded stream with `FailedPrecondition`, and hands what it learns to the tables that status and pool status were always read from. The agent sends only changes, deletes what is no longer served, and samples its pools every 2 s instead of 10 s while it has a stream, because a sample costs nothing on the stream.
- **Measured** (load test `TestLoadIdleFleetsPollingAgainstNotifications`, real PostgreSQL, idle fleets, 16 pool connections): the database transactions per second with nothing happening fell from 501 to 0.6 for 100 fleets and from 2,001 to 0.6 for 400 (the polling cost was five a second per fleet and linear in the number of fleets); a change reached 95% of the fleets after 28 ms instead of 108 ms (100 fleets) and 86 ms instead of 279 ms (400 fleets), most of it the reconciler's own dispatch. Pool readiness reached the control plane 15 ms after it happened on the stream and 452 ms with unary reports at proportionally scaled sampling intervals (`TestAnObservationStreamLets...`; at the defaults 2 s instead of 10 s).
- **Not carried over WebSocket and HTTP+SSE:** those transports keep the long poll and the unary reports, which also profit from the notification hub on the server. The state of a fleet is seen by the Platform API through the same tables as before; a view of `fleet_observed_objects` and its `last_seen_at` (staleness) is not yet in the API.

### Rule (2026-11-18, from the kine review): never tail an event table by id

`fleet_events.id` is a `bigserial` written by many fleets at once. A sequence value is drawn before the transaction commits, so rows become visible out of id order: a reader that has seen id 11 can still receive id 10 later. Listing newest first with `id < cursor` (what `ListFleetEvents` does) is safe for a history page. A **tail** (`id > cursor`, resume from the last id seen) would skip the late row for good. kine solves this for its global log with gap detection and filler rows (`docs/architecture/learnings-kine.md`); we do not need that machinery, because decision 1 already says what a stream is for. So:

- the "watch of changes for a UI" (decision 5) is a notification followed by a re-read of the computed sync state, never a tail of `fleet_events`;
- events stay a display and history source: a client that wants new ones asks for the newest page again and de-duplicates by id;
- if a consumer ever needs a lossless ordered feed of events, give it a counter row per scope bumped in the writing transaction (as `fleet_revisions` is) and not a global sequence.

## Consequences

- The coordinator's load follows changes, not fleets, and propagation latency falls from up to a poll interval to a notification.
- The agent transfers each release once, however often the manifest changes.
- The control plane gains a store of observed objects with freshness and an epoch protocol to get right, and a request path that needs routing between replicas.
- The view is only as true as the agent's last report; it always shows how old that is, and a missing fleet is Unknown, not "last known".
- Sync and health are separate answers, so a dashboard can tell "not yet deployed" from "deployed but unhealthy".
- Only small structured status flows upstream. The control plane stores no customer data from clusters.
- CloudEvents is not used here. It stays an option at the outward edge (webhooks, a broker) for control plane events.

## Alternatives considered

- **Event-sourced desired state with deltas as the main path** (the conversation protocol's shape). Rejected as the authority: it needs reducers and gap handling on every agent, a bounded log still forces a full re-snapshot path, revocation needs delivered tombstones filtered per fleet, and it contradicts ADR 0013's PostgreSQL authority. Kept in a small form: a revision cursor, a stream of notifications and a re-list when the cursor is unknown.
- **Keep polling.** Correct and simple; rejected for its load growth with fleet count and its latency. The timer in decision 2 keeps the same safety.
- **A message broker (Kafka, NATS) between control plane and fleets.** Adds an operational dependency and inbound reachability or broker credentials at every fleet. Not needed by the change rate. Revisit only if fleets must be reached through a broker for other reasons.
- **argocd-agent's bidirectional event stream for everything.** Fits its Kubernetes-resource state; we have an immutable-artifact model where a manifest and a digest are simpler and idempotent. We take its idea of the agent-initiated stream and of a resource proxy, restricted as in decision 5.
- **Log streaming, pod inspection or a proxy of the Kubernetes API through the agent** (argocd-agent's resource proxy and terminal). Not wanted, and unsafe on shared pools: they expose every tenant's data and could give a write path. Rejected for now.
- **WebSocket or HTTP/1.1 instead of gRPC streams.** Possible as a fallback for proxies that block HTTP/2; not needed first.

## Open questions and spikes

1. How many fleets does the polling design carry? Measure the coordinator and database load with 100, 1,000 and 5,000 idle simulated fleets before and after slice 1; the acceptance target is propagation p95 under 100 ms and no per-fleet query while idle.
2. Manifest size at 1,000 and 10,000 releases per fleet, and whether a delta is then needed.
3. The observed-object store: the cap on objects per fleet, and the staleness limit after which state is Unknown (it must exceed the agent's reconnect backoff).
4. Revocation latency for an open stream, and the target for the Platform API's sync-state read at a few thousand agents.
5. Whether pool health for account members is a summary per pool or only per release, so that it reveals nothing about other tenants' load.
6. Whether `OutOfSync` needs a grace period, so that the seconds between a deploy and the fleet's report do not show as a defect.

## Not verified

The polling cost is read from the code (`Coordinator.SetPollInterval`, default 200 ms) and was not measured with many fleets. Nothing here was implemented. The behaviour of `LISTEN/NOTIFY` with many channels and of gRPC streams behind the target load balancers is not verified; slices 1 and 3 begin by checking it. The Argo CD comparison of sync and health is taken from its documented model, not from a measurement of this system. argocd-agent's behaviour is taken from its documentation.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** `api/proto/robotelos/fleet/v1/fleet.proto` defines `FleetSync` (`WaitRevision`, `GetSnapshot`, `ReportStatus`, `ReportPools`), `FleetWatch` (`Watch`, server stream) and `FleetObserve` (`Observe`, bidirectional stream). The coordinator is `runtime/controlplane/fleetsync` (`watch.go`, `observe.go`, `notify.go`, `sequenced.go`, `grpc.go`, `gateway.go`); the agent side is `fleet/agent.go`, `fleet/agent_streams.go`, `fleet/observe.go`. The notification migrations are `db/control/migrations/20261118120001_fleet_revision_notify.sql` and `20261118130001_fleet_observation.sql`.
- **Stale paths in the body.** The file `fleetsync/http.go` named in the update of 2026-11-18 and in the first implementation note no longer exists; the update itself says the WebSocket and HTTP+SSE fallbacks were replaced by the grpc-gateway mapping (`gateway.go`). The link to `docs/architecture/learnings-kine.md` in the rule of 2026-11-18 points to a file that is not on this branch (OPEN: restore the file or drop the link; the rule itself stands without it).
- **Not implemented or not measured.** Open questions 1 to 6 above. The sentence "Nothing here was implemented" under "Not verified" is from 2026-11-17 and is superseded by the implementation notes and by this amendment.
- **Used by later decisions.** What a data-plane process cannot serve (an unknown implementation type, a model provider it has not configured, a release schema it does not know) is refused at admission and reported as `Blocked` through fleet sync (requirement R-DYN, ADR 0023). `fleet/agent.go` already reports `Blocked` for a release whose strategy is not wired.


<!-- file: docs/adr/0016-openbao-as-portable-secrets-backend.md -->

# ADR 0016: OpenBao as a portable secrets and key backend

- **Status:** Proposed, 2026-11-17. Raised by a maintainer in a design conversation; not reviewed. It amends, and does not replace, ADR 0005. Numbered 0016 because the branch `claude/robotelos-go-prd-plan-review-c5ae6c` already uses 0008 to 0015; renumber again if that changes.
- **Implemented:** partly (2026-11-25). Built: an OpenBao Transit key backend (`runtime/controlplane/internal/signingkeys/openbao`), so "No Broker or key-provider code exists yet" below is out of date. Tenant credential encryption and secret delivery through OpenBao were not checked. The number 0016 is fixed; the remark about renumbering no longer applies.
- **Date:** 2026-11-17
- **Scope:** Whether and how OpenBao is used for tenant credential encryption, platform secrets, and delivery to the workloads. Not the Broker's policy logic (ADR 0002), not end-user authentication (ADR 0007).
- **Evidence:** `docs/adr/0005-aws-secrets-and-credential-encryption.md` (decisions 1, 2, 3, 6, 8, 11 and "Not chosen"); `docs/adr/0004-retention-erasure-and-gdpr.md` (crypto-shredding); `docs/adr/0007-web-architecture-and-identity.md` (decision 7: API keys and service accounts are issued by Robotelos); `docs/architecture/deployment-units.md` (only `engine` holds effect credentials); `deploy/gateway/k8s/gateway.yaml` (secrets are Kubernetes `Secret` objects today); `AGENTS.md` (dependency licences, interfaces only where they are a real seam). From the branch `claude/robotelos-go-prd-plan-review-c5ae6c` (not merged, read 2026-11-17): `docs/architecture/hybrid-control-plane-prd.md` (§12 to §15, §16 criterion 7), `docs/adr/0013-separate-control-plane-and-data-plane-databases.md` (decisions 4 to 6), `docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md` (decision 6), the review of the hybrid control plane PRD (secrets and effects; not published). OpenBao facts come from [openbao.org](https://openbao.org) (storage and Kubernetes documentation) and are marked *verify* where not tried.
- **Limits of this draft:** Nothing here was run against a live OpenBao. The **reason** for adding OpenBao is not recorded; it is assumed to be portability (on-premises or several clouds), which is the condition ADR 0005 named for revisiting it. DT's own secrets and KMS policy was **not checked** (the Telecontext server was unreachable when this was written). No Broker or key-provider code exists yet, so this ADR adds no code.

## Context

ADR 0005 chose AWS (KMS envelope encryption, Secrets Manager, External Secrets Operator) and listed OpenBao under "Not chosen: revisit if the platform must run on-premises or on several clouds". OpenBao is a community fork of Vault 1.14 under MPL-2.0, hosted by the Linux Foundation's OpenSSF, with a largely Vault-compatible HTTP API. It provides encrypted key/value storage with versions, a Transit engine (encrypt, decrypt and generate data keys without handing the key to the caller), policies, audit devices, Kubernetes and OIDC authentication, and dynamic credentials.

Nothing in the repository depends on AWS yet. ADR 0005 itself puts the key authority behind a "small key-provider interface, defined where it is consumed" (decision 11), so a second implementation is an expected change, not a redesign.

## Decision

1. **OpenBao is an additional backend, not a replacement.** ADR 0005 stays correct for deployments on AWS. A deployment chooses one key provider at start-up; the choice is configuration, and the application code does not branch on it.
2. **Tenant credentials keep the ADR 0005 structure: ciphertext in PostgreSQL, wrapped data keys beside it.** OpenBao's **Transit engine** replaces KMS as the key authority. Tenant credentials are **not** stored in OpenBao's KV engine, because ADR 0004 shredding (delete the wrapped key of an account or conversation) and the row binding of decision 3 are simpler and already specified with ciphertext in our own tables.
3. **Mapping to the key-provider interface** (*verify* every call against the OpenBao version pinned):

   | Key-provider operation | AWS KMS (ADR 0005) | OpenBao Transit |
   |---|---|---|
   | Generate a wrapped data key | `GenerateDataKey` | `POST transit/datakey/plaintext/<key>` |
   | Unwrap | `Decrypt` | `POST transit/decrypt/<key>` |
   | Bind to the row | encryption context (`account_id`, `conversation_id`) | `context` on a key created with `derived=true` |
   | Rotate the key | annual automatic rotation | `transit/keys/<key>/rotate`, then `transit/rewrap` for old wrapped keys |
   | Shred | delete the wrapped key | delete the wrapped key; the Transit key is never deleted (set `deletion_allowed` false) |

   Transit's `context` is an input to key derivation, KMS's encryption context is authenticated data. Both make a ciphertext copied to another row fail, but this must be proven by a test, not assumed.
4. **Access is by plain HTTP to `/v1`, with no import of the OpenBao Go client.** MPL-2.0 is not on the `AGENTS.md` list of allowed dependency licences, so importing `github.com/openbao/openbao/api` would need a recorded licence decision. The adapter needs six calls, so the HTTP client is small. If the maintainers accept MPL-2.0 for the client, this decision can be reversed. The *server* is deployed infrastructure and is not a Go dependency.
5. **Identity: Kubernetes auth for workloads.** The `engine` service account is bound to a policy that allows `datakey`, `decrypt` and `rewrap` on the Robotelos Transit keys only. The `gateway` and the harnesses get no policy (ADR 0005 decision 6). Tokens are short-lived and renewed by the adapter; no static OpenBao token is stored. *Verify* TokenReview permissions and the audience configuration.
6. **Platform secrets (provider keys, Substrate token, database URLs) can come from OpenBao KV v2**, delivered as files by the OpenBao Agent or by External Secrets Operator, following ADR 0005 decision 8. This needs no Go code, because the application already reads `*_FILE` paths and re-reads them. With External Secrets Operator the values land in Kubernetes `Secret` objects and therefore in etcd; Agent-rendered files avoid that. *Verify* which of the two is used.
7. **Keys issued by Robotelos are not stored in OpenBao.** API keys, service accounts and personal access tokens are stored as a salted hash in PostgreSQL, because the plaintext is never read back (ADR 0007 decision 7).
8. **OpenBao's own storage is a separate concern.** Use its PostgreSQL backend or integrated Raft, not the Robotelos application database; at minimum a separate database and role, preferably a separate instance. Unseal material (auto-unseal through a cloud KMS, or a static key) and backup are operations decisions this ADR does not make.
9. **The local development provider stays** (ADR 0005 decision 11) and still refuses to start when the configuration says production.
10. **One conformance suite for all key providers.** Local, AWS KMS and OpenBao run the same tests (round trip, context mismatch fails, rotation and rewrap, shredded key is unrecoverable, cancellation). The OpenBao run uses Testcontainers and the `integration` build tag, so a container engine is required as for the PostgreSQL tests.

11. **Secrets are never reconciled to fleets; only references are.** The hybrid control plane documents already fix this: a release carries secret references only, per-environment values sit outside the digest, promotion never copies secrets, and the sync streams carry no secrets (ADR 0013 decision 4, ADR 0015 decision 6). This ADR keeps that rule and does not add a path for values through the control plane or the Fleet Agent.
12. **A reference is a logical name; the environment binding maps it to a locator that each fleet resolves locally.** The release holds, for example, `secretRef: model-openai-main`. The binding for a fleet and environment says which backend and path that name means there (an AWS Secrets Manager name, an OpenBao path, a mounted file). The fleet's engine resolves it through the key-provider and file-delivery seams (decisions 1 and 6). So every fleet can run its own backend, and one digest still promotes unchanged.
    **The binding is control-plane state, distributed like a pointer.** It is a small versioned object per account, environment and fleet class, with its own monotonic `generation`, audit trail and row level security. The release distributor pushes it into the data database through the same restricted login role as releases and pointers (ADR 0013 decision 5); the data plane applies it only if the generation is higher and reads it locally, so it keeps working when the control plane is down. It holds names and locators only, never values, and stays outside the release digest. It lives in the control plane because promotion must validate the target environment's bindings before approving (hybrid plan M5). This reinstates a minimal `EnvironmentRevision`, which the new PRD had dropped.
13. **Values reach a fleet only through that fleet's own credential intake, on the engine side.** A customer's credential is sent to an intake endpoint in the **engine's trust zone**, authenticated as the tenant, and stored as ciphertext in the fleet's own database (ADR 0005). It is not sent through the `gateway`, which never holds effect credentials (`deployment-units.md`), and not through the control plane or the Fleet Agent. Credentials are entered per environment, because production and development differ. Platform secrets (Substrate token, database URLs) are provisioned by the deployer into the fleet's own backend, outside Robotelos.
14. **A missing or unresolvable secret is a status, not a runtime surprise.** The fleet reports a `SecretUnresolved` condition per release and environment on the observation stream (ADR 0015 decision 4), so a fleet that is `Synced` but cannot resolve a reference is `Degraded` or `Blocked`, never `Ready`. Rotation inside a backend is local and does not change the release; revocation of a credential needs an explicit state with a measured propagation limit, like the pointer revocation in ADR 0013 decision 6.

15. **Roles stay as the hybrid control plane defines them.** The distributor pushes releases, pointers and bindings. The Fleet Agent projects pools and reports status, including `SecretUnresolved`; it never carries, receives or stores a credential. The engine side receives credentials and decrypts them. No role is added for secrets.
16. **A run's secret scope comes from its pinned release, not from the pool.** Shared pools (ADR 0014) and their workers hold no secret authority. The engine's Broker resolves a reference only when (a) the run's pinned release declares it and (b) it belongs to the run's account, per operation, with the value held in memory for a short time and never passed to the harness or actor. The account in the encryption context (ADR 0005 decision 3) makes a wrong-account unwrap fail even if the check has a bug. A harness still makes model and tool calls, but through an **engine-side egress proxy**, not with a provider key. The harness sends the request to the proxy with a per-run credential that identifies the run; the proxy checks the run's account and pinned release (above), adds the provider key, forwards the request and streams the response back. The harness never holds the key, and the proxy is also the place for metering, rate limits and audit. Where a provider can issue short-lived scoped credentials (for example a cloud workload role per run), the engine may hand those out instead; that is a later step and provider-specific. *Verify* streaming and latency through the proxy, and how it fits the model-access layer chosen in the sibling branch's ADR 0009 (not read).
17. **SPIFFE/SPIRE is not adopted now.** The designed fleet identity is mTLS with a certificate bound to the fleet's credential plus a bearer token (`control-plane-poc.md`). SPIRE could later issue those certificates and authenticate workloads to OpenBao, without changing the interfaces above. The DT platform diagram shows no SPIRE.

## Not chosen

- **Encrypting credentials client-side to a fleet-held public key and relaying them through the control plane.** It keeps the control plane blind to plaintext but needs fleet key distribution, rotation and browser-side crypto. Revisit only if decision 13's intake is unreachable (open question 6).
- **Credential intake through the gateway or the Fleet Agent.** Both would break their trust boundaries (decision 15).
- **Replacing AWS in ADR 0005.** Nothing says AWS is dropped. Keeping both costs one more adapter, and the conformance suite keeps them equal.
- **Tenant credentials in OpenBao KV.** Rejected in decision 2.
- **HashiCorp Vault.** Business Source License; conflicts with the Apache-2.0 intent (ADR 0005).
- **The OpenBao Go client.** Deferred to a licence decision (decision 4).
- **Dynamic database credentials now.** OpenBao's database engine could issue short-lived Postgres roles, replacing RDS IAM authentication (ADR 0005 decision 9) off AWS. Not needed until a deployment cannot use RDS IAM; revisit then.

## Consequences

- A cluster to run: high availability, unseal, backup, upgrades. If OpenBao is unreachable or sealed, the engine cannot unwrap data keys, so tenant credentials are unusable until it recovers. The data-key cache (ADR 0005 decision 5) softens short outages only for keys already cached.
- Latency and load on Transit calls follow ADR 0005's cache decision; the TTL spike covers both providers.
- Audit moves from CloudTrail to OpenBao audit devices on this backend; alarms on the engine's key use must exist for both.
- OpenBao's policy model does not enforce tenant isolation for the engine, which reads many tenants under one identity. Tenant checks stay in Robotelos (ADR 0002 Broker, ADR 0007 authorization).

## Spikes before acceptance

1. **Derived-key context:** prove that a data key wrapped for one `account_id` and `conversation_id` cannot be unwrapped for another, and decide how this maps to ADR 0005 decision 3.
2. **Transit key granularity:** one key per environment against one key per account. Keys are cheap in OpenBao, unlike KMS, which may change the answer to ADR 0005 spike 1.
3. **Shredding:** the ADR 0004 spike, repeated with Transit (nothing recoverable from the database, the cache, or a restored backup, with the Transit key present).
4. **Kubernetes auth:** login, token renewal and behaviour when OpenBao fails over.
5. **Delivery:** file rotation of a Substrate token through the Agent and through External Secrets Operator.
6. **Pinned version and licence:** the OpenBao release to support, the licence of its container image and Go client, and whether MPL-2.0 is accepted for either.

## Open questions

1. **Why OpenBao?** The driver (on-premises, several clouds, a Telekom requirement, cost) decides how much of this is worth building and whether AWS or OpenBao is the default.
2. **DT requirements:** whether DT mandates a secrets store, key residency or an approval for key policy (as ADR 0005 open question 4). Not checked here. One input is known: the DT platform diagram supplied by the maintainer (2026-11-17) lists **AWS Secrets Manager** and IAM, IAM Roles Anywhere, T-PAM and CyberArk in its Security Plane, and EKS, RDS and S3 in its Resource Plane. It lists no OpenBao or Vault and does not name KMS or External Secrets Operator. On that platform OpenBao would be a self-operated workload outside the offered services, so ADR 0005 stays the default there and this ADR applies to deployments outside it. *Verify* with the platform team that KMS and External Secrets Operator are available.
3. **Storage backend and unseal:** PostgreSQL or Raft, and which auto-unseal.
4. **Who operates OpenBao:** the platform team, or each deployer?
5. **Go client licence:** accept MPL-2.0 for `openbao/api`, or keep the HTTP client. ADR 0008 (Apache-2.0 for the whole repository) does not decide dependency licences; the allowed list is in `scripts/dependency-licenses.ps1`.
6. **Intake reachability (decision 13):** browsers and CLIs must reach the engine-side intake of each fleet. Confirm that this is acceptable on the DT platform, where inbound paths may be restricted. If not, the sealed-envelope option under "Not chosen" returns.
7. **Binding schema (decision 12):** the exact fields of the environment binding and how a locator is written per backend (AWS name, OpenBao path, file).
8. **Short-lived scoped tokens (decision 16):** when, and for which providers, the engine stops proxying calls and issues them. ADR 0014 was only searched for secret mentions (none) and not read in full.


<!-- file: docs/adr/0017-control-plane-background-work-on-postgres-rows.md -->

# ADR 0017: Control plane background work stays on PostgreSQL rows: no River, no DBOS

- **Status:** Accepted, 2026-11-18. Drafted by an architecture review (not published) that compared River, DBOS, the Kubernetes work queue and the existing reconciler. Built so far: per-event isolation with backoff and parking, a progress deadline, outbox retention (`reconcile`) and the NOTIFY wake-up of the reconciler (`outbox_events` notifies per statement; `Worker.Run` listens and keeps its tick as the backstop; a deployment reached the fleet revision in 22 ms against an hour-long tick).
- **Implemented:** partly (2026-11-25), as the status line above lists. Verified by existence: `runtime/controlplane/internal/reconcile`. "The PRD (§13, §18)" below means `docs/architecture/hybrid-control-plane-prd.md`.
- **Date:** 2026-11-18
- **Scope:** How the control plane runs reconciliation, background jobs and long-lived workflows (promotion with approval, canary steps, rollback). Not the engine's execution model (ADR 0002). Not the Kubernetes operator, which keeps controller-runtime.
- **Depends on:** ADR 0002, 0013, 0015, 0018. `docs/architecture/queues-and-schedulers.md`.
- **Evidence:** shallow-clone source reads of riverqueue/river `1f19003` (v0.51.2) and dbos-inc/dbos-transact-golang `de9ba0c` (v1.9.0), client-go `71f6edb` and controller-runtime `aa5ca99`, with file and line references in the review document. Repository code: `runtime/controlplane/internal/reconcile/reconcile.go`, `deploy/advance.go`, `deploy/deploy.go`, `deploy/promotion.go`.

## Context

The PRD (§13, §18) leaves "River vs a small outbox-driven worker" open. The product owner's initial preference was DBOS for finite jobs and workflows, plus the Kubernetes workqueue for continuous local reconciliation, provided the source review showed this to be simpler.

The control plane already has:

- An outbox written in the same transaction as every desired-state change.
- A level-based reconciler (`Dispatch`, `Settle`, `Progress`) with `SKIP LOCKED`.
- An advisory lock per agent and environment, plus a generation compare-and-set.
- Promotions and canary steps as explicit state machines in rows. Waits are expressed as a due time (`step_started_at` plus pause) or as a state (`awaiting_approval`).

The source review found:

1. **River** offers transactional insert (`InsertTx`) and good retries. Its license is MPL-2.0, which `scripts/dependency-licenses.ps1` refuses. Global and partitioned concurrency appear to be Pro-only. Completion is not fenced by attempt.
2. **DBOS** offers transactional enqueue only when the application's tables live in DBOS's system database. In the open-source edition:
   - It recovers PENDING workflows only for the same executor ID (default `"local"`), with no lease.
   - It pins workflows to the binary's version hash.
   - It holds a waiting workflow (sleep, receive) in memory. Database-backed suspension and automatic version upgrade are Enterprise features.
3. **client-go workqueue** gives correct per-key deduplication in memory and is already used, through controller-runtime, in the operator.
4. The existing reconciler lacks per-item retry, backoff and poison isolation, a dispatcher wake-up, health-gated canary steps and a progress deadline.

## Decision

1. **Background work is rows in the control database, advanced by level-based reconcilers.** A reconciler pass reads current rows, writes its effect and its handled mark in one transaction, and is safe to repeat and to run in several replicas (`SKIP LOCKED`, advisory locks per target, generation compare-and-set).
2. **Long-lived workflows are explicit state machines on the resource they change**, not workflow instances:
   - A promotion is `promotion_requests.state`.
   - A canary is `agent_rollouts.current_step` with `step_started_at`.
   - A wait is a state or a due time that a reconciler scans for. No workflow runs per deployed agent.
   - A reconciler that changes spec does so only along steps a person declared, under the same lock and compare-and-set as the API.
3. **River is not used.** Reason: the license policy, a second job model and schema, and no RLS fit. Revisit only if the license policy changes, with a recorded reason.
4. **DBOS is not used in the control plane.** Reason: the transactional-enqueue constraint, executor ID and version semantics in the open-source edition, and in-memory waits. Revisit for a multi-step workflow with non-database side effects that must not repeat (for example an evaluation run against model providers). That revisit runs on the data database with an explicit `ApplicationVersion` and per-replica `ExecutorID`, in its own ADR.
5. **The client-go workqueue stays inside the operator** (controller-runtime). The platform module does not import it. The fleet agent remains one level-based loop over one snapshot.
6. **A generic `control_jobs` table** (`kind`, `account_id`, `payload`, `run_at`, `status`, `lease_until`, `attempts`, `last_error`), claimed with `SKIP LOCKED`, is added **when the first finite background job is built** (retention, artifact garbage collection). It is not added before. Compile and snapshot stay synchronous and on demand.
7. **Required hardening of the reconciler**, each change test first:
   - (a) Per-item isolation, with capped exponential backoff in `next_attempt_at` and a parked state after N attempts. Count the parked items.
   - (b) A dispatcher wake-up by coalesced post-commit `NOTIFY`, with the tick kept as the backstop.
   - (c) A canary step is due only when its pause has elapsed **and** every expected fleet reports the current generation `Ready`. `Degraded` pauses the rollout with a reason.
   - (d) A canary promotion succeeds only when its rollout completes and is `Ready`.
   - (e) A progress deadline before a revision fails.
   - (f) Retention for processed outbox rows.
8. **Leader election is never a fence.** Any work that needs a single runner holds a lease row with an epoch, which every write checks.

## Consequences

- No new dependency, schema or operational component. Tenant isolation (RLS) and the migration and pgTAP discipline cover every job.
- Robotelos owns its retry and backoff code (about 60 lines) and its tests. The edge cases are the ones listed in decision 7.
- Workflow semantics stay visible as data. The API and the console read the same rows the reconciler acts on.
- If many independent job kinds appear, the `control_jobs` table grows into a small queue. That is the point at which to re-score River or DBOS against it.

## Alternatives considered

| Option | Why not |
|---|---|
| River for control-plane jobs | MPL-2.0. Duplicates the outbox. Pro-only partitioned concurrency |
| DBOS for jobs and workflows | Requires app tables in DBOS's system database for atomic enqueue. Executor ID and version recovery rules. In-memory waits for approvals that last days |
| River for jobs plus DBOS for workflows | Two job models, two schemas, and both sets of costs |
| A workflow per rollout or deployed agent | Must cancel and restart on every spec edit. Contradicts "always read the latest desired state" |

## Tests

These are first, against real PostgreSQL. They are scenarios T3, T4, T7, T8 and T11 of that review:

- A poison outbox event is parked and the others still dispatch.
- A degraded canary step does not advance.
- A canary promotion succeeds only at completion.
- A transient `Degraded` before the deadline does not fail a promotion.
- A reconciler killed mid-pass resumes without a duplicate step.


<!-- file: docs/adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md -->

# ADR 0018: Agent rollouts and promotions as desired-state resources

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-18; the direction (desired state over commands, one way to do each thing, a small CLI) is the project owner's.
- **Implemented:** partly. The `AgentRollout` and `Promotion` resources, the canary and blue/green mechanism (decision 16, slices 1 to 4), preview versions (decision 17) and stored permissions with the environment policy (decision 18) are built; decision 13 is reserved and not built, and parts of 18 are not built. See "Amendments" at the end.
- **Date:** 2026-11-18
- **Scope:** How a user says "this agent should run this version in this environment", and "this release should move to the next environment", in the Control API and the CLI. It does not decide any rollout strategy beyond `immediate`.
- **Depends on:** ADR 0013, 0014, 0015 and `api/proto/robotelos/controlplane/v1/platform.proto`.
- **Evidence:** the current `Deployments` and `Promotions` services and the `robotelos deploy`, `promote` and `deployment ...` commands; `robotelos agent apply -f`, which already treats an agent as a file; the Argo Rollouts documentation (Rollout spec, AnalysisTemplate and AnalysisRun, traffic management, the kubectl plugin), and the Kargo source (`akuity/kargo`, Apache-2.0, commit a307dec of 2026-11-16: `api/v1alpha1` types and the core-concept, freight, verification and promotion-window guides), all read on 2026-11-18. Ideas only; no Kargo code is copied.

## Context

Today a user changes what runs by calling a command: `deploy <agent> <version> --env dev`, `promote <agent> <version> --from dev --to prod`, `deployment rollback`, `deployment revoke`. Each command takes its own flags (`--expected-generation`, `--expected-target-generation`, `--comment`) and the server records the call as a *deployment* or *promotion* row.

This has three problems.

1. **The flags do not scale.** The next needs are known: a canary share, pauses, a list of gates, a progress deadline, what makes a rollout abort. Each becomes another flag on a command that already takes eight, and a different way of spelling the same thing in the console, the REST API and CI.
2. **There is no object to point at.** "What should `support` run in `prod`?" is answered by the newest row in a history. A deployment is a verb in the past tense, so it cannot be diffed, kept in Git, reviewed, applied twice with the same result, or watched for status.
3. **The words overlap.** Users cannot tell *deploy* from *deployment* and *promote* from *promotion*, because one name stands for both the action and the record.

Argo Rollouts solves the same problem inside a cluster. A single `Rollout` object carries the desired version and the strategy (canary steps such as `setWeight`, `pause`, `analysis`; or blue-green with pre- and post-promotion analysis). Its status reports the phase and why it is paused. Reusable checks are separate resources (`AnalysisTemplate`, an `AnalysisRun` per use). Old ReplicaSets are the history, and the CLI (`get`, `promote`, `abort`, `retry`, `undo`) edits or reads that object. New capability arrived as new fields on the object, not as new commands. We take the pattern, not the feature set.

## Decision

1. **Desired state is a resource, and the CLI has one way to change it.** The interface for putting a version into an environment is an object with a `spec` (what we want) and a `status` (what is true), applied with `robotelos apply -f`. Once the resources exist, the CLI loses `deploy`, `promote`, `deployment rollback`, `deployment revoke` and the other commands that only edit a spec (owner decision, 2026-11-18: several ways to do the same thing is confusing). What remains is small and uniform: `apply`, `get`, `delete`, and the decisions that cannot be a spec edit (decision 3). See decision 14.

2. **`AgentRollout` is a resource per agent and environment.** `AgentRollout` `support/prod` exists once. It is named after Argo Rollouts' `Rollout` because it plays the same part: the desired version, later a strategy, and the progress of getting there. Its spec is the desired state; the rows we now call deployments become its **revisions** (history), each with the generation it produced.

   ```yaml
   apiVersion: robotelos.io/v1
   kind: AgentRollout
   metadata:
     account: acme
     agent: support
     environment: prod
   spec:
     version: 7                 # the immutable agent version to run
     paused: false              # stop applying further changes; the current version keeps running
     strategy:
       type: immediate          # the only type in this ADR; the field is reserved for later types
     revisionHistoryLimit: 20
   status:
     observedGeneration: 12
     phase: Ready               # Accepted, Progressing, Distributed, Applied, Ready, Degraded
     conditions: []             # type, status, reason, message, lastTransitionTime
     currentVersion: 7
     previousVersion: 6
   ```

   `metadata.generation` increases on every change to `spec`. `status.observedGeneration` is what the fleets last reported. The two are never merged: *distributed* is not *applied* and *applied* is not *ready*, as today.

3. **A promotion is a record the system derives from applying a rollout; it is not authored.** Users write one kind to change what runs, the `AgentRollout`, in every environment. What happens next depends on the target environment's **promotion policy**, which is data:
   - **No gate** (the default for `dev` and `stg`): the apply takes effect at once, as a new generation.
   - **Gated** (the default for `prod`): the apply does **not** change the rollout. The server creates a `Promotion`, returns the rollout unchanged with `status.pendingPromotion` set, and the CLI prints `agentrollout/support/prod generation 3 unchanged; promotion/<id> awaiting approval`. When the promotion is approved, the rollout gets its new generation; if it is rejected or cancelled, nothing changes.
   - **Records, not edits.** A `Promotion` is an immutable statement of what was asked and what it relied on (`agent`, `version`, the digest, the requester, the evidence that satisfied the policy) with a status that follows today's states (`awaiting_approval`, `approved`, `applying`, `succeeded`, `failed`, `rejected`, `cancelled`). It is read with `get promotion(s)` and decided with `approve`, `reject` and `cancel`; it is not an `apply` kind. The `RequestPromotion` RPC stays for API clients and creates the same record.
   - **One pending promotion per agent and environment.** Applying the same version again returns the pending one. Applying a different version **supersedes** it: the earlier promotion becomes `cancelled` with the reason "superseded", because the latest declared intent wins.
   - **The policy lives on the `Environment`, not in the rollout file** (`Environment.spec.promotion`: whether approval is needed, which upstream environment's passing `Evaluation` counts as evidence (default: the previous enabled environment), who may approve). Only maintainers and owners may edit it. The reason is Kargo's: it keeps auto-promotion a project-level setting because anyone able to edit a stage but not to promote would otherwise grant themselves the right. A developer who may apply rollouts must not be able to switch the gate off by editing the file.
   - **Who may do what.** A developer may apply a production rollout, which only *requests* a change. Approving needs the approver role, as today. A request and its approval are recorded with who, when and why. Whether a maintainer may approve their own request is a policy field (default: no).
   - **A decision is not an edit of any spec.** It is written by a different principal than the requester, so it stays a verb on the promotion, recorded in the audit trail.
   - There is one path to a gated environment and it passes through a promotion, so direct writes of `spec.version` on a gated `prod` never take effect on their own.

4. **Rollback, abort and retry are edits and status, not new commands with new parameters.**
   - *Rollback* is setting `spec.version` to a version in the revision history. There is no separate command.
   - *Pause* is `spec.paused`. *Revoke* is `spec.revoked: true` (nothing is served; the version stays in the spec). Amended 2026-12-04 (issue #62): it was `spec.version: null`; see the amendment "Revoke is explicit" below.
   - A rollout that failed or stalled is reported in `status` (phase and conditions with a reason). Nothing about it is a spec field, so re-applying the same file is always safe and a no-op if nothing changed.

5. **Concurrency uses the resource's own version, not a per-command flag.** `--expected-generation` and `--expected-target-generation` become the standard precondition: an apply or update that carries the `generation` (or an entity tag) it was based on is refused with `Aborted` if the resource moved. A plain `apply -f` without it is last write wins on the spec and is recorded as such.

6. **Reusable checks are separate resources later, and evidence stays as it is.** Argo's split of `AnalysisTemplate` (how to measure) from `AnalysisRun` (one result) is the right shape for Robotelos gates, but this ADR does not build it. The existing `Evaluation` record (`eval record`) remains the evidence a promotion policy can require. A later ADR may add a `Gate` template that produces evaluations automatically.

7. **Strategy is reserved here and designed in decision 16.** `spec.strategy.type` accepts `immediate` only until decision 16 is built.

8. **Naming: a promotion changes what an environment should run; the `AgentRollout` is that environment's desired state and how far the fleets have got.** Kargo draws the same line: a *promotion* changes the desired state of a stage, and making the actual state match is left to a GitOps agent. In Robotelos the fleet agent plays that role. We adopt the split, and we retire *deployment* as a user-facing noun, because it is the word users confuse with *deploy*:
   - **A promotion** is what applying a rollout to a gated environment creates (decision 3). There is no *source* field to write: the policy names the upstream environment whose evidence counts, and the promotion records which one satisfied it.
   - **AgentRollout** is the resource that holds the result and its progress (`status.phase`, per-fleet observation, revisions). It is read, not issued: `robotelos rollout status`, `rollout history`, `rollout rollback`, `rollout resume`, `rollout revoke`. (Corrected 2026-12-04 to match the code: the CLI reads with `get rollout|revisions` and acts with `apply`, `advance rollout`, `approve`, `reject`, `cancel`, `can-i`, plus `revoke rollout AGENT ENVIRONMENT [--generation N]`, the verb over `spec.revoked`; see decision 14.)
   - There is no `deploy` or `promote` command in the CLI (decision 14). Every environment is changed by `robotelos apply -f` with a rollout file; a gated environment answers with the promotion that now awaits approval.
   - The `Deployments` service and the REST routes stay for existing API clients (decision 9); the CLI does not keep them. The word *deployment* then appears only in those compatibility names.
   - Argo Rollouts uses *promote* for "continue past a pause". Robotelos's meaning is "change what an environment runs". The docs say so, and a rollout leaves `paused` by applying it with `paused: false`.
   - **Why not make `Promotion` the resource that holds the state.** A promotion is an event: there are many per environment over time, each immutable once decided, each with its own requester, approver and outcome. State is one object per agent and environment that changes by generation. Merging them would make either the history unreadable or the state unstable. Kargo keeps them apart too: `Promotion` is the event and `Stage` holds the current freight and history.
   - **Why `AgentRollout` and not `AgentDeployment`.** It follows Argo Rollouts, whose `Rollout` carries the version and the strategy. It leaves no *deploy* / *deployment* pair to confuse. It does not collide with the Kubernetes `Deployment` kind. `AgentDeployment` would have kept the confusing noun. The choice changes names only.

9. **Compatibility.** The existing RPCs (`DeployAgentVersion`, `RollbackDeployment`, `RequestPromotion`, ...) and their REST routes stay and are implemented on top of the resources, so no client breaks. `RevokeDeployment` and its route `POST ...environments/{env}:revoke` are **removed** (2026-12-04, issue #62: greenfield, no compatibility); `RevokeAgentRollout` (`POST .../rollout:revoke`) replaces them. New RPCs: `ApplyAgentRollout`, `GetAgentRollout`, `ListAgentRollouts`, `ListAgentRolloutRevisions`, `ApplyEnvironment`, `RevokeAgentRollout`. The CLI no longer maps each RPC to a command (decision 14); its test instead checks that every resource kind can be applied, got and deleted, and that nothing else changes desired state.

10. **Fleet sync is unchanged.** The fleet snapshot is derived from the resources as it is derived from the rows today (ADR 0015). Nothing in a cluster is touched by this ADR.

11. **Verification is recorded per release and environment, and gates the next one** (Kargo: `verifiedIn`). After a promotion reaches Ready, the environment is *verifying* until the evidence the policy requires has been recorded. A release that is verified in `dev` becomes available to promote to `stg`; one that failed is not. Today's `Evaluation` records are the evidence. Two additions from Kargo: a **soak time** (a release must have been Ready in the upstream environment for a minimum time) and **one promotion at a time per environment**: a second promotion queues until the first has settled, instead of being refused with `Aborted`. The generation precondition of decision 5 stays for edits to the spec.
12. **A verification override skips evidence and soak time, and nothing else.** For a hotfix, an approver may override the evidence and soak requirement for one version in one environment: the promotion is created with the override recorded (who, why), and still needs the approval the policy asks for. The release must still exist. This is Kargo's "manual approval" rule, renamed here because in Robotelos *approval* means a person's decision on a promotion, and Kargo's means "skip verification". It keeps a hotfix path from becoming a second, unaudited path.
13. **Reserved, not built:** *auto-promotion* (a policy that promotes a newly verified release to the next environment), *promotion windows* (freeze and allow periods), *fan-out across fleets* with `maxConcurrent` and `maxFailures` (an environment served by many fleets is rolled out in batches and stops on too many failures; Kargo does this for its targets), and *auto-rollback* to the last verified release on a failed verification. Each is an additive field on the environment policy or the promotion. Kargo ships auto-rollback only in its paid edition, which tells us it is the hardest of the four to get right.

14. **The CLI is small and uniform.** After this ADR the commands that change or read desired state are:
   - `robotelos apply -f FILE` creates or updates any resource (`Agent`, `AgentVersion`, `AgentRollout`, `Evaluation`, `Environment`, later `Fleet` and `RuntimePool`); it prints what changed, or that nothing did. `Promotion` is not an apply kind.
   - `robotelos get KIND [NAME]` reads one resource or a list, with `-o json|yaml` and `-w` to watch status until it settles; `robotelos delete KIND NAME` removes one where deletion exists (no rollout deletion exists yet; it is designed in [design-delete-rollout.md](../architecture/design-delete-rollout.md)).
   - `robotelos approve promotion ID` and `robotelos reject promotion ID` record a decision by a person other than the requester (decision 3). `robotelos cancel promotion ID` withdraws one.
   - `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]` stops serving by setting `spec.revoked: true` on the current spec, as a pause command would set `spec.paused` (2026-12-04, issue #62). It is the verb over a spec field, not a second way to carry other state. `robotelos delete rollout` is designed in [design-delete-rollout.md](../architecture/design-delete-rollout.md) and is not part of this ADR.
   - Evidence is recorded by applying an `Evaluation` resource, not by `eval record`.
   - The account, login, `dev` and `db migrate` commands are unrelated and stay.
   Built so far (2026-11-18, including decision 3: applying a production rollout derives the promotion; the `Promotion` apply kind is gone; the policy is still the service's default gate, not yet the `Environment` data): `apply` for `Agent`, `AgentVersion`, `AgentRollout`, `Evaluation` and `Environment`; `get` for agents, drafts, versions (with their release), environments, rollouts, revisions and promotions; `approve`, `reject` and `cancel`. `Fleet` and `RuntimePool` are not resources yet, so `fleet ...` and `pool ...` keep their verbs until they are. Removed as soon as the resource commands exist: `deploy`, `promote`, `deployment status|history|rollback|revoke` (revoke returns in 2026-12-04 as `revoke rollout`, see decision 14), `eval record`, `promotion show|list`, `agent version create` and `agent release show` (read through `get`), `env enable|disable` (an `Environment` resource), and the `fleet` and `pool` verbs (the `Fleet` and `RuntimePool` resources). No aliases: this is a proof of concept, and two spellings of one action are what we are removing. Existing scripts must move to `apply`; the REST and gRPC API are unchanged.

15. **Labels and annotations on every resource; label selectors on lists; no field selectors.**
   - `metadata.labels` and `metadata.annotations` are string maps on every resource kind, stored as `jsonb` columns with a GIN index on labels. Keys and values follow the Kubernetes rules (a key is an optional DNS prefix and a name of at most 63 characters; a value at most 63 characters), because users already know them. Annotations are not queryable and are limited to 256 KiB in total.
   - Applying a file **replaces** the labels and annotations with what the file says; it does not merge. This keeps a file the whole truth.
   - **A change of metadata is not a change of spec.** It does not raise `generation`, create a revision, write an outbox event or change a fleet snapshot. It is audited.
   - A list (`get KIND -l SELECTOR`, `labelSelector` on the list RPCs) takes the Kubernetes selector grammar: `a=b`, `a==b`, `a!=b`, `a in (x,y)`, `a notin (x,y)`, `a` and `!a`, joined by commas. The numeric `>` and `<` forms are refused.
   - **The selector is evaluated in PostgreSQL, not in Go.** A small internal package parses it (with `k8s.io/apimachinery/pkg/labels`, so the grammar is not re-implemented) and translates the requirements into parameterised SQL on the `jsonb` column. Filtering after the query would break paging and counts. Row-level security still applies, so a selector only ever sees the caller's account.
   - **Safety.** Keys and values travel only as query arguments; the SQL text is built from fixed fragments and depends on the operators, never on user text. The only interpolated name, the column, must be a plain identifier. The condition is a parenthesised conjunction with no OR, so it can only narrow what the transaction may already read. It knows nothing about accounts: a list runs it inside `core.InTx` as `robotelos_app`, so row-level security bounds it, and a list is never run as `robotelos_control` with a user-supplied selector. Size limits: 2 KiB of text, 16 requirements, 50 values per set, 64 labels per resource.
   - **Field selectors are not offered.** A list takes typed filters of its own (environment, state, agent) where they are useful.
   - `k8s.io/apimachinery` is imported by that one package only; no other package in the platform module sees a Kubernetes type.
16. **Canary and blue/green are one mechanism: a stable release plus an optional candidate with a share and a match. Not a feature-flag product.** Status: slices 1 to 4 built. The slices, the tests and the open decisions are in [the implementation plan](../architecture/canary-and-blue-green-plan.md).
   - **What exists.** The data database holds one pointer per account, agent and environment (`serving_releases`: the release a conversation uses, with a forward-only generation). The earlier version (`apps/agent-runtime`) solves the same problem with a feature-flag service: an OpenFeature provider (Flagsmith) evaluates an `agent_routing` flag for a targeting key and returns a *variant key*; a table maps `(agent, environment, variant_key)` to an agent version; and each thread's first decision is stored in a thread-assignment table, so a thread keeps its version. The admin UI manages variants and assignments. The part worth keeping is the **sticky assignment** and the **variant to version map**. The part to leave out is the external flag service with its targeting rules, segments and UI.
   - **The data plane** (`serving_releases` gains four columns, all or none: `candidate_release_id`, `candidate_digest`, `candidate_percent` (0 to 100) and `candidate_match` (a label selector, possibly empty); a check says the candidate differs from the stable release, and the existing forward-only trigger covers the whole row, so stable and candidate always change together and atomically). A release is chosen **once, when a conversation starts**: the candidate if the conversation's match holds *and* a stable hash of its id falls within `candidate_percent`, otherwise the stable release. The chosen release id and `variant` (`stable` or `candidate`) are stored on the conversation, so a conversation never changes version mid-way (a conversation is durable, which a pod is not). Compiled releases are immutable and never removed while a conversation pins them, so a rollback does not break running conversations. Whether a rolled-back, still-running conversation moves to the stable release at its next turn is a policy field (`pinned: keep` or `drain`), default `keep`.
   - **Canary** is `percent: 5`, then 25, 50, 100. **Blue/green** is the same row with `percent: 100` and a `match` that selects test traffic (for example the `team=qa` claim of the user's token; the share applies within the match): the candidate (green) is exercised by test conversations only, and the flip is applying the new version as the stable one (a single generation change). The previous release stays in `compiled_releases`, so going back is one apply. There is no separate blue/green machinery.
   - **Targeting without a rules engine.** `candidate_match` reuses the label selector of decision 15, evaluated by the data plane in memory (`labels.Selector.Matches`) against **attributes the server knows and a client cannot choose**: the account, the channel, the caller class and labels set by the account on the conversation at creation by an authenticated caller. A client-supplied header is never a targeting input, so an end user cannot opt in or out of a canary. There are no per-user rules, no segments, no schedules.
   - **The control plane.** `spec.strategy` becomes `immediate` (today), `canary` (`steps: [{percent: 5}, {pause: 10m}, {percent: 25}, ...]`, optional `match`) or `blueGreen` (`match`, `autoPromote: false`). The spec stays constant while a rollout progresses, as in Argo Rollouts; a controller advances `status.currentStep` and **publishes the effective split** (stable, candidate, percent, match) to the fleet snapshot, with its own sequence number that feeds the pointer's forward-only generation. A new `spec.version` while one is in progress replaces the candidate (latest intent wins); `spec.paused` freezes the step; applying the stable version again is an abort, and the candidate share goes to zero in one step. A step's `pause` waits for the clock or for a person (`robotelos apply` with the next step released); automatic promotion needs a gate, and the gate is the evidence of decision 11 (evaluations and, later, error and quality rates per variant).
   - **Observation.** Every conversation, turn and metric carries the release digest and variant, so stable and candidate can be compared. The fleet reports the pointer's generation as now; the status gains the per-variant conversation counts when the data plane reports them.
   - **Pluggable decision.** The data plane asks one small interface, `Select(ctx, conversation) (release, variant)`, whose default is the percentage-and-match rule above. A deployment that already runs a flag service could provide an OpenFeature-backed implementation of the same interface. We do not build, host or manage flags.
   - **Not in scope:** user-facing flag management, per-user targeting, experiments with statistical analysis, and a traffic split between more than two releases.
17. **A draft is tested on dev as a preview version, which can never be promoted.** Status: built (2026-11-18).
   - **Why not test the draft itself, or in `dev` unmarked.** `dev` is the first step of the promotion path, and what runs there is the evidence production relies on. An unnumbered, moving draft would make that evidence meaningless. The earlier version keeps a `draft` environment apart from `dev` for this reason. The first design here was the same (a fourth environment that follows the draft). It was replaced because it needed changes to the environment catalog, the data database constraints, the fleet snapshot and the release tables, and a preview version reuses all of them.
   - **What a preview is.** A numbered, immutable version with status `preview` and its own release, built from the draft by `AgentVersion` with `spec.preview: true` (the API's `CreateAgentVersionRequest.preview`). It takes the next version number, never becomes the agent's current version, and is returned again while the draft is unchanged. If the draft has not changed since a *published* version, that version is returned: it is already testable.
   - **Where it runs.** In `dev` only. Applying it to `stg` or `prod`, deploying it, rolling it back there, or requesting a promotion of it is refused with a precondition failure that says it is a preview. A published version cannot use a preview as a sub-agent.
   - **The way to production.** Publishing after a preview makes a new published version. If the draft is unchanged, its release is byte for byte the one that was tested (the same digest, so what was tested is what ships), but evidence is per version: the published version must run in dev and be evaluated itself before a promotion is accepted.
   - **Cost.** Previews take version numbers (gaps in the published sequence) and stay in the history; a retention rule for old previews is not built. The permission to build one is `agents.update`.
18. **Permissions are fine-grained and stored in Postgres; approval is a policy of the environment. Not OPA, for now.** Status: built, except per-account customisation of the role table (2026-11-18).
   - **What the earlier version has** (`apps/web/supabase/migrations`): the same five roles, an `app_permissions` enum of dotted names (`agents.deploy`, `deployments.manage`, `environments.manage`, `approvals.review`, `agents.read` ...), a `role_permissions` table that maps roles to permissions, and a `has_permission(user, account, permission)` function. The mapping is seeded once for the whole installation; I found no per-account customisation of it. API access from outside goes through gateway-issued tokens and an *exposure binding* that fixes the account, never a claim in the token.
   - **Built.** The three fixed levels in the code are gone. Every operation asks for a permission by name, and a role holds it when `role_permissions` says so (`core.Require`; the table already existed for `invites.manage`). The seeds reproduce the old behaviour: every role reads (`agents.read`, `deployments.read`, `promotions.read`); owners, maintainers and developers author (`agents.create`, `agents.update`, `versions.publish`, `agents.deploy`, `evaluations.record`, `promotions.request`); owners and maintainers review and administer (`promotions.review`, `deployments.manage`, `environments.manage`). `promotions.review` covers approving and rejecting, and is not called `approvals.review` because the earlier version uses that name for approving a tool call in a running conversation. A refusal names the role and the permission. Changing the table changes the answer at once (tested). A requester still cannot approve their own promotion. `ListPermissions` (REST `GET /api/v1/accounts/{id}/permissions`) and `robotelos can-i [PERMISSION]` let a person ask before trying.
   - **The environment policy is built.** `environments` carries `promotion_requires_evaluation`, `promotion_requires_approval`, `promotion_approver_roles` and `promotion_min_approvals`; production is gated by default (an evaluation, one approval from an owner or maintainer) and the others are not. `SetPromotionPolicy` (REST `PUT .../environments/{env}/promotion-policy`, `robotelos apply` of an `Environment` with `spec.promotion`) needs `environments.manage` and is audited; saving the stored policy again creates no version and no audit entry. A role must hold `promotions.review` **and** be named by the environment to approve or reject; several approvals must come from different people and one rejection ends a waiting promotion. A promotion that waits is decided under the policy as it stands when it is decided.
   - **Not built.** Account owners granting permissions to roles in their own account (`account_role_permissions`, row-level security by account, audited), and an API to edit `role_permissions`. Today the table is changed by whoever operates the database.
   - **OPA.** Not now. The question is one decision per call (may this user approve this promotion in this account), the data it needs is already in the database, account owners must change it themselves, and each added service is something to run, secure and test. If a customer later needs central, attribute-based policy across products, the service calls one `Authorizer` interface (user, account, permission, resource attributes), whose default is the Postgres check and whose alternative implementation could ask OPA.

## Comparison with Kargo (revisited after decision 3)

| | Kargo | This ADR |
|---|---|---|
| **State and event** | `Stage` holds the current freight and history; `Promotion` is the event | `AgentRollout` holds the state and revisions; `Promotion` is the event |
| **Who writes a promotion** | A user (`kargo promote`) or the system: auto-promotion creates `Promotion` resources when a policy allows | The system, when a rollout apply meets a gated environment. Kargo's auto-promotion is the precedent for a derived promotion |
| **Where the policy lives** | Project-level (`ProjectConfig`), not on the `Stage`, so that someone who can edit a stage cannot enable auto-promotion for themselves | On the `Environment`, editable only by maintainers and owners, never in the rollout file. Same reason |
| **Who may promote** | Kubernetes RBAC: the permission to create a `Promotion` | Roles: a developer requests, an approver decides |
| **Human approval of a promotion** | Not in the open-source edition. A `wait-for-approval` step (minimum approvals, approvers by claim or role) exists only on the Akuity Platform. Kargo's `approve` means "skip verification" | Built in: awaiting approval, approve, reject, with the decision audited. Kargo's `minApprovals` and claim- or role-based approvers are the natural next fields |
| **Verification** | `AnalysisRun` after a promotion; verified freight may go downstream; soak time | Evaluation evidence from the upstream environment; soak time reserved (decision 11) |
| **What moves** | Freight, a bundle of artifacts | One agent version; a bundle is an open question |
| **Promotion mechanics** | A configurable pipeline of steps (git, helm, Argo CD, ...) | None: the promotion only moves the desired version and the fleet pulls it |
| **Rollout across clusters** | Targets with `maxConcurrent` and `maxFailures` | Reserved (decision 13) |

What we take: derived promotions, policy outside the authored resource, per-environment gates, soak time. What we leave: the step pipeline, which exists because Kargo has to write to Git and call other systems, and Robotelos does not.

## Alternatives considered

- **Keep commands and add flags.** Cheapest now; each new need adds a flag, and nothing is declarative. Rejected for the reasons in the context.
- **Only a file format for the command's arguments** (a `deploy.yaml` read by `robotelos deploy`). It fixes the flag count but gives the server no object, no status and no history to watch. Rejected.
- **Two authored kinds, `AgentRollout` and `Promotion`.** What the first version of this ADR proposed. It is correct but makes users author two things for one intent ("production should run version 3"). Replaced by decision 3: one authored kind, with the promotion derived.
- **One resource with a pending slot in its spec** (`spec.version` plus a proposed version awaiting approval). It puts workflow state in the spec and makes approval a write to a spec by a second person, which breaks "spec is the owner's intent, status is the system's report". The derived record keeps both clean.
- **Keep `deploy` and `promote` as shortcuts next to `apply`.** Cheaper for users who know the old commands, but it is the second way to do one thing, and each shortcut needs its own flags and tests. Rejected by the owner.
- **Use Argo Rollouts itself.** It manages pods and traffic inside one cluster. Robotelos's unit is an agent version that points at a shared runtime pool (ADR 0014); a new version changes no Kubernetes object. A pool could still become a Rollout when its image changes, which is independent of this decision.

## Consequences

- One object answers "what should run where" and can be reviewed, stored in Git, applied twice and watched. The console's Management view reads the same objects.
- The API grows one authored kind, a read-only record and an environment policy. The old RPCs stay, so there are two ways to do the same thing for a while.
- Revision history needs a limit and a retention rule, because every rollout revision keeps a record.
- The distinction between `generation` (desired) and `observedGeneration` (reported) becomes visible to users, which is what the synced or out-of-date view of ADR 0015 needs anyway.
- Policy on `prod` moves from a code path to data, so it must be tested as data: who may edit, who may approve, what happens when the policy changes while a promotion is awaiting approval.

## Tests (first, against real PostgreSQL)

(Decision 16 will add its own: the split is stable per conversation and close to the percentage over many conversations; a match that no client input can satisfy; the candidate and stable pointer never disagree; a rollback leaves running conversations on their release.)

1. Applying the same `AgentRollout` twice produces one generation, not two.
2. A stale `generation` is refused with `Aborted`, and the stored spec is unchanged.
3. Applying a `prod` rollout under the default policy changes nothing and returns a pending promotion; approving it creates exactly one generation; rejecting or cancelling it creates none. Applying the same version again returns the same promotion; applying another version supersedes it.
3a. With a policy that has no gate, a `prod` apply takes effect at once. A developer cannot edit the policy; a maintainer can. A change of policy while a promotion awaits approval has a defined result.
3b. The evidence rule: a version without a passing `Evaluation` in the policy's upstream environment produces no promotion and a precondition failure that says what is missing.
4. A rollback by editing `spec.version` to a history version produces the same fleet snapshot as `RollbackDeployment` does today.
5. Each existing RPC still returns what it returned before (contract tests), now served from the resources.
6. `status` never reports Ready before a fleet's observation says so (extends the existing convergence tests); a partitioned fleet shows `Progressing` or `OutOfSync` per ADR 0015 and recovers.
7. A policy change while a promotion is awaiting approval has a defined, tested outcome.
8. Every resource kind has exactly the CLI verbs `apply`, `get` and `delete` (plus the decision verbs below), and no other command edits a spec.
9. A release not verified in `dev` cannot be promoted to `stg`; a soak time that has not elapsed blocks it; a manual approval lifts the verification and soak requirement and is recorded with its reason.
10. Two promotions to one environment run one after the other, in order, and neither is lost.

11. For every selector form, the rows PostgreSQL returns are exactly the rows `labels.Selector.Matches` accepts, for arbitrary label sets (a differential test against the library, with a fuzz test that no accepted selector produces SQL with a wrong number of parameters).
12. Hostile selectors and columns (quotes, comments, `OR`, semicolons, placeholders, oversized input) are refused or stay data; the SQL contains only known tokens for any accepted selector (fuzzed); and against a table with row-level security, no selector returns another account's row and the table survives. Every list that takes a selector repeats the cross-account test against its real table.
13. A label or annotation change leaves `generation`, the revision list, the outbox and the fleet revision unchanged, and is audited.

## Open questions

- Whether the console and the docs keep the word *deployment* anywhere once the CLI no longer has it (decision 8 retires it as a noun).
- Whether a promotion may carry a *set* of agents that must move together (Kargo's freight is a bundle of artifacts). The compiled release of one agent is already a content-addressed unit; bundles are not needed until an agent and its sub-agents must be promoted atomically.
- Whether `Environment` becomes a resource per account (needed for the promotion policy) or the policy lives in account settings.
- Whether approval comments and the evidence list belong in the promotion's spec or in its status.
- How long revisions are kept, and whether an old version that a revision references can ever be deleted.
- The shape of a canary for conversations (decision 7), which needs its own ADR.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** Services `AgentRollouts` (`ApplyAgentRollout`, `GetAgentRollout`, `AdvanceAgentRollout`, `ListAgentRolloutRevisions`) and `Promotions` (`RequestPromotion`, `GetPromotion`, `ListPromotions`, `ApprovePromotion`, `RejectPromotion`, `CancelPromotion`) in `api/proto/robotelos/controlplane/v1/platform.proto`. Migrations of the control chain: `20261118190000_rollout_strategy.sql`, `20261118200000_rollout_progress.sql`, `20261118210000_rollout_table_names.sql`, `20261118170000_promotion_policy.sql`, `20261118290000_promotion_states.sql`, `20261118160000_preview_versions.sql`, `20261118150001_permissions.sql`. On the data plane the stable and candidate pointers and the per-conversation pin are in `releasestore` and `runtime/dataplane/internal/split/router.go` (`db/data/migrations/20261118190000_release_candidate.sql`, `20261118200000_conversation_releases.sql`).
- **Not implemented.** Decision 13 (auto-promotion, promotion windows, fan-out across fleets), as the decision itself says. Of decision 18: per-account customisation of the role table and an API to edit `role_permissions`. The status sentence of each decision in the body (dated 2026-11-18) remains the detailed record; it was not re-verified line by line.
- **Added by later decisions, recorded elsewhere.** A release pins its execution strategy (`goal_task` or `react`, ADR 0020); a release whose strategy the data plane cannot run is `Blocked`, not served. A rollout, a changed canary share, a promotion and a rollback take effect for new conversations without a restart of the gateway or the engine (requirement R-DYN, ADR 0023). Whether a pinned sub-agent must itself be deployed in the environment is open (ADR 0023, open point).
- **Open details that stay open:** every item under "Open questions" above.

### 2026-11-26: declarative files for every authored resource

Agreed by the owner. TARGET, not built. It widens decisions 14 and 9; the design, its points (DO1 to DO24, mostly decided) and the slices are in [the authoring contract, section 5.5](../architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) and the MA-DECL stories of [the task list](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

- **Added kinds.** `Model`, `Prompt`, `Skill`, `McpServer`, `McpServerBinding`; later `Persona`, `MockUser`, `Channel`.
- **Added verbs.** `diff` and `init KIND`, next to `apply`, `get` (with `-o yaml` that re-applies unchanged) and `delete`.
- **References.** `spec` holds the author's intent as written; the server resolves each dependency reference and records the result in `status`. Applying again a reference without a version moves it to the newest version; with a version it stays. "Re-applies unchanged" therefore means no change when the newest versions equal the resolved ones. This does not change `spec.version` of an `AgentRollout`, which is always required and always a number (amended 2026-12-04: omitting it no longer stops serving; see "Revoke is explicit").
- **Removed commands.** The per-type `create` and `update` commands, each only once its apply kind exists. `set-credential`, `sync-tools`, tool call, test run, `approve`, `reject` and the rollout commands stay verbs.
- **Unchanged.** The API stays typed per-resource services; the existing create and update RPCs stay. For CLI parity an apply kind counts as the way for Create and Update.
- **Decided later on 2026-11-26.** Names are immutable and `agent update` goes; a reference to an archived resource fails on every agent write (running rollouts unaffected); where someone changed a resource in the UI, the applied file wins (decision 5), `diff` shows it and apply reports what it overwrote. Changed bindings roll out on the connection instead (ADR 0032, design open).
- **Also decided on 2026-11-26.** `AgentVersion` is renamed to `AgentRelease` on every visible surface before the new kinds (tables may stay); `AgentVersion` and `Evaluation` are read-only in round-trip; apply reports who wrote the overwritten state, when and through which surface; the existing `metadata.generation` input precondition stays and `get` writes `generation` only into `status`; a pending approval shows the requested `spec.version` plus `status`, and applying again creates no second request.
- **The rename, decided on 2026-11-26.** One message `AgentRelease` merges today's `AgentVersion` and the `AgentRelease` wrapper (DO22). The rename is a clean break with no old names in API, MCP, CLI or UI (DO23); this is an exception to "existing RPCs stay" above and to decision 9.

### 2026-12-04: Revoke is explicit (issue #62)

Decided by the owner; the design is [design-delete-rollout.md](../architecture/design-delete-rollout.md), section 4. It replaces "revoke is `spec.version: null`" (decision 4) and the removal of the revoke command (decision 1) as follows. Earlier text above is left as written.

- `AgentRolloutSpec` has `revoked` (bool, default false), like Argo Rollouts' `spec.paused` (its `pause` command patches `spec.paused`; abort is status). `spec.version` is required in every apply; without it the apply is `INVALID_ARGUMENT` ("spec.version is required").
- `revoked: true` stops serving: state `REVOKED`, generation +1. The rollout keeps its stable version in the spec, so `get -o yaml | apply` is round trip safe, and `status.state` shows `REVOKED`. `revoked: false`, or applying a new version, serves again.
- A revoke takes no strategy, steps or pause. The version must be the stored stable one. In production a revoke is never a promotion. It does not cancel a pending promotion: if that promotion is approved later it applies a version and serves again (known gap, not solved here).
- The verb over the field is `RevokeAgentRollout` (`POST .../rollout:revoke`), the CLI command `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]`, the MCP tool `revoke_agent_rollout` and a Stop button in the UI. The old `RevokeDeployment` RPC and its route are removed (greenfield, no compatibility).
- Status: the backend (field, apply rules, RPC) is built; the CLI verb, the MCP tool and the UI button are part of the same change.


<!-- file: docs/adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md -->

# ADR 0019: Capabilities as control-plane resources and the release capability list (goal_task only)

- **Status:** Accepted, 2026-11-25. The project owner accepted decision 1 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 ("make capabilities control-plane resources resolved into the release") and, in the consolidation of the same day, decision O8 (the release scope is a list of capability ids now, the resource later) and O2 (capabilities belong to the `goal_task` strategy only). **Amended in the fix round of 2026-11-25** by owner decision O14: stage 2 is planned work with an earlier priority, and its first implementation type is `mcp` (decision 3a); decision 8 is reworded so that it does not govern `react` tools.
- **Implemented:** no. Stage 1 and stage 2 below are both TARGET. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Where the capability catalog of the `goal_task` strategy comes from, how a release limits it, and what a capability resource is. Not the planner's use of the catalog (ADR 0027), not the `react` strategy's tools (ADR 0020, ADR 0024), not Wasm (ADR 0022).
- **Depends on:** ADR 0013 (compiled release), ADR 0018 (rollouts), ADR 0020 (two strategies).
- **Supersedes:** ADR-MA-004 ("Release-scoped typed capability catalog in PostgreSQL") and ADR-X2 of the study. It keeps their direction and drops two things: the "typed graph stored under PostgreSQL authority", and the provider and policy shared with ReAct.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/dataplane/capabilities/registry.go`, `runtime/dataplane/capabilities/platform/catalog.go`, `runtime/dataplane/engine_role.go` (`catalogAndProviders`, `allowAll`), `runtime/dataplane/engine/types.go` (`Config.Catalog`, `Config.Policy`, `Config.Providers`), `runtime/dataplane/planning/taskplanner/plan.go` (`CapabilityDef`, `PortType`, `Pins`), `runtime/controlplane/releases/compile.go`, `db/control/migrations/`; study sections 1.2 (F1, F8), 4.2 and 7; report D cards D2 and N1. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

The capability catalog is Go code (VERIFIED): `capabilities.Registry()` builds it from three literals, the platform capabilities come from `platform/catalog.go`, and `catalogAndProviders` wires the providers from environment variables. There is one catalog per engine process. `engine.Config.Providers` is a map "by capability id". The policy is `allowAll{}`: every account may use every capability. No table in `db/control/migrations` describes a capability, no proto defines one, and the compiled release (`schemaVersion` 4) has the keys `agent`, `model`, `instructions`, `skills`, `tools`, `subAgents` and `settings`; the only `capabilities` key in it is the feature list of the model.

Two consequences follow. A goal agent of an account sees every capability of the process, so a narrow agent pays for a selection call over capabilities it should not have (report D, D2). And nobody can publish a capability without a change to the Robotelos core (study, headline 1).

`ROBOTELOS-AGENT-CURRENT-STATE.md` described "a semantic capability graph stored in PostgreSQL". No migration creates one. The typed-port graph is computed per planning call from the contracts (ADR 0027).

## Decision

1. **Capabilities are the `goal_task` strategy's vocabulary.** A release of a `react` agent carries no capability list and a `react` run never reads the capability catalog (ADR 0020).

2. **Stage 1 (now): the release names capability ids.** A release of a `goal_task` agent carries a list of capability ids. Before selection and planning the engine intersects the process catalog with that list; an id the process does not know is refused at admission with a named reason and reported as `Blocked` (requirement R-DYN, ADR 0023). The list in force is frozen with the planning Operation, as the catalog is frozen today, so a run does not change its scope when a rollout moves. The contracts stay in Go in this stage.

3. **Stage 2 (planned, next after stage 1): `Capability` is a control-plane resource.** It is versioned like every other dependency of an agent, applied through the same resource path as `Agent` and `AgentRollout` (ADR 0018), and an agent version pins capability **version ids**. The resource has two parts:
   - the **contract**: what `taskplanner.CapabilityDef` holds today (id, version, description, input schema in the planner profile, outputs, outcome, kind, retry safety, approval, typed ports);
   - the **implementation**: one of `native`, `mcp`, `http`, `agent`, and later `wasm`, with what that type needs. The study calls this part "binding"; the resource key is `implementation`, because "binding" already names the link between two plan steps (ADR 0027).

3a. **The first implementation type of stage 2 is `mcp`: a capability implemented by an MCP tool (O14).** The capability's implementation names a pinned MCP tool of a registered server. The MCP server is connected once: the MCP server resource and its deployment binding, the serving connection row, the secret resolver, the client library and the runner that performs the call are shared with the `react` strategy (ADR 0020 decision 9, ADR 0024 decisions 6 and 7). Nothing above that layer is shared: the capability is an entry of the goal path's catalog with its own contract (outcome and outputs declared by its owner), its own provider key and its own policy question (ADR 0020 decision 10). `react` addresses the same tool directly through `tools[]`. With this increment both strategies can act on the same MCP server and so on the same mock (ADR 0028 decision 8).

4. **Resolution happens at release compile, not at run time.** In stage 2 `releases.Compile` writes `capabilities[]` with contract and implementation into the release text, as it writes `tools[]` today. A run pins the release and so its catalog. Parts that differ per environment (address, secret reference) travel as deployment connections, outside the digest (ADR 0013 decision 4).

5. **The compiler checks what an implementation type can keep.** An author cannot declare a property the technology does not have: a `mcp` implementation is retry-safe only for a read-only tool; a pure `wasm` implementation is a query without credentials; a `native` id must exist in the engine build.

6. **No stored graph.** The catalog is a list of contracts. Adjacency over typed ports is derived from it when a plan is made. Nothing writes or reads a graph table.

7. **A capability's description is tenant-authored text once customers publish capabilities.** It goes into planner prompts, so it stays scoped to that tenant's releases and never enters a catalog another account reads (study F8).

8. **Per-account execution policy is data, not `allowAll`.** Which capabilities, and which implementation types and limits of capabilities, an account may use is a control-plane setting the engine enforces together with the per-capability limits. This policy answers questions of the goal path only. Whether an account may call MCP tools in a `react` run is a separate question with its own answer; allowing the implementation type `mcp` for capabilities does not allow `react` tools, and the reverse (ADR 0020 decision 10). Not designed here (open point 3).

## Alternatives considered

- **Catalog in code (today).** It works for the capabilities Robotelos ships. It blocks release scope and customer-published capabilities; that is the reason for the decision (study, headline 1; report D, D2).
- **Discovery at run time, per invocation.** Rejected in ADR-MA-004 and again in the study: a run would not be reproducible, and a rollout could change what a pinned conversation may do.
- **A capability graph or ontology stored in PostgreSQL now.** Rejected (report D, N1): adjacency is computed in two short loops per call over 31 capabilities; the benefit that matters is release scope, which needs a list. No measurement shows a cost that a stored graph would remove.
- **Wait for stage 2 and build no list.** Rejected by the owner (O8): the list gives release scope without the resource, its store and its API.
- **One provider and one policy check per implementation type, shared by `goal_task` and `react`** (study section 10, ReAct plan S-b). Superseded by ADR 0020: the two strategies stay separate so that they can be compared. What stays shared after owner decision O14 is the connection layer below the providers (decision 3a), not a registration, a catalog entry or a policy answer.

## Consequences

- Stage 1 is small: one field in the release settings and in `engine.Agent`, one filter before selection. It needs a release schema decision (open point 1).
- A `goal_task` agent with twenty or fewer capabilities in its release plans in one call instead of two (the selection threshold of ADR 0027). The effect on success with small models is not measured.
- Stage 2 changes the release schema, adds a resource with store, API, CLI kind and MCP tool, and changes how the engine finds a provider for a capability that is not compiled in. Until then no customer can publish a capability.
- Stage 2 is no longer "later": it has tasks (below) and comes before any Wasm work and before the comparison of the two strategies on an MCP server. Its `mcp` increment depends on the connection layer that the `react` slices build first (serving connections, secret resolver, the invoking runner).
- The same MCP tool can be described twice: as a tool of a `react` release and, in stage 2, as the implementation of a capability. That is intended (ADR 0020). The capability needs an owner-declared outcome and outputs, which an MCP tool definition does not carry (`taskplanner` refuses a capability without them).

## Verification

- Stage 1: an integration test that an agent whose release omits a capability group neither sees it in a planning prompt nor runs it ("an agent without the group never sees or runs its capabilities", `DESIGN-HTP-METHODS.md` H5); a test that a release naming an unknown id is `Blocked`; a test that a run keeps its frozen list across a rollout. Metric: selection calls per run by agent (ADR 0028).
- Stage 2, `mcp` increment: one scenario in which a `goal_task` capability and a `react` tool reach the same tool of the same MCP mock through one connection row and one secret reference, with two different Operation capability values in the ledger and two different policy questions asked; a test that refusing the one policy question does not refuse the other.
- Stage 2: the scenario "publish and use without a core change" (study 8.3, scenario 1): apply a `Capability`, publish an agent version, roll out, a plan uses it, the engine binary is unchanged; and "tenant isolation" (scenario 10).

## Stage 2 tasks to plan (for the plans to reference; not implemented here)

| Id | Task | Depends on |
|---|---|---|
| S2-1 | `Capability` resource: proto, store with row level security, Control API, CLI kind, MCP tool; an agent version pins capability version ids | Open point 1 (where the list lives), stage 1 |
| S2-2 | `releases.Compile` writes `capabilities[]` with contract and implementation; schema bump; the compile checks of decision 5 | S2-1 |
| S2-3 | The engine builds a run's catalog from the pinned release instead of the process registry; an unknown implementation type is `Blocked` | S2-2 |
| S2-4 | The mapping from an MCP tool definition to a capability contract (kind, retry safety, approval; owner-declared outcome and outputs) | Open point 4 |
| S2-5 | Goal-path provider for the implementation type `mcp` over the shared connection layer, under a goal-path provider key and with the goal path's policy question | S2-3, S2-4; the connection layer of ADR 0024 decisions 6 and 7 |
| S2-6 | The shared-mock scenario and the separation tests named under Verification | S2-5; the `react` tool path |
| S2-7 | Per-account execution policy as data (decision 8) | Open point 3 |

The order S2-1 to S2-6 is the `mcp` increment. Implementation types `http`, `agent` and `wasm` follow it and are not planned here.

## Open points

1. **Where the stage 1 list lives in the release** (a key of `settings`, or a top-level key and schema 5), and how an agent version states it in the Control API and the manifest. OPEN QUESTION; recommendation: a top-level key with a schema bump, so that stage 2 extends the same key from ids to full entries.
2. **Default when an agent names no capability.** OPEN QUESTION; recommendation: an empty list means no capabilities, and existing releases of an earlier schema keep the whole process catalog, as they run today.
3. Per-account execution policy (decision 8).
4. How an MCP tool becomes the implementation of a capability: the mapping of read-only to kind and retry safety, of `needsApproval` to the approval flag, and who declares the outcome (report D section 4, finding for T2). It is task S2-4 below and must be answered before the `mcp` increment is built.
5. Whether a developer sandbox release may allow the full catalog (`DESIGN-HTP-METHODS.md` question 5).


<!-- file: docs/adr/0019-personal-profile-avatars.md -->

# ADR 0019: Personal profile avatars

- **Status:** Accepted, 2026-11-26
- **Scope:** How signed-in users set a profile picture on the personal workspace.

## Context

The Control API exposes `picture_url` on personal accounts (`UpdatePersonalAccount`). Robotelos has no object store for user-uploaded blobs. earlier version used Supabase Storage for avatar files.

The control-plane `accounts` table has the column `picture_url VARCHAR(1000)` on `accounts` (see `docs/architecture/account-identity.md`). Postgres never held image bytes—only a URL string.

### Reference: the earlier version's `account_image`

| Piece | earlier version behavior |
|-------|----------------|
| **Postgres** | `public.accounts.picture_url` updated after upload; no avatar table or `bytea` column. |
| **Storage** | Public Supabase bucket `account_image` (`storage.buckets` / `storage.objects`; schema `16-storage.sql`). |
| **Object key** | Personal account id (same as user id): upload path = UUID, `upsert: true`. |
| **Client flow** | Upload to storage → `getPublicUrl` + optional `?v=` cache buster → `UPDATE accounts SET picture_url = …` (Supabase client + RLS). |
| **Signup** | `kit.setup_new_user` may seed `picture_url` from OAuth `raw_user_meta_data.avatar_url`. |
| **Team accounts** | Same column on team rows; storage RLS allows objects keyed by account UUID when the member has `settings.manage`. |

Migrated rows keep working while `picture_url` remains a reachable HTTPS URL (typical earlier version values are Supabase public object URLs). Replacing Supabase Storage is a **blob rehost or user re-upload** problem, not a schema migration.

## Decision

1. **Ship external HTTPS URLs only** in the UI and API (`picture_url`, max 1000 characters). Users may clear the field with an empty string.
2. **Do not** add multipart upload, S3, or a dedicated avatar RPC until product chooses a storage backend and documents it in a follow-up ADR.
3. **Optional later:** sync `picture_url` from the OIDC `picture` claim on login (parity with earlier version `avatar_url` seeding), or hosted storage behind a new upload endpoint. A future upload slice should still write only `accounts.picture_url` (object key = account UUID, same contract as `account_image`).

## Consequences

- Self-hosters rely on Gravatar, corporate CDNs, or other HTTPS URLs.
- No new infrastructure in this slice; OpenAPI and SDK carry `pictureUrl` only.

<!-- file: docs/adr/0020-delete-personal-account.md -->

# ADR 0020: Self-service delete personal account

- **Status:** Accepted, 2026-11-26
- **Scope:** Preconditions and ordering when a signed-in user deletes their Robotelos identity via `DeletePersonalAccount`.

## Context

Robotelos stores users in `robotelos_users` with OIDC linkage in `robotelos_external_identities`. Team workspaces have owners. Some control-plane rows reference `owner_user_id` with `ON DELETE RESTRICT`. Credentials and email live in the IdP (Keycloak). ADR 0007: Robotelos does not store passwords.

## Decision

1. **Confirmation:** `confirm_email` on the RPC must match the session user's email (case-insensitive). No OTP until Robotelos sends mail itself.
2. **Block delete** while the user is **owner of any team (non-personal) account**. They must transfer ownership or delete those projects first (`FailedPrecondition`).
3. **Block delete** while **control-plane resources** still reference the user as `owner_user_id` with `ON DELETE RESTRICT` (for example agents, prompts, skills). Message guides the user to remove or transfer them.
4. **Order of operations:** validate → `DELETE FROM robotelos_users` under RLS (CASCADE removes personal account, memberships, external identities) → remove the user in Keycloak when an admin adapter is configured (subjects collected before delete). If external identities exist and no adapter is configured, the operation fails with `FailedPrecondition`. Non-configured issuer rows are skipped for Keycloak delete. Session revocation after delete uses `POST /auth/logout` in the UI; server-side session index is a follow-up.
5. **Not** the same as platform `DeleteAccount` (team slug confirm, admin actor).

## Consequences

- Keycloak admin client needs `manage-users` (or equivalent) in environments that enforce IdP deletion.
- Integration tests use users without blocking resources; contract tests avoid deleting the shared fixture user.

<!-- file: docs/adr/0020-two-execution-strategies-goal-task-and-react.md -->

# ADR 0020: Two execution strategies, `goal_task` and `react`: separate and comparable

- **Status:** Accepted, 2026-11-25. Decision O2 of the project owner in the architecture consolidation, together with the owner's answers Q0 to Q13 to the ReAct plan of the same day. The strategy field itself was decided on 2026-11-22 (ADR-MA-003). **Amended in the fix round of 2026-11-25:** owner decision O14 (the connection layer is shared, catalog and policy are not; decision 9) and the architect's decision on the engine's seams (decision 10, review finding M12); open points 2 and 3 are answered.
- **Implemented:** partly. The strategy field, its default, its pin in the release and the refusal of `react` on the data plane are built. The `react` runtime is not built (ADR 0021, ADR 0024). The separation rules of decision 3 are TARGET for everything that does not exist yet. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Which execution strategies an agent can have, what each one may see and use, what they share, and how a release pins the choice. Not the mechanics of the `react` loop on the ledger (ADR 0021, ADR 0024), not the planner (ADR 0027), not the capability resource (ADR 0019).
- **Depends on:** ADR 0002 (the engine owns progression), ADR 0009 (Genkit for model access), ADR 0013 (the release is the configuration).
- **Supersedes:** ADR-MA-003 (carried, with the refusal rule reworded). In `REACT-STRATEGY-PLAN.md`: decision S-b ("keyed by its binding type, shared with the goal path"), the last sentence of section 3.10 ("one check for the binding type, shared with the goal path later") and the seam of track T2 for ReAct. In `EXECUTION-INFRASTRUCTURE-STUDY.md`: the last paragraph of section 10 ("share one provider and one policy check") and the part of ADR-X2 that keys one provider by binding type for both paths. In report D section 4: item 1 ("both meet at one policy check").
- **Evidence:** read on 2026-11-25, nothing executed: `api/proto/robotelos/controlplane/v1/platform.proto` (`AgentStrategy`, `strategy`, `max_steps`, `execution_type`), `db/control/migrations/20261121123000_agent_execution_strategy.sql`, `runtime/controlplane/agents/agents.go` (strategy validation and default), `runtime/controlplane/releases/compile.go` (`SchemaVersion = 4`, strategy in `settings`), `fleet/types.go` (`ReleaseStrategy`), `fleet/agent.go`, `runtime/dataplane/internal/split/router.go`, `runtime/dataplane/internal/configprovider/provider.go`. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

Robotelos has one built execution path: a Goal Manager, a Task Planner and a Behavior Tree over semantic capabilities (`goal_task`). The owner wants a second one that most developers already know: a model loop with Skills and MCP tools (`react`), ported from the TypeScript runtime of the earlier version.

The first plan for it shared machinery between the two: a tool Operation "keyed by its binding type (`mcp`), shared with the goal path", and one policy check per binding type for both. That sharing would have made an MCP tool of a ReAct agent and a capability of a goal agent the same catalog entry behind the same provider. The owner decided against it: the two strategies exist so that they can be **compared on the same tasks**, and a comparison needs two things that stay what they are.

What is built (VERIFIED): the Control API accepts `goal_task` or `react`; an omitted strategy is stored as `goal_task`; the compiler writes the effective strategy into the release settings; `fleet.ReleaseStrategy` reads it and treats releases of earlier schemas as `goal_task`. Three places refuse a `react` release today: the fleet agent reports it `Blocked` ("is not wired for execution", stable and candidate), the split router refuses it, and `configprovider` refuses it at admission.

## Decision

1. **Two strategies, one scalar field.** `strategy` is `goal_task` or `react`. There is no strategy object and no per-strategy contract version; parameters live in the existing spec fields (`max_steps`, named keys of `runtime_behavior`). An omitted strategy resolves to `goal_task` when the draft is stored, and the immutable release pins the effective choice. Releases of schemas 1 to 3 pinned none; they keep running as `goal_task`, and their artifacts and digests are never rewritten.

2. **What each strategy is.**

   | | `goal_task` | `react` |
   |---|---|---|
   | Who decides the next step | Code: the plan, lowered to a Behavior Tree, evaluated over committed Operations | The model, one step at a time, inside a bounded loop the engine owns |
   | What the model is shown | An index of semantic capabilities, then the contracts of the chosen ones (ADR 0027) | The Skills and the MCP tools of the pinned release |
   | Vocabulary | Semantic capabilities with typed ports; Goals, Tasks | Skills (instruction text that may narrow the tools of a run) and tools |
   | Comes from | The capability catalog, limited by the release list (ADR 0019) | `skills[]` and `tools[]` of the release |
   | Text to the person | Narrated from facts and checked | The model's answer verbatim; stop messages narrated |

3. **They are separate.** A `react` run never sees semantic capabilities, the capability catalog, typed ports or the port graph. A `goal_task` run never sees the release's `tools[]` as tools and runs no tool loop. Neither falls through into the other: a goal plan that cannot be made does not become a tool loop, and a ReAct run gets no planner, derivation or tree. No provider registration, policy decision or catalog entry is shared between them. A capability of the goal path may be implemented by an MCP tool through its own implementation entry (ADR 0019 decision 3a); that does not make the tool a `react` tool. What may be shared below the strategies is listed in decision 9.

4. **They are comparable.** Both run on the same engine and the same Operation ledger, under the same fencing, `UNKNOWN` rule, approval obligations, release pinning, tenant isolation and telemetry rules. Both can be given the same task, the same model and the same sandbox effects, and are measured by the same protocol (ADR 0028). What is shared is the platform under the strategy, not the strategy's vocabulary.

5. **The strategy of a run is data on the run.** It is read from the admitted release and written on the run's request by the submitter; nothing infers it from a capability name, an agent name or a prompt.

6. **A strategy the data plane cannot run is refused at admission**, with a named reason, and the release is reported `Blocked` through fleet sync. It is never discovered in the middle of a run. `react` is refused in this way until its runtime exists; the refusal is lifted gate by gate as the runtime is built. A gate is lifted only when the process behind it can run a `react` release end to end; the fleet agent's gate, which makes a rollout report as active, is the last.

7. **`max_steps`: default 10, cap 50** (owner's answer Q6 and consolidation default B-Q6), applied in one place at admission. At the limit the model gets one last step without tools.

8. **`execution_type: state_machine` is a setting carried over from the TypeScript product with no meaning in the Go runtime.** Such an agent chooses no strategy and runs as `goal_task`; an explicit strategy next to `state_machine` is invalid (built).

9. **The connection layer is shared (owner decision O14).** An MCP server is connected once. Shared by both strategies: the MCP server resource and its deployment binding in the control plane; the serving connection row and the secret reference on the data plane (ADR 0024 decision 6); the secret resolver (ADR 0024 decision 7); the transport library `runtime/controlplane/mcpclient` with its egress policy and limits; and the runner that performs one call for a given server pin, tool, arguments and deadline. `react` addresses a tool directly (`tools[]`); `goal_task` addresses a capability whose implementation points to the same tool (ADR 0019 decision 3a). Each strategy keeps its own catalog, its own provider key and its own policy check ("which tools may this agent use", "which capabilities may this agent use"). What is shared is transport and credentials, not the registration.

10. **The engine's provider map and policy interface are platform seams, used with disjoint keys and separate questions (architect's decision, review finding M12).** `engine.Config.Providers` (one map from an Operation's capability value to a provider) and `engine.Config.Policy` (one interface, `Authorize(account, key)`) belong to the engine, the platform under the strategies, not to the goal path, although the interface is declared in `taskplanner` today. No second field is added for the executor. The separation of decision 3 is kept by the keys:
    - *`react` keys are a reserved, closed set:* `model.step`, `mcp`, `skill.fetch`, `conversation.say`, `conversation.ask_approval` (ADR 0024 decision 2). The `react` policy question is asked with the key `mcp` and means "may this account call MCP tools in a `react` run".
    - *Goal-path keys are capability ids,* and for a capability that is not compiled in (ADR 0019 stage 2) a key in a namespace reserved for the goal path that is never the bare name of an implementation type. The registry refuses a capability whose id is a reserved `react` key. The goal path's policy questions are asked with capability ids and with keys of that namespace.
    - *One answer never serves both.* A policy implementation answers the `react` key and the goal-path keys independently (ADR 0019 decision 8). A provider registered under a `react` key is never looked up for a goal-path Operation, and the reverse.

## Alternatives considered

- **One universal loop.** Rejected in ADR-MA-003: the two behaviours could not be reviewed or compared, and progression would be the model's on every path.
- **Strategy inferred from the agent name or the prompt, or named after a framework.** Rejected in ADR-MA-003: the choice must be explicit and typed to be reviewable.
- **One provider and one policy check per binding type, shared by both strategies** (ReAct plan S-b, study section 10). Rejected by the owner (O2). Its merit was one implementation of the MCP call path; its cost is that the two strategies stop being independent, so a difference measured between them could come from the shared layer. Owner decision O14 keeps that merit below the providers (decision 9) and the independence above them.
- **A second policy field and a second provider map on the engine for the step executor.** Not chosen (decision 10): it would add two fields with one user each, and the separation that matters, that no key and no answer is shared, is a property of the keys and is tested there. Its merit would have been a separation the type system shows.
- **A tagged union with a configuration object per strategy and independently versioned strategy contracts** (`ROBOTELOS-AGENT-SDK-DESIGN.md` section 5). Not chosen (B-Q2): the enum and the existing fields are built, and no second version of a strategy exists that a version would distinguish.
- **A Go interface `Strategy`.** Not added: there is one producer of step requests today (ADR 0021).

## Consequences

- Two catalogs, two gates, two validators stay two: the planner's restricted input-schema profile for capabilities, full JSON Schema for tool arguments. The same MCP tool may be described twice, once per strategy.
- Mechanisms that are useful to both are built as platform rules and applied on each side: a bounded retry of `UNKNOWN` read-only calls, structured answers to approvals, the pin check at dispatch.
- The rule that no natural-language text is hard-coded in code (owner decision O12) is a TARGET rule for both strategies with three known deviations in the code: the ordinal word list in `runtime/dataplane/goalagent/bind.go`, the fixed sentences of `Fallback` and `StoppedFallback` in `runtime/dataplane/narrator/narrator.go` (the stop reports of a `react` run go through the same reporter), and the labels in `protocol/server/approvals.go`. The owner decided their removal (O12-fix): a structured answer of the model (an index among the offered options) in place of the word list; a fact code delivered by the server and localised by the client when the narrator model cannot write; codes with client-side localisation for the approval labels. Until that is built, "narrated" in the table of decision 2 includes those fixed sentences; do not extend them.
- The word Skill has one meaning: versioned instruction text that may narrow a run's tools (owner decision O4). It is a `react` concept. Skill content does not become planner guidance without a decision.
- Whether the gap between a small and a large model is smaller under `goal_task` than under `react` is a hypothesis to be measured (report C, hypothesis T9), not a result. The literature gives no clear prediction.
- Existing documents that describe the shared provider are corrected by their owners; the plan's slices that build the seam for the goal path are dropped.

## Verification

- Built: `TestAdmissionRefusesReActUntilItsRuntimeIsWired` (`runtime/dataplane/internal/configprovider/provider_test.go`); `fleet/release_strategy_test.go`.
- To add with the `react` runtime: a test that the request of a `react` model step contains no capability id and no contract text; a test that a `goal_task` planning prompt contains no tool of the release's `tools[]`; an architecture test (`internal/architecture`) that the `react` packages do not import `planning/taskplanner` or `capabilities`, and that `taskplanner` does not import them; the shared connection layer of decision 9 sits in packages that import neither side. For decision 10: a test that the registry refuses a capability id equal to a reserved `react` key, and a test with a policy that refuses the `react` key and allows a capability (and the reverse).
- Comparison: the same task set on both strategies with one model and the statistics of ADR 0028.

## Open points

1. `max_steps` has a third value in the code: the proto comment and the column default say 20 (`platform.proto`, `db/control/migrations/20261117100001_control_plane_resources.sql`). Decision 7 stands; changing the comment and the default is an implementation task.
2. ~~Whether both strategies may use the same transport library for MCP calls.~~ Answered by owner decision O14 (decision 9): yes, and not only the library. Shared: the MCP server resource and binding, the serving connection rows, the secret resolver, `runtime/controlplane/mcpclient`, and the invoking runner. Not shared: catalog, provider key, policy check.
3. ~~The provider key of a goal-path capability with an `mcp` implementation.~~ Answered by decision 10: a key in a goal-path namespace, never the bare type name and never a reserved `react` key. The exact spelling of that namespace is fixed with ADR 0019 task S2-5.
4. Refusing `state_machine` for new agents once no draft uses it (B-Q8) is not decided.
5. Where the policy interface is declared. It is `taskplanner.Policy` today, which names a platform seam after one strategy. Moving the declaration to the engine is a code change with no behaviour; not scheduled.


<!-- file: docs/adr/0021-in-process-step-executor-and-the-harness-message-set.md -->

# ADR 0021: The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`)

- **Status:** Accepted, 2026-11-25. The project owner's answers Q1 and Q2 to the ReAct plan, decision S-a, and decisions 12 and 14 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12, all of 2026-11-25.
- **Implemented:** no. `runtime/dataplane/steps`, `runtime/dataplane/react` and the executor files do not exist. One model step with returned tool requests exists (`(*Models).RequestTools`) and has no production caller. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Who owns the loop of the `react` strategy, in which form a strategy asks the engine for its next action, and how that form relates to the Harness contract of ADR 0002. Not the mapping of each message onto Operations (ADR 0024), not sandboxed agent code (ADR 0022).
- **Depends on:** ADR 0001 (Harness), ADR 0002 (engine-owned progression, the message set), ADR 0009 (Genkit for model access), ADR 0020.
- **Supersedes:** the "manual tool requests" decision of ADR-MA-005 is carried here; its title's "compare ADK before framework adoption" is closed (no ADK). The `Strategy` Go interface of `ROBOTELOS-AGENT-SDK-DESIGN.md` section 5 is not built.
- **Evidence:** read on 2026-11-25, nothing executed: `api/proto/robotelos/harness/v1/harness.proto` (`Start`, `Inspect`), `harness/internal/runtime.go`, `runtime/dataplane/models/tools.go` (`RequestTools`), `runtime/dataplane/engine/engine.go` (`step`, the claim, the lease); `REACT-STRATEGY-PLAN.md` sections 1, 3.1 to 3.4; study sections 1.2 (F3, F5), 4.4, 10. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

ADR 0002 says the Harness contract is one bidirectional stream on which a harness sends `Invoke`, `Model`, `Emit` and `Yield`, and the engine answers each from the ledger. That stream is not built: the proto has two unary calls, and the harness runtime keeps receipts and epochs in memory (a prototype, as ADR 0001 says).

The `react` strategy needs a loop: ask the model, run the tools it asks for, ask again, answer. Four descriptions of who drives such a loop were in the documents at once (report A, finding B6): the unary proto, the stream of ADR 0002, a Go `Strategy` interface, and a step executor. This ADR fixes one.

## Decision

1. **The engine owns the loop.** Genkit performs one model step and returns the model's tool requests; it never executes a tool and never continues by itself (ADR 0009). No ADK, no Genkit agent loop, no framework session.

2. **A strategy is a pure decision over committed state.** Given a view of the run's ledger and the release's settings it returns the next request. It does no I/O, holds no state between calls and reads no clock. After a crash the same ledger gives the same request.

3. **The requests are the harness message set of ADR 0002, as Go values**: `Model` (ask the model), `Invoke` (run a tool), `Emit` (say something to the person), `Yield` (wait for a person), plus bookkeeping values for "advance an unfinished Operation", "stop" and "done". They live in a package of their own that knows no strategy (`runtime/dataplane/steps`, TARGET), because the executor must not know ReAct.

4. **An in-process step executor in the engine turns each request into Operations**, with the engine's existing decide, insert, dispatch and record path. It is entered from `Engine.step` by one branch on the run's strategy (ADR 0020 decision 5). A run of the goal path does not pass through it.

5. **The remote harness is a later transport of the same executor.** When agent code runs outside the engine (a sandbox, ADR 0022), it produces the same message values over a stream, and the executor treats them as it treats the in-process ones. Nothing in the first `react` slices depends on the stream.

6. **No Go interface named "strategy".** There is one producer of step requests today. An interface is added when the second producer exists (the remote harness), at that seam.

7. **Terminology.** The box the owner's picture calls "Agent Harness" is the **Engine**. "Harness" means only the sandboxed runner of agent code under `harness/` and `api/proto/robotelos/harness/v1`.

## Alternatives considered

- **A framework loop (Genkit's own tool loop, or ADK's Runner).** Rejected. ADR 0002 requires engine-owned progression and one Operation ledger; ADR 0009 excludes framework-owned durability. ADK Go was compared for ADR-MA-005 and not selected: its Runner, session and agent-tree abstraction is larger than the model-call boundary that is needed.
- **Build the remote harness stream first and run the loop behind it.** Rejected for now (study section 10): the remote path needs a lease heartbeat or an asynchronous Operation state (a provider call that outlives the 75 s lease lets another engine claim the run), suspend on `Yield` (`ExecutionHost.Suspend` has no production caller) and a stream contract that does not exist. None of it is needed for a first answer.
- **A `Strategy` interface with `Step(ctx, StepInput) (StepProposal, error)`.** Not built: one implementation, and the repository rule is an interface only at a real test or replacement seam.
- **Extend the goal path's step function to ReAct.** Rejected: its approval and reconcile code reads the plan's steps (`approvals.go` `stepOf`, `engine.go` `reconcile`), and a run without a plan would fail there. The executor has its own handling and leaves that code untouched.

## Consequences

- The Harness contract has two states that must be named whenever it is cited: the built prototype (`Start`, `Inspect`) and the target stream of ADR 0002. `AGENTS.md` names the proto as "the Harness contract"; that is the prototype.
- The message set gets its first user without any change to the proto. When the stream is built, its messages must carry what the Go values carry.
- The models adapter needs a field for earlier turns and must stop failing a whole step on an unknown tool or an invalid argument; those become tool results the model reads (ADR 0024).
- A Wasm guest with effects, later, gets this message set as its only host interface (ADR 0022).

## Verification

To build with the first slices of the ReAct plan (none exists yet):
- a table test of the pure decision: for a sequence of ledger views it returns `Model`, `Invoke`, `Model`, `Emit`, done, with no clock and no I/O, and step ten sorts after step nine;
- a scenario on PostgreSQL in which a `react` run without tools posts the model's answer through the ledger, and a run with an empty strategy behaves as before;
- an architecture test that the message package imports the standard library only and that the pure decision package imports nothing but it.

## Open points

1. The shape of the stream messages and the handshake of the remote harness (ADR 0002 decision 8) are not designed. Not needed before the sandbox provider of ADR 0022.
2. Token streaming to the client is not part of the executor; only the ephemeral kind `progress` is built in the protocol.


<!-- file: docs/adr/0022-execution-providers-sandboxes-and-webassembly.md -->

# ADR 0022: Execution providers, sandboxes and WebAssembly

- **Status:** Accepted, 2026-11-25. The project owner accepted decisions 2 to 11 and 13 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 as recommended. The study ran no experiment; the measurements that decision 9 names are a condition of building, not of this decision.
- **Implemented:** partly. The two abstractions exist and are used. Nothing of the Wasm provider, the wasm worker role, `agent.run` or suspend on wait is built. The two empty packages still exist. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Which abstractions execute an Operation and provision an isolated environment, where WebAssembly is used and where not, and how Agent Substrate is used. Not the capability resource (ADR 0019), not the message set (ADR 0021).
- **Depends on:** ADR 0001 (Runtime, Harness, host), ADR 0002 (Broker rule, ledger), ADR 0014 (pools, delegation as an engine operation).
- **Records:** ADR-X1 and ADR-X3 to ADR-X8 of the study, section 9. ADR-X2 is ADR 0019.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/dataplane/engine/types.go` (`Provider`, `OutcomeProvider`), `runtime/dataplane/internal/execution/hosts/contracts.go` (`ExecutionHost`), `runtime/internal/execution/providers/doc.go` and `runtime/internal/execution/runs/doc.go` (both removed 2026-11-27), `harness/wasmhost/transport.go`, `go.mod` (wazero v1.12.0, Substrate v1.0.1); the study sections 1 to 6. Statements about wazero, Substrate, runwasi, Extism and the Component Model are the study's: wazero and Substrate from their source in the module cache, the others from documentation only.

## Context

The owner's target picture shows five execution columns (native Go, embedded Wasm, remote Wasm, stateful sandbox, remote service) under a capability layer. The study compared it with the repository and with the technologies named. Its findings, as far as they were verified in the code: `engine.Provider` (`Invoke`, `Lookup`) runs one Operation; `hosts.ExecutionHost` (`Ensure`, `Resume`, `Suspend`, `Inspect`, `Endpoint`) manages an isolated place that outlives a call; `ExecutionHost.Suspend` has no production caller; two packages (`execution/providers`, `execution/runs`, removed 2026-11-27) contain a doc comment only and describe a selection layer that ADR 0001 withdrew; `harness/wasmhost` runs wazero with the default configuration (no memory cap, no interruption of a running guest, guest stderr to the process's stderr) and is imported only by the conformance test.

## Decision

1. **Two abstractions, no third (ADR-X1).** `engine.Provider` is the Execution Provider. `hosts.ExecutionHost` is the Sandbox Provider, and it sits behind exactly one provider family: agent runs in a sandbox. A native function, a Wasm call and a remote call have no environment to provision and do not pass through it. No provider-selection package is added; `runtime/internal/execution/providers` and `runtime/internal/execution/runs` are removed.

2. **Embedded Wasm uses wazero directly (ADR-X3).** Guest target `wasip1`; JSON on stdin, JSON on stdout; no host functions in the first version. Its scope is pure functions: validation, mapping, transformation, business rules. A module that needs effects is agent code and gets the harness message set (ADR 0021) as its only host interface.

3. **Customer Wasm does not run in the engine process (ADR-X4).** The engine holds the credentials of every account. Customer modules run in a wasm worker role of the data-plane binary that has no database role, no secrets and no egress except its reply. Agent-generated or hostile code runs inside a Substrate actor. Platform-signed modules may run in process.

4. **No runwasi, no SpinKube, no "Remote Wasm" execution model (ADR-X5).** A Wasm service in a pod is a remote service from the engine's side and is reached like any other. "Remote Wasm" is removed from the picture as a column.

5. **Component Model and WIT are deferred (ADR-X6).** JSON Schema in the planner profile plus port types stay the only authoritative contract. If components are adopted later, WIT is generated from the capability contract and never authored beside it.

6. **Wasm artifacts are stored by digest in PostgreSQL and delivered through fleet sync (ADR-X8).** An OCI registry is an import source later, not a required dependency.

7. **Substrate is the stateful sandbox, behind `agent.run`.** An agent run in a sandbox is a child run with a durable wait (ADR 0014 decision 3), not a blocking provider call. On `Yield` the engine commits the wait and then suspends the actor.

8. **Substrate snapshots are a cache, never the record (ADR-X7).** The Operation ledger stays the only authority; a resumed harness is checked against the ledger and rebuilt from the transcript when it differs. Workspace files, which a transcript cannot rebuild, need an explicit checkpoint Operation whose recorded result is a snapshot tag. Workspace agents are out of scope until the sandbox provider is done, and need their own ADR then.

9. **Measure before building the Wasm path.** The benchmarks B0 to B3 of the study (ledger cost per Operation, wazero compile and call, a loopback hop, an MCP call with one session per call) run before any Wasm provider is built. If the ledger's cost dominates, low invocation overhead is not an argument for embedding in the engine.

10. **Substrate tenancy.** One shared atespace with the engine role as the only ingress identity; an atespace of its own for an account with a dedicated pool (ADR 0014 decision 4).

## Alternatives considered

- **A sandbox layer every execution model passes through, or a provider-selection package.** Rejected: each would be an abstraction with one implementation, which the repository rule forbids ("add an interface only where a real test or replacement seam exists").
- **Extism in place of wazero.** Rejected. Its HTTP host function would make effects that no Operation records, against the Broker rule of ADR 0002 decision 5; its last tagged release pinned an older wazero than the repository's; it brings its own calling convention. Its real advantage, guest development kits in many languages, is not needed for JSON over stdio. Whether Extism builds against wazero v1.12.0 was not tested.
- **Wasmtime, for the Component Model.** Rejected now: it is a Rust runtime, so embedding it in the Go engine needs cgo or a sidecar process; wazero cannot run components and the standard Go toolchain cannot build them. The capability contract already is the authoritative type system.
- **runwasi as a Substrate sandbox class, or beside Substrate.** Rejected. Substrate's sandbox classes are a closed set implemented by a herder binary that drives `runsc` or Kata; a containerd shim is not its extension point (read in the Substrate v1.0.1 source). Beside Substrate it would add a second lifecycle system and no new invocation path.
- **Customer Wasm inside the engine process.** Rejected: wazero compiles guest code to machine code in the host process, so a defect in the compiler or runtime would expose the address space that holds every account's credentials. The cost of the alternative is one hop per call, unmeasured (B2).
- **Snapshots as the truth for a sandboxed agent.** Rejected: it contradicts ADR 0002, where the ledger is the only authority.
- **An OCI registry as a required store for Wasm modules.** Rejected for now: new infrastructure, and the repository has no OCI client or blob store. PostgreSQL by digest reuses row level security, backup and the digest check. Its cost is a size cap on modules.

## Consequences

- Embedded Wasm is a narrow, optional technology for pure functions. It is not the plugin mechanism; third-party integrations stay remote services, because they need network and credentials.
- Wasm is not scheduled before capabilities are control-plane resources (ADR 0019 stage 2) and before B0 to B3 exist. A customer can publish a capability through MCP or HTTP first.
- `harness/wasmhost` is conformance code. Before any other use it needs a memory limit, context cancellation (`WithCloseOnContextDone`), one instance per call and captured stderr.
- wazero has no instruction metering. CPU fairness comes from deadlines and concurrency limits and is weaker than a cgroup.
- An idle actor keeps its worker until the engine suspends it; without suspend on `Yield` Substrate gives no density benefit.
- Any call behind a provider that can outlive the lease needs a heartbeat or an asynchronous Operation state first (ADR 0024 decision 5 covers the `react` case without one).
- Substrate's per-actor snapshot encryption is listed as future work upstream; for regulated accounts that is a stated gap Robotelos cannot close.

## Verification

Nothing of the target is built, so nothing proves it yet. What must exist before it is called implemented:
- B0 to B4 and the spikes S1 to S3 of the study, section 8.2 (hostile modules end within their limits and the process survives; a stream survives suspend and resume or the reopen path is proven; the same module and input give identical bytes);
- the end-to-end scenarios of the study, section 8.3, for whichever part is built (crash between dispatch and record on a Wasm Operation; suspend on wait; snapshot loss; no secret in a worker's memory or a snapshot);
- for decision 1: the two packages are gone and `internal/architecture` still passes.
All latency statements in the study are upstream claims or inferences; none was measured.

## Open points

1. Removal of the two empty packages is a code change that has not been made.
2. The wasm worker role, the blob path in fleet sync, the size cap of a module and signature verification on import are not designed.
3. Workspace agents (coding, browser) and the checkpoint Operation: decide when the sandbox provider is done (study decision 10).
4. Substrate behaviour (suspend and resume latency, a long-lived stream through its router) is unverified on a live cluster with v1.0.1; `features/local-development.md` records a verification against an older revision.


<!-- file: docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md -->

# ADR 0023: Agent visibility, addressing and tenant isolation on the data plane

- **Status:** Accepted, 2026-11-25. The project owner's answer Q10, the binding answer to design note D1 and requirement R-DYN of `REACT-STRATEGY-PLAN.md` (sections 1, 1a and 4), and consolidation decision O3 on the visibility default, all of 2026-11-25. **Amended in the fix round of 2026-11-25:** O3-fix (personal agents, decision 8) and the owner's ruling that serving `goal_task` releases through the directory is required (decision 3).
- **Implemented:** partly. The release store, row level security on it and the owner-only rule (`AllowedSubject`) are built. The agent directory, the visibility field outside the control database and the run-time resolution in the gateway are not. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** How a client names the agent it talks to, which agents a client may reach, where the data plane learns which agents exist, and what must never be read from process configuration. Not the rollout that decides which release of an agent serves a conversation (ADR 0018), not sub-agent calls.
- **Depends on:** ADR 0011 (two servers), ADR 0013 (release store, admission reads local data), ADR 0015 (fleet sync), ADR 0018 (rollouts, canary, the per-conversation pin).
- **Evidence:** read on 2026-11-25, nothing executed: `db/control/migrations/20261117100001_control_plane_resources.sql` (`agents.visibility`, `agent_versions.visibility`), `fleet/types.go` (`Item.AllowedSubject`), `releasestore/releasestore.go`, `db/data/migrations/20261118090000_release_store.sql` and `20261119180000_serving_allowed_subject.sql`, `runtime/dataplane/internal/configprovider/provider.go`, `runtime/dataplane/gateway/agents.go`, `runtime/dataplane/gateway/config.go`, `protocol/server/server.go` (`Config.Agents`, the `agents` map). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

The gateway serves a fixed agent (VERIFIED): `gateway.agents` returns one `server.AgentSpec`, either the goal agent under the id `concierge` or the mock, chosen by `ROBOTELOS_GATEWAY_AGENT`; `protocol/server` keeps the specs in a map built at start. An agent deployed through the control plane reaches the fleet's release store, and nothing in the gateway reads it: `configprovider` and the split router have no production caller.

The control database has had `agents.visibility` since the first resource migration: `text NOT NULL DEFAULT 'internal'` with the values `public` and `internal`. No Go code, proto field or fleet item reads or writes it. `agent_versions` has a second, unrelated `visibility` column with the default `private`, also unused.

One addressing rule is built: `fleet.Item.AllowedSubject` travels to `serving_releases.allowed_subject`, and `configprovider` admits a call to such a release only from that subject (the owner of a personal agent).

## Decision

1. **Requirement R-DYN: a rollout never needs a redeployment of the gateway or the engine.** Everything that varies per agent or per release is read at run time from the data plane's release store, never from process configuration, a registration at start or a compiled-in table. That covers the agent directory, tools, skills, settings, step limit, tool deadline, model name and parameters, connections, the strategy and the capability list. A new agent, a new release, a changed canary share or match, a promotion and a rollback take effect for **new** conversations without a restart; conversations already pinned keep their release. Process configuration holds only platform-wide limits and endpoints.

2. **What a process cannot do without new code is refused at admission** with a named reason and reported as `Blocked` through fleet sync: an unknown implementation type, a model provider that is not compiled in or configured, a release schema it does not know, a strategy it cannot run. It is never discovered in the middle of a run.

3. **An agent directory resolves agents per request from the release store only.** `protocol/server` gets an optional directory beside its fixed list (TARGET; the proposal names `server.Config.Directory` with a question "is this agent known to this principal" asked when a conversation is created or an agent is added, and a non-blocking lookup of the agent's spec for the worker). The gateway implements it over the release store. It may cache only with invalidation on a pointer change and a bounded staleness. No list of agents is built at start. The directory serves agents of **both** strategies: serving `goal_task` releases through it is required, not optional (owner ruling of the fix round), because decision 1 binds every agent and `goal_task` is the only strategy that runs today. The fixed agent id of the gateway is not the target for either strategy.

4. **Tenant isolation comes from the caller's token.** The directory is asked for the principal's account, and the store is read as `robotelos_app`, bound to one account by row level security. An agent of another account is **unknown**, never forbidden: the answer does not reveal that it exists.

5. **A client names the agent it talks to, and not every principal may reach every agent.** A personal agent is reachable only by its owner (`AllowedSubject`, built). A team agent is reachable by the members of the account that the rollout's selector admits.

6. **Visibility has two values.** `public`: a client may address the agent. `internal`: the agent is usable only as a sub-agent and is never addressable by a client. The directory answers "known" only for a `public` agent with an active release in the environment, whose account matches the token and whose subject rule admits the principal.

7. **Visibility is a property of the deployed item, not of the release artifact.** Like `AllowedSubject` it travels Control API field, desired state, fleet item, serving row, admission. Changing it needs no new release and does not change a digest.

8. **Default and migration (O3, O3-fix).** New agents default to `internal`, and the field is explicit in the Control API and in the manifest. The migration that carries visibility to the data plane sets every existing agent with an active rollout to `public`, team agents and personal agents alike, so that **no deployed agent becomes unreachable**. A personal agent keeps its owner rule (`AllowedSubject`) unchanged: it is `public` and reachable by its owner only. Visibility and the subject rule are independent, and both must admit the caller. The unused `agent_versions.visibility` column is dropped or documented as unused.

## Alternatives considered

- **Register every active agent in the gateway at start.** Rejected in the owner's answer to D1: it is not dynamic; a new agent or a rollback would need a restart, which decision 1 forbids.
- **Keep the column default `internal` and apply the visibility rule literally.** Rejected (report B, deficiency A4): every existing agent would become unreachable for clients on the day the field reaches the data plane.
- **Visibility inside the release artifact.** Rejected: opening or closing an agent to clients would then need a new release and a rollout, and the same digest could not be promoted with a different visibility.
- **Answer "forbidden" for an agent of another account.** Rejected: it confirms that the id exists in another tenant.

## Consequences

- A public type of `protocol/server` changes (the optional directory). Embedders that pass a fixed list keep working.
- The gateway and the engine role read the release store in the database their application roles already connect to (the release tables are in that database), as `robotelos_app`, and each needs an environment name to read pointers for: `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_ENGINE_ENVIRONMENT`. Neither variable exists in the code yet.
- Staleness after a pointer change is bounded by the cache rule of decision 3; the bound is not chosen yet (open point 1). ADR 0013 decision 6 (staleness policy, revocation latency) is still unmeasured.
- A release that names a model provider the process did not configure is `Blocked` until per-request provider selection exists; the models layer opens one provider with one key per process today (`runtime/dataplane/models`).
- An `internal` agent is refused for a client. Sub-agent calls will read the same store without the visibility filter; they are not designed.

## Verification

- Built: `runtime/dataplane/internal/configprovider/provider_test.go` (admission, the owner-only rule), pgTAP `db/tests/data/release-store.test.sql` (the writer role can do nothing else; reads are bound to the account).
- To build (named in the ReAct plan, slices 14, 16a, 17, 18, 24): `TestAnAgentDeployedWhileTheGatewayRunsIsReachableWithoutARestart`, `TestAChangedCanaryShareAppliesToNewConversationsAndNotToPinnedOnes`, `TestARollbackAppliesWithoutARestart`, `TestAnAddedConnectionAndRotatedSecretAreUsedWithoutARestart`; a test that an agent of another account and an `internal` agent both answer as unknown to a client; a migration test that an existing team agent and an existing personal agent with an active rollout are both `public` afterwards, that the personal agent still admits its owner only, and that an agent without an active rollout and a new agent are `internal`; a test that a `goal_task` release deployed while the gateway runs is served through the directory without a restart.

## Open points

1. The staleness bound of the directory cache, and whether invalidation uses the existing serving notification (`db/data/migrations/20261118220000_serving_notify.sql`).
2. Whether a pinned sub-agent must itself be deployed in the environment, and how a sub-agent call is authorized (report B, deficiency A12). Decide before sub-agent calls are built.
3. ~~How a personal agent's visibility is set.~~ Answered by the owner (O3-fix): see decision 8.
4. Display-name addressing of platform resources inside a plan (owner decision O11) is a planner prototype and not part of this ADR.


<!-- file: docs/adr/0024-react-on-the-operation-ledger.md -->

# ADR 0024: ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling

- **Status:** Accepted, 2026-11-25: decisions 1 to 4 and 6 to 8 by the project owner's answers Q2, Q5, Q6, Q8, Q9, Q10b, Q12 and Q13 to the ReAct plan; decisions 5 (design note D3) and 9 (design note D2) by the project owner in the fix round of the same day (they were recorded as Proposed until then); decision 10 (trace shape, D4-fix) by the project owner in the fix round.
- **Implemented:** no. Nothing of the `react` runtime exists. The tables it uses exist, except `serving_connections`. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** How a run of the `react` strategy is stored and recovered, where the address and the credential of an MCP server come from on the data plane, and how a run behaves under the engine's lease. Not who owns the loop (ADR 0021), not delegated user credentials (ADR 0025).
- **Depends on:** ADR 0002 (Operation ledger, fencing, `UNKNOWN`), ADR 0005 and ADR 0016 (secret references), ADR 0013 (data database, release store), ADR 0020, ADR 0021.
- **Supersedes:** the paragraph "Storage (decision of 2026-11-22)" of ADR-MA-005. See "What changed".
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261113130000_goals_and_engine.sql`, `20261118120000_engine_waits.sql`, `20261118130000_engine_commands.sql`, `20261125100000_waits_per_run.sql`, `20261113120000_durable_dispatch.sql`; `db/data/migrations/` (seven files); `runtime/dataplane/engine/engine.go` (lease, `maxModelAttempts`, `insertOp`), `approvals.go` (`DefaultApprovalTTL`), `types.go` (`ErrRefused`); `fleet/types.go` (`Connection`, `Item.Connections`); `releasestore/releasestore.go`; `runtime/controlplane/internal/mcpservers/spec.go` (`authHeaders`); `protocol/server/approvals.go`. Facts cited as "plan fact n" were read by the planner of `REACT-STRATEGY-PLAN.md` section 2 and not re-read here. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

ADR-MA-005 decided on 2026-11-22 that the ReAct runtime "uses the data-plane tables that are already deployed (`robotelos_executions`, `robotelos_dispatch_outbox`, `robotelos_engine_operations`, `robotelos_pending_approvals`, `robotelos_agent_turns`, `robotelos_conversation_events`) and adds no ReAct-specific table", and left open "which of them carries which step". Two of those tables, `robotelos_executions` and `robotelos_dispatch_outbox`, belong to the earlier execution scaffold (`20261113120000_durable_dispatch.sql`), which `docs/README.md` lists as legacy that must not be extended. The owner's answers of 2026-11-25 are the missing design, and they name different tables.

An MCP server's address and credential reach the fleet and stop there (VERIFIED): `fleet.Item.Connections` carries, per server, how the environment reaches it and a `SecretRef`; `releasestore.Writer.Activate` does not store them, no migration of the data chain has a table for them, and the data plane has no secret resolver. The control plane builds authentication headers in an unexported function.

The engine's lease is set at the claim only, 75 s by default, and is not extended while a run is processed. A re-claimed Operation found in `DISPATCHING` becomes `UNKNOWN` (plan fact 12).

## Decision

1. **A `react` run is a run of the engine on the engine's tables.** It uses `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits` and `robotelos_engine_commands`. No engine table is added. The legacy scaffold tables are not used.

2. **Mapping of the message set (ADR 0021) onto Operations.**

   | Request | Operation key | `kind` | `capability` | Notes |
   |---|---|---|---|---|
   | `Model` | `m<k>` | `model` | `model.step` | The input chains over the ledger (step number, release digest, the keys and result digests of what came before), so `requested_digest` is the replay match. The model request is rebuilt from the ledger at dispatch. Token usage is written to the Operation's `usage` column, never into `result` (see below) |
   | `Invoke` | `m<k>/t<i>` | `capability` | `mcp` | The input freezes the server and tool pins, `read_only`, the deadline, the arguments and the call id. Idempotency key `run_id/op_key`, as for every Operation |
   | `Invoke`, never sent | `m<k>/t<i>` | `capability` | `mcp` or `skill.fetch` | Inserted already settled: `FAILED` with a reason code from a closed set, or `SUCCEEDED` for `fetch_skill`. Attempt 0 shows that nothing was sent |
   | `Yield` | `r/approval/m<k>/t<i>` and a wait row with `node_key = m<k>/t<i>` | `capability` | `conversation.ask_approval` | The tool Operation is created only after the approval |
   | `Emit` | `r/say/m<k>` | `capability` | `conversation.say` | The final answer, once |

   The planner of the goal path also writes keys of the form `m<n>` with capability `planner`. A query over the ledger therefore filters on `capability`, never on the key prefix. Step numbers are compared as numbers.

   The five capability values of the table are the reserved keys of the `react` strategy in the engine's provider map; no capability of the goal path may take one (ADR 0020 decision 10).

   **Token usage lives in a column.** The usage a provider reports for a model call is stored in an additive, nullable column `usage` of `robotelos_engine_operations`, for the model Operations of both strategies, and one statement over that column gives the tokens of a run of either. It is not a member of `result`: the planner's result is handed on raw and decoded strictly (`runtime/dataplane/engine/planning.go`, `taskplanner/answer.go` with `DisallowUnknownFields`), so an extra member would break planning. The field names are fixed once in `docs/architecture/measurement-design.md`. Absent usage is recorded as absent, never as zero.

3. **A failed tool call is a tool result, not the end of the run.** A tool that is not in the release, is outside the active skill's permit list, has invalid arguments or was rejected by the person is settled as `FAILED` with its reason code, and the model is told. A result that the server marks as an error is `SUCCEEDED` with the error flag.

4. **`UNKNOWN` follows ADR 0002, without a lookup.** MCP has no lookup by idempotency key. A call that was sent and then timed out or lost its stream is `UNKNOWN`. If `read_only` is frozen in its input it is authorized again under the same key, at most three attempts, then `FAILED`. Otherwise the run stops, the person is told, and nothing is sent again. A writing call is never re-dispatched and exactly-once is never claimed. A call that was not sent (egress policy, no connection, no secret, connect failure) is `engine.ErrRefused` and `FAILED`.

5. **One external call per claim (D3, accepted by the owner on 2026-11-25).** Within the owner's answer Q9 ("startup check only; a heartbeat is later") the executor gives the claim back after every model or tool call, so one claim covers at most one external call. The engine role refuses to start with `react` enabled when the lease is shorter than the longest model timeout or tool deadline plus a margin. There is no heartbeat in round one; it is a precondition of the remote harness (ADR 0022).

6. **Serving connections.** A new table `serving_connections` in the data chain holds one row per (account, agent, environment, release, server), written by the fleet agent's release writer when it activates a release and removed when the release is unloaded. The table, the secret resolver of decision 7, the client library and the runner that performs one call are the connection layer that both strategies share (owner decision O14, ADR 0020 decision 9); a goal-path capability implemented by an MCP tool reads the same row (ADR 0019 decision 3a). Rows of a release stay while the release may be pinned by a conversation. It follows the rules of the release store: row level security on the account, and the writer role may do nothing else.

7. **Secret resolver.** The row holds a secret **reference**, never a value (ADR 0005, ADR 0016). The credential is resolved in the engine only, per call, through a resolver interface whose first implementation reads one file per reference under a mounted directory and reads it again on every call, so a rotated secret or a new connection is used without a restart (ADR 0023 decision 1). The header for the server's authentication type is built by the function the control plane uses today, moved to the shared client package.

8. **No MCP session cache and no discovery at run time.** One session per call. Tool definitions are pinned in the release; a server that has drifted answers with an error result. A cache is decided by a measurement (study benchmark B3).

9. **Approvals: one obligation per waiting tool call, no queue across runs (D2, accepted by the owner on 2026-11-25).** An approval is a `robotelos.obligation` plus a `robotelos.surface`, raised through an exported function of `protocol/server`; the engine's wait TTL is the authority for expiry and the obligation carries the same instant; the person answers the obligation by its digest, and no interpreter reads a yes or no. A new message while an approval is open is a new run, and the approval stays open. Within one run approvals are asked one at a time in the order of the tool requests. Several approval cards can therefore be open in one conversation, each run with its own card, and a waiting run counts toward the limit of five open runs. The labels of an approval surface are fixed English strings in `protocol/server/approvals.go` today, a known deviation from the rule against natural-language text in code; the owner decided codes with client-side localisation (O12-fix, ADR 0020 consequences).

10. **One trace per run, with links between attempts (D4-fix, owner, 2026-11-25).** Each run gets a run-level trace context, created when the run is submitted. The span of every claim is a child of it, and the span of every Operation under its claim. Each attempt of an Operation records its span context, so that a retry links to the attempt before it; this needs one additive, nullable column for the span context on `robotelos_engine_operations` (additive and forward-only, so within the standing rule for migrations). The run row's existing `traceparent` stays what it is: the link from the run to the trace of the request that started it. No tool, server, model or account name is a metric label. This replaces the built convention (VERIFIED in `runtime/dataplane/engine/telemetry.go`: each claim is a root span `robotelos.run.process` linked to the request trace) and the proposal of design note D4 to keep it. The change is in the engine's telemetry, which the runs of both strategies use.

## What changed against ADR-MA-005 of 2026-11-22

| 2026-11-22 | 2026-11-25 |
|---|---|
| Uses `robotelos_executions` and `robotelos_dispatch_outbox` | Not used: they are the legacy scaffold. The run is a row of `robotelos_engine_runs` |
| Uses `robotelos_pending_approvals` | Approvals are waits of the engine (`robotelos_engine_waits`, kind `APPROVAL`, one open per run and node since `20261125100000_waits_per_run.sql`) and obligations in the conversation |
| Uses `robotelos_engine_operations` | Unchanged, and now with the mapping of decision 2 |
| "Adds no ReAct-specific table" | Still true for the engine. One table is added to the release store, `serving_connections`; it is not ReAct-specific in content (it is the deployed connection of a release) but `react` is its first reader |
| "Which of them carries which step is still to be designed" | Designed: decision 2 |
| Nothing on credentials | Decisions 6 and 7 |

The rest of ADR-MA-005 stands and is carried by ADR 0021: Genkit for one model step with returned tool requests, no framework-owned continuation, skills explicit and pinned.

## Alternatives considered

- **The legacy tables of the 2026-11-22 decision.** Rejected by the answers of 2026-11-25: the scaffold is not the ADR 0002 engine, has no fenced decisions and is marked not to be extended.
- **New ReAct tables (a step table, a tool-call table).** Rejected (Q2): the ledger already holds intent before dispatch, the replay match, attempts and outcomes; a second store would need its own recovery rules.
- **Extend the lease in fenced commits while a run is processed.** Not chosen (D3, owner): it is a heartbeat by another name and touches the goal path. Its cost against decision 5 is not measured; decision 5 costs one more claim statement per external call.
- **Resolve credentials in the gateway or cache them in the engine.** Rejected: the engine is the Broker (ADR 0002 decision 5), and a cached credential would need a restart or an invalidation path after a rotation.
- **A queue of approvals per conversation, one card at a time.** Rejected (D2, owner): it needs a new wait state and a wake-up rule. Not built or measured.
- **Linked traces per claim, identified by run id and attempt number** (design note D4, the built convention). Rejected by the owner (D4-fix) for traceability: a run could not be opened as one trace, and nothing joined a retry to the attempt it repeats. It needed no column.

## Consequences

- The run of either strategy is inspected, purged and audited through the same tables (ADR 0026).
- The engine role needs the secrets directory and the egress policy as platform configuration, validated at start.
- A run that makes ten model calls is claimed at least ten times; the 256-step guard of one claim is never reached.
- The generic loop of the goal path stops a run on a `FAILED` capability Operation; the executor does not, so it has its own handling of `UNKNOWN` and does not call the goal path's reconcile, which reads the plan (plan facts 9, 10).
- `serving_connections` is the first data-chain table that is not a release or a pointer; the fleet agent's writer role gains insert and delete on it and nothing else.
- Two additive, nullable columns are added to `robotelos_engine_operations`: `usage` (decision 2) and the span context of the attempt (decision 10). Both are forward-only and delete nothing.
- A stopped run is reported by the narrator; when the narrator model cannot write, the code falls back to fixed sentences today (`runtime/dataplane/narrator/narrator.go`), which a `react` run inherits. The owner decided a fact code localised by the client in their place (O12-fix); until then this is a known deviation.

## Verification

To build with the slices of the ReAct plan (none exists): scenarios on PostgreSQL with a real MCP mock and a scripted model for one tool call (the tool Operation is committed `AUTHORIZED` before the call), a tool that is not in the release (attempt 0, zero calls at the mock), crash and restart around a writing call (`UNKNOWN`, the run stops, one call at the mock), the step limit, an approval answered by digest, and a rotated secret used without a restart. pgTAP for `serving_connections`: the writer role cannot read or write anything else, and an account cannot read another account's rows. Each slice ships a telemetry test that no argument, result, prompt or secret appears in a span, metric or log. For decision 10: a test that all spans of one run, across two claims and a restart, share one trace id and descend from the run-level context; that the second attempt of an Operation carries a link to the span of the first; and that the request trace is reachable through the run row's `traceparent`. For the usage column: one SQL statement over `usage` returns the scripted totals for a `react` run and for a goal run.

## Open points

1. ~~Decisions 5 and 9 await the owner's confirmation.~~ Confirmed on 2026-11-25.
2. A release that names a model provider or key the process did not configure: per-request provider selection depends on spike SP3 of the plan; until then such a release is `Blocked` (ADR 0023 decision 2).
3. Whether Genkit passes a tool's full JSON Schema to the provider unchanged (spike SP1). If not, tool schemas are reduced to a documented subset.
4. Where the run-level trace context of decision 10 is kept between claims: the owner's decision names the column on the Operation only. OPEN QUESTION; recommendation: one more additive, nullable column on `robotelos_engine_runs`, written at submit, beside the existing `traceparent`.
5. The retry bound of three for `UNKNOWN` read-only calls should be the same rule as the bounded retry of the goal path (report D, card D9); the two are not yet one constant.


<!-- file: docs/adr/0025-delegated-credentials-for-mcp-servers.md -->

# ADR 0025: Delegated credentials for MCP servers (broker)

- **Status:** Proposed, 2026-11-25. Open. Two parts are already decided and are stated as such: the constraint (no stored user credential, ADR-MA-009, approved 2026-11-22) and the behaviour of round one (fail closed, the project owner's answer Q7 of 2026-11-25). The broker itself is not designed and nothing here is agreed beyond those two.
- **Implemented:** no. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** How a tool call of a durable run reaches an MCP server that expects the **user's** identity (`forwardUserToken`), when the user's session may be over. Not servers with their own credential (ADR 0024), not the engine's calls to the Robotelos Control API (ADR 0029).
- **Depends on:** ADR 0002 (the engine is the Broker), ADR 0007 (Robotelos stores no credentials), ADR 0024, ADR 0029.
- **Evidence:** `runtime/controlplane/releases/compile.go` (the release carries `forwardUserToken` per server; read 2026-11-25); `REACT-STRATEGY-PLAN.md` Q7 and section 3.10; `ROBOTELOS-AGENT-ADRS.md`, ADR-MA-009 decision constraint, earlier version evidence and proposal point 2. The statements about the earlier version are from that evidence section (pinned commit `60cbe6829`), not re-read here.

## Context

An MCP server can be registered with `forwardUserToken`: it expects the caller's own token, so that its data access is scoped to that person. In the earlier version an interactive turn builds an MCP client with the caller's token for such a server, never caches it and closes it with the turn. For work that outlives the request, the short-lived request token is invalid there by design; a `forwardUserToken` tool is not replayable unless its binding declares a durable credential source (`static_server`, `oauth_refresh`, `credential_ref` or `broker_ref`).

In Robotelos a run is durable from the start: the gateway accepts the turn, and the engine performs the tool calls later, possibly after a restart, possibly after the person has gone. The engine never receives the caller's token.

ADR-MA-009 sets the constraint: "A durable execution may not treat a prior user session or authorization decision as a permanent Broker grant", and its proposal keeps the earlier version rule that "a user token is per request and never persisted. Robotelos stores no password or refresh token."

Two texts disagree on what happens when no credential is available. ADR-MA-009 proposal point 2: the step "opens a durable obligation asking the user to continue from a live session (`PENDING`, never a silent failure)". The ReAct plan (Q7, 3.10): the call is settled as `FAILED(needs_live_session)`, the server is never called, and the model continues.

## Decision

Decided:

1. **No stored user credential.** A user's token, password or refresh token is never persisted by Robotelos, in any table, release, connection row or snapshot.
2. **Round one fails closed.** A tool of a server with `forwardUserToken` is settled as `FAILED` with the reason code `needs_live_session`; the server is never called; the model is told and continues. Servers with their own credential run (ADR 0024).

Proposed, not decided:

3. **A broker in the engine obtains, per call, a credential that stands for the user, from a source the server's connection declares.** The credential is short-lived, bound to the account, the subject, the run and the Operation, and is requested at dispatch, so a revoked membership or grant blocks the next call.
4. **When no source can issue one, the step opens a durable obligation** asking the person to continue from a live session, as ADR-MA-009 proposed. Decision 2 remains the behaviour until the obligation is built.

## Alternatives considered

None of these is chosen. Each is a candidate source for decision 3; what is known about each is stated, and nothing was tested.

- **Forward the live caller token during the turn (the earlier version interactive path).** It needs the token to reach the place that makes the call. In Robotelos that place is the engine, which runs after the turn and does not receive the token. It would also not cover a call after a restart or after the session ended.
- **Persist the user's token or a refresh token.** Rejected in ADR-MA-009 and by ADR 0007: Robotelos stores no credentials.
- **A per-binding server credential (`credential_ref`).** Built as the target of ADR 0024 for servers with their own credential. It is not the user's identity: the server cannot scope data to the person. It answers a different requirement.
- **Token exchange at the identity provider at dispatch** (the engine presents its own identity and the subject, and receives a short-lived token for the user and the server's audience). It keeps decision 1. It ties every such tool call to the identity provider's availability and needs a provider that supports the exchange for a user who is not present; ADR-MA-009 notes that the identity provider's impersonation "needs a preview feature". Not verified against Keycloak here.
- **A Robotelos-signed delegation assertion, as for the Control API (ADR 0029).** It works where the server trusts Robotelos's key. A customer's MCP server would have to verify a Robotelos assertion, which is a requirement on the customer.
- **A privileged service client as fallback** (what the earlier version does when no user-scoped client can be built). Rejected in ADR-MA-009: scoping then happens in code and not in the server's own access control, and the earlier version evidence records tables that were readable that way before a guard was added.

## Consequences

- Until a broker exists, an agent whose tools need the user's identity cannot use them in a `react` run. The failure is explicit and visible to the model and in the ledger, never an empty success.
- Decision 4 changes the meaning of such a step from "failed, the model goes on" to "waiting for a person". The two must not both be active for one call; the switch is a behaviour change with its own tests.
- A broker makes the engine a client of an identity provider or a signer of assertions for third parties; either is a security-relevant path that needs the review ADR-MA-009 received.

## Verification

- For decision 2 (to build with the ReAct plan, slice of section 3.10): a scenario in which a tool of a `forwardUserToken` server is requested: the Operation is `FAILED`, attempt 0, error `needs_live_session`, the MCP mock counts zero calls, and the next model request holds that result.
- For decision 1: the existing rule that connection rows hold references only (ADR 0024), and a scan test that no token value appears in a ledger row, a span or a log.
- For decisions 3 and 4, when designed: the test gate of ADR-MA-009 applies ("a same-user reconnect resumes only authorized work; revoked membership or grants block every new effect; cross-account access remains denied; in-flight effects stay reconcilable from evidence").

## Open points

1. Which source the broker uses first. OPEN QUESTION; recommendation: decide after one target customer server is named, because the choice between token exchange and a Robotelos-signed assertion depends on what that server can verify.
2. Whether the durable obligation of decision 4 replaces `needs_live_session` or follows it (the model is told first, then the person is asked).
3. Expiry and revocation propagation of a brokered credential, and the behaviour of a call that is already dispatched or `UNKNOWN` when the grant is revoked (ADR-MA-009 "choice to make").
4. Whether the `goal_task` strategy needs the same broker for a capability implemented by an MCP tool (ADR 0019 stage 2). Under ADR 0020 that is a separate decision of the goal path.


<!-- file: docs/adr/0026-persistence-of-task-and-effect.md -->

# ADR 0026: Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own

- **Status:** Accepted, 2026-11-25. The project owner delegated the decision to the architect (consolidation decision O6: "the architect decides", on evidence). The owner may reverse it; the conditions under which it must be revisited are listed in the decision.
- **Implemented:** yes for the decision itself (it is the state of the code). No for the read model and the gaps of decision 5; they are listed as tasks. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Where the identities **Task** and **Effect** of `docs/PRD.md` section 3.1 live in the data database, and what serves the reads that customers, the UI, audit and retention need. Not the Goal (it has tables), not the engine's logic (ADR 0002), not the shape of a customer-facing read API.
- **Depends on:** ADR 0002 (one Operation ledger, fenced decisions), ADR 0004 (retention and erasure; **Proposed**, not accepted), ADR 0013 (data database), ADR 0020 (two strategies on one ledger).
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261113130000_goals_and_engine.sql`, `20261118120000_engine_waits.sql`, `20261118130000_engine_commands.sql`, `20261118140000_app_reads_goals.sql`, `20261119120000_engine_replan.sql`, `20261119140000_inspect_operations.sql`, `20261113120900_retention_purge.sql`; `runtime/dataplane/engine/{engine.go,types.go,provider_outcome.go,workitems.go}`; `runtime/dataplane/inspect/inspect.go`; `runtime/internal/retention/retention.go`; `runtime/internal/{tasks,effects}/doc.go` (removed 2026-11-27); `docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md` (verified fact 6). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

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

6. **Revisit this decision when one of these becomes true**, and then add the narrowest table that answers it, written in the engine's fenced transaction or built from the ledger, never as an independent authority:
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


<!-- file: docs/adr/0027-typed-ports-derivation-and-progressive-disclosure.md -->

# ADR 0027: Typed ports, derivation and progressive disclosure

- **Status:** Accepted, 2026-11-25. The direction was agreed by the project owner on 2026-11-24 (`DESIGN-HTP-METHODS.md`); slices H1 to H4 are built. Slice H5 is not part of this ADR: its first half is ADR 0019 (release scope), its second half (planning to the next boundary) is deferred.
- **Implemented:** yes for decisions 1 to 5 (H1 to H4). The evidence limits of the last section are part of the decision. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** How the `goal_task` strategy divides planning between the model and code: what a capability contract declares, what code derives from it, and how much of the catalog the model is shown. Not the `react` strategy, which uses none of this (ADR 0020).
- **Depends on:** ADR 0002, ADR 0019, ADR 0020.
- **Evidence:** code read on 2026-11-25, nothing executed: `runtime/dataplane/planning/taskplanner/plan.go` (`CapabilityDef`, `PortType`, `Pins`), `derive.go` (`ExpandAnswer`, `maxDerivationDepth`), `select.go` (`SelectionThreshold`, `MaxSelection`, `NeedsSelection`, `NarrowCatalog`, `RenderSelection`), `runtime/dataplane/engine/bindings.go` (`resolveBindings`), `runtime/dataplane/capabilities/platform/catalog.go`. Measurements: ledger rows E18 and E19 of `ROBOTELOS-AGENT-PROGRESS.md`. Research: the primary sources read for the consolidation (41 papers; the numbers were transcribed from extracted page text and must be checked against the PDFs before they are quoted outside this project). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

Before these slices the planner prompt carried every offered capability with every input line (11,188 characters with 3 capabilities, 17,665 with 31; ledger E15, E16), and the model composed the steps: which capabilities, in which order, with which inputs. A step that needs the output of another (a write fenced by the version that a read returns) could not be expressed, because a step's input was a fixed JSON value.

The owner's reason for changing it: a planner that hands every tool description to the model and lets it compose the steps is the ReAct pattern. The `goal_task` strategy is meant to derive in code what contracts can state, and to leave to the model what needs language. The normative source for that division is the owner's book *Building Reliable and Durable AI Agents: Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems* (not public; cited by title).

## Decision

1. **H1, typed ports.** An input or an output of a capability may carry a semantic type, a stable name for a kind of fact (`agent.version`), and the inputs that say which thing the value is about. A typed input the model did not fill is a **precondition**: the fact must exist before the step runs. A typed output is an **effect**. Types are declared data on the contract; they are never inferred from names.

2. **H1, derivation in code.** For each typed input without a value, `ExpandAnswer` looks for the producer of that type for the same thing: a step the model already planned, else the one capability of the catalog whose own required inputs are covered. Exactly one: its step is added before the consumer under a derived key, with a dependency and a binding. None: the precondition is unmet, and the plan asks the person or is unsupported with a capability gap. Several: the model chooses. The search is bounded (depth 3, no cycles). The model never writes a binding; one written by the model is refused.

3. **H1, bindings are in the plan, values are not.** A step holds `input name -> {step, output}`. The engine resolves a binding when it dispatches the step: it reads the output recorded for the producer's Operation, validates the completed input against the capability's schema and records the resolved input with the Operation. The plan's digest therefore does not change with the world, and a replay uses what was recorded.

4. **H2 and H3.** The platform capabilities carry types (reads produce versions and draft revisions, writes consume them), so a request that names a thing and not its version is planned as read, approval, write. An effect of a derived step becomes a criterion of the Goal. A precondition that nothing produces asks the person and never invents a value.

5. **H4, progressive disclosure in two calls.** When more than `SelectionThreshold` (20) capabilities are offered, the model first sees an index of one line per capability and names at most six; the planning call then holds the contracts of the chosen ones and of what their typed inputs need, and nothing else. The choice is an Operation of its own (`s1`), frozen with the catalog it was asked over. At or below the threshold the plan is made in one call as before. There is no fallback to the full catalog: a request the index does not cover is unsupported or a question.

6. **What the model decides and what code decides.** Model: which capabilities the request means, the values from the person's words with their provenance, whether to ask, the choice among several producers. Code: the steps a chosen capability needs before it, their order and bindings, approvals, fences, retry safety, the Goal's criteria, and which capabilities are offered at all.

## What was measured, and what was not

Measured in this repository (ledger E18, E19; one model, qwen3:8b, on the 31 capabilities of the product and platform catalogs):
- the index choice found what the request needs in 42 of 42 runs (14 requests, English and German, three runs each) and chose nothing beyond it;
- choice, plan and derivation of the read were right in 12 of 12 runs (rename an agent, archive a model, publish a draft, bring back an MCP server);
- prompt size: 4,363 characters for the choice plus 10,856 for the plan, 15,219 together, against 17,665 for one call with everything. That is 14 per cent less text for one more model call.

Not measured: tokens (no token count exists yet, ADR 0028); any catalog larger than 31; the miss rate of the choice as the catalog grows; the selector with conversation history; a comparison of derived against model-written bindings on the same cases; any model other than qwen3:8b on these slices.

## Evidence limits (from the research review of 2026-11-25)

What the literature supports:
- **Models pick tools better than they wire them.** On tool graphs, node selection is far ahead of dependency edges and argument values, and the gap is largest for 7B to 13B models (TaskBench, arXiv 2311.18760). This is the strongest support for deriving edges and bindings in code.
- **Deterministic search over a correct model beats model composition** in closed planning domains (LLM+P, arXiv 2304.11477; Guan et al., arXiv 2305.14909; BETR-XP-LLM, arXiv 2409.13356).
- **Small models lose most as the catalog grows**, and fewer tools in the prompt helps them (LongFuncEval, arXiv 2505.10570; Less-is-More, arXiv 2411.15399).
- **Code validators beat a model checking itself** (Stechly et al., arXiv 2402.08115; Valmeekam et al., arXiv 2305.15771).

What it does not support, and what this ADR therefore does not claim:
- **The threshold of about 20 has no source.** The quantified catalog sweeps start at 46 to 49 tools. One result shows selection hurting where a small tool set was enough (MCP-Zero, arXiv 2506.01056). The constant is a working value until it is measured here.
- **The two-call form (an index of one-liners, then contracts) has not been measured with any model in the literature.** The nearest results use trained retrievers or large-model agents with dozens of calls per query (ToolLLM, AnyTool).
- **The selection stage is a ceiling.** In one study a selector with recall 0.949 did worse than no selection at 16 tools (TinyAgent, arXiv 2409.00608). A wrong choice cannot be repaired by the planning call, because there is no fallback.
- **Typed-port producer matching at plan time over enterprise APIs is unmeasured anywhere.** The published precedent for deriving a producer from an unmet precondition is backchaining in behavior trees (Colledanchise, Almeida, Ögren, arXiv 1611.00230), which works at run time over world conditions, has no quantitative evaluation and assumes that a conflict-free order exists. The evidence is closed-world, and the search is only as good as the declarations: in one study GPT-4 made 53 errors in 22 action definitions.
- **No primary source shows an untuned 1 to 8B model reaching large-model reliability on multi-step tool use through architecture alone.** That this design helps small models is a hypothesis to be measured (ADR 0028), not a result to be cited.
- **The rules were not prescribed by the cited papers.** `DESIGN-HTP-METHODS.md` section 2 lists them under "what the sources prescribe"; they come from internal source documents that cite no paper. Neither EmboTeam (arXiv 2601.11063) nor the behavior-tree book contains progressive disclosure or the boundary rule. EmboTeam must be cited with its version: the text that the internal documents describe is v2, and v3 (5 November 2026) has a different title and method.

## Alternatives considered

- **Hand-written methods per task (the first draft, HTN-style decompositions).** Rejected in the design: they write down what the contracts already say, and a Skill would become a workflow language.
- **The model composes all steps from all contracts.** It was the state before H1. It cannot express a binding, and the prompt grows with the catalog (measured above).
- **Types inferred from field names.** Rejected: a wrong inference binds a version of one thing to a write on another. Types are declared, and the entity inputs must be inputs of both capabilities with the same name and schema.
- **Read-only discovery tools the model calls in a loop** (`capability.search`, `capability.describe`). Not chosen first: the same information in a fixed order with no loop. It can replace the first call later without touching the rest. Not measured against the two-call form.
- **A lexical or embedding ranker in code before the choice.** Rejected for now (report D, card D4): no measured miss to fix, and a lexical ranker would key behaviour on words, which the rule against natural-language text and language-specific logic in code forbids (owner decision O12; a TARGET rule with three known deviations, listed in ADR 0020).
- **Full PDDL or HTN modelling of each capability.** Rejected (`planner-design.md` section 3, option d): a world model per capability is a poor fit for open requests; typed ports are the light form of it.

## Consequences

- Typing is a new thing to get right. A wrong `of` is a defect in a contract, caught by the same-name rule and by integration tests with two things of a kind, not by the planner.
- The version fence that a derived read gives protects the seconds between the read and the write, not the time since the person looked at a screen. A refused fenced write is never repaired by reading again and sending again; a conflict needs a new approval (consolidation default on card D8).
- The limit of three plan steps is checked after derivation today, so two fenced writes with their two derived reads exceed it and the model is asked to repair steps it did not write. The limit is to count the model's steps only (card D1, adopted; not built).
- The plan pins contract versions, and nothing compares the pin with the catalog at dispatch. That check is adopted (card D6; not built).
- A plan revision does not select again and renders the whole allowed catalog; reusing the frozen choice is adopted (card D4a; not built).
- Open requests with no typed chain are still the model's to plan, within the capabilities it chose.

## Verification

- Unit: `runtime/dataplane/planning/taskplanner/derive_test.go` (golden derivations, `TestTheExpansionIsDeterministic`), `select_test.go`, `plan_test.go` (`TestCompileIsDeterministic...`).
- Engine on PostgreSQL: a read then a write with the bound version, one effect on a redelivered step and after a restart; `TestASmallCatalogIsPlannedInOneCallAsBefore`.
- Real model: `runtime/dataplane/models/live_selector_test.go` (the numbers above; needs a model host).
- Still to produce (ADR 0028): the catalog-size sweep at 50, 100 and 200 entries with the position of the right entry; the first-call recall with intervals; a one-call against two-call comparison below and above the threshold; derived against model-written edges on the same cases.

## Open points

1. The value of `SelectionThreshold` after the sweep. Until then it is 20 by convention, not by evidence.
2. Grouping the index by domain (the design says so; the code sorts by id) and passing recent messages to the selector: prototypes, judged by the measurements above.
3. Planning to the next domain boundary (H5, second half) and guard conditions over fact values: deferred until the planner dataset has cases of four to six steps and the fifteen right-order failures of the baseline are classified.
4. Chapter references to the owner's book for decisions 1, 2 and 6 are to be added by the owner of the target architecture; they were not looked up here.


<!-- file: docs/adr/0028-measurement-and-the-small-model-benchmark-protocol.md -->

# ADR 0028: Measurement and the small-model benchmark protocol

- **Status:** Accepted, 2026-11-25. Owner decision O9 of the architecture consolidation and the defaults E-Q1, E-Q2, E-Q4, E-Q5 and E-Q6, taken from the measurement review because the owner did not object (DECIDED-BY-DEFAULT; the owner may reverse them). **Amended in the fix round of 2026-11-25:** owner decision O14 replaces the default E-Q8 and the first wording of decision 8; decision 3 names the usage column.
- **Implemented:** partly. The evaluation runner, the datasets for planner, interpreter, narrator and chooser, and the call and duration metrics exist. Token counting, a seed, the structural plan digest, the selection suite and the A/A noise baseline do not. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Which document is the authority for how Robotelos measures model-dependent behaviour, and the few rules that other decisions depend on. The metric catalog, suites, run parameters, statistics, baselines and result format are **not** restated here: they are in [`docs/architecture/measurement-design.md`](../architecture/measurement-design.md).
- **Depends on:** ADR 0006 (OpenTelemetry API in core packages), ADR 0020 (two comparable strategies), ADR 0027 (claims that need measuring).
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/internal/models/models.go` and `telemetry.go` (two instruments, calls and duration; no token count), `runtime/internal/obs/obs.go` (`Allowed`), `runtime/internal/evalkit`, `runtime/internal/evals`, `docs/architecture/measurement-design.md`, `docs/architecture/observability.md`; the measurement review of the consolidation. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## Context

Three documents described measurement and testing with overlapping vocabularies, and the claims that matter most for the product had no agreed way to be tested: that the `goal_task` strategy lets small models do reliable work (ADR 0027), and how it compares with `react` on the same tasks (ADR 0020). The review found, among others: no token count anywhere; no seed is sent; no measurement of run-to-run noise at one commit; "failed checks" is a sum over graders with no clean denominator; the plan digest contains model-written prose, so it cannot tell whether two runs planned the same structure.

## Decision

1. **One authority.** `docs/architecture/measurement-design.md` is the single document for measurement: metric catalog, benchmark protocol, statistics, gates and the result ledger. Other documents link to it and do not restate it. No second measurement document is created.

2. **Where it runs, and the reference model.** Measurements run on the owner's development machine. The reference model is `qwen3:8b`. Results from different host classes are not compared.

3. **Count first.** Tokens and model calls per run are recorded before any change that claims to reduce them. Tokens use the GenAI histogram `gen_ai.client.token.usage` with one new allowed attribute key, `gen_ai.token.type`. In the ledger the usage of a model call is stored in an additive, nullable column `usage` of the Operation, the same column for both strategies, and never inside the Operation's `result` (ADR 0024 decision 2 gives the reason).

4. **The model name is never a metric attribute.** Model names come from tenants' releases. The model matrix lives in result files, not in OpenTelemetry.

5. **Repetitions.** Five runs per case for the gate, three for the model matrix. Numbers are not compared across different repetition counts. A seed is sent for evaluation runs only.

6. **A claim about a small model is a statistical statement**, made as the measurement design defines it (cases that pass every run, with an interval, paired comparison on the same cases, and the A/A spread as the floor). "Within the noise" is not a result without a measured noise.

7. **Lanes.** Deterministic count gates fail the build. The reference-model gate runs on the fixed host. The model matrix, quantisation and edge hardware are informational. A cassette replay lane for a small held-out set follows the first baseline.

8. **The two strategies are compared on the same tasks and the same external system (owner decision O14).** An MCP server is connected once, and the connection layer is shared: the server resource and binding, the serving connection, the secret resolver, the client library and the invoking runner. `react` addresses a tool directly; `goal_task` addresses a capability whose implementation points to the same tool. Each strategy keeps its own catalog, provider key and policy check (ADR 0020 decisions 9 and 10). Both can run against the same mock once a capability can be implemented by an MCP tool (ADR 0019 decision 3a, tasks S2-1 to S2-6). Until then no goal-path scenario runs on the MCP mock, and the measurement design says what can be compared.

## Alternatives considered

- **A new `MEASUREMENT-AND-BENCHMARKS.md` beside the existing documents.** Rejected (E-Q1): it would be a fourth place for the same subject; the existing design is extended.
- **A custom token counter (`robotelos.model.tokens`).** Not chosen (E-Q2): the GenAI semantic-convention histogram carries the same data with one attribute key. The convention's name was taken from memory in the review and is to be checked against the specification when the instrument is built.
- **The model name as a metric label, for a per-model dashboard.** Rejected: unbounded cardinality from tenant data, against the attribute allow-list of `runtime/internal/obs`.

## Consequences

- Cards that promise fewer calls or tokens (the calls-per-goal prototypes) cannot be judged until decision 3 is built. Those prototypes reduce calls by non-text means only; replacing model-written sentences by fixed text in code is ruled out (owner decision O12, with the removals of O12-fix, ADR 0020 consequences).
- History in the ledger (two and three runs per case) stays as recorded and is not compared with new numbers.
- The gate depends on one machine being available; it is a gate on that host only.

## Verification

The proof of each rule is defined in the measurement design. For this ADR: every new instrument ships with a test that asserts its value and that no unbounded attribute and no payload leaks (`runtime/internal/obs/obstest`, as `runtime/internal/scenarios/telemetry_test.go` does); the first A/A baseline is recorded before any later difference is reported.

## Open points

1. **OPEN (owner, O9):** the model tags of the small-model matrix (about 1B, 2B and 4B) and the edge device are not named yet.
2. Whether Genkit's Ollama configuration passes a seed is unverified; until then a run header says `seed: none`.
3. Token usage on the Azure (OpenAI-compatible) path was not checked.


<!-- file: docs/adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md -->

# ADR 0029: Delegated identity for engine calls to the Control API, and claim-based Control API tokens

- **Status:** Accepted. Approved by the project owner on 2026-11-22 as ADR-MA-009 (design first), with its follow-up decisions of the same day. Recorded as a numbered ADR on 2026-11-25 without a change of content.
- **Implemented:** partly. See "Implemented and open". Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-22 (decisions); 2026-11-25 (this record)
- **Scope:** With which identity a durable run acts when the engine calls the Robotelos Control API for a person (agent authoring), and how the Control API authorizes a caller from a verified token. Not user credentials for third-party MCP servers (ADR 0025).
- **Depends on:** ADR 0002 (the engine is the Broker), ADR 0005 and ADR 0016 (keys), ADR 0007 (identity; Robotelos stores no credentials), ADR 0012 (Control API).
- **Carries:** ADR-MA-009. The full original text, the earlier version's evidence and the dated implementation notes stay in the history section of [`ROBOTELOS-AGENT-ADRS.md`](../architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md); code and one applied migration cite the id `ADR-MA-009`, which remains valid as an alias of this ADR.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/internal/domain/delegation/` (`delegation.go`, `keyfile.go`), `runtime/controlplane/internal/apiaccess/apiaccess.go`, `runtime/internal/controlplane/scopes/scopes.go`, `runtime/controlplane/internal/signingkeys/` (and `openbao/`), `runtime/controlplane/internal/server/native.go` (`ROBOTELOS_API_DELEGATION_PUBLIC_KEY`, `ROBOTELOS_API_DELEGATION_KEYS_FILE`), `runtime/dataplane/engine_role.go` (`ROBOTELOS_ENGINE_CONTROLAPI_ADDR`), `runtime/dataplane/capabilities/agentauthoring/provider.go` (`Connect`, `UserIDOf`), `db/control/migrations/20261122180000_claimed_role.sql`, `api/proto/robotelos/controlplane/v1/accounts.proto` (`IssueApiToken`). The proofs named below are rows of `ROBOTELOS-AGENT-PROGRESS.md`; they were not re-run.

## Context

A run outlives the session that started it. If the engine acted with the starting user's session token, a reconnect, an expiry or a revoked membership would either stop legitimate work or let work continue with authority the person no longer has. The earlier version solved the second case with a privileged service client, so that scoping happened in code and not in the database.

## Decision

1. **Constraint.** A durable execution does not treat a prior user session or authorization decision as a permanent grant. Dispatch is scoped to the durable actor and account and to a grant that the authorization boundary can check again at use.

2. **No stored user credential.** A user token is per request and never persisted. Robotelos stores no password and no refresh token.

3. **A signed delegation assertion per attempt.** For a call to the Control API the engine signs a short-lived assertion with its own key: account, subject, run, operation key, allowed method, a unique id and an expiry. The Control API verifies it against the engine's registered public key, authenticates the request as that subject and enforces the method allow-list. The subject's current permissions are evaluated by the same row level security as a direct call, so the engine never has more than the subject has, and the database always sees the caller. There is no fallback to another credential.

4. **Revocation and reconnect.** A reconnect of the same user needs nothing, because nothing depends on the session. A revoked subject makes the next attempt a permission failure, reported as not applied, and the run pauses with a visible reason. A refusal on an attempt after the first is `UNKNOWN`, because an earlier attempt may have committed. An attempt already dispatched stays reconcilable only through evidence the subject may still read.

5. **The subject is the control-plane user id carried in the conversation token** (participant id `par_` plus user id). There is no mapping table. A subject of another form names no user and is refused, never guessed.

6. **Scopes are a registry with default deny.** A scope names the RPCs it covers. Delegation may sign only the scopes registered as delegable; a delegation for `CreateAgent` is bound to the command id it was signed for.

7. **Engine keys are registered per engine, with the accounts each may act in.** A delegation must name a registered key, be signed by it and be for one of its accounts.

8. **Run ownership.** A run acts with the authority of the person who started it, so only that person's approval, change or stop is taken for it. An answer to a question starts a new run whose subject is the answerer.

9. **The Control API accepts its own token type.** Audience `robotelos-api`, signed by the control plane's key, carrying subject, account, role and scope, short-lived, issued only to a caller with an identity provider's token (a claimed token cannot issue another). The conversation token is not accepted by the Control API and the API token is not accepted by the gateway. The database uses the claimed role for the claimed account, otherwise the membership lookup. Interactive calls trust the claim until the token expires; delegated effects of a durable run are checked live against the database.

## Alternatives considered

From ADR-MA-009, each with its reason there:
- **Reuse the reconnecting client's token.** Rejected: the run would depend on a session.
- **Persist the original user token or a refresh token.** Rejected: Robotelos stores no credentials (ADR 0007).
- **An unbounded execution identity.** Rejected: it is a permanent grant, against decision 1.
- **The identity provider's impersonation.** Not chosen: it needs a preview feature and ties every effect to the identity provider's availability. It remains open as an option for customers who forbid a second signer.
- **A privileged service client as fallback (the earlier version behaviour).** Rejected: scoping happens in code, not in the database.
- **A membership version in the claim for delegated effects.** Proposed, then withdrawn on 2026-11-22: the Control API already evaluates current membership in its own transaction. Deferred until the Control API trusts claims for more than interactive calls.

## Consequences

- The engine holds a signing key, and the Control API a registry of engine keys. A compromised engine key can act only as subjects of its registered accounts, only for the delegable methods, and only with the permissions each subject currently has.
- A role change shows for interactive Control API calls after the token lifetime (about five minutes); for delegated calls at once.
- The database cannot itself tell a forged claimed-role setting from a real one; the guarantee is that no path leads from a request field to that setting, which is a property of the server code and is tested there.
- Every new RPC that an agent should call for a person needs a scope and an explicit entry in the delegable set.

## Implemented and open

Implemented, with the ledger proofs that ADR-MA-009 names: the Ed25519 assertion with method allow-list and account binding (`delegation`; proofs P10, P11, I04, I05); the subject from the conversation token (P12, I06, I07); the scope registry and the delegable set; signing keys with a published key set, a PEM file backend and an OpenBao Transit backend (P15, I11); the API token, its issue endpoint and its use by the CLI and the MCP server (P16, I12); the claimed role in the permission functions (migration `20261122180000_claimed_role.sql`; I13); the engine role's configuration and the authoring capability (P14, I09, I10); several engine keys per account; run ownership.

Open (from ADR-MA-009, unchanged):
1. Provisioning and rotation of the engine's signing key; a key-management backend for it (it is a PEM file); the AWS KMS provider.
2. Whether identity-provider impersonation is an acceptable alternative for customers who forbid a second signer (point c).
3. One scope per RPC for the whole API; scopes on conversation tokens; a shared verifier for the gateway and the Control API; sender-constrained tokens.
4. Mapping the same claims from the customer's identity provider.
5. The interactive path for `forwardUserToken` MCP servers: ADR 0025.

## Verification

The test gate of ADR-MA-009 stands: with real authorization boundaries, a same-user reconnect resumes only authorized work; a revoked membership or grant blocks every new effect and the disclosure of receipt data; cross-account access stays denied; in-flight effects stay reconcilable from evidence; an assertion for another method, another account or an expired id is refused, and a replayed id does nothing beyond the idempotent command. The proofs listed above cover it for agent authoring; scenarios L, O and J of `ROBOTELOS-AGENT-E2E-SCENARIOS.md` are the end-to-end form.


<!-- file: docs/adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md -->

# ADR 0030: The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects

- **Status:** Accepted. Recorded in `ROBOTELOS-AGENT-ADRS.md` as ADR-MA-001, ADR-MA-002 and ADR-MA-008, each "accepted direction" or "accepted product invariant" (mission constraint, `docs/PRD.md`, ADR 0002). Recorded as a numbered ADR on 2026-11-25 without a change of content.
- **Implemented:** yes for decisions 2 and 3 in the engine as it stands; partly for decision 1 (the assistant's capabilities are compiled into the engine build and offered per deployment, not yet per release: ADR 0019). Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25 (this record)
- **Scope:** Three rules that bind every design of Robotelos Agent (the built-in assistant) and of the `goal_task` strategy. Not how the assistant is built. **Note (2026-11-27):** the assistant starts as a `react` agent ([ADR 0033](0033-robotelos-assistant-starts-as-a-react-agent.md)); the three rules apply to it.
- **Depends on:** ADR 0002, `docs/PRD.md` section 3.
- **Carries:** ADR-MA-001, ADR-MA-002, ADR-MA-008. The ids remain valid as aliases.
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261118140000_app_reads_goals.sql` (the application role may only read goals), `db/migrations/20261113130000_goals_and_engine.sql` (`robotelos_goal_events`, append only for the engine role), `db/migrations/20261119120000_engine_replan.sql` (`robotelos_engine_plan_revisions`), `runtime/dataplane/engine/engine.go` (`opKeyFor`), `runtime/dataplane/capabilities/agentauthoring/provider.go` (the assistant's authoring capability calls the Control API with a delegation for the person, ADR 0029), `runtime/dataplane/capabilities/platform/`.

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


<!-- file: docs/adr/0031-version-retention-and-purge.md -->

# ADR 0031: Version retention: unused old versions are purged by a housekeeping job

- **Status:** Accepted as direction, 2026-11-26 (owner decisions D8 and D10 of that day). The former open points were decided later that day; one detail is open (below).
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-26
- **Scope:** Old versions of authored resources in the control database. Not engine tables, conversations or their retention (ADR 0004 is Proposed; task T1 of ADR 0026 stays "not now").
- **Depends on:** ADR 0013, ADR 0018; `db/AGENTS.md` (the no-delete rule and its exception).

## Context

Every authored resource that is versioned keeps all its versions: a version is created when content changes and is never removed on its own. With declarative files and references that follow the newest version (the authoring contract, section 5.5) the number of versions grows with normal use.

## Decision

1. A housekeeping job purges old versions automatically.
2. A version is purged only if it is **both** unused **and** its last use is older than a configurable interval.
3. The current version and the two next-older existing versions are always kept (fixed).
4. The owner explicitly authorized narrowing the no-delete rule of `db/AGENTS.md` for this purge. The exception covers this purge and nothing else.

## Constraints on any design

The first two are stated in other documents. The rest were read in the migrations on 2026-11-26, nothing executed.

- **Pinned definitions.** [PRD](../PRD.md) section 3, item 4: agent definitions and releases are immutable, and executions pin their definition, policy, environment and bindings. A purge must not remove what such a pin needs. Reading applied here (the requirement is not rewritten): immutable means a version is never changed; removing the content of an unused version, with a tombstone, is compatible as long as no pin needs it.
- **History and audit.** ADR 0013 gives the control database the retention "keep history and audit". A purge has to be reconciled with it.
- **Triggers block deletion.** Version rows are guarded `BEFORE UPDATE OR DELETE`: `db/control/migrations/20261117100001_control_plane_resources.sql` (dependency versions, about lines 200 to 216; agent versions, about 327 to 333; releases, about 514 to 524), redefined or added for models, prompts, skills, MCP servers, bindings and tools in `20261118320000_models.sql`, `20261118340000_prompts.sql`, `20261118350000_skills.sql` and `20261118360000_mcp_servers.sql`. The purge needs a narrow, named way through them in a new, forward-only migration. It does not drop the guards.
- **Usage crosses databases.** Control and data databases share no query or foreign key (ADR 0013). If usage cannot be established, the version is treated as used and kept.
- **Tenant isolation.** The purge works per account under row-level security. A version of one account is never judged or removed by data of another.
- **Version numbers are never reused.** A purged number stays gone; the next version takes the next number after the highest ever given.
- **Revision references.** ADR 0018, "Open questions" (about line 188), leaves open how long rollout revisions are kept and whether a version a revision references can ever be deleted. The second question is answered by point 4 below for history entries older than the last three rolled-out releases per environment; how long revisions are kept stays open.
- **Deletion order.** An `AgentVersion` holds prompt, skill and other dependency versions by `RESTRICT` keys. A tombstoned holder drops its dependency references, so the prompt and skill versions it held become free (still subject to points 2, 4 and 7).

## Decided points (owner, 2026-11-26; not built)

1. **Interval:** platform-wide, set by the operator, default 90 days. The purge is **off by default**.
2. **Age** counts from last use, which must be recorded. Existing versions start at the introduction of that record.
3. **Kinds:** all versioned resources, built stepwise, starting with `AgentRelease` (today `AgentVersion`). Credentials need a stricter rule (early delete, at most one kept for rollback), to be designed with ADR 0032.
4. **Used:** referenced by drafts, releases, rollouts, open approvals, running conversations or executions, plus the last three rolled-out releases per environment. Unknown counts as used. Used versions always stay. Rollout-history revisions older than the last three rolled-out releases per environment do **not** protect a release: those history entries show the tombstone, and a rollback or undo to a tombstoned entry is refused.
5. **Previews:** only published releases count for the keep rule of an `Agent`; preview versions are not protected by it.
6. **Evidence:** a tombstone stays (number, digest, who and when created, when deleted); the content is removed.
7. **Keep rule:** the current version and the two next-older existing versions, fixed.
8. **Visibility:** a preview and the tombstones on the CLI, the MCP tools and the web UI. The preview exists before anything can be deleted and shows at least the next 14 days.

**Open detail:** dependency versions (prompt, skill and others) have no digest, so what their tombstone holds in its place is not decided (DO24).

A story that depends on an open point stays blocked until it is settled. The slices are MA-DECL-27 to MA-DECL-30, MA-DECL-35 and MA-DECL-36 in [the task list](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

## Alternatives considered

- **Keep every version for ever.** The state today. Rejected by the owner's request for a purge.
- **Delete by age alone.** Not chosen: a version in use must stay.

## Consequences

- The history of a resource has gaps. Readers must not assume contiguous version numbers.
- A reference to a purged number is refused like any unknown version.

## Verification

None: nothing is built. Each slice writes its failing test first.


<!-- file: docs/adr/0032-connection-rollout-and-versioned-credentials.md -->

# ADR 0032: MCP connection changes roll out on the connection, with versioned credentials

- **Status:** Accepted as direction, 2026-11-26 (owner decision D5 of that day). The design is open and needs its own document.
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-26
- **Scope:** How a changed URL or credential of an MCP server connection reaches an environment.
- **Depends on:** ADR 0014, 0015, 0018, 0024. Related: ADR 0025 (Proposed).

## Context

An agent rollout generation pins, per MCP server of the release, the binding version of its environment. Applying the same rollout again after a binding change creates no generation, so the new address does not reach the environment (open point DO3 of the [authoring contract](../architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md), section 5.5).

## Decision

1. A change of URL or credential gets its **own gradual rollout on the connection**, not through agent rollouts.
2. Credentials are versioned.
3. Tool changes are not part of it: they still go through a new server version and an agent rollout.

This supersedes DO3. DO4 was decided on 2026-11-26: creating a server still requires a binding.

## What the design must handle

- Immediate revocation of a compromised credential, which cannot wait for a gradual rollout.
- OAuth token refresh. Proposed, not decided by the owner: a refresh is **not** a new credential version.
- Calls whose outcome is `UNKNOWN` while the connection changes (ADR 0002).
- The default binding "all".
- Purge of old credential versions: stricter than ADR 0031 (early delete, at most one kept for rollback; owner decision of 2026-11-26).
- Constraint, the binding pins of the [PRD](../PRD.md) (section 3, item 4): agent definitions and releases are immutable, and executions pin their definition, policy, environment, model/capability bindings and engine compatibility revision. Also its control-plane rule: a rollback changes future admission and does not mutate already pinned executions.

Everything else is open: the resource, its steps and health signals, rollback, surfaces (CLI, MCP tools and web UI must offer the same), and the migration from the pin in `agent_rollout_connections`.

## Consequences

- Until the design is accepted, the `McpServer` and `McpServerBinding` kinds are blocked (MA-DECL-06); the design story is MA-DECL-31.

## Safe subset of apply before this design is built (2026-12-06)

The owner decided on 2026-12-06 to build `McpServer` through `robotelos apply -f` (issue #190) before this design exists, on one condition: apply never changes how an existing connection is reached.

- Apply may: create a server with its bindings (specific environments first, `all` last); apply `title` and `description`; add a binding in an environment that has none, when no `all` binding would be shadowed; report a binding with the same URL as unchanged.
- Apply may not: change a binding URL, `transport`, `authType`, `authConfig` or `forwardUserToken` of an existing server (refused before any write, naming the field and both values); add `dev`, `stg` or `prod` to a server that has an `all` binding (that environment would switch at once to a binding with no credential); delete or prune bindings; carry a credential or `secret_ref`. These stay with `mcp-server update`, `mcp-server binding create`, `mcp-server binding update`, `set-credential`, `credential-link` and `remove-credential` until this design is accepted and built.
- Known limit: a `binding create all` by someone else between apply's read and write cannot be closed client-side.
- The kind `McpServerBinding` as a file stays blocked (MA-DECL-06) until this design is built.
- Source: the issue and its plan check; not a test run for this document.

## Secrets today, as reported on 2026-12-06

Reported by the Kubernetes Setup session (fleet secrets work), not verified against a live cluster or read by the author of this section.

- On `main` there is no value store: tables hold only an opaque `secret_ref` (`secret://<kind>/<id>`, enforced by CHECK constraints in `db/control/migrations`). Nothing resolves a `secret_ref` to a value yet.
- Target (`docs/architecture/design-secrets.md`, not on `main`): encrypted, immutable versions in the fleet's data database; only the engine role reads them; only the intake role writes them; the control plane never sees a value. The value reaches the fleet through a short-lived signed grant that the control plane issues and the client presents to the fleet's intake.
- Consequences for apply: a file never carries a value or a `secret_ref`; `set-credential` stays a command and later fetches a grant. Rotation and the run-time switch to a new version belong to this design and are not built. A future `McpServerBinding` file would carry only the URL and the reference, and stays blocked with it (decision of 2026-12-06: keep it unbuilt).

## Verification

None: nothing is designed in detail or built.


<!-- file: docs/adr/0033-monorepo-application-boundaries.md -->

# ADR 0033: Monorepo application and module boundaries

- **Status:** Accepted
- **Implemented:** See [the migration plan](../architecture/monorepo-migration.md).

## Context

The application entry points are spread across `runtime/cmd` and `operator/cmd`.
The `runtime/internal` boundary is too broad to distinguish server implementations
from clients. Go workspace modules isolate some toolchains but do not enforce
dependencies between applications that import each other’s public packages.

## Decision

Use one checked-in Go module. Organize product entry points under `cmd/` and
keep the Control Plane, Data Plane, Fleet Agent, Operator, MCP server, and CLI
independently buildable. The Next.js app keeps its own build under `ui/`.
The Hugo site stages its pinned theme dependencies in the site build directory.

Keep component implementation in a nested `internal/` package where other
applications must not import it. Public wire contracts, clients, and SDKs may
depend on client-side libraries and versioned contracts. They may not depend on
server persistence or controllers. A narrow shared package requires named
consumers and a defined owner. Existing public import paths remain supported
through the migration.

The CLI, MCP server, and UI use the Control API for management. The same CLI
binary also composes explicitly isolated adapters for local development and
database administration. Cross-component checks use direct import rules and
transitive binary dependency checks. Kubernetes client libraries are confined to
the operator and fleet projection adapters. The label selector implementation
may use Kubernetes label syntax without connecting to a cluster.

Move packages when the move enforces a boundary or improves the build.
Keep durable execution and data ownership under their existing contracts.


<!-- file: docs/adr/0033-robotelos-assistant-starts-as-a-react-agent.md -->

# ADR 0033: The Robotelos Assistant starts as a `react` agent

- **Status:** Accepted, 2026-11-27 (owner decisions A and B of that day).
- **Implemented:** no. TARGET. Only MA-ASSIST-01 (files and import test) is built. The `react` runtime it needs is not built.
- **Date:** 2026-11-27
- **Scope:** Which assistant is ported first, on which strategy, with which skills. Not who else may use it ([ADR 0034](0034-provided-agents.md)).
- **Depends on:** ADR 0020, 0024, 0029, 0030. Related: ADR 0025 (Proposed), ADR 0028.
- **Changes:** the statement that the built-in assistant follows the Goal Manager, Task Planner and Behavior Tree, in two places: [ROBOTELOS-AGENT-ADRS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md), the table of owner decisions of 2026-11-22 (section 3, the last row), and [ROBOTELOS-AGENT-PRD.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-PRD.md), section 1 ("The built-in assistant uses it" under `goal_task`). For the first version of the assistant neither holds.
- **Evidence:** a survey of the earlier version repository and of this repository, done before this record; its facts are copied here and were not checked again for this record.

## Context

The earlier version offers every workspace a data-defined assistant, "Robotelos Assistant". It is rows in `apps/web/supabase/seed.sql` of that repository: one system prompt (about 1.4 KB), skills and platform MCP tools. It uses Azure GPT-4, at most 30 steps, temperature 0.2. Read tools run freely; write tools need approval. It forwards the user's token to the MCP server. The repository also holds a hand-coded service under `apps/`, which is legacy.

This repository has built part of an assistant on `goal_task`: capabilities compiled into the engine, one authoring journey and platform reads and writes (ledger rows I14, E14, E15, E16, E17 of [ROBOTELOS-AGENT-PROGRESS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md)).

## Decision

1. **Port the data-defined "Robotelos Assistant" as a `react` agent first:** its system prompt, its skills and the platform MCP tools. The legacy hand-coded agent service is not ported.
2. **A `goal_task` version is a later iteration.** Then the two versions are compared.
3. **The first version has five skills:** `discovery`, `models-and-prompts`, `agent-builder`, `skill-studio`, `platform-ops`.
4. **Flow designer, automation and testing lab are migrated later,** because their features do not exist. *Proposal, not an owner decision (the owner has not objected):* the persona and mock-user MCP tools exist but wait with the testing lab; `discovery` may still list personas and mock users.
5. **`discovery` leaves out** test cases, automations, conversation flows, analytics and resources. *Proposal, not an owner decision (the owner has not objected):* the addition "until those exist".
6. **Until [ADR 0034](0034-provided-agents.md) is built, the assistant lives in one account.**

## What stays

- **[ADR 0020](0020-two-execution-strategies-goal-task-and-react.md) decision 3:** a `react` run uses Skills and MCP tools, never capabilities. The assistant gets no exception.
- **[ADR 0030](0030-built-in-agent-as-platform-customer-and-one-goal-authority.md):** the assistant is a platform customer. It acts with the person's authority and has no privileged path.
- **The `goal_task` assistant work already built** (ledger rows I14, E14, E15 to E17) is kept. It is the base of the later `goal_task` version.
- The comparison of the two versions follows [ADR 0028](0028-measurement-and-the-small-model-benchmark-protocol.md).

## Dependencies

None of these is met today.

| Dependency | State |
|---|---|
| The `react` runtime (row R2 of the [roadmap](../architecture/robotelos-agent/ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md)) | Not built |
| The admission gates of ADR 0020 decision 6: a gate is lifted only when the process behind it can run a `react` release end to end; the fleet agent's gate is the last, and until then a rollout of the assistant is reported `Blocked` | `react` is refused |
| Calling the platform MCP tools with the person's authority ([ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md), [ADR 0025](0025-delegated-credentials-for-mcp-servers.md)) | OPEN. ADR 0029 covers the engine's calls to the Control API, not tool calls to an MCP server. ADR 0025 is Proposed; today's rule for a `forwardUserToken` server is to fail closed (`needs_live_session`) |
| Approvals in `react` ([ADR 0024](0024-react-on-the-operation-ledger.md); ReAct tasks 20 to 23) | Not built |
| Skills in `react` (ReAct tasks 26 and following) | Not built |

## Survey of the tools

What the skills of the earlier version need, counted against the MCP tools of this repository.

| Skill | Covered | Partly | Missing | First version |
|---|---|---|---|---|
| `discovery` | 9 | 2 | 8 | yes |
| `models-and-prompts` | 8 | 2 | 0 | yes |
| `agent-builder` | 8 | 4 | 3 | yes |
| `skill-studio` | 9 | 0 | 0 | yes |
| `platform-ops` | 12 | 0 | 3 | yes |
| testing lab | 9 | 0 | 10 | later |
| flow designer | 3 | 0 | 7 | later |
| automation | 0 | 0 | 10 | later |

Known gaps:

- No MCP tool lists environments. The Control API has `ListEnvironments`.
- No MCP tool deploys, rolls out or promotes. The Control API has `DeployAgentVersion`, `ApplyAgentRollout` and `RequestPromotion`. The rename of `AgentVersion` to `AgentRelease` (story MA-DECL-33) is pending. *Note (2026-11-27):* the rename is merged; `DeployAgentVersion` is `DeployAgentRelease` now, and the MCP tools are `create_agent_release` and `list_agent_releases`.
- No RPC at all creates or deletes an environment, or serves resources or analytics.
- `list-prompt-versions` works per prompt, and there is no separate tool for personalities.

## Open

Not decided by the owner.

- The model of the assistant, its step limit and its temperature. (The earlier version: Azure GPT-4, 30 steps, 0.2. ADR 0020 decision 7 sets a default of 10 and a cap of 50.)
- Which account holds the assistant.
- How a tool call carries the person's authority (see Dependencies).
- Whether missing tools of the five skills are built before the first version, or the skill text leaves them out. Decision 5 settles this only for the items it names.

No credential is copied from the earlier version.

## Consequences

- The first version of the assistant is not Goal-based. What a Goal gives a person comes with the `goal_task` version.
- The tasks are MA-ASSIST-01 to 06 in [ROBOTELOS-AGENT-TASKS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

## Verification

MA-ASSIST-01 is built (files and import test, `TestTheAssistantFilesImportFromTheCommandLine`). The others are not built.


<!-- file: docs/adr/0034-fleet-agent-and-operator-ownership.md -->

# ADR 0034: Fleet agent and Kubernetes operator ownership

- **Status:** Accepted
- **Implemented:** The projection and reconciliation split exists today. See [the migration plan](../architecture/monorepo-migration.md) for build and dependency checks.
- **Depends on:** [ADR 0013](0013-separate-control-plane-and-data-plane-databases.md), [ADR 0014](0014-shared-runtime-pools-no-workload-per-agent.md), and [ADR 0015](0015-fleet-sync-watch-manifest-and-observation-streams.md).

## Decision

The Control Plane's PostgreSQL database is authoritative for fleet intent. The
Fleet Agent initiates outbound synchronization, verifies and caches snapshots,
activates compiled releases, and reports observations. Its optional Kubernetes
adapter is the sole writer of the desired `AgentRuntimePool.spec`.

The Kubernetes Operator reconciles pool-owned Deployments, Services, and HPAs.
It writes pool status and handles finalizers. Use separate Deployments, service
accounts, and RBAC for the Fleet Agent and Operator. The operator has no
Control Plane credential. The Kubernetes-free fleet path disables pool projection
and retains release activation and observation.

Keep release activation separate from infrastructure reconciliation. A
configuration-only release changes the release store without changing a workload.
Preserve last known good releases across disconnects, reject stale revisions,
and preserve active run release pins and fencing.


<!-- file: docs/adr/0034-provided-agents.md -->

# ADR 0034: Provided agents: one account's agent offered to every account

- **Status:** Accepted as direction, 2026-11-27 (owner decision C of that day). Deferred to a later point. The design is OPEN.
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-27
- **Scope:** How an agent that one account owns can be used by every account. The first case is the Robotelos Assistant ([ADR 0033](0033-robotelos-assistant-starts-as-a-react-agent.md)).
- **Depends on:** ADR 0023, 0030, 0033.

## Context

The earlier version offers its assistant to every workspace through a publisher account and a mark on the agent that only a super admin can set (`apps/web/supabase/schemas/29-y-provided-agents.sql` of that repository; from a survey, not checked again for this record). This repository has no such mechanism: an agent belongs to one account, and the data plane admits it only for that account ([ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md)).

## Decision

1. The direction is accepted: Robotelos will be able to offer one account's agent to every account.
2. It is deferred. Until it is built, the assistant lives in one account (ADR 0033).

Nothing else is decided.

## Proposed properties

Proposals, not decisions.

- A publisher account publishes the agent and rolls it out.
- Only a platform admin can mark an agent as provided.
- Other accounts can use it and cannot change it.
- It acts with the authority of the person who is chatting (ADR 0030 decision 1).
- The conversation stays in that person's account.

## Open questions

- Who pays for the model and holds its key, and which usage limits apply.
- What another account may read of the definition, the prompts and the skills.
- The relation to the visibility of ADR 0023 (`public`, `internal`) and to ReAct task 16a.
- Rollouts and versions per account.
- The same operations on CLI, MCP tools and web UI.
- Audit.

## Consequences

- No work that depends on this starts before its design is agreed with the owner. The task is MA-ASSIST-06 in [ROBOTELOS-AGENT-TASKS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).
- Account isolation is unchanged until a design is accepted.

## Verification

None: nothing is designed in detail or built.


<!-- file: docs/adr/0035-fine-grained-authorization.md -->

# ADR 0035: Fine-grained authorization: extend the native model, no relationship store now

- **Status:** Proposed, 2026-11-30. Not agreed by the owner, except the two decisions under "Agreed so far".
- **Implemented:** no.
- **Date:** 2026-11-30
- **Scope:** How Robotelos decides what a person, an agent and an execution may do; delegation and task-scoped rights; whether an authorization engine is added. Not authentication, not tenant isolation in storage (ADR 0013, 0023), not user credentials for third-party servers (ADR 0025).
- **Depends on:** ADR 0002, 0013, 0018 (decision 18), 0019, 0020 (decision 10), 0029.
- **Evidence:** the analysis, model, threat model, plan and test scenarios in [architecture/authorization/README.md](../architecture/authorization/README.md); the relationship model in [architecture/authorization/MODEL.md](../architecture/authorization/MODEL.md). Code was read, not run. External facts are from a research pass of 2026-11-30.

## Agreed so far (2026-11-30)

The owner decided:

1. OpenFGA is not introduced for now.
2. Robotelos needs a separate invoke right (proposed name `agents.invoke`, following the permission names in `runtime/controlplane/core/core.go`).

Product requirement: a tenant (owners, maintainers, developers) defines and deploys agents which are then used by parties (persons and organizations that are not members; first called end users).

Nothing else in this ADR is agreed, including the default holders of the invoke right. The direction for parties was decided later that day in [ADR 0036](0036-party-access-to-agents.md): `agents.invoke` is the permission for members; parties are admitted by an audience per deployed agent.

## Context

Authorization today is account roles in Postgres, ownership rules (personal resources, run owner, obligation responders), conversation membership and row level security. There are no groups, no resource hierarchy and no per-resource sharing between users.

What is missing is of another kind. The capability policy allows everything (PRD invariant 9 is not met), it is asked at plan admission and not at dispatch, and there is no right that is scoped to one task, delegated with attenuation and revocable while work waits or retries. Such a right has to agree with the Operation ledger and fencing at the moment of dispatch.

ADR 0007 (Proposed) and ADR 0018 decision 18 (Accepted) both say: a role table in Postgres until it is not enough.

## Decision (proposed)

1. **Do not introduce OpenFGA now.** There is no relationship graph to evaluate. The hard problem is transactional state next to the ledger, which a separate store cannot give: it offers no consistency token, and it would add a second source of truth and an availability dependency for a data plane that runs on its own.
2. **Extend the existing seams; add no third interface.** The account execution policy is an implementation of `taskplanner.Policy.Authorize(account, key)`. Control Plane permission checks stay behind the check ADR 0018 calls the `Authorizer` (today `core.Require`; no Go interface of that name exists yet). No provider interface for an external engine is added before a trigger fires.
3. **Postgres stays the source of truth.** The role table, ownership checks and row level security stay. Attribute conditions are typed Go predicates over trusted values; there is no policy language. [hybrid-control-plane-prd.md](../architecture/hybrid-control-plane-prd.md) section 15 says "RBAC/ABAC" and needs amending to say this.
4. **Delegation and task grants are native rows** in the data database: account, grant id, parent grant, the user on whose behalf, the actor chain (agent and release, execution, task), actions, resource selectors, expiry, revocation time and epoch, creator. A child is a subset of its parent.
5. **Effective right** = the release capability list (frozen with the planning Operation, ADR 0019 decision 2; an upper bound only) ∩ account execution policy ∩ the invoking user's current invoke right on that agent and their other permissions ∩ the task grant. Policy, grant and user permission are checked again at every dispatch, including resume and retry.
6. **Across the two planes.** The grant is checked in the engine's dispatch transaction. The data plane has no membership tables, so the user's permission is checked live by the Control API through the signed delegation (ADR 0029) for platform effects. For effects local to the data plane, recommended first: the same live check for consequential effects, fail closed. The alternative is a replicated snapshot with a stated staleness bound (ADR 0013 decision 6, open). A refusal before anything was sent is "not applied"; a refusal on any attempt after the first is `UNKNOWN` (ADR 0029 decision 4).
7. **The two strategies stay separate.** `goal_task` asks with capability ids; `react` asks with the key `mcp` (ADR 0020 decision 10), and one answer never serves the other.
8. **Triggers to revisit OpenFGA:** per-resource sharing between users; groups or teams; a resource hierarchy (projects, folders); cross-account sharing beyond what provided agents need (ADR 0034, on another branch); reverse queries that SQL cannot serve. Then it answers relationship questions only, never tenant isolation, fencing, approvals or task grants, under these conditions: server at least 1.23.0 (re-verify the advisories of 2026-11-23); private network; authentication on (the default is none); pinned model id; outbox sync with `ReadChanges` reconciliation; `HIGHER_CONSISTENCY` for revocation-sensitive checks; fail closed; `ListObjects` never treated as complete. Party audiences store no row per party and agent ([ADR 0036](0036-party-access-to-agents.md) decision 3). If sharing or per-resource roles arrive, "no OpenFGA" is re-opened (ADR 0036 decision 11).
9. **No OPA** for application decisions (it stays a choice for infrastructure and admission control) and **no Cedar** now. Cedar (`cedar-go`) is the candidate if customers must write their own policies.

## Conflicts with accepted decisions

These need an amendment before the slice that depends on them; this ADR does not make them.

- **ADR 0013** says control plane downtime does not stop running or new executions of distributed releases. The live check of decision 6 stops consequential data-plane effects when the Control API is unreachable.
- **ADR 0020 decision 10** says no second field is added to the engine's policy and provider seams. `Authorize(account, key)` carries no subject, run or grant. The grant check needs no new seam (engine SQL in the dispatch transaction); the live user check for data-plane effects does.
- **ADR 0029 decision 8** gives stopping to the run owner only. An account-level stop or revocation would widen it.

## Alternatives considered

| | Gives | Costs | Verdict |
|---|---|---|---|
| A. Extend the native model | One database and transaction for rights, ledger and fencing; no new service; RLS stays | We build grants, attenuation and lists ourselves; no graph queries | **Chosen** |
| B. OpenFGA now | Relationship model, reverse queries, a known tool before sharing arrives | Tuple sync and drift; no atomic check with the ledger; extra service to secure and run; recent correctness advisories | Later, on a trigger |
| C. SpiceDB | ZedTokens give read-after-write; expiring relationships | Same duplication and dependency; no CNCF membership found | Compare again with B on a trigger |
| D. OPA | Mature, expressive, central policy | Data must be shipped to it; bundle distribution makes revocation eventual | Not for application decisions |
| E. Cedar | Analyzable policy language, in-process library | `cedar-go` lacks a stable validator, templates and stable partial evaluation; hosted Verified Permissions locks in | Candidate for customer-authored policy |
| F. Capability tokens (Biscuit, macaroons) instead of grant rows | Offline attenuation; verifiable without a database | Revocation needs a list that must be read anyway; a bearer secret in workers and sandboxes; harder audit | Rejected while every check is at the engine; revisit for effects verified outside Robotelos |

## Consequences

- Rights, ledger and fencing commit together; revocation of a grant is exact at dispatch.
- The user's permission is not exact for data-plane effects: a race between check and effect remains and is documented.
- Every consequential dispatch costs a local check (hypothesis: p99 at most 5 ms added, to be measured) and, with the recommendation, a Control API call.
- Moving to a relationship store later means projecting facts that stay owned by Postgres. The shared conformance cases keep the two comparable, not identical: consistency, list completeness, latency and failure modes differ.
- Users see new things (execution policy, grants, decisions), each on CLI, MCP and web.

## Open

The questions of [section 12 of the analysis](../architecture/authorization/README.md#12-open-questions-for-the-owner); several party questions are answered by [ADR 0036](0036-party-access-to-agents.md). The effective right of decision 5 is written for members; how it reads for a party is open.

## Verification

None: nothing is built. The plan's slices carry the acceptance criteria; the test scenarios are AZ01 to AZ18 and AZP1 to AZP5.


<!-- file: docs/adr/0036-party-access-to-agents.md -->

# ADR 0036: Party access to agents

- **Status:** Accepted as direction, 2026-11-30 (owner decisions). The detailed design is open. Agreed are only "Agreed decisions" and the amendment of ADR 0029 that the owner confirmed (first paragraph of "Amendments and conflicts").
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-30
- **Scope:** How people and organizations that are not account members use a tenant's deployed agents: identity, admission, tools, their own connections, visibility of their data, channels, limits, retention. Not the rights of Members ([ADR 0035](0035-fine-grained-authorization.md), Proposed).
- **Depends on:** ADR 0002, 0005, 0013, 0023, 0029, 0035. Touches ADR 0007, 0025, 0031, 0032.
- **Detail:** [architecture/authorization/party-access.md](../architecture/authorization/party-access.md) (PROPOSED design: flows, enforcement, threats, slices, tests).

## Context

Tenants define and deploy agents that others use. Today only account members get a conversation token (`runtime/controlplane/internal/conversationaccess/issuer.go:85-87`; code claim carried over from the [authorization analysis](../architecture/authorization/README.md), gap G16). The [PRD](../PRD.md) (section 2) already names the persona "Customer or represented party".

**Member** means a person with a membership in the account (builders are Members). **Party** is defined below. The term Party is taken from TM Forum and kept deliberately.

## Agreed decisions (owner, 2026-11-30)

1. **Party.** A person or an organization, under exactly one tenant, never automatically an account member.
2. **Identity** comes from the tenant's system by token exchange. Robotelos stores no passwords for parties.
3. **Invoke right.** For parties it is an audience per deployed agent; no row is stored per party and agent. ADR 0035's `agents.invoke` is the permission for Members; the audience is how parties are admitted.
4. **Own integrations.** Parties will have their own third-party integrations, chosen from a per-agent catalog that the tenant sets. No arbitrary services.
5. **Tool classification.** *shared* (tenant credential, same for all); *party-filtered* (the platform passes a signed party id and the tool filters; the tenant vouches, Robotelos cannot verify); *acts as party* (the party's connection); *unclassified* is blocked for parties and is the default. The model never chooses the party. The party's sign-in token is never passed to a tool. For now, EVERY write or send action needs the party's confirmation. An open option, mentioned by the owner and not rejected, NOT agreed: the tenant may later mark individual actions harmless. At identifier level there are no writes (decision 7). Inferred, to be confirmed by the owner, NOT agreed: unknown or withheld numbers get no writes either (from "shared only" and their lower trust). So write or send through a shared tool is blocked for both, and needs confirmation when logged in.
6. **Visibility.** A party sees only conversations it takes part in. Members see operational data by default. Reading transcripts needs its own right, and every access is logged with person and reason. A Member who takes over a conversation is a visible participant. Builders see test parties fully. A second row level security layer per party is added; its performance is to be measured.
7. **Phone and messenger.** A channel service is its own principal; the account comes from the channel configuration. Two assurance levels: *channel identifier* and *logged in*. Step-up is a login link (no Robotelos PIN or password). Agreed 2026-11-30, all together: a conversation is upgraded only if the signed-in party already owns the channel identifier; the link goes only to that identifier; and after sign-in a code is shown that must be entered in the same call or chat. The owner was told that a residual risk remains: someone is talked into passing on the code. At identifier level: shared tools; party-filtered reads only if the tenant allows it per tool; no writes; never acts-as-party. Unknown or withheld number: shared only. Audience and tool release state a minimum level.
8. **Party records.** A party is created automatically at its first exchange (the tenant may disable this); an unknown caller is a provisional party. An identity belongs to exactly one party per tenant. Identities are linked only with proof by the party or through the tenant backend API (audited), never because e-mail or phone match. Agreed 2026-11-30: the first linking of a number starts in the party's app, no longer in the running call (this changes the earlier in-call linking of this decision). Consequence: a first-time caller cannot upgrade mid-call. That first linking needs proof of control of the identifier. Linking through the tenant backend API stays. At identifier level no earlier conversation content is available. Provisional history is not carried over. The tenant can unlink.
9. **Party connections.** Robotelos keeps the party's refresh token for a service it connects, with explicit consent that also covers absence, bounded in time and revocable. It is encrypted per account and party, opened only by a control-plane broker at call time, never visible to model, builders, runtime or tool processes, and checked on every call. Otherwise the task waits and the party is asked. There is never a fallback to the tenant credential. **A real key service and an own threat model are needed before building.**
10. **Limits.** Per party (messages per minute, concurrent conversations, open background tasks, model cost and voice minutes per day), per agent audience and per tenant; a shared small pool for unknown callers; token exchange attempts per client limited before the identity provider is called. Cautious defaults are on; the tenant may adjust them, also per segment. The gateway enforces rates; the engine enforces budgets before model and tool calls. Work waits and does not fail silently. Test parties are counted separately. No billing of end customers. A budget can be overshot by one call.
11. **Organizations** only group persons (audience, shared limits, signed organization id for filtering). Only persons sign in; conversations and connections belong to a person. Sharing, organization-owned connections and organization roles are later. **If sharing or per-resource roles arrive, that re-opens the ADR 0035 decision "no OpenFGA".**
12. **Retention and erasure.** The tenant sets retention periods per data class, with defaults; provisional parties expire sooner. The tenant backend API triggers export and deletion. Deletion removes conversation content, identities, recordings, memory and connections (revoked at the provider where supported). Audit and effect records remain without content, under a pseudonym. Running tasks are cancelled first and ambiguous effects are recorded. Every new data kind must be attributable to a party. Backups and model providers are not covered automatically. Legal review is needed.

For everything manageable, CLI, MCP and web UI work the same. Only the party can give consent.

## Step-up: closed design and residual risk

A login link alone could upgrade an attacker's session: by session fixation, a forwarded link or a spoofed caller ID, the person who signs in would raise the level of a call or chat that someone else controls. The agreed conditions of decisions 7 and 8 close this by design (nothing is built or tested). **Residual risk:** someone is talked into passing on the code.

PROPOSED, not agreed: the proof of control at first linking is a code sent to the identifier; the platform checks the code entered in the call or chat, never model or conversation text.

## Amendments and conflicts

**Amendment confirmed by the owner (2026-11-30), for party connections ONLY.** Accepted [ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md) decision 2 ("Robotelos stores no password and no refresh token": "no refresh token") and decision 1 ("no permanent grant") are amended: decision 9 above applies to party connections. In decision 1, the part that a prior decision is not treated as a grant changes; that the grant is checked again at use still holds. Members are unchanged. The existing ADR text is not edited; this ADR records the amendment.

Follows from the same decision, party connections only:

- [ADR 0025](0025-delegated-credentials-for-mcp-servers.md): the broker question is decided (a control-plane broker). Its decided part 1 ("no stored user credential", also refresh tokens) no longer holds for party connections, and its proposed part 3 (a broker *in the engine*) does not apply to them.
- [ADR 0007](0007-web-architecture-and-identity.md) (Proposed) decision 3 states the same rule and is touched in the same way.

Conflicts and touched texts that still need their own amendment before the slice that depends on them:

| Text | Conflict |
|---|---|
| ADR 0023 decisions 5 and 6 | Decision 5: "A team agent is reachable by the members of the account that the rollout's selector admits". Decision 6: the directory answers "known" only if, among its conditions, the subject rule admits the principal. Neither admits a party |
| ADR 0029 decision 5 | The subject is the control-plane user id carried in the conversation token; a subject of another form is refused. A party is not a control-plane user |
| ADR 0025 decision 2 (decided, round one) | It fails closed: the call is `FAILED` with `needs_live_session` and the model continues. Decision 9 above: the task waits and the party is asked |
| PRD section 6, RLS step 3; ADR 0013 | Tenant resolved from membership at ingress; the data plane has no membership tables |
| ADR 0005, open question 3 | Asks for an own ADR for production end-user authentication. This ADR gives the direction; production details are open |
| ADR 0013, consequences | A control-plane broker makes acts-as-party calls depend on control plane availability |
| ADR 0032 | Party tokens are credentials beside its versioned ones; proposed there and not decided: a refresh is not a new version |
| ADR 0031, ADR 0004 (Proposed) | Purge and erasure. ADR 0031 covers authored versions only; conversation and ledger erasure is ADR 0004's subject |

## Proposed, NOT agreed

1. Default audience of an agent: members only.
2. The transcript right is held by owner and maintainer by default.
3. Exchange hardening taken from the TypeScript earlier version (the earlier repository): confidential client; account derived from the registered issuer, never from a claim; a 5-minute conversation token, so the gateway keeps one issuer; audience from an allowlist; rate limit before the identity provider; audit of every attempt; `jti` revocation; `real` or `test` party category set by the server.
4. Model connection owner (account or party) in the data model now, behaviour built later.
5. Confirmation of a write or send comes from an authenticated party session and is bound to the exact effect ([PRD](../PRD.md) approvals: actor, effect fingerprint, policy, expiry, one-time consumption). It never comes from model or conversation text. How to reach such a session on messenger or voice is open (open item 6). Writes of background `goal_task` work wait for it.
6. The engine's fenced `DISPATCHING` commit (ADR 0002, 0026) precedes any broker call. A broker failure before anything was sent is "not applied"; if something was possibly sent, it is `UNKNOWN`. An ambiguous token refresh (rotated refresh token) is not an effect, but may break the connection: the task waits and the party reconnects.
7. The audience is checked again at engine dispatch.

## Open items

1. The party dimension in the ADR 0029 dispatch scope (the engine calls on behalf of a party; today a subject is a control-plane user).
2. Which database holds parties (ADR 0013).
3. Consent revocation flow and what happens to waiting tasks.
4. Ledger rows (ADR 0002, 0026) must hold party references only, never content, so that deletion does not rewrite the ledger. Today they hold inputs, results and errors (ADR 0026).
5. Identity linking and just-in-time rules of the earlier version: not yet read.
6. Who may confirm on voice, and how a party's authenticated session is reached for a confirmation on messenger or voice. Whether the tenant may mark individual actions harmless (not agreed).
7. Performance of party isolation, and the scale to support.
8. Anonymous web widget: not covered.
9. How a call carries the party's access token if runtime and tool processes must not see it.
10. The earlier authorization [open questions](../architecture/authorization/README.md#12-open-questions-for-the-owner) 2 to 14, and the rest of 15, 18, 22 and 23.
11. Erasure and connection revocation while effects are `UNKNOWN`: the evidence that ADR 0029 decision 4 needs for reconciliation must stay readable.
12. Linking an identifier that another non-provisional party already holds. PROPOSED rule: the proof is refused, nothing moves silently, and only the tenant backend API can move it (audited). From a provisional party it moves after proof; earlier history is not carried over (decision 8).
13. Landlines and many VoIP numbers cannot receive a link or code, and withheld numbers have no identifier: those callers cannot step up.
14. Some messengers may restrict business-initiated messages, which would affect sending the link or code (unverified).

## Consequences

- A second kind of principal appears beside the Member: in tokens, the gateway, the engine, row level security, audit and every new data kind.
- Robotelos becomes a holder of third-party credentials for parties, a high-value target; building waits for the key service and the threat model.
- Parties' protection against other parties in party-filtered tools rests on the tenant's tool.
- Nothing here is modelled in `model.fga` or `model.fga.yaml`: **parties are not modelled yet.**

## Verification

None: nothing is built. Proposed slices, acceptance criteria and test scenarios are in the design document.


<!-- file: docs/adr/0037-release-versioning-and-publishing.md -->

# ADR 0037: Release versioning and publishing

- **Status:** Accepted, 2026-12-03 (proposed 2026-12-02). The owner agreed on 2026-12-03 that decisions 11 and 13 to 23 stand as written; owner decisions 1 to 10 and decision 12 were agreed before. Implementation is partial: R1, R2 and R3 are done; R4 to R8 are not.
- **Implemented:** partly. Slices R1 (the version package, `--version` and `robotelos version`, decision 12) and R2, and R3 (R3.1 to R3.9 done: the snapshot is verified by `make release-snapshot` on Windows and by the CI job `release build (snapshot)`, which ran on a pull request, see the plan R3.7; R3.6 by a Go test, R3.9 is a config line not exercised by it; archive SBOMs are proven in CI, image SBOMs are not) are built on the branch `feat/release-and-binaries`; the spikes were run on 2026-12-03. Checked on 2026-12-02 at `418aca1`, before R1: the repository had no git tag, no `.goreleaser.yaml`, no `internal/version` package, and no workflow that publishes an image, a chart or a GitHub Release (`.github/workflows` holds `ci.yml`, `flake.yml`, `license.yml`, `site.yaml`).
- **Date:** 2026-12-02
- **Scope:** How a build gets its version, which artifacts a release consists of, where they are published, how snapshots of `main` differ from releases, and how artifacts are signed. Not the product's API versioning, not the release of an agent (the compiled release of ADR 0013), not the documentation site.
- **Depends on:** [ADR 0008](0008-license-strategy.md), [ADR 0011](0011-two-servers-control-and-data-plane.md), [ADR 0013](0013-separate-control-plane-and-data-plane-databases.md), [ADR 0033](0033-monorepo-application-boundaries.md) (monorepo), [ADR 0034](0034-fleet-agent-and-operator-ownership.md) (fleet agent). Touches ADR 0033: see "Conflicts with accepted decisions".
- **Evidence:** the code and build files named in "Context" were read on 2026-12-02, not run. The statements about GoReleaser v2, cosign and GitHub come from the owner's research pass of 2026-12-02; the ones that were not confirmed are listed under "Not verified". Update 2026-12-03: R1 and R2 are done, R3 is done (R3.1 to R3.6, R3.8, R3.9 verified by `make release-snapshot` on Windows; R3.7 ran in CI on a pull request: its job succeeded, while other jobs of the same run failed in voice packages this branch does not touch; archive SBOMs proven in CI, image SBOMs not; arm64 images built on a runner without QEMU and inspected, not run), and the spikes R8.1, R8.4 and R8.5 were run (results in the plan, R8 table); the two Dockerfiles of decisions 16 and 17 were built on linux/amd64 and linux/arm64 and checked by hand with `--version` and the image contents.
- **Plan and tasks:** [architecture/release-and-publishing-plan.md](../architecture/release-and-publishing-plan.md).

## Decided by the owner (2026-12-02)

1. **Registry.** GitHub Container Registry only. No Docker Hub, no Homebrew tap, no Scoop bucket for now.
2. **Trigger.** A release is cut by a git tag `vX.Y.Z` (or `vX.Y.Z-rc.N`). There are two ways to make it, and both run the same workflow steps: **(a) the manual job (the normal way)**, a `workflow_dispatch` of `release.yml` with the inputs `version` and `dry_run`, which checks the version, runs the gate, waits for the approval of the protected `release` environment, creates the tag on the commit it runs on, and releases; **(b) pushing the tag by hand**, which stays supported. Nothing else creates a release. Amended 2026-12-02 on the owner's wish that releasing be one click. A tag created with the workflow's own `GITHUB_TOKEN` does not start another workflow, so the manual job tags and releases inside one workflow run. `dry_run` runs `goreleaser release --snapshot` and publishes nothing. Consequence for signatures: the signing identity of a manual release is the workflow at `refs/heads/main`, of a tag-push release `refs/tags/v...`; a `cosign verify` must accept both.
3. **Visibility.** The repository, the images and the charts are public.
4. **First release.** `v0.1.0`, preceded by `v0.1.0-rc.1`.
5. **Version stamping follows Go practice** and the way Kubernetes (`component-base/version`, `hack/lib/version.sh`), Argo CD (`common/version.go`, `-X` flags, dirty marker) and Gardener (build flags, effective version) do it: variables in one package, set by the linker, never edited by hand.
6. **Build once.** Each binary is compiled once per platform. Images package the prebuilt binary. No compiler runs inside a release image build.
7. **Tool.** GoReleaser v2, open source edition, as it works today:
   - `dockers_v2` is the current image pipe; `dockers` and `docker_manifests` are deprecated.
   - The image build context is a temporary directory that holds `linux/amd64/<binary>` and `linux/arm64/<binary>`; the Dockerfile uses `ARG TARGETPLATFORM`.
   - `extra_files` takes no wildcards.
   - `--snapshot` builds local images per architecture and pushes nothing.
   - The nightly feature is Pro only, so a nightly is a scheduled workflow that runs `release --snapshot`.
   - GoReleaser has no Helm support. Charts are built with `helm package --version X --app-version X` and pushed with `helm push oci://ghcr.io/<org>/charts`.
   - `goreleaser-action` installs neither buildx, cosign nor syft and does not log in to GHCR. The checkout needs `fetch-depth: 0`. The job needs `contents: write`, `packages: write` and `id-token: write`.
8. **Supply chain.** cosign keyless signatures for images, the checksums file and the charts; build provenance; SBOMs.
9. **The released CLI** needs no Robotelos server image and links no server code.
10. **A local installation without Kubernetes** must be possible, including more than one fleet on one machine. It is its own slice (R7 of the plan) with its own design check.

## Context

What exists on `main` (read at `418aca1`):

- **Six release binaries** under `cmd/`: `robotelos` (CLI), `robotelos-control-plane`, `robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-operator`, `robotelos-mcp-server`. Each `main.go` only calls `Execute()` of an application package (`runtime/app/*`, `operator/app/*`). `make binaries` builds them with `-trimpath` and no linker flags (`Makefile`, target `binary-%`).
- **No version.** Three applications each carry a private function that reads `runtime/debug.ReadBuildInfo` for the telemetry attribute `service.version`, and they disagree on the fallback: `"dev"` in `runtime/controlplane/app/main.go` and `runtime/dataplane/app/main.go`, `"devel"` in `runtime/app/cli/main.go` and `operator/app/fleetagent/main.go`. The MCP server and the operator report none. No binary answers `--version`. The CLI has no `version` command.
- **Images compile inside the image.** `deploy/app/Dockerfile` (one file, `ARG APP`, used by `make image-%`) runs `go build` and `go-licenses save` in a `golang` stage. `deploy/runtime/Dockerfile` builds a combined image with `/controlplane`, `/dataplane`, `/migrate`, `/mcp` and three migration directories; `deploy/gateway/Dockerfile` and `deploy/harness/Dockerfile` are older variants. `ui/Dockerfile` builds the Next.js application; it is not a Go binary.
- **The charts pull nothing.** `deploy/helm/robotelos-control/values.yaml` says "Images are built by scripts/k8s-install.sh and loaded into kind, never pulled" and names `robotelos-runtime:dev` and `robotelos-ui:dev`; `robotelos-data` names `robotelos-runtime:dev`, `robotelos-runtime-operator:e2e`, `robotelos-fleet-agent:e2e` and `robotelos/robotelos-data-plane:dev`. Both `Chart.yaml` files say `version: 0.1.0`, `appVersion: "dev"`. The combined runtime image is the default; per-binary images are optional overrides (`images.controlPlane`, `mcp.image`, `gateway.image`, `engine.image`).
- **Migrations in the charts** run the binary `/migrate` (`runtime/cmd/migrate`, not one of the six) from the combined image, against SQL directories copied into that image. The data chain (`db/data/migrations`) is applied alone because it shares version numbers with the control chain.
- **The image organization is not settled.** The only Robotelos image reference with a registry is `ghcr.io/robotelos-ai/robotelos-harness:dev` in `deploy/harness/k8s/harness.yaml`. The repository is `github.com/robotelos/robotelos`.
- **The CLI links server code.** `robotelos dev up` runs the gateway in the CLI process (`runtime/internal/devstack` imports `runtime/dataplane/gateway`, `runtime/dataplane` and `runtime/internal/persistence/postgres`). It needs Docker for PostgreSQL (`postgres:16-alpine`) and no Robotelos image. `robotelos db migrate` and `robotelos db rotate-epoch` link the PostgreSQL driver. ADR 0033 allows this ("The same CLI binary also composes explicitly isolated adapters for local development and database administration") and `.golangci.yml` exempts `dev.go`, `run.go` and `rotateepoch.go` from the management client rule.
- **CI** has no release job. `.github/release.yml` already groups the generated release notes by label.

## Decision

11. **One organization path.** Images are `ghcr.io/robotelos/<name>`, charts are `oci://ghcr.io/robotelos/charts/<chart>`. The organization equals the repository owner, so the workflow's `GITHUB_TOKEN` can push without a personal token. `ghcr.io/robotelos-ai/...` is corrected.

12. **One version package: `internal/version`** at the repository root. *Agreed by the owner on 2026-12-02, when they approved starting slice R1 on this design; built in R1.*
    - Why this path: the root `internal/` directory is importable by every package of the module and by nothing outside it, and it already holds what several applications share (`internal/serviceconfig` is used by `runtime/` and `operator/`). The package imports the standard library only, so no rule of `internal/architecture` or of Depguard is touched. An architecture test pins that.
    - Variables `Version`, `Commit`, `TreeState`, `Date`, set with `-ldflags "-X github.com/robotelos/robotelos/internal/version.<Name>=<value>"`.
    - Fallback when the linker set nothing: `runtime/debug.ReadBuildInfo` (the module version, and the settings `vcs.revision`, `vcs.time`, `vcs.modified`), so `go install .../cmd/robotelos@v0.1.0` and a plain `go build` in a checkout still report something true. Last fallback: `dev`.
    - `Info` with lower-camel JSON tags (`version`, `commit`, `treeState`, `buildDate`, `goVersion`, `platform`); `Get() Info`. A module version of `""` or `(devel)` counts as "not set" (an image build without `.git` reports `(devel)`), and a leading `v` is removed from the version whether it came from the linker or from the build information. For a plain build `buildDate` is `vcs.time`, the commit time.
    - `String(name)` returns one line, for example `robotelos-control-plane 0.1.0 (commit abc1234, built 2026-12-02T10:00:00Z, go1.27.4)`; a dirty tree adds `dirty, ` after the commit, and an unknown commit or date prints `unknown`. The platform is in the JSON only.
    - `HandleFlag(name, args, w) bool` prints that line when `--version` is the only argument. Every `cmd/*/main.go` calls it before `Execute()`, so a version query needs no configuration, no telemetry and no database. It handles only the sole argument, so it cannot collide with Cobra (CLI) or the operator's flag set.
    - Every server logs one line at start with `version` and `commit`, and passes the version to `otelsetup` as `service.version`. The private functions named in "Context" are removed.
    - `robotelos version [-o text|json]` prints the CLI's `Info`.
    - `Date` is the commit time, not the build time, so that two builds of one commit are equal.

13. **The git tag is the only source of the version.** There is no `VERSION` file. The version without the leading `v` is what binaries, images and charts carry; the tag and the GitHub Release keep the `v`. One program computes every derived value (version, image tags, chart version) from `git describe`, and Make, the Windows script and the workflows call it, so the rule exists once and has tests.

14. **Version formats.**

    | Build | Git state | `Version` | Image tags | Chart version (OCI tag) |
    |---|---|---|---|---|
    | Release | tag `v0.1.0` | `0.1.0` | `0.1.0` pushed by the release; the promote step adds `0.1` and `latest` after the smoke test (decision 19) | `0.1.0` |
    | Release candidate | tag `v0.2.0-rc.1` | `0.2.0-rc.1` | `0.2.0-rc.1` | `0.2.0-rc.1` |
    | Snapshot of `main` after a release | `v0.1.0-12-gabc1234` | `0.1.1-dev.12+abc1234` | `main`, `sha-abc1234`, `0.1.1-dev.12-abc1234` | `0.1.1-dev.12+abc1234` (`0.1.1-dev.12_abc1234`) |
    | Snapshot of `main` after a release candidate | `v0.2.0-rc.1-5-gabc1234` | `0.2.0-rc.1.dev.5+abc1234` | `main`, `sha-abc1234`, `0.2.0-rc.1.dev.5-abc1234` | `0.2.0-rc.1.dev.5+abc1234` (`..._abc1234`) |
    | Before the first tag | no tag, N commits on the branch | `0.0.0-dev.N+abc1234` | as a snapshot | as a snapshot |
    | Uncommitted changes | dirty tree | the above with `.dirty` appended to the build metadata; `TreeState` is `dirty` | never published | never published |

    - Release images carry only the exact version tag and no `sha-` tag: a release candidate and its final release can sit on one commit, so a sha tag would be overwritten. The commit is in the image label `org.opencontainers.image.revision`. `scripts/buildversion` still computes `sha-`, `X.Y` and `latest` for a tagged commit (it describes the commit); `scripts/release-env.sh release` keeps only the exact version, and `scripts/release-env.sh snapshot` passes the computed tags through, so a snapshot workflow must not push `latest` or the version tag on a tagged `main` head.
    - The snapshot after a release raises the patch number, so it sorts after the release. The snapshot after a release candidate appends `.dev.N` instead: `0.2.0-dev.5` would sort before `0.2.0-rc.1` under Semantic Versioning, `0.2.0-rc.1.dev.5` sorts between `rc.1` and `rc.2`.
    - `+` is not allowed in an image tag, so the image tag uses `-`. Helm writes `+` as `_` in an OCI tag and reads it back.
    - The short SHA is 7 characters, fixed by the program and not by git's own abbreviation. `Date` is the commit time in UTC (RFC 3339, `Z`). With no `+` in the version yet, the dirty marker is `+dirty` (`0.1.0+dirty`); otherwise `.dirty` is appended (`0.0.0-dev.12+abc1234.dirty`). A dirty tree has no image tags and no chart version, and the program reports `IS_PUBLISHABLE=false`. A shallow clone is refused with a message that names `fetch-depth: 0`.
    - `latest` and `X.Y` move only for a release without a pre-release part. A release candidate never moves them. `main` moves only for a snapshot of `main`.
    - Every image carries the OCI labels `org.opencontainers.image.source`, `.version`, `.revision`, `.created`, `.licenses` (`Apache-2.0`), `.title`.

15. **Artifacts.**

    | Artifact | Content | Built by | Published to |
    |---|---|---|---|
    | CLI archive `robotelos_<version>_<os>_<arch>` | `robotelos`, `LICENSE`, third-party license texts | GoReleaser `builds`, `archives`; linux, darwin, windows on amd64 and arm64 | GitHub Release |
    | Server archive `robotelos-server_<version>_<os>_<arch>` | `robotelos-control-plane`, `robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-mcp-server`, `robotelos-migrate`, licenses | the same | GitHub Release |
    | Load test archive `robotelos-load_<version>_<os>_<arch>` | `robotelos-load` (developer load test tool), `LICENSE`, third-party license texts | GoReleaser `builds`, `archives`; linux, darwin, windows on amd64 and arm64; archive only, no image, not installed by the installers | GitHub Release |
    | `checksums.txt`, its signature, SBOMs | | GoReleaser `checksum`, `sboms`; signed by a workflow step (decision 21) | GitHub Release |
    | Image `robotelos-control-plane` | the binary, licenses | GoReleaser `dockers_v2`, linux amd64 and arm64 | `ghcr.io/robotelos/robotelos-control-plane` |
    | Image `robotelos-data-plane` | the binary (roles `gateway`, `engine`, `dispatch`), licenses | the same | `ghcr.io/robotelos/robotelos-data-plane` |
    | Image `robotelos-fleet-agent` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-fleet-agent` |
    | Image `robotelos-operator` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-operator` |
    | Image `robotelos-mcp-server` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-mcp-server` |
    | Image `robotelos-migrate` | the migrate binary and the three migration chains | the same | `ghcr.io/robotelos/robotelos-migrate` |
    | Image `robotelos-ui` | the Next.js application | `docker/build-push-action` (a Node build, not GoReleaser) | `ghcr.io/robotelos/robotelos-ui` |
    | Chart `robotelos-control` | | `helm package`, `helm push` | `oci://ghcr.io/robotelos/charts/robotelos-control`, and the `.tgz` on the GitHub Release |
    | Chart `robotelos-data` | | the same | `oci://ghcr.io/robotelos/charts/robotelos-data` |
    | Quickstart Compose file | | copied from `deploy/` | GitHub Release |

    Not released in `v0.1.0`: the harness image (`deploy/harness`, "Not built or run in CI yet" by its own header), the voice gateway (`voice/Dockerfile`, built with cgo, so it cannot follow rule 6 without a cross toolchain), the console (`apps/console`), the chart `robotelos-observability-dev` (development only), and a CLI image.

16. **One image per binary; the combined runtime image is retired.** The image name is the binary name, which is what `make image-%` and the chart overrides already assume. The release Dockerfile only copies: a pinned distroless base (`gcr.io/distroless/static-debian12:nonroot` by digest), `ARG TARGETPLATFORM`, `COPY $TARGETPLATFORM/<binary>`, the license directory, `USER nonroot`, `ENTRYPOINT`. The entrypoint of every image is the fixed path `/usr/local/bin/app`: the Dockerfiles `COPY $TARGETPLATFORM/<binary>` to it, because `ENTRYPOINT` cannot use an `ARG`. No `ENV` and no `EXPOSE` are kept (the charts set the environment). A test (`internal/architecture/release_dockerfile_test.go`) holds the Dockerfiles to an allowlist of instructions. The charts move from `images.runtime` with a `command:` per container to one image per container. `deploy/app/Dockerfile` stays for local builds until the local scripts use the release path; `deploy/runtime/Dockerfile` and `deploy/gateway/Dockerfile` are deleted when nothing refers to them.

17. **Migrations get their own image and binary name.** `runtime/cmd/migrate` is built as `robotelos-migrate`. R8.4 is answered (spike of 2026-12-03): a directory works in `extra_files`, so the migrate image copies the three chains directly, `db/migrations` to `/migrations/app`, `db/control/migrations` to `/migrations/control` and `db/data/migrations` to `/migrations/data`. The embed fallback (all three chains inside the binary, one selected by a setting) is not needed.

18. **Charts.** Chart `version` and `appVersion` are set at package time and are equal. Each image value is `registry` / `repository` : `tag`, with `tag` empty by default and falling back to `.Chart.AppVersion`; an optional digest wins over the tag. The registry is one value, so a mirror is one override.

19. **Publication is gated, and `latest` moves last.** The release workflow runs the full gate before anything is built. GoReleaser creates the GitHub Release as a draft. A smoke test then installs the published artifacts (CLI archive, images and charts on kind). Only when it passes does the workflow publish the draft and, for a stable version, move `latest` and `X.Y`. A broken release therefore never becomes what a new user gets by default. A published version is never overwritten: a fix is a new tag.

20. **Snapshots.** Every push to `main` and a nightly schedule run `goreleaser release --snapshot`, then the workflow itself pushes the per-architecture images, joins them into multi-architecture tags, and pushes the charts with the snapshot version. A snapshot is not a GitHub Release; its archives are workflow artifacts. A scheduled job deletes snapshot images and charts older than 30 days and never touches a version tag, `latest` or `main`.

21. **Signing and provenance.** cosign keyless (GitHub OIDC), run in workflow steps by digest after the push (not GoReleaser `signs`; amended 2026-12-03 with the owner's OK), signs every image digest, `checksums.txt` and every chart digest. SBOMs are generated for archives (GoReleaser `sboms`) and for images (per-platform signed SPDX attestations made by `cosign attest` after the push; amended 2026-12-03, owner agreed; see Not verified 1a). Build provenance is attested for archives and images. The quickstart shows the `cosign verify` command with the expected identity (the release workflow of this repository, at `refs/tags/v*` for a release made by pushing a tag, or at `refs/heads/main` for one made by the manual job; the command accepts both, see decision 2).

22. **The CLI stops linking server code** (owner decision 9). `robotelos dev up` starts the released server binaries as child processes: it looks next to its own executable, then on `PATH`, and refuses a server whose major and minor version differ from its own. A transitive architecture test replaces the Depguard exemption of `dev.go`. Whether `robotelos db migrate` and `db rotate-epoch` also leave the CLI is an open question.

23. **Parity.** `robotelos version` reports the build of the client, which is not a Control API capability, so the parity rule (CLI, MCP, web UI) does not apply to it. The MCP server reports its build in the `serverInfo` of `initialize` (today the literal `"v1"` in `runtime/internal/mcpapi/mcpapi.go`), and the UI shows the version it was built from. A "server version" call of the Control API is not part of this ADR; if it is added, it is added to all three surfaces.

## Conflicts with accepted decisions

- **ADR 0033** (Accepted) lets the CLI compose "explicitly isolated adapters for local development and database administration". Owner decision 9 and decision 22 end the local development part of that sentence. ADR 0033 is amended when decision 22 is built, not before.
- **ADR 0011** (Accepted) keeps two server programs with roles. Nothing here merges them: the "same binary started again as a fleet" of owner decision 10 is realised with the existing three server binaries (see the plan, slice R7), unless the owner asks for one multiplexing binary (open question 2).

## Alternatives considered

- **A `VERSION` file in the repository.** It needs a commit for every release and can disagree with the tag. Argo CD and Gardener keep such a file; Kubernetes derives the version from `git describe`. A tag-only scheme has one source.
- **Variables in each `main` package** (GoReleaser's default `main.version`). Six copies, and library code (telemetry, startup log) cannot read them.
- **Only `debug.ReadBuildInfo`, no linker flags.** It works for `go install module@version`, but a build from a checkout reports a pseudo-version that is not the tag-derived snapshot version, and a build from a source archive reports nothing.
- **Compile inside the image** (today's `deploy/app/Dockerfile`). The binary in the image is then not the binary in the archive, the arm64 image needs emulation or a cross build inside Docker, and the build depends on `.dockerignore`.
- **Keep the combined runtime image as the released image.** Smaller chart change, but one image then holds four binaries with different exposure, and its tag says nothing about which process runs.
- **ko** for images. It builds from source per image, which breaks "build once", and it does not produce the archives.
- **A separate chart repository on GitHub Pages.** OCI in GHCR needs no index file, and signing and retention work as for images.
- **A rolling `nightly` GitHub Release.** It needs GoReleaser Pro or a hand-written replacement; snapshot images and workflow artifacts cover the need.

## Consequences

- A stranger can install a named version from public artifacts and verify where it was built.
- The charts change shape (one image per container, tag from `appVersion`). `scripts/k8s-install.sh`, `scripts/k8s-e2e.sh` and `deploy/helm/README.md` change with them.
- Two image build paths exist until the local scripts use the release path. The plan removes the old one; until then they can drift.
- `--version` is handled before configuration is read. A process started with only `--version` never starts a server, which is the point, and is a behaviour change for anyone who passed that string by accident.
- Snapshot publishing on every push to `main` costs CI minutes and registry storage; the retention job bounds the storage.
- Moving `latest` after the smoke test means a failed smoke test leaves a draft release and versioned images that nobody is pointed to. They are deleted by hand or superseded by the next tag.
- The CLI archive alone no longer runs a local stack: `dev up` needs the server archive next to it.

## Not verified

1. (Resolved 2026-12-03, R8.1.) `dockers_v2` builds linux/amd64 and linux/arm64 images from prebuilt binaries on a Linux runner without QEMU: in the CI log of job 144107525976 `docker buildx inspect --bootstrap` lists no linux/arm64 platform, and the arm64 images were built and their architecture inspected. Copy-only Dockerfiles need no emulation. The arm64 images were inspected, not run.
1a. Image SBOMs. The archive SBOMs are proven in CI (`12 SBOM files for 12 archives`). Approach chosen (owner decision 2026-12-03, owner agreed; amendment, status stays Accepted): signed SPDX SBOMs by `cosign attest` per platform digest (12 attestations: 6 images, linux/amd64 and linux/arm64) after the push, with `dockers_v2` `sbom: false` and `--provenance=false`. The signed SBOMs are the cosign ones; any unsigned buildx attestation entries (`unknown/unknown`) that a real publish might still add are ignored by the smoke test. Still UNVERIFIED: the syft `registry:` scheme, its flags and `--platform`; that syft reads the ghcr credentials from `docker login`; the format of the `imagetools` manifest listing; the keyless flags of `cosign attest` and `cosign verify-attestation`; whether attestations on platform digests resolve through ghcr; whether `--provenance=false` is accepted by `dockers_v2` `flags`. Nothing of this ran.
2. The arguments of `cosign sign` (by image digest) and `cosign sign-blob --bundle` in workflow steps, and the verify command in the smoke test. Amended 2026-12-03 with the owner's OK: signing runs in workflow steps after the push, not in GoReleaser `signs`/`docker_signs`, so every signature is made by digest. Plan task R8.2.
3. The exact GHCR login step next to `goreleaser-action` (`docker/login-action` with `GITHUB_TOKEN` is assumed). Plan task R8.3.
4. (Resolved 2026-12-03, R8.4.) A directory works in `extra_files`; see decision 17.
5. (Resolved 2026-12-03, R8.5.) `dockers_v2` passes `build_args`, so one Dockerfile with `ARG APP` serves the single-binary images; see decision 16.
6. Whether build provenance attestation needs the permission `attestations: write` in addition to the three of owner decision 7. Plan task R8.6.
7. Whether deleting old package versions with `actions/delete-package-versions` can remove the untagged per-architecture manifests of a tagged multi-architecture image. Plan task R8.7; the retention job is not switched on before this is answered.
8. (Settled in R1.) R1 was written from decision 12 with an earlier draft as reference only; no statement here depends on that draft.

## Open

Listed with a recommendation in the plan, section "Open questions for the owner".

## Verification

Nothing is built. This ADR is implemented when the acceptance criteria of slices R1 to R6 of the plan pass, and for decision 22 those of slice R7a.


<!-- file: docs/adr/0038-voice-heard-state-and-turn-detection.md -->

# ADR 0038: Voice barge-in, heard state (V3b) and turn detection (V3c)

- **Status:** V3b Accepted (owner, 2026-12-06 and 2026-12-07); V3c Proposed. On 2026-12-06 the owner approved findings 1 to 4 (M2 `total_ms` and value checks, M7 `question_event_id`, M8 inverted bind rule, M11 with its store reader method), the model note (M11) and the recording limits of ADR 0040. On 2026-12-07 the owner told the agent to follow its recommendations on the four open items: `method` "estimate" (M5), markers only for interrupted or unplayed messages plus every choice question (M6), a spoken re-ask (M10, question 4) and "estimate by rate" instead of "last sentence" (question 1). The details that follow from the approved findings (M3, M4, M9, M12, M13) were written by the agent and were not reviewed one by one in chat. V3c: nothing agreed; questions 2 and 3 are open. Proposed 2026-12-04, amended 2026-12-06 and 2026-12-07.
- **Implemented:** no. V3a (stop, resume after noise, hold and drop stale speech) is built and off by default (`BARGE_IN`). V3b and V3c are not built.
- **Date:** 2026-12-04 (amended 2026-12-06)
- **Scope:** What the system knows about how much of an agent message the person heard, and how the voice channel decides that a person has finished talking. Not the voice quality gates beyond Q6, and not the choice of speech services.
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md). Builds on [design-voice-barge-in.md](../architecture/design-voice-barge-in.md) (V3a, decisions B1 to B7; its section 4 is the design of V3b).
- **Closes:** the marker part of open question 7 of [conversation-model.md](../architecture/conversation-model.md) ("Protocol: shape of the interrupted-message marker"), which asks for an ADR or a slice in [protocol-slices.md](../architecture/protocol-slices.md) (slice 12 there). The shape of agent messages outside a turn stays open.
- **Evidence:** the code paths below were read in the worktree on 2026-12-06 and not run. A source design (a plan written against an older checkout) was re-checked line by line; what could not be re-checked is marked "not verified".

## Context

V3a lets the person interrupt the agent on the voice channel. It deliberately leaves two gaps (see sections 3.5, 3.6 and 7 of the design):

1. **The server does not know what was heard.** Committed agent messages are shared with text clients, so they are never shortened. When a person interrupts, the model's next turn still sees the whole message as if it had been said. A choice question that was not heard can still be answered by voice, because the server checks state, version, responder, expiry and trigger, and not that the question was heard (`applyAnswerEffect`, `protocol/server/bindings.go`).
2. **Turn detection is a timer.** V3a decides on pause and noise with a short pause and a word count (decision B3). It has no model of when a person has finished a thought.

Gate Q6 of [voice-quality-test-plan.md](../architecture/voice-quality-test-plan.md) wants the played position in the journal. It is not passed.

### Findings that shape the decision

Four gaps in the first proposal of this ADR. The owner approved the four fixes on 2026-12-06.

1. **The server cannot check "played_ms is not above the audio length".** It holds text, no audio length. The command therefore also carries `total_ms` (the synthesized total), and the server checks it against a cap derived from the text length.
2. **A choice question is not linked to its obligation.** `raiseChoice` (`protocol/server/choices.go`) relates the obligation to the trigger event only, and the question message is committed by `commitTurn`, whose result at that call is an error and no event ID. "This question was not heard" needs a `question_event_id` on the obligation.
3. **Under V3a a choice question is never interrupted (B6).** "Unheard" therefore arises when the person was already talking, when the call ended or when playback failed. A spoken answer can then be bound before a "not heard" marker arrives. So the rule is inverted: heard evidence is required (M8).
4. **The model's history holds messages only.** `Messages` of the store reader returns `robotelos.message` events (`protocol/server/store/store.go:172`, `memstore.go:394`, `runtime/internal/conversations/postgres/store.go:1047`). A context note needs a new reader method.

## Decision (proposed)

### V3b: a marker of what was heard

M1. **A separate event, the message stays unchanged.** A timeline event `robotelos.heard`, related to the agent message by the relation `robotelos.annotation`. That relation type is reserved today (`protocol/wire.go` defines only `RelReply` and `RelCause`; INV-21 in [protocol-v1-proposal.md](../architecture/protocol-v1-proposal.md) reserves annotations). This ADR makes it first-party. Content: `{interrupted, played_ms, total_ms, heard_text, method}`. INV-21 holds: the message keeps its identity and position.

M2. **A command, with the numbers the server can check.** `robotelos.mark_heard`, target `{event_id}`, content `{played_ms, total_ms, heard_text, method, interrupted}`. It runs through `inConversation` like the other commands. The server checks:
- the sender is a joined member of the conversation;
- the target exists in this conversation and is an agent message (`robotelos.message` with `Agent` set);
- `played_ms <= total_ms`;
- `total_ms` is under a cap derived from the text length (the cap is chosen in the slice, generous, and tested);
- `heard_text` is a prefix of the message text that ends at a word boundary.

The connection kind `voice` is declared by the client at `initialize` (`ClientInfo.Kind`, `protocol/wire.go:399`) and is **not** an authority (INV-22: capabilities are hints). Membership plus the value checks are the checks. The kind only routes.

M3. **The listener is the sender.** The marker's sender is the person who listened (the gateway connects as the person). The bind rule (M8) therefore asks for a marker whose sender equals the sender of the trigger message, the same test `applyAnswerEffect` applies to the responder (`slices.Contains(oc.Responders, trigger.Sender)`, `bindings.go`). One person's marker never lets another person's spoken answer bind. Multi-user conversations exist (slice 2).

M4. **Which marker counts.** The dedup key is (message event ID, sender). Playback can resume after noise (V3a), so one message can get several markers from the same listener. The latest marker per key counts for the model note (M11) and for "interrupted". The bind rule only asks for any marker of that sender with `played_ms > 0` for the question. A repeat with the same `command_id` is idempotent, as for every command. A new marker for the same message and sender with another `command_id` is a new event. The test line "idempotent by message ID" of the first draft changes accordingly: idempotency is by `command_id`, and the latest marker per key wins. The first draft said at most one marker per message and sender; that is replaced.

M5. **`method` is an estimate by the gateway's own playout counter** (owner decided 2026-12-07: follow the recommendation). LiveKit gives no played position (design 3.1), so the gateway counts what its playout buffer wrote. The value is `"estimate"`. The value `"aligned"` is reserved for word timing and is not built.

M6. **Which messages get a marker** (owner decided 2026-12-07: follow the recommendation). A marker is written for an interrupted message, for a message dropped unspoken (`played_ms` 0), and for every choice question, also when it was played in full. A fully played ordinary message gets none.

M7. **The question names its obligation.** `ObligationContent` gains `question_event_id`, set by `raiseChoice` to the committed question message. An approval obligation has none. The gateway uses it instead of guessing from a later frame (design 3.5).

M8. **Inverted bind rule.** A spoken answer (source `voice`) binds only if a heard marker from the same sender with `played_ms > 0` exists for the obligation's `question_event_id`. Missing evidence means "not heard", which fits "ambiguous is UNKNOWN". A tap (`answer_obligation`) and a typed answer bind without a marker. A new invariant is added to the proposal: a voice answer binds only to a question that this listener heard.

M9. **Re-ask is a new version of the same obligation.** The agent re-raises the same obligation with a bumped `version`. [protocol-v1-proposal.md](../architecture/protocol-v1-proposal.md), section 14, defines `superseded` as "a new version of the request", and `applyAnswerEffect` checks `oc.Version` (`bindings.go`). `superseded` gets no new meaning. An answer to the old version is `STALE`.

M10. **The re-ask is spoken** (owner decided 2026-12-07: follow the recommendation; question 4). The refused spoken answer leads to the question being asked again by voice, not only shown in text. The model writes the words; no fixed sentence.

M11. **The model's context says the reply was interrupted** (approved). A short note built by code, for example "interrupted after: ...", is added to the interrupted message in the model's history. The message is never shortened. It needs a **new** store reader method for markers. Widening `Messages` is not an option: `applyAnswerEffect` takes the last of `Messages()` as the trigger (`bindings.go`, near lines 73 to 78).

M12. **Ordering.** The gateway sends the marker **before** it forwards the person's utterance, on the same connection. If the marker cannot be sent, the utterance is not forwarded as an answer, and the agent asks again. This keeps M8 free of a race.

M13. **Rollout.** The bind rule must not ship before the gateway writes markers; otherwise every spoken answer is refused. Order: A1 protocol command and server, A2 client, A3 playout reports played, total and heard text, A4 gateway writes markers, A5 `question_event_id`, then A6 bind rule, A7 re-ask, A8 model note, A9 to A11 surfaces (CLI, MCP, UI), A12 and A13 specs. The task list with acceptance criteria is in [design-voice-barge-in.md](../architecture/design-voice-barge-in.md), section 4.

Touch points (read on 2026-12-06): `protocol/server/store/store.go` (the reader interface), `protocol/server/memstore/memstore.go`, `runtime/internal/conversations/postgres/store.go`, `protocol/server/storetest/storetest.go`, `protocol/server/faulttest/scenarios.go` (calls `Messages`), `runtime/internal/dataplane/releaseagent/agent.go` (`modelMessages`). Whether the PostgreSQL schema needs a migration for a new event type was not verified (`db/AGENTS.md` not read; the tests under `db/tests` use the type as plain text).

Not in scope: cancelling the reply turn (B4 stands), word-aligned timing, approvals by voice, changing the `BARGE_IN` default.

Protocol change: yes. One new event type, one new command, one obligation field and one invariant. It needs the proposal changed first and the slice 12 row in [protocol-slices.md](../architecture/protocol-slices.md), and the conformance suite.

### V3c: turn detection

C1. **Turn detection with a voice activity model**, replacing the pause timer where a person is talking. It sits behind the existing barge-in decision (B2: pause, then decide), so the stop behaviour of V3a does not change.

C2. **New dependency: ONNX Runtime** (native library). It is allowed only after the licence is checked against the allowed list in `scripts/dependency-licenses.ps1` and the model's own licence is recorded. If either fails, V3c stays unbuilt.

C3. **V3c is gated by measurement, not by taste.** It is built only if the measured stop time and the false-interrupt rate on the barge-in specs (`voice/scripts/chain-specs-bargein`) are better than the timer, with numbers recorded in the slice.

## Consequences

- Q6 can be passed: the played position is in the journal (gate in [voice-quality-test-plan.md](../architecture/voice-quality-test-plan.md)).
- Text clients see no change in committed messages. They may show "interrupted" from the marker.
- A spoken answer to a question the person did not hear is no longer possible once M8 is built. The price: a lost marker causes a re-ask, not a wrong binding.
- A new event type, a new command and a new field are part of the protocol and its compatibility rules.
- A group conversation with two voice listeners gives two markers per message; M3 keeps them apart.
- V3c adds a native dependency to the voice gateway image.

## Parity

| Capability | CLI | MCP | `ui/` and console |
|---|---|---|---|
| Marker of what was heard | No voice channel; `robotelos-chat` shows "(interrupted)" and the heard text (A9) | Return it on the message if a conversation tool exists (not verified: none was found in `runtime/app/mcpserver`; A10 confirms first) | Show "interrupted" on the message (A11; the `ui/` component was not located) |
| Refused spoken answer to an unheard choice | No voice channel | No voice channel | Voice pane shows that the question is asked again |
| Turn detection | No voice channel | No voice channel | No change |

## Tests (when built, written first and seen failing)

- An interrupt at a known position sends one marker; the next turn's context contains the note with `heard_text`.
- `mark_heard` is refused for a person's message, another conversation, `played_ms > total_ms`, `total_ms` over the cap, a `heard_text` that is no word-boundary prefix, and a non-member. The message event is byte-identical before and after.
- The same `command_id` returns the same receipt; a second marker with another `command_id` is a new event and the latest counts.
- A voice answer without a marker from the same sender does not bind; with a marker of `played_ms > 0` it binds; with a marker of another person it does not; a tap and a typed answer bind without a marker.
- A re-raised obligation has a higher version; an answer to the old version is `STALE`.
- The marker is sent before the utterance; if the send fails the utterance is not forwarded as an answer.
- The memory and PostgreSQL stores return the same markers (`storetest`).
- The barge-in chain specs gain the criterion `agent_heard_marker` and an unheard-choice spec; `BARGE_IN=off` fails on its own criterion only. The `stop` spec's intermittent failure (2 of 11 earlier) is measured before and after.

## Risks

- **Echo.** An agent hearing itself pauses itself. Echo cancellation in the browser is assumed, not verified. Telephony is not covered.
- **The estimate is optimistic.** The played value counts whole frames, so it includes padding, and the listener's jitter buffer is not seen. Mitigation: a safety margin on `heard_text`, and `method` says it is an estimate.
- **Strict decoders.** A client with strict decoding may reject the new event type or the new obligation field. INV-14 says unknown types are skipped; behaviour outside Go is not verified.
- **Marker and answer race.** Mitigated by M8 and M12; the gateway becomes a required writer for voice choices.
- **Store seam.** A new reader method touches both stores and the coverage floors.
- **Native dependency.** ONNX Runtime adds build and licence work for one gain that is not proven yet (C3).

## Open questions for the owner

1. First version of "how far": the estimate by speaking rate (recommended and used in M1 to M5; owner decided 2026-12-07: follow the recommendation), or the last sentence played in full (the earlier proposal)?
2. After V3b, should `BARGE_IN` be on by default, or stay off until V3c? (Open.)
3. Is V3c wanted at all before there is a measured problem with the timer? (Open.)
4. May a refused spoken answer to an unheard choice fall back to asking the person again by voice (M10), or must it always show the question in text? (Owner decided 2026-12-07: by voice, as recommended.)


<!-- file: docs/adr/0039-web-console-distribution.md -->

# ADR 0039: Web console distribution: Next.js server, static export or Go-served SPA

- **Status:** Proposed (2026-12-06). Decides issue #174. Needs review before any implementation.
- **Implemented:** no. Evidence only: a throwaway spike, run once and not kept in the repository.
- **Scope:** How the web console under `ui/` is built and shipped. Not the Hugo website (`site/`), not the Wails console (`apps/console/`), not the Control API contract.
- **Relates to:** [ADR 0012](0012-react-web-and-go-backend.md) (Next.js stays under `ui/`), [ADR 0007](0007-web-architecture-and-identity.md) (embedded Vite SPA, hosting part superseded), [ADR 0011](0011-two-servers-control-and-data-plane.md), issues #139 and #140 (no server code in the CLI release).

## Context

ADR 0012 already chose Next.js with Go Control APIs. Issue #174 asks whether the console can instead be shipped without a Node runtime, either as a static export or as a Vite SPA served by Go with `embed.FS`. This ADR does not reopen the decision by default; it records what a change would cost, so the roadmap issues #165 to #173 build on a known base.

### Evidence 1: what `ui/` needs from a server (counted on this checkout)

| Feature | Count / location | Effect on a static bundle |
|---|---|---|
| Server actions (`"use server"`) | 33 files under `ui/app`; 28 also call `revalidatePath`/`revalidateTag` | Block export; rewrite as client calls to the Go API |
| Route handlers | 3: `app/api/[...path]`, `app/auth/[...path]`, `app/mcop/[...path]` | Block export; `api` and `auth` are a 61-line reverse proxy (`lib/robotelos-proxy.ts`) that forwards cookies, streams the body and checks `Origin` on writes. Go or a front proxy must serve the same paths |
| `cookies()` / `headers()` | 5 files (`lib/control-api.ts`, locale, theme, two layouts) | Block export; session stays an opaque cookie held by Go, locale and theme need a client source |
| Server-side data fetching | 51 non-test files import `server-only`; 52 of 55 pages are not `"use client"` | Largest cost: pages fetch through `lib/control-api.ts` on the server. The TypeScript SDK `@robotelos/control-api` already exists for the client side |
| Dynamic segments | 17 directories, no `generateStaticParams` | Block export unless a client router or catch-all shell replaces them |
| `force-dynamic` | `app/admin/layout.tsx`, the mcop route | Block export |
| Streaming (SSE/NDJSON) | `lib/mcop/*`, `app/[[...path]]/_lib/mcop-client.ts` run in the browser against `/mcop` | Unaffected if `/mcop` stays same-origin |
| `next/image`, `next/font` | 0 uses | Unaffected |
| Env | server-only `ROBOTELOS_WEB_API_URL`, `ROBOTELOS_WEB_ORIGIN`, `LIVEKIT_*`; about 25 `NEXT_PUBLIC_*` build-time flags | A static bundle needs a runtime config source |

Already client-only: `app/[[...path]]/page.tsx` loads its routes with `ssr: false`, and about 170 of 294 `.tsx` files are `"use client"`.

A real attempt, `output: "export"` in a scratch copy, failed first on `force-dynamic` in `/mcop/[...path]`; after the three route handlers were removed it failed on `/[[...path]]` missing `generateStaticParams()`. The full error list was **not** collected (the attempt stopped at the first error each run). A non-export build time and output size were **not measured**.

### Evidence 2: bounded spike for the Go-served option (not kept)

The spike was a stdlib-only Go module with its own `go.mod`, written test first and discarded after this study because Next.js is kept. Its httptest tests passed for: SPA deep-link fallback with 404 for unknown `/assets/*` and `/api/*`; `immutable` cache headers for hashed assets and `no-cache` for `index.html`; `/api` reverse proxy with cookie and `Set-Cookie` passthrough; `Origin` check (mismatch and `null` get 403 on POST/PUT/PATCH/DELETE; absent `Origin` is allowed as a non-browser client); SSE passthrough (immediate flush, `Last-Event-ID` forwarded, client cancel cancels upstream, no buffering); graceful shutdown. Measured on Windows 11, stub bundle only: binary 6.44 MiB with `-ldflags="-s -w"`; cold start to first 200 about 175 to 190 ms (1.16 s on the first run, probably antivirus scanning the new file). These numbers say nothing about a real console bundle and were not taken on Linux. The Next.js image size and start time were not measured either, so no size or speed comparison is claimed. What it shows is only that Go can serve the static-asset, cache, cookie, proxy and streaming-passthrough behavior a SPA needs. It is **weaker than `ui/lib/robotelos-proxy.ts`** in three ways: it accepts a request with no `Origin`, compares only the host (not the scheme) and has no configured public origin (`ROBOTELOS_WEB_ORIGIN`), and it has no `/auth` route or `/auth/logout` protection. It forwards `Last-Event-ID` but does not test an SSE reconnect. Memory use and a build-tag strategy were not studied. A real implementation must reproduce the stricter proxy behavior; the spike does not prove it.

## Options

- **A. Keep the Next.js server (`ui/Dockerfile`, Node image, port 3000).** No migration. Costs: a Node runtime and a single-stage image with source and `node_modules` (`node:22-bookworm-slim`, no standalone output). Improvement within A, not required for the decision: Next `output: "standalone"` and a multi-stage image.
- **B. Next static export.** Not feasible without removing every row marked "block" above; it keeps Next's build tooling but gives up server components and actions. It has the cost of C without the benefit of dropping Next.
- **C. Vite SPA served by Go (embedded or separate static host).** Feasible for HTTP behavior (Evidence 2). The cost is rewriting the data layer of about 52 pages and 33 actions onto the SDK, moving `Origin`, locale and theme handling, replacing 17 dynamic segment directories with client routing, and providing runtime config. Embedding adds a binary-ownership rule: by ADR 0011 and #139 the CLI release must link no server code, so the UI could be embedded only into a server binary, never the CLI; a separate static image avoids that coupling and keeps UI and API release cadences independent.

## Decision (proposed)

1. **Keep option A for now.** The evidence shows C is a rewrite of the console's data layer, not a packaging change, and the roadmap issues #165 to #173 (Execution Explorer, React Flow graph, dashboards, resizable workspace) add client-side components that work in either architecture.
2. **Do not pursue B.**
3. **Direction for new code, so C stays open at low cost:** new UI features call the Control API through `@robotelos/control-api` from client components where practical, avoid new server actions that only forward a call, and add no new server-only state. This is a guideline, not a rewrite.
4. **Revisit C** when one of these holds: a requirement to run the console without Node (air-gapped or single-binary install), or a measured Node image or start-time problem. Whether a client-page share should also trigger a review is left to the owner; today it is about 3 of 55 pages.
5. If C is later chosen: serve it as its own static artifact first (separate image or Go server module), embed only into a server binary, keep `site/` and `apps/console/` independent, and migrate route by route behind the same paths. Rollback is to keep shipping the Next image, which remains the default until parity tests pass.

## Consequences

- No code in `ui/`, the Helm chart or release workflows changes now.
- The unresolved items above (full export error list, Next image size and start time, Linux numbers for the spike) must be measured before any decision to implement C.
- Whether the release publishes a `robotelos-ui` image is separate: ADR 0037 lists it as a planned target (R4 to R8); this ADR does not change that.

## Testing and distribution of a future C

Parity checks: the existing Playwright suite in `ui/` run against the Go-served bundle; deep-link and cookie tests as in the spike (to be rewritten, the code is not kept); `Origin` tests at least as strict as the current proxy (absent `Origin`, scheme, configured public origin, `/auth/logout`); an SSE reconnect test against the real `/mcop`.

## Open items for the owner

Memory and release-effort figures, the Next.js image size and start time, the full static-export error list, a build-tag strategy for embedding, an `/auth` demo and an SSE reconnect test are not done. Issue #174 therefore stays open after the review of this ADR.


<!-- file: docs/adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md -->

# ADR 0040: Test-call audio is recorded only at the simulated caller and never stored in the product

- **Status:** Accepted, 2026-12-06. The owner approved the design and the limits (120 s per call, 7 days, 50 MB per CI run, `--environment local` only until a DPIA exists) in chat on 2026-12-06.
- **Implemented:** no. Nothing of this is built.
- **Date:** 2026-12-06
- **Scope:** Where audio of an end-to-end test call may be recorded, where the files may live, and who may switch it on. Not real customer calls, not the choice of speech services, not the format of the report.
- **Depends on:** [ADR 0004](0004-retention-erasure-and-gdpr.md), decisions 12 and 13. Builds on [design-one-e2e-runner.md](../architecture/design-one-e2e-runner.md).
- **Evidence:** ADR 0004 and the paths named in [design-e2e-audio-recording.md](../architecture/design-e2e-audio-recording.md) were read on 2026-12-06. Nothing was run.
- **Design:** [design-e2e-audio-recording.md](../architecture/design-e2e-audio-recording.md).

## Context

A failed voice run in the scenario runner leaves a timeline and a transcript, but nobody can listen to it. ADR 0004, decision 12, says that no audio frames are stored by the product: "Only durable turns, decisions and Operations are stored; no audio frames, partial transcripts or token deltas". Decision 13 says that the telephony recording case "will need" a data protection impact assessment (DPIA). A recording feature must not widen either.

In a test call both directions meet in one place: the simulated caller (`voice/caller`) hears the agent (16 kHz) and speaks as the person (24 kHz), and it sees the arrival time of every sample. The gateway sees the same audio but also serves real calls.

## Decision

1. **Only the simulated caller process records.** It is the only place with both directions on one clock. The gateway, PostgreSQL and the report store never receive audio.
2. **Two switches, both needed.** The caller process allows recording with the environment variable `CALLER_RECORDING=on`, and the request that starts the call asks for it with a field. A deployed caller cannot be switched into recording by a request alone.
3. **Limits.** 120 seconds of audio per call (the recorder stops and reports truncation), 7 days retention of CI artifacts, 50 MB per CI run.
4. **No recording against shared environments until a DPIA exists.** `robotelos test run --record-audio` is refused unless `--environment local`. This follows ADR 0004, decision 13.
5. **The files are fetched over the caller's API with the caller token.** They are not written to a shared volume by the caller and not sent to the product.
6. **CI uploads recordings only when the job failed.** A green run uploads nothing.
7. **What is recorded is test audio.** The fake speech services say a 440 Hz tone, so a recording of a chain run proves timing and not content. A later step may use real synthetic speech from the local speech profile; it still records only at the caller.

## Consequences

- Decision 12 of ADR 0004 holds: the product stores no audio. The recorder is test tooling.
- A recording of a real person's call is not possible with this feature. If it is ever wanted, that needs a new decision after a DPIA.
- The runner and the caller gain one flag and one request field each.

## Not decided here

- Recording of the gateway side or of real calls.
- Storing recordings in a durable report store.
- An HTML viewer (task B6) and real speech (task B7) in the design document.

## Risks

- Agent audio times are arrival times at the caller, so network jitter shows as gaps. The recording is evidence of what the caller heard, not of what the gateway sent.
- Size: 32 KB per second for the agent (16 kHz) and 48 KB per second for the person (24 kHz); with the stereo mix a full 120 s call is about 17 MB. The 120 s cap bounds it.
- A person could point the caller at a shared environment by hand. The runner flag refuses it; the caller itself cannot tell, so decision 2 is a process-level allow.
