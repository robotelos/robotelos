# Robotelos — Product Requirements Document

> Status: TARGET | 2026-12-08 | Section 3 (product invariants) is the authority and is cited by tooling. What is built is listed in `docs/README.md`; this document states the product the platform is built toward, not what is finished today. Decisions that were open when it was first written are settled in the ADRs ([ADR 0002](adr/0002-engine-owned-progression-and-operation-ledger.md), [ADR 0012](adr/0012-react-web-and-go-backend.md)) and in `db/README.md`.

## 1. Purpose

Robotelos enables organizations to build, deploy, manage and operate AI agents that pursue goals, adapt to changing circumstances and reliably achieve meaningful outcomes.

The vision is an open-source, infrastructure-independent platform for the entire agent lifecycle: development, evaluation, deployment, operation and continuous improvement. Agents are not just stateless chatbots. They can pursue durable goals, carry ongoing responsibilities and respond proactively to authorized events and schedules, even when no user is connected.

Inspired by autonomous robotics, Robotelos combines AI reasoning with deterministic software: semantic capabilities, hierarchical task planning, reactive execution and evidence-based outcome verification. Models help understand intent and handle uncertainty; software controls what may run, when it may run and how results are recorded.

A unified Control Plane and distributed Data Planes let organizations retain control of their agents, data, models, capabilities and customer experiences. Kubernetes is a supported deployment option, not the domain model or a required foundation for every workload. The target spans cloud, on-premises, edge and standalone environments.

Native multimodal interaction connects text, real-time voice, files and artifacts, and interactive generative UI across devices and channels. The work, its authority and its progress persist independently of any client or process.

The Control Plane manages versioned agent definitions, releases, deployments and policy; the Data Plane owns execution, goals, tasks, authorization, external effects and shared interaction state. Both use separate PostgreSQL databases ([ADR 0013](adr/0013-separate-control-plane-and-data-plane-databases.md)). A hosted offering runs the same software; no mandatory vendor-operated service is in the path. Infrastructure, model providers, tools and transports are replaceable implementation choices, not domain authorities.

The product's initial focus is durable conversational AI. Proactive activation, ongoing concerns, wider multimodal interaction, and non-Kubernetes fleet deployment are strategic target outcomes. This purpose does not declare them implemented or change the accepted ADRs.

### Carrier communications mission (strategic target)

Enable telecommunications operators and other organizations to offer a developer-friendly, programmable real-time AI communication service on infrastructure they control. A person can speak with a personal assistant or customer-service agent from a website, mobile app or native phone, invite authorized human or AI participants, and transfer to an external human service without losing authorized context. Audio is the first delivery slice; video, screen sharing and structured data are separately qualified extensions.

A web or app participant need not own an E.164 number, SIM or mobile subscription. Web identity and the represented principal are separate from transport identity. Where a qualified operator offers WebRTC-to-IMS access, use authorized SIP identities or scoped allocations; alternatively a gateway owns the IMS leg and a direct WebRTC session need not register in IMS. Native telephony remains independent of WebRTC and LiveKit. Provide a credible self-hosted/operator-native alternative for the required communication profiles, not mandatory feature parity with a specific vendor.

Integrate existing IMS/SBC, MRF/conference, WebRTC/media and external CCaaS services through capability-aware interfaces. Robotelos owns agent execution, authorization, durable context and reliable orchestration, not the carrier core, general MMTel TAS, full MRF/SFU, contact-center queues, workforce, agent desktop or CRM. Human services such as Sprinklr are external providers, not product modules. Carrier-grade is a measured, profile-specific operational goal, not an assertion about current functionality. See the [proposed carrier multimedia strategy](architecture/carrier-multimedia-communication-strategy.md).

## 2. Users and outcomes

| User | Outcome |
|---|---|
| Customer or represented person | Delegate outcomes and ongoing responsibilities within agreed limits; start work in one channel, continue on another device, approve exact effects, cancel a defined scope, and understand unresolved consequences. |
| Agent and agent builder | Develop and evaluate agents with reusable capabilities; discover and use only version-pinned, authorized capabilities; decompose goals into tasks; delegate within an attenuated authority grant. |
| Tenant administrator | Configure agents, models, capabilities, policies, environments, and rollout cohorts through versioned declarative resources. |
| Operator | Inspect leases, workflow progress, effect certainty, retries, costs, placement, and audit history; recover without duplicating external effects. |
| Integrator | Add a protocol, execution provider, model provider, or capability adapter without changing domain semantics. |

