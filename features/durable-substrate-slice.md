# Feature: Durable execution and Substrate provider slice

**Status:** Workspace/module scaffold implemented; durable execution slice remains planned
**Scope:** Greenfield Go implementation; no compatibility with the TypeScript API or stored planner contracts is required.

**Architecture decision:** [ADR 0001](../docs/adr/0001-runtime-harness-host-and-durability.md) separates Runtime, Agent SDK, Harness, durable engine, capability/effect handling, and execution host. This feature is the first proof of those seams, not a claim that each seam already has a production implementation.

## Goal

Prove that a Robotelos logical execution can run one bounded operation in an Agent Substrate actor, preserve Robotelos-owned progress across interruption, and recover without creating a second logical execution or duplicating a protected effect.

This is an inner vertical slice. It deliberately begins below natural-language interaction, Goal Manager, and model-based Task Planner. Those layers will use the proven execution contract in the next slice.

## Product boundary

```text
Robotelos command / accepted plan
        │
        ▼
Robotelos application and durable execution coordinator
  canonical run + plan + operation/effect records
        │  ExecutionHost port
        ▼
Substrate adapter ── gRPC ── Agent Substrate
        │                         │
        │                         └── actor placement / suspend / resume
        ▼
typed progress and result receipts
```

Runtime and the durable engine stay outside the per-run Substrate sandbox. The
actor runs the pinned agent and Harness and receives only a scoped run envelope.
For the first proof, use one actor per active AgentRun. A tenant-dedicated,
long-lived host is a later placement profile, not a second source of work or
durability truth. The same logical host contract must support a local/shared
worker fake so ordinary Go development needs no cluster.

The product has three separate persistence responsibilities: canonical domain
state plus domain-event outbox, the durable engine's replay journal, and the
effect ledger. CQRS projections are read models. They do not dispatch work or
replace any of those owners. Full event sourcing is not required for every
aggregate.

Identity ownership:

| Identity/state | Owner | Meaning |
|---|---|---|
| `AgentExecutionID` | Robotelos | Stable logical accepted execution; survives hosting changes |
| `ExecutionAttemptID` and fencing epoch | Robotelos | One authorized hosting/dispatch attempt |
| `ProviderActorID` | Substrate adapter mapping | External actor identity; never the customer work identity |
| `ProviderOperationID` | Provider adapter | Deduplication/correlation for one protocol operation |
| `EffectID` and outcome certainty | Robotelos effect ledger | Stable business write identity and reconciliation state |
| Substrate actor state/snapshot | Substrate | Physical actor lifecycle and process snapshot state |

Substrate suspension is not a substitute for committing Robotelos state. Actor memory may be restored, lost, or replaced; Robotelos must be able to identify the accepted plan and its last committed step independently.

## First scenario

1. Start a logical execution with a pinned, deterministic plan containing one bounded operation.
2. Commit the execution identity, plan/compiler version, operation identity, and dispatch intent before asking a provider to run it.
3. Resolve or create the mapped Substrate actor and resume it.
4. Execute a deterministic fake capability operation in the actor and return a typed receipt.
5. Commit operation/effect outcome and a customer-safe progress fact idempotently.
6. Suspend and resume the actor, then demonstrate that the logical execution remains the same.
7. Inject process/response loss at the dispatch boundary. Recovery looks up/reconciles the same operation/effect identity; it never allocates a fresh write identity because a response was lost.
8. Handle no eligible worker as pending/retryable placement, not as Task failure.

Initially, the fake capability can be read-only. The recovery contract must nevertheless model `UNKNOWN` for a write whose external outcome cannot be proven. Do not claim exactly-once external effects; guarantee stable identity, deduplicated admission, and explicit reconciliation semantics.

## Findings from the AX and Substrate source checkouts

The repositories were cloned under WSL at `~/projects/ax` and `~/projects/substrate` for source review. AX is useful as a reference implementation and workflow example; this plan does not add AX as a Robotelos dependency.

### Observed lifecycle

