# ADR 0001: Runtime, Harness, execution hosts, and durability

- **Status:** Accepted direction. Partly superseded by [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md): the Harness no longer owns durable progression, and the durability records merge into one Operation ledger. The choice of a durable engine, left open here, was settled by ADR 0002: no external durable engine is adopted. Everything else here stands.
- **Implemented:** partly (2026-11-25). The Runtime, Harness and host boundary exists as a prototype: `harness/` with `Start` and `Inspect` (`api/proto/robotelos/harness/v1/harness.proto`) and `hosts.ExecutionHost` with the Substrate adapter (`runtime/dataplane/internal/execution/hosts`). The durability part is superseded by ADR 0002, which adopts no external durable engine.
- **Date:** 2026-11-10
- **Scope:** Robotelos Go architecture and first durable Substrate slice

## In short

**Problem.** Robotelos has to keep customer work, the mechanics of one agent run, durable replay and physical hosting apart, so that hosts and languages can change without moving the authority over work. The question was which part owns what, and which part is deployed where.

**Options.**

- One process that admits work and runs agents
- A runtime that admits and coordinates work, and a separate harness that runs one agent run on an execution host

**Decision.** The runtime (admission, policy, registry, coordination) and the harness (one run on a host) are separate responsibilities and deployables. The durability part of this record was later replaced by [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md).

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