### Strategic outcomes

- Organizations can develop, evaluate, release, operate and improve agents without rebuilding the platform foundation.
- Agents achieve evidence-backed goals and, when authorized, proactively pursue ongoing responsibilities.
- Hybrid intelligence improves outcome quality, reliability and cost per achieved goal; model and strategy choices are evaluated rather than assumed.
- People use text, voice, files and interactive UI with consistent progress and authority across channels.
- Operators can expose qualified native phone and numberless web/mobile communication, authorized multiparty media and external human handover through a consistent developer API without a mandatory proprietary communications platform.
- Organizations retain provider and infrastructure choice, including self-hosted non-Kubernetes deployments.
- Operators can scale shared trusted runtimes economically, require stronger workload isolation when needed, and audit and control autonomous actions.

Measures, baselines and release horizons are maintained in the [architecture and requirements specification](https://robotelos.dev/goals/). Existing product invariants remain authoritative.

## 3. Product principles and invariants

1. A **Goal**, **Task**, **AgentExecution**, **AgentOperation**, external
   **Effect**, **Conversation**, and customer-visible **TaskResult** are distinct
   identities and lifecycles.
   Mapping to the implementation (2026-11-25, see
   [ADR 0026](adr/0026-persistence-of-task-and-effect.md)): the execution
   identity the engine of ADR 0002 advances is the run (`robotelos_engine_runs`);
   the code uses the name AgentExecution only for the legacy dispatch role and
   its `robotelos_executions` table. An AgentOperation is a row of the Operation
   ledger; a Task is a step of the run's admitted plan and an Effect is a
   capability Operation with its outcome, distinct by key and without tables of
   their own.
2. Commands express intent; committed events record facts; projections serve
   reads. Projections do not become command authority.
3. Accepted work is independent of any browser, mobile app, voice connection,
   worker process, or protocol session. Losing a client connection does not
   restart or cancel work.
4. Agent definitions and releases are immutable; each step of an execution
   runs on one pinned definition, policy, environment, set of model/capability
   bindings, and engine compatibility revision.
   Goals of every agent, and a personal assistant's own conversation, move to
   the eligible release of the same environment at the next safe point, the
   start of a step; a yes is asked again when what it covers changed. A short
   conversation of an ordinary agent may finish on its release
   ([ADR 0063](adr/0063-one-assistant-address-and-the-release-it-follows.md),
   [ADR 0065](adr/0065-goals-belong-to-an-owner-conversations-are-streams.md)).
5. The model proposes semantic work; trusted deterministic code validates,
   admits, compiles, authorizes, and executes it. The model cannot grant
   capabilities or provide trusted executable Behavior Tree topology.
6. Every consequential external write has a stable idempotency identity and a
   reconciliation path. An ambiguous outcome remains `UNKNOWN`; it is not
   retried as a fresh create or reported as a definite failure.
7. Retry, timeout, wait, signal, checkpoint, and journal semantics belong to a
   durability boundary. A Go process restart must not erase accepted work.
8. Every tenant-owned row and relationship has explicit ownership. Tenant
   identity comes from authenticated server context, never an untrusted request
   field alone.
9. Authority, capability, availability, requirement, approval, and execution
   placement are separate concepts. A technically available tool does not
   imply permission to use it.
10. Protocols, UI representations, Kubernetes resources, and substrate actors
    are adapters or infrastructure; they do not redefine Robotelos domain state.
11. **Conversation first** (owner, 2026-12-29). Speech and conversation are the
    primary interface for people. Everything a person can do must work in plain
    words, on a phone call with no screen. The conversation protocol gets no
    commands that let a person steer work by machine-to-machine messages;
    commands stay for transport (start a conversation, send a message, answer
    an open question). Generative UI and data channels show widgets that support
    the conversation, and a press does exactly what the spoken words do. Work is
    never ended or cancelled without asking first.
12. **Goals belong to an owner, conversations are streams** (owner, 2026-12-29,
    [ADR 0065](adr/0065-goals-belong-to-an-owner-conversations-are-streams.md)).
    Every goal belongs to the instance of the person (later a group) the agent
    works for, never to a conversation. Only the owner instructs it, on every
    channel, also when the agent is in a call or a group. Only the owner sees
    it, with two exceptions: until group principals exist, account members who
    joined a team agent's conversation see the work in that conversation
    ([ADR 0050](adr/0050-who-may-give-an-agent-a-task.md) decision 6), but no
    goal events; and an operator of the account sees it only with the owner's
    consent, through audited tools. There is no limit on the number of open
    goals; admission limits how many goals one message may start and how many
    one owner may start in a short time, and budgets bound cost. The limit on
    standing goals per owner stays until a budget per owner exists.
13. **No internal identifiers on clients** (owner, 2026-12-29). Run, goal,
    Operation, account and step ids stay on the server. Clients get opaque
    handles, one per goal for all channels of its owner; a handle grants
    nothing by itself.


## 4. Scope

### In scope

- Separate `controlplane` and `dataplane` processes with explicit package
  boundaries and structured observability.
- Direct PostgreSQL persistence and SQL migrations.
- Tenant-aware authentication/authorization context, repository ports, and
  defense-in-depth PostgreSQL row security.
- Declarative immutable agent definitions and versions; environments,
  deployments, channel/tenant routing, staged rollout, pause, drain, and rollback
  semantics.
- Agent admission and execution lifecycle; leases with fencing tokens; durable
  commands, events, effects, signals, timers, and recovery boundaries.
- Target: authorized event- and schedule-triggered work, ongoing concerns, bounded proactive observation and goal reconciliation. No continuously running model loop is required for an idle agent.
- Hierarchical customer Goals and Tasks, per-agent TaskPlanner configuration,
  semantic capability discovery, and bounded delegation.
- Deterministic semantic-plan-to-reactive-behavior compiler/runtime. The planner
  proposes provider-independent semantics; versioned compiler logic creates a
  reproducible executable representation.
- Capability and integration mediation, typed human requirements and approvals,
  effect idempotency, audit, budgets, and compensation/reconciliation.
- An account-scoped authoritative interaction stream with committed event
  order, snapshots, cursors, replay, concurrent subscriptions, and typed
  commands.
- Native multimodal interaction as a target: text, real-time voice, files/artifacts and generative UI with shared, resumable state and explicit client capability negotiation.
- Provider and transport adapters with explicit capability gaps and test
  contracts. Candidate boundaries include A2A, MCP, AG-UI/A2UI and voice,
  IMS/WebRTC.
- Execution-provider seam supporting shared workers and isolated sandbox/actor
  execution without changing AgentExecution semantics.
- Self-hosting and portable deployment: every part should run on infrastructure the organization controls,
  with its own identity provider, secret store, model providers and MCP servers.

### Out of scope

- Reimplementing a consensus system, Kubernetes, an agent SDK, or a sandbox.
- A general workflow visual editor, unrestricted autonomous purchasing, or
  atomic rollback across external vendors.
- Making each AgentExecution a dedicated process or Kubernetes Pod by default.
- Compatibility with another product's client/server wire contract. Accepted
  work and effects still need safe migration, drain, or reconciliation when a
  protocol changes.

## 5. Core product capabilities

### 5.1 Control plane

The Control Plane is the declarative management and policy surface, conceptually
similar to `kubectl` plus a reconciliation API. Users and automation submit
versioned resources through HTTP/gRPC, CLI, UI, or MCP adapters; adapters map to
the same application commands and persistence model.

It owns or coordinates:

- Tenant, account, principal, role, resource access, quota, and policy records.
- `AgentDefinition`, immutable `AgentRelease`, `EnvironmentRevision`,
  `Deployment`, `ChannelRouting`, model configuration, capability bindings,
  and rollout policy.
- Admission policy, resource validation, version publication, routing and
  execution assignment; new work records its release when it is admitted
  (invariant 4 says when it moves).
- Reconciliation of desired deployment state and observed worker/provider
  state. Kubernetes may be an execution backend and API inspiration, not a
  mandatory domain store for every customer object.
- Audit for authorship, approval, policy decision, release, and rollout.

Updates create a new agent version. Promotion selects an immutable version
through a deployment and stable cohort rules. Rollback changes future
admission; running goals and a personal assistant's conversation follow at
their next safe point (invariant 4), and a started step finishes on its
release. Drain and compatibility
rules govern old in-flight work.

> Note (2026-11-26): some names above are the wording of the first week. In force:
> [ADR 0012](adr/0012-react-web-and-go-backend.md) (protobuf-first Control API),
> [ADR 0013](adr/0013-separate-control-plane-and-data-plane-databases.md) (compiled release) and
> [ADR 0018](adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md) (`AgentRollout`
> and `Promotion`). The API has, among others, `Agent`, `AgentRelease`, `Environment`,
> `AgentRollout` and `Promotion`; there is no `AgentDefinition`, `EnvironmentRevision` or
> `ChannelRouting` message. Capabilities as resources are
> [ADR 0019](adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md),
> not built.

### 5.2 Data plane

The Data Plane admits and advances accepted customer work. It owns no
independent customer identity source and does not trust agent-supplied tenant,
authority, or capability claims.

It coordinates agent execution and harness lifecycle, Goal/Task plans,
reactive reevaluation on relevant facts, waits, external effects, retries,
cancellation, compensation, reconciliation, and capability calls through a
trusted Integration Layer. It uses leases and fencing for dispatch; queue
delivery and notifications may duplicate, while durable receipts decide who
may commit. Channels attach to durable work without owning its lifecycle.

> Note (2026-11-26): in force are
> [ADR 0002](adr/0002-engine-owned-progression-and-operation-ledger.md) (the engine owns
> progression; one Operation ledger) and
> [ADR 0011](adr/0011-two-servers-control-and-data-plane.md) (gateway and engine roles).
> Reactive reevaluation on relevant facts is not built: the Behavior Tree reads Operation
> outcomes only and has no condition node
> ([target architecture](architecture/robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md), section 12,
> item 13). Do not describe the tree as reactive until a guard exists. Compensation is not built.

### 5.3 Domain model and planning

- A customer Goal can contain independent but related Tasks; Task results and
  external resources have their own identities and lifecycles.
- Goal activation is an explicit authorized decision. A proposal or satisfied
  existing Goal does not automatically create duplicate work.
- Every autonomous AgentRelease configures TaskPlanner behavior; deterministic
  strategies may handle simple work without an LLM.
- A Concierge Goal Manager coordinates the Goals of each owner (invariant 12), while
  each AgentExecution plans within its own bounded responsibility. Sub-agents
  own delegated subplans with explicit caller, objective, output contract,
  authority, budget, version, and deadline.
- A Semantic Capability describes a supported outcome/contract. It belongs to
  the `goal_task` strategy. MCP tools, OpenAPI operations, and provider APIs
  are operations that may implement a capability; they are not capabilities by
  themselves ([ADR 0019](adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md)).
- A Skill is versioned instruction text that may narrow the tools of a run. It
  is not a way to realize a Semantic Capability and not an execution model; it
  belongs to the `react` strategy (decision of 2026-11-25,
  [ADR 0020](adr/0020-two-execution-strategies-goal-task-and-react.md)). This
  replaces the earlier sentence "A Skill is one versioned way to realize it".
- Runtime-extensible semantic definitions use JSON Schema as the canonical
  structural contract and separate metadata/relationships for meaning. New
  Domains and Semantic Types should be installable as data without Go code
  generation; semantic graph edges do not change validation behavior.
- The planner emits a semantic plan with typed requirements, dependencies,
  preconditions, postconditions, and operation intents. Deterministic compiler
  logic maps it to finite reactive behavior. Conditions are `TRUE`/`FALSE`/
  `UNKNOWN`; missing, stale, or conflicting facts cannot silently authorize
  consequential fallback behavior.
- Requirements, decisions, approvals, and human attention are typed, scoped,
  version-checked, and separate from ordinary conversation. Approval binds to
  the exact actor, effect fingerprint, policy, expiry, and one-time consumption.

### 5.4 Durable execution and effects

The durable model distinguishes logical AgentExecution from process, worker,
container, Kubernetes Pod, or substrate actor. One execution may move between
providers; a provider may disappear without changing the public programming
model.

Persist decisions and effect receipts around external calls with a clear
transactional boundary. Effect states include at least `PLANNED`, `DISPATCHED`,
`SUCCEEDED`, `FAILED`, `UNKNOWN`, and reconciliation/compensation states. An
accepted command has an idempotency key and canonical payload fingerprint.
Stale lease holders cannot issue new writes. If a provider committed but the
response was lost, inspect authoritative external evidence before retrying.

Runtime engine adapters (for example DBOS, Restate, or Temporal) are replaceable
behind explicit semantics and conformance checks. The product must not claim
engine portability where replay, signal, cancellation, timer, or recovery
behavior differs.

> Note (2026-11-26): in force are
> [ADR 0002](adr/0002-engine-owned-progression-and-operation-ledger.md) and
> [ADR 0026](adr/0026-persistence-of-task-and-effect.md). The effect states are those of the
> Operation ledger: `AUTHORIZED` (not `PLANNED`), `DISPATCHING` (not `DISPATCHED`), `SUCCEEDED`,
> `FAILED`, `UNKNOWN`; the ledger has no separate reconciliation or compensation state. No
> external durable engine is adopted, so DBOS, Restate and Temporal are not adapters of the
> product: ADR 0002 keeps the engine behind a port so that Temporal can be added later if
> measured evidence requires it, and excludes DBOS.

### 5.5 Multi-client interaction

Conversation history and interaction state are durable, ordered, and
account-/principal-scoped. The server is the authority for committed events;
subscriptions and transport notifications are wakeups, not the source of truth.

Required behavior:

1. Authenticate and authorize every snapshot, replay, subscription, and command.
2. Attach clients to an existing conversation without resubmitting the last
   user turn or restarting its AgentExecution.
3. Return a snapshot at a committed sequence watermark, then replay ordered
   events after the acknowledged cursor with a race-free attach/catch-up step.
4. Support independent simultaneous clients, duplicate delivery, reconnect,
   client cursors, idempotent command receipts, and version-checked actions.
5. Project authorized message parts, generated UI, task/goal progress, pending
   input, decisions, approvals, and artifacts without disclosing private model
   reasoning, tool inputs, or secrets.
6. Keep Goal/Task/effect owners authoritative; the interaction timeline is a
   projection of committed facts, not a second business ledger.

PostgreSQL transactionally appends canonical events and an outbox/wakeup record.
Subscribers use `LISTEN`/`NOTIFY` or a broker as a low-latency hint, then read
durable rows to catch up. Notifications are not durable delivery.

## 6. PostgreSQL persistence and tenant isolation

### Direct PostgreSQL

Use PostgreSQL directly through a Go driver and explicit SQL migrations. A
reasonable initial choice is `pgx` with `pgxpool`; keep driver choice behind a
small persistence boundary only if a real substitution need exists. Use
explicit transaction functions for command admission, tenant context, event
append, outbox insert, effect receipts, and projection updates. Use parameterized
queries, bounded pools, statement/transaction timeouts, and context cancellation.
Migrations are versioned and reviewed alongside schema changes; no Supabase RPC
or generated Supabase types are assumed.

### PostgreSQL Row-Level Security (RLS)

RLS is a PostgreSQL server feature, not a Supabase feature, and Go needs no
special language support. Go code opens a transaction; PostgreSQL policies
enforce row visibility and writes. PostgreSQL documents default-deny behavior
when RLS is enabled without a matching policy, and notes that superusers,
`BYPASSRLS` roles, and normally table owners bypass policies. A table owner can
be forced through policies with `FORCE ROW LEVEL SECURITY`.

Recommended shared-database design:

1. Put a non-null `tenant_id` on every tenant-owned aggregate, projection,
   journal, event, artifact metadata, and association row. Use composite foreign
   keys including `tenant_id` so a row cannot reference another tenant's object.
2. Use a least-privilege application role that is not a superuser, not
   `BYPASSRLS`, and not owner of protected tables. Keep migration ownership in a
   separate role. Enable and force RLS on tenant-owned tables.
3. Resolve the tenant from verified authentication and membership at ingress.
   Begin a database transaction, set a transaction-local tenant value (for
   example `set_config('app.tenant_id', ..., true)`), run all queries within
   that same transaction, then commit/rollback before returning the connection
   to the pool. Never use persistent session-level `SET` on pooled connections.
4. Write `USING` and `WITH CHECK` policies for reads and writes. Apply policies
   to all tenant tables and exercise SELECT/INSERT/UPDATE/DELETE, joins, foreign
   keys, background jobs, and event replay for cross-tenant denial.
5. Retain explicit tenant predicates in repository SQL and authorization checks
   as defense in depth. Missing tenant context must deny access. RLS does not
   replace authentication, role authorization, API authorization, or private
   audience filtering.
6. Keep privileged migrations/admin/batch access separate and auditable.
   Never trust client-supplied tenant context. RLS based on a custom setting
   protects against omitted filters; it does not contain arbitrary SQL run with
   the application's own database credentials, so prevent injection and limit
   database privileges.

For stronger isolation, offer tiers: shared tables with RLS; separate
schema/database and credentials per tenant; or separate PostgreSQL clusters for
regulated/high-risk tenants. RLS is a language-independent database feature;
the Go risk is making tenant-scoped transaction handling hard to bypass.

### Kubernetes isolation lessons

Kubernetes namespaces are useful isolation and management boundaries, but a
namespace alone is not complete multi-tenant security. Kubernetes guidance
combines namespace separation with RBAC, network policy, quotas, admission
controls, workload security, and sometimes virtual control planes. Robotelos should
apply the same layered model:

- **Identity and authorization:** verified principal/tenant/resource bindings;
  policy checks at every API and capability boundary.
- **Data:** tenant keys, RLS, storage authorization, and tenant-aware event
  projection and replay.
- **Resources:** quotas, budgets, rate/concurrency limits, and noisy-neighbor
  controls.
- **Network and secrets:** tenant egress policy, credential brokers, least
  privilege, and audited delegation.
- **Execution:** shared worker pool for ordinary risk; sandbox/actor, dedicated
  node pool, virtual control plane, or separate cluster for stronger isolation.
- **Control plane:** resource scopes, RBAC, admission policy, and auditable
  rollout, independent of the execution substrate.


## 7. Go architecture and development practices

One Go module with `cmd/` and `internal/` layout. Domain and application
packages stay private until there is a demonstrated public API. There is no
microservice-per-package layout; the console is a separate module. The current
layout and the dependency rules enforced by `internal/architecture` are in
[project-structure.md](architecture/project-structure.md).

Keep core domain types free of HTTP/PostgreSQL/Kubernetes dependencies. Use
constructor injection and small interfaces owned by consumers. Prefer
`context.Context` for cancellation, `errors.Is/As`-friendly errors, `slog`
structured logs, explicit configuration validation, graceful shutdown, and
bounded concurrency. Avoid global mutable state and unmanaged goroutines. Add
OpenTelemetry where tracing crosses process/provider boundaries.

Use the standard Go toolchain (`gofmt`, `go test`, `go vet`, race detector,
benchmarks where useful) and one lint policy. Add tests with each
implementation slice: pure domain invariants; PostgreSQL integration and RLS
negatives; provider contracts; restart/replay; and a real-Postgres
multi-client path. This PRD asserts no test result; the gates are in
`AGENTS.md`.

## 8. Lessons from referenced projects

### Kubernetes

Adopt declarative resources, reconciliation, explicit scopes, API versioning,
RBAC, quotas, policy admission, status conditions, and layered isolation. Avoid
forcing all customer/business concepts into Kubernetes CRDs. Kubernetes may
manage execution placement while PostgreSQL remains the authority for
cross-provider customer work and effects.

### Agent Substrate

Use it as a possible sandbox/actor execution backend. Keep AgentDefinition,
AgentExecution, durable journal, and substrate Actor/Worker identities separate.
The substrate can create, route, isolate, suspend, or resume compute; Robotelos
retains admission, tenant policy, capability grants, releases, work semantics,
and customer-visible state. Target concrete, versioned APIs verified in the
chosen deployment; do not equate logical execution with process lifetime.

### Google AX

Learn from declarative task/workspace/model primitives, high-density
orchestration, CLI/YAML workflow, and Agent Substrate for isolated compute.
Robotelos can add customer Goals/Tasks, long-lived interaction continuity,
cross-agent capability composition, human approvals, tenant-owned credentials,
versioned releases, and effect reconciliation. These are complementary layers,
not reasons to rebuild AX's sandbox scheduler.

### kagent

Learn from Kubernetes-native Agent/Harness/AgentTemplate resources, multiple
harnesses, PostgreSQL-backed sessions/history, and a control-plane-to-Substrate
execution flow. Evaluate overlap and potential integration before building
another agent catalog or sandbox controller. Robotelos's distinct value is the
customer-work model: Goals and hierarchical Tasks, per-agent planning, semantic
capabilities, durable effects, shared multi-client state, authority/consent,
and provider-neutral lifecycle across execution backends. Each of these is
shown in a small vertical slice with evidence, not assumed.

## 9. Acceptance outcomes

The platform meets this PRD when it can demonstrate, with evidence:

1. Two separately launched Go processes have clear control/data-plane ownership
   and each use their own PostgreSQL database directly, without binding the domain to a transport or
   runtime.
2. Two tenants cannot read, mutate, replay, link, or subscribe to each other's
   rows/events, including after pooled-connection reuse and in background jobs.
3. An immutable agent version is published and recorded for each step of an
   execution; promotion and rollback never change a started step, and running
   goals follow at their next safe point (invariant 4).
4. One customer Goal produces hierarchical Tasks; a Task delegates to a pinned
   child AgentExecution with attenuated capability and budget.
5. A client disconnects, another attaches, and both observe the same committed
   messages, task progress, UI state, and pending approval through snapshot and
   ordered replay, while execution continues once.
6. A fault after an external provider commits but before Robotelos stores the
   response produces `UNKNOWN`, reconciles by idempotency/evidence, and cannot
   cause a duplicate booking.
7. The same application contract runs with a deterministic local provider and
   a real PostgreSQL adapter.
8. The platform installs and runs on infrastructure the organization controls,
   with its own PostgreSQL, identity provider, secret store and cluster, and
   without a call to a vendor-operated service.

These are staged outcomes. `docs/README.md` states which are met today.

## 10. Delivery sequence

1. **Baseline:** module, two binaries, config, logs, health, shutdown, local
   Postgres workflow, migration runner.
2. **Tenant/Postgres slice:** principal/account resolution, RLS transaction
   context, one tenant-owned resource, composite tenant FK, SQL and RLS negative
   tests.
3. **Control-plane lifecycle:** AgentDefinition/Version, EnvironmentRevision,
   Deployment, validation, publish, route, canary, pause, drain, rollback.
4. **Durable execution:** admission, AgentExecution, outbox/lease/fencing,
   deterministic engine adapter, effects, restart and reconciliation.
5. **Goal/task planning:** hierarchical decomposition, deterministic admission,
   semantic plan contract/compiler, capabilities and delegation.
6. **Interaction continuity:** ordered event append, snapshot/replay, commands,
   two-client attach, generated UI projection, and approvals.
7. **Provider integration:** shared worker and substrate/kagent integration,
   each validated against the same acceptance scenarios.
8. **Self-hosted installation:** images, Helm chart and a documented
   on-premises install, verified on a live cluster.

Do not mark a layer complete on in-memory tests alone when its claim depends on
PostgreSQL, restart, provider behavior, or multi-client races.

## 11. Source documents and research

Design background is in [docs/README.md](README.md), the ADRs and the
architecture documents. External references reviewed:

- [PostgreSQL row security](https://www.postgresql.org/docs/17/ddl-rowsecurity.html)
- [PostgreSQL session settings](https://www.postgresql.org/docs/current/config-setting.html)
- [Kubernetes multi-tenancy](https://kubernetes.io/docs/concepts/security/multi-tenancy/)
- [Kubernetes namespaces](https://kubernetes.io/docs/concepts/overview/working-with-objects/namespaces/)
- [Go module layout](https://go.dev/doc/modules/layout)
- [Go release history](https://go.dev/doc/devel/release)
- [Agent Substrate](https://github.com/agent-substrate/substrate) and its
  [architecture](https://github.com/agent-substrate/substrate/blob/main/docs/architecture.md)
- [Google AX](https://github.com/google/ax)
- [kagent architecture and README](https://github.com/kagent-dev/kagent)

## 12. Decisions and open questions

Settled: the module path is `github.com/robotelos/robotelos` (`go.mod`); the
Control API is protobuf-first gRPC with a REST/JSON gateway
([ADR 0012](adr/0012-react-web-and-go-backend.md)); the PostgreSQL driver is pgx
and migrations run with the repository's own runner (`db/README.md`); no
external durable engine is adopted
([ADR 0002](adr/0002-engine-owned-progression-and-operation-ledger.md)).

Open:

- Whether tenants share one database/RLS boundary or have tiered isolation
  options.
- Which kagent and AX APIs are viable integration targets, and which
  capabilities remain Robotelos-owned.
- The supported on-premises installation: the reference topology, the minimum
  versions of PostgreSQL, Kubernetes and the identity provider, and the upgrade
  path between releases.