1. Substrate administrators install the control plane and create a `WorkerPool`; warm worker pods are managed by Kubernetes.
2. An agent image/configuration is represented by an immutable Substrate `ActorTemplate`. Substrate creates a golden snapshot from the template.
3. The higher-level system creates a logical Substrate `Actor` referring to the template. It starts suspended.
4. `ResumeActor` assigns a worker and restores the actor's latest snapshot (golden snapshot on first run; actor snapshot later). Requests may also reach actors through Substrate routing, which resumes and resolves placement.
5. The actor runs on a worker. When idle, `SuspendActor` checkpoints its process/state, and the worker can be reclaimed.
6. A later resume can place it on another worker. `RevertActor` returns to the last completed external snapshot; `DeleteActor` terminates hosting and removes the actor and its snapshots.

The AX runner illustrates the in-sandbox contract: the control plane passes task/workspace configuration to a PID 1 runner; the runner prepares persistent workspace data once, starts and supervises the agent command, exposes health/readiness and optional debug services, handles SIGTERM, and remains available for inspection after the agent command exits. AX treats a resumed sandbox as restored filesystem plus a new process tree; applications must not assume an uninterrupted process stack.

Substrate's asynchronous suspend can return after the local checkpoint while upload to durable object storage is still pending. The latest checkpoint may therefore depend temporarily on the node-local copy. This distinction must be explicit in Robotelos's durability promises: an actor reporting suspended does not necessarily mean its newest snapshot is already durable against node loss. For the first slice, use a durability mode whose guarantees are understood and observable, and separately persist Robotelos's accepted plan, operation/effect receipt, and progress.

### Fit with Robotelos's execution-host boundary

**Yes, Substrate fits the ExecutionHost abstraction**, specifically as a compute/isolation host for a Robotelos logical execution. The Robotelos port expresses run/host intent and returns receipts; a Substrate adapter maps those calls to Substrate gRPC/resources. It must not expose generated Substrate protobuf types to domain/application packages. `ExecutionProvider` is reserved for an engine-facing invocation/evidence contract if one is introduced; the current actor lifecycle port is `ExecutionHost`.

The mapping is not one-to-one:

| Robotelos | Substrate / AX analogue | Mapping rule |
|---|---|---|
| AgentDefinition / immutable release | ActorTemplate plus image/config | Robotelos release pins its own config and records the template reference/digest |
| AgentExecution | Actor | Related by an explicit mapping; Actor does not own Goal/Task/effect state |
| ExecutionAttempt / placement | Actor's worker assignment and provider observations | Each changed owner/placement is fenced in Robotelos; actor ID can persist across placements |
| Workspace/environment | AX Workspace and Substrate volumes/snapshots | Optional provider capability; credentials and authority are not workspace files |
| Durable wait / human input | No direct Actor lifecycle equivalent | Robotelos durability engine owns wait/signal; actor may be suspended while waiting |
| Cancel Goal/Task | Stop/suspend/delete actor are insufficient | Robotelos applies domain cancellation, stops new dispatch, reconciles in-flight effects, then chooses provider action |
| Task success/result | Runner/actor exit or status is insufficient | Robotelos validates typed result evidence and commits TaskResult/Goal transitions |

The Robotelos provider API therefore needs capability negotiation: lifecycle start/resume/suspend/status may be supported, but checkpoint export/restore, streaming, cancellation guarantees, or inbound attachment must be declared and contract-tested instead of assumed. A `LOST`/`CRASHED` actor is hosting evidence, not proof that a business operation failed. A timeout/lost response must reconcile by stable Robotelos dispatch/effect identity.

AX's task/workspace/model resources and CLI are good examples for operator ergonomics and declarative setup. They solve a narrower problem: an isolated task sandbox plus prepared workspace. Robotelos should learn from their resource status, readiness conditions, inspectability, and runner contract while keeping its own Goal/Task, authority, approval, durable-effect, and cross-channel interaction semantics.

## Explicitly deferred

- Natural-language understanding and interaction transport.
- Goal portfolio management and multi-Task decomposition.
- LLM-driven planner, ADK/Eino adoption, and Behavior Tree authoring.
- Child-agent delegation, parallel task execution, and fairness/quota policy.
- Real third-party writes, approvals, compensation, and production provider credentials.
- Multi-client snapshot/replay and the complete control-plane resource API.
- Legacy TypeScript API/storage compatibility and migration/backfill.

The next feature should add a deterministic Goal/Task and compiled finite Behavior Tree over this execution port, then add model-proposed semantic plans behind deterministic admission.

## Decisions this slice must produce

### D1. Durability authority

The ownership boundary is settled in [ADR 0001](../docs/adr/0001-runtime-harness-host-and-durability.md): Runtime owns canonical domain state/events/outbox; the durable engine owns execution replay history; the effect ledger owns external effect disposition. The **implementation choice** remains open: compare a Robotelos PostgreSQL journal, a supported Go durable workflow engine, or a bounded combination. Do not create mutable dual authority for the same lifecycle.

Candidate engines to compare only against this scenario: DBOS Go, Restate Go, and Temporal Go. Check current Go SDK capabilities, failure/replay semantics, signal/wait behavior, database transaction support, deployment topology, and license at decision time. A Robotelos-owned PostgreSQL command/event/effect ledger remains necessary for business identity and external-effect certainty regardless of engine choice.

### D2. Executor protocol

Define a versioned, transport-neutral application contract before choosing HTTP or gRPC details. It must cover:

- Start/ensure execution by stable `AgentExecutionID` and idempotent dispatch ID.
- Resume/attach to an existing execution and report provider placement.
- Suspend, cancel, and query status with explicit accepted/in-progress/terminal outcomes.
- Deliver bounded typed input and return typed progress/result/error receipts.
- Correlate provider actor and attempt IDs without allowing provider messages to assert domain completion.
- Authenticate the caller and bind tenant/principal/authority server-side; never trust actor-supplied tenant or grant claims.
- Carry trace/correlation IDs and protocol version; exclude credentials and unbounded model context.
- Reconcile timeouts and lost responses using stable IDs.

Keep the first protocol minimal: ensure/start, status/result receipt, suspend/resume. Add cancellation and streaming only where the scenario needs them, while documenting their future semantics.

### D3. Provider lifecycle mapping

Map Substrate actor states and errors to Robotelos provider-attempt states without mapping them directly to Goal/Task states. In particular, no worker, actor crash, lost provider connection, suspended actor, and uncertain capability outcome are distinct conditions.

### D4. Local development topology

Document a reproducible local Kubernetes/Substrate/WorkerPool path and the simpler mock-provider path. Record pinned Substrate revision, install method, required container runtime, ingress/network assumptions, and cleanup steps. Keep normal Go package development runnable without a cluster.

### D5. Runtime and Harness deployment boundary

Runtime remains the control plane and owns Goal lifecycle, policy, admission,
release pins, provider selection, and CQRS command/query behavior. Harness plus
the agent runs inside the selected host. The Go workspace modules are `api`,
`agent-sdk`, `execution-sdk`, `runtime`, and `harness`; the hand-written client
SDK is deferred until the Runtime gRPC contract stabilizes, and the Web client
stays in the TypeScript repository. These module boundaries do not require one
container per package.
The initial Substrate actor is one active AgentRun; a tenant-dedicated
environment is a later profile for explicit isolation requirements.

**Exit evidence:** Dependency direction and module ownership are documented;
Runtime does not link Substrate actor state to Goal/Task truth; the Harness can
be launched by a fake/local host without importing Runtime internals.

## Work plan and tasks

### Phase A — Source mapping and contracts

- [x] A1. Read and extract normative requirements from target docs 06, 08, 09, 10, 13, 17, 20, and 22; link each retained rule to a task/evidence item below.
- [ ] A2. Read the existing runtime-refactoring execution-provider, durable-engine, and Goal/Task/BT plans. Reclassify items as **retain**, **adapt**, or **drop**; do not carry TypeScript completion marks forward.
- [ ] A3. Write the first-slice sequence and non-goals into this document; identify assumptions that are still open.
- [ ] A4. Inspect current AX runner and Substrate API/docs at pinned revisions. Record the exact resources/RPCs used, actor/WorkerPool prerequisites, errors, and ownership boundaries. Treat AX as a reference, not a dependency.
- [ ] A5. Produce a concise sequence diagram for command admission, durable start, host resume, operation receipt, and recovery.
- [x] A6. Record Runtime, Agent SDK, Harness, durable journal, domain event/outbox, effect ledger, and ExecutionHost ownership and deployment boundaries in ADR 0001.

**Exit evidence:** Reviewed source map; exact first scenario; confirmed host API/revision; no unresolved ambiguity about which service owns each state.

### Phase B — Engine and protocol spike

- [ ] B1. Define Robotelos identity/value types for logical execution, attempt, dispatch, provider actor, provider operation, plan revision, and effect.
- [ ] B2. Define typed provider-neutral request/receipt/error contracts and protocol versioning rules. Include idempotency, deadlines, cancellation context, and correlation metadata.
- [ ] B3. Define engine-neutral durable operations needed by the slice: start, recorded step, wait/signal (only if needed), status, cancel, and terminal result.
- [ ] B4. Build a contract fixture with a fake provider and a fake clock. Prove idempotent start, duplicate receipt, no-worker pending state, actor-loss reporting, and stale attempt/fencing rejection.
- [ ] B5. Implement the same recovery scenario in the shortlisted durable engines, or document with evidence why an engine is ruled out before implementation.
- [ ] B6. Compare behavior, not feature lists: crash before start, lost start response, crash during operation, result committed before acknowledgement, restart, and pending wait if included.
- [ ] B7. Record ADRs for durability authority, engine selection, protocol transport/schema, and Substrate mapping. Pin versions and license evidence.

**Exit evidence:** Passing protocol contract fixture; crash matrix results per candidate; ADR selects one ownership model and states its operational limitations.

### Phase C — Robotelos durable core

- [ ] C1. Add only the domain/application types required by the slice under `internal/`; keep engine SDK and Substrate types out of domain packages.
- [ ] C2. Add PostgreSQL migrations for logical execution, pinned plan reference/version, attempts/fencing, dispatch receipt/outbox, and operation/effect receipt as justified by ADR.
- [ ] C3. Implement transactional command admission with idempotency key and canonical payload fingerprint.
- [ ] C4. Implement durable dispatch/outbox delivery and duplicate-safe engine/provider start.
- [ ] C5. Implement a stable operation/effect identity and explicit outcome states including `UNKNOWN`; ensure an uncertain write is reconciled, not retried as a new create.
- [ ] C6. Implement status/result receipt handling with ownership, attempt epoch, schema, and state-transition validation.
- [ ] C7. Persist progress facts before notifying any observer; provider notifications are hints and receipts are validated against durable state.

**Exit evidence:** PostgreSQL integration proves transaction rollback/commit, duplicate command behavior, persisted plan pinning, stale attempt rejection, and recovery from outbox redelivery.

### Phase D — Substrate execution provider

- [x] D1. Define Robotelos `ExecutionHost` interface around actor hosting operations; avoid leaking Substrate protobuf/generated types outside the adapter.
- [ ] D2. Implement a Substrate client adapter for actor create/lookup, resume, status, suspend, and delete only as required by chosen lifecycle.
- [ ] D3. Store the Robotelos execution-to-Substrate actor mapping idempotently and enforce tenant/atespace mapping policy.
- [ ] D4. Implement a minimal actor/runner contract that accepts one bounded operation and returns a versioned typed receipt.
- [ ] D5. Map Substrate resource exhaustion/no WorkerPool capacity to retryable placement pending; map crashed/lost actors separately from business operation failure.
- [ ] D6. Prove suspend/resume retains provider actor identity where supported; prove replacement attempt has a fresh fencing epoch while logical execution and effect identity stay fixed.
- [ ] D7. Ensure credentials are provided through the trusted provider boundary and never serialized into plans, events, snapshots visible to clients, or ordinary logs.

**Exit evidence:** Real local Substrate test demonstrates create/resume/operation/receipt/suspend/resume; provider errors map as documented; no claim that actor snapshot alone is Robotelos durability.

### Phase E — Integrated crash and recovery proof

- [ ] E1. Run the accepted one-operation execution end to end against real PostgreSQL and Substrate.
- [ ] E2. Kill/restart the Robotelos coordinator before provider start; prove outbox dispatch completes once logically.
- [ ] E3. Drop the provider response after operation completion; prove lookup/reconciliation uses the same dispatch and effect IDs.
- [ ] E4. Kill the provider actor or worker; prove Robotelos recovers/reports uncertainty without marking customer work failed solely from actor state.
- [ ] E5. Exhaust WorkerPool; prove execution stays pending and progresses when capacity returns.
- [ ] E6. Suspend/resume and coordinator restart; prove pinned plan and logical execution identity remain stable.
- [ ] E7. Capture trace showing command, execution, attempt, actor, operation/effect, and final receipt correlation with secrets redacted.
- [ ] E8. Record actual evidence, limitations, timings, setup friction, and follow-up risks. Mark each acceptance as pass, fail, or not tested.

**Exit evidence:** Reproducible runbook and evidence bundle; crash matrix completed; no unsupported exactly-once or portability claim.

## Acceptance criteria

- One accepted Robotelos execution has a stable identity independent of process, workflow engine, provider attempt, and Substrate actor.
- The accepted plan/version is pinned before dispatch and is not regenerated during replay.
- Duplicate command, start, and receipt delivery converge on one canonical execution/operation result.
- A stale attempt cannot dispatch or commit after fencing ownership changes.
- Substrate no-capacity and actor lifecycle conditions remain distinct from Task/Goal outcome.
- Restart recovers from Robotelos durable state and reconciles the same operation identity.
- An unknowable external outcome remains explicitly unknown and cannot cause a blind fresh write.
- Substrate credentials and private model/tool data do not leak into user-visible projections or ordinary telemetry.
- Real Substrate evidence is clearly separated from mock-provider and unit-level evidence.

## Follow-on slice

After this feature passes its gates, add the small user-facing flow:

1. Interaction layer interprets a request into a typed proposal (mocked first).
2. Deterministic admission chooses READY/CLARIFY/REJECT and execution disposition/task adoption.
3. Goal Manager creates/activates one Goal and Task.
4. Task Planner emits a small semantic plan; deterministic compiler produces a versioned finite reactive Behavior Tree.
5. Durability layer evaluates one condition, invokes the Substrate-backed operation, and waits for a signal if needed.
6. Interaction projection presents progress and result.

This follow-on must preserve the distinction between conversational interpretation, admission, Goal lifecycle, Task planning, compiled behavior, durable execution, and actor hosting.

## Source material

Robotelos source docs to adapt:

- the predecessor's `docs/robotelos-target/04-delivery-traceability.md`
- the predecessor's `docs/robotelos-target/06-domain-api-command-event-contracts.md`
- the predecessor's `docs/robotelos-target/08-domain-durable-engine-integration.md`
- the predecessor's `docs/robotelos-target/09-planner-and-node-execution-providers.md`
- the predecessor's `docs/robotelos-target/10-control-data-planes-and-agent-release-lifecycle.md`
- the predecessor's `docs/robotelos-target/13-execution-provider-lifecycle-and-remote-protocol.md`
- the predecessor's `docs/robotelos-target/17-reactive-task-plan-and-observation-runtime.md`
- the predecessor's `docs/robotelos-target/20-semantic-plans-and-compiled-behavior.md`
- the predecessor's `docs/robotelos-target/22-agent-harness-runtime-architecture.md`
- the predecessor's `runtime-refactoring/GOAL-TASK-BT-EXECUTION-PLAN.md`
- the predecessor's `runtime-refactoring/IMPLEMENTATION-ORDER.md`
- the predecessor's `runtime-refactoring/TESTING-TWO-TRACKS.md`

