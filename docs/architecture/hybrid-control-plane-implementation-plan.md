# Implementation Plan — Hybrid Robotelos Control Plane (PostgreSQL + Kubernetes Operator)

> Status: PLAN | 2026-11-25 | M1 to M6 built by its status table; M7 not started. Two rows were corrected on 2026-11-25: M6 canary routing is built in slices 1 to 5b (`canary-and-blue-green-plan.md`), and the WebSocket and HTTP+SSE fallbacks of M4 were replaced by the grpc-gateway mapping (ADR 0015, update of 2026-11-18). The three documents it links that are not in the repository are marked so in the text.

**Status:** Hybrid architecture SELECTED. **Revised 2026-11-16** against robotelos-go (`main`, `feat/goal-manager`), the earlier version and the Argo CD sources; review not published. Blocking decisions are listed in the PRD §18.
**Date:** 2026-11-16 (status updated 2026-11-18)  
**PRD:** `hybrid-control-plane-prd.md`; database split: `docs/adr/0013-separate-control-plane-and-data-plane-databases.md`

## Status (2026-11-18)

A working proof of concept covers M1 to M5 (the core of M5), without the engine, and goes beyond the plan in three places. The record of what
exists, how it is tested and measured, and what is open is [control-plane-poc.md](control-plane-poc.md).

| Milestone | State |
|---|---|
| M1 desired-state core | Built: drafts, immutable versions, environments, deployments, generations; Platform API (gRPC and REST) and 32 CLI commands |
| M2 immutable releases, reconciliation | Built: compiled releases by digest, outbox, reconciler; the engine is not involved |
| M3 Kubernetes operator | Built: `AgentRuntimePool`, one shared workload per pool, single-writer projector; tested with envtest and on kind |
| M4 fleet sync and outage recovery | Built and extended: `FleetSync`, `FleetWatch` and `FleetObserve` over gRPC, with the grpc-gateway HTTP/1.1 mapping of the same services as the fallback (corrected 2026-11-25: the row said "WebSocket and HTTP+SSE fallbacks"; ADR 0015, update of 2026-11-18, replaced them; package `fleetlink`), mutual TLS bound to the fleet, notification-driven waiting; outage and chaos tests |
| M5 promotion | Built: dev to stg to prod with evaluation and approval, approval is not success; end to end through the Platform API |
| M6 canary routing | Built in slices 1 to 5b, 2026-11-18 (corrected 2026-11-25: the row said "Not started"); record: [canary-and-blue-green-plan.md](canary-and-blue-green-plan.md); its slices 6 and 7 are not started |
| M7 hardening | Not started |

Beyond the plan: the **data database** of ADR 0013 (its own migration chain, the release store and admission, written by the fleet agent: distribution is by pull); the
**Management view** in the Wails console; and **load, soak and chaos tests**. Not built: the engine and harness integration (B1), UI and MCP parity beyond the console view,
a server-side read model for the overview (it is slow at 140 agents), `Watch` and `Observe` over the fallback transports, certificate issuing and revocation, CI jobs for the kind and chaos suites.

## 0. Mission and execution rules

**Implement the selected hybrid architecture**, incrementally using **test-driven development**. First produce one working end-to-end deployment through the real persistence/API/controller/runtime-adapter boundaries before implementing edge cases, advanced promotion, complex routing or large-scale refactors.

**Non-negotiable rules:**

- Read `docs/README.md`, ADR 0001 to 0003, 0005, 0011 to 0013, `deployment-units.md`, `db/README.md`, `runtime/dataplane/engine`, `runtime/internal/controlplane` and `runtime/dataplane` (the last three on `feat/goal-manager`). Read the earlier version's ADR-0060 and ADR-0067 and its `agent_versions` / `active_agent_versions` schema, the migration source. `docs/robotelos-target` and `runtime-refactoring` were not found in the earlier version; locate them or drop the reference. Record findings in `docs/architecture/`.
- Reuse existing components when their contracts satisfy the PRD; propose ADRs for breaking differences. Backward compatibility is not mandatory if it blocks a sounder design, but migrations must be explicit.
- **Do not implement per-agent Kubernetes Deployments by default.** A runtime may host multiple logical agents owned by different principals.
- No Git repository as required deployment state. No Supabase-specific data API. Use PostgreSQL directly for logical resources. Use **Kubebuilder/controller-runtime** for Kubernetes runtime infrastructure.
- Logical desired state and promotion live in PostgreSQL; Kubernetes `AgentRuntimePool` is a **derived, single-writer projection** used by a local infrastructure operator.
- Do not model every AgentDefinition/Release/Deployment as a Kubernetes CRD. The CRD is for shared runtime pools, not per-agent deployment.
- The architectural decision is **hybrid**. Do not spend M0 re-debating three equally viable alternatives; identify blockers and record deviations in ADRs only when necessary.
- Build deterministic tests with a fake LLM/runtime and real ephemeral Postgres; no network calls to external model/tool providers.
- No full-stack rewrite before the E2E vertical slice passes.
- **Two databases (ADR 0013).** Control tables go to the control database, compiled releases, pointers and engine state to the data database. No cross-database query or foreign key. A run pins a release by value.
- **Reuse the repo's rules:** `account_id` and row level security on every table, forward-only checksummed migrations, role-per-process (`db/README.md`), protobuf-first Control API with grpc-gateway (ADR 0012), license check for every dependency, Kubernetes types only in adapters (`AGENTS.md`).
- **Scope order:** this track starts after the protocol slice and the ADR 0002 engine slice it depends on (M2). Do not open a parallel unanchored slice.
- Never conflate desired deployment state, observed status, local fleet snapshot and durable execution state.

## 1. Mandatory research and architecture alignment (Milestone M0)

**The architecture is decided: hybrid**. Perform a focused source-code review to reuse good patterns, validate existing Robotelos boundaries, and avoid unnecessary custom controller infrastructure. Do not implement code before documenting the integration assumptions; do not block on exhaustive upstream analysis.

### Read the actual upstream code and tests

| Repository | Inspect | Questions and candidate patterns |
|---|---|---|
| `argoproj/argo-cd` | `controller/appcontroller.go`, `controller/state.go`, `controller/sync.go`, `controller/sharding/` and relevant tests | How are live vs desired compared? How are refresh, health, backoff, sharding and partial failure handled? |
| `argoproj/gitops-engine` (including its Argo CD module version) | diff, health and sync packages | Reusable status/diff semantics? Which paths are too tied to Kubernetes object sync? |
| `argoproj-labs/argocd-agent` | `agent/`, `principal/`, `docs/concepts/architecture.md`, `docs/concepts/sync-protocol.md`, managed/autonomous mode docs | How are outbound sessions, resync, resource identity, status direction and reconciliation authority implemented? |
| `kubernetes-sigs/controller-runtime` + `kubebuilder` | reconcile, manager, client/cache, watches, conditions/finalizers, envtest examples | What should be **used directly** in the Kubernetes operator? |
| `ThreeDotsLabs/watermill` | outbox support | River is **rejected** (ADR 0017; license MPL-2.0. This cell first cited ADR 0002). Watermill only if several transports justify it. Use the wakeups pattern. |

For every useful pattern, include **repository path, relevant symbol, link or pinned commit, what it solves, adoption verdict (`adopt` / `adapt` / `reject`), and the effect on the Robotelos implementation**. Do not conflate `argocd-agent` (a deployment sync daemon) with an AI Agent. Do not copy upstream internals without a license and maintenance assessment.

### Review the current Robotelos repository

- Inspect the current branch/repo, `docs/robotelos-target`, `runtime-refactoring` (both not found; see the note above), and current Control Plane and Data Plane implementations.
- Inventory existing `Agent`, `AgentDefinition`, `AgentRuntime`, `Channel`, `ChannelRouting`, `ChannelRollout`, `Environment`, `Tenant`, `Principal`, `Skill`, `Tool`, and `Capability` models and APIs.
- Trace one logical agent definition through publishing, deployment, runtime configuration and execution; identify legacy coupling and reusable interfaces.
- Identify existing runtime deployment manifests, Kubernetes controllers, Helm/Argo CD use, Postgres schema/migrations and auth boundaries.
- Identify whether an existing RuntimePool abstraction can be extended instead of adding a conflicting type.

### Required deliverables and exit gate

1. `docs/architecture/learnings-argocd.md` (**not in the repository**, checked 2026-11-25): source-level findings with adopt/adapt/reject matrix. A first version is in PRD §17.1 (Argo CD `b01f112`, argocd-agent `5918fe4`); extend it with test files and the controller-runtime and kagent/AX study.
2. `docs/architecture/hybrid-gap-analysis.md` (**not in the repository**, checked 2026-11-25): code paths, existing/new responsibilities and migration issues. A first version is `docs/review/hybrid-control-plane-prd-review.md` (**not in the repository**; the review is not published).
3. ADRs: **0013** (database split, drafted); new ADRs for (a) fleet contents and the fleet agent as a deployable (amends ADR 0011), (b) the release and environment model, reusing the earlier version's ADR-0060 and ADR-0067, and (c) the pool infrastructure target (Kubernetes, Substrate or both). Together they confirm the PostgreSQL authority, the Kubernetes operator boundary, the single-writer projection and the non-Kubernetes adapter.
4. Target-state component diagram and scoped implementation issue list; update this plan if real repository constraints require it.

**Exit:** ownership and projection contracts are sufficiently precise to start M1; no competing writers; first slice feasible. Do not redesign the whole runtime before M2 tests.

## 2. Target package boundaries and interfaces

Adapt to actual repo layout. Suggested packages (these are logical boundaries, not necessarily microservices):

```text
runtime/controlplane/cmd/controlplane/          # existing; new roles: releases, fleet-coordinator
runtime/dataplane/cmd/dataplane/             # existing; roles gateway, engine
cmd/fleet-agent/                   # new deployable (outbound fleet sync, local projection)
cmd/runtime-operator/              # new deployable (controller-runtime); own top-level package
runtime/internal/controlplane/     # accounts (exists); agents, releases, deployments, promotions,
                                   #   runtimepools (intent), fleets, outbox
runtime/dataplane/        # exists; compiled-release reader, active pointers, admission
runtime/dataplane/engine/           # exists (ADR 0002); pins release by value
runtime/dataplane/internal/execution/hosts/  # exists; Substrate adapter. Kubernetes pool adapter beside it
operator/                          # new top-level package: CRD types, controllers (Kubernetes types stay here)
fleet/                             # new top-level package: coordinator client, local reconciler, cache
api/proto/robotelos/controlplane/v1/  # protobuf-first Control API (agents, releases, deployments, pools)
api/proto/robotelos/fleet/v1/         # fleet sync protocol
db/control/migrations/             # control database chain
db/data/migrations/                # data database chain (today's db/migrations)
db/tests/                          # pgTAP for both chains
internal/architecture/             # add rules: operator/fleet imports; no Kubernetes types in runtime
docs/adr/                          # 0013 and follow-ups
```

Interfaces must keep **domain reconciliation separate from Kubernetes infrastructure reconciliation**:

```go
// Conceptual only; align with the repository's existing types.
type ResourceStore interface {
    ApplyAgent(ctx context.Context, cmd ApplyAgentCommand) (Resource, error)
    GetAgent(ctx context.Context, key AgentKey) (Resource, error)
}

type ReleasePublisher interface {
    Publish(ctx context.Context, key AgentKey, expectedVersion string) (Release, error)
}

type DeploymentStore interface {
    SetDesired(ctx context.Context, cmd SetDeploymentCommand) (Deployment, error)
    GetDesired(ctx context.Context, key DeploymentKey) (Deployment, error)
    RecordObserved(ctx context.Context, report ObservedDeployment) error
}

type RuntimeConfigAdapter interface {
    ApplyRelease(ctx context.Context, target RuntimeTarget, release ReleaseArtifact) error
    Observe(ctx context.Context, target RuntimeTarget) (RuntimeObservation, error)
}

type RuntimeInfrastructureAdapter interface {
    EnsurePool(ctx context.Context, intent RuntimePoolIntent) error
    ObservePool(ctx context.Context, key RuntimePoolKey) (RuntimePoolObservation, error)
}
```

For Kubernetes fleets, `RuntimeInfrastructureAdapter` **projects centrally approved intent to a versioned `AgentRuntimePool` CRD** and a separate `controller-runtime` reconciler manages the CRD's child Deployments/Services/HPA. Neither the operator nor the fleet writes Postgres logical specs.

`RuntimeConfigAdapter` activates logical AI AgentReleases inside existing runtimes and does not imply a new Pod. The execution/durability API remains independent of Control Plane reachability.

## 3. State and lifecycle specification (deliver in M1)

Define these as distinct persisted models with explicit ownership:

| State | Authority | Stable key | Mutations | Recovery |
|---|---|---|---|---|
| Agent desired spec | Control database | `(tenant,namespace,agent UID)` | Apply through API; `generation`, `resourceVersion` | DB transaction + revision history |
| Agent release (compiled, flat) | Build record in control database; compiled copy in data database | `(account, release_id, digest)` | Publish compiles; the fleet agent's activation adapter inserts; immutable | Re-distribute by digest |
| Desired deployment | Control database | `(tenant,agent,env,target)` | Deployment/promotion controllers | Reconcile latest generation |
| Observed deployment | Control status tables (fed by data plane and fleet events) | deployment + fleet + generation | Reports/health only | New observations after restart |
| Local fleet snapshot | Fleet durable cache | fleet + revision + digest | Atomic accepted snapshot | Last-known-good + resync |
| Execution/conversation | Data database (engine, ADR 0002); pins release id, digest and schema version | execution/session ID | Execution engine | Own checkpoints/events/replay |
| Promotion workflow | Control database | promotion ID | State machine + approval policy | Idempotent workflow resume |
| Runtime pool intent | Control database | `(tenant/fleet,pool UID)` | Authorized infrastructure intent/spec change | Postgres revision + outbox + fleet snapshot |
| Derived runtime pool CRD | Kubernetes API (spec projected from Postgres) | namespace/name + source UID/generation/digest | Fleet projector owns `.spec`; operator owns `.status` | Reapply latest projection on watch/reconnect |
| Native runtime infra | Kubernetes API | Deployment/Service/HPA/Pod UIDs | Dedicated operator owns generated children | controller-runtime reconcilers and Kubernetes controllers |

**Condition guidelines:** `PoolReady`/`OperatorReconciling` are infrastructure conditions; `Applied`/`Ready` for a logical agent require that its **exact release digest** was loaded and served. A healthy Pod alone does not imply a ready AgentRelease. `Accepted` (API commit), `Distributed` (fleet received), `Applied` (runtime activated), `Ready` (health passed), `Degraded`, `Blocked`, `Disconnected` are not interchangeable. `observedGeneration` records last inspected desired generation, not necessarily successful readiness. Use explicit `Ready` conditions and exact observed release digest.

**Concurrency:** API changes require ETag/resourceVersion preconditions, and controllers must re-read actual desired state before applying stale queue events. Use per-deployment atomic generation updates; avoid depending on global DB sequence allocation as a proxy for commit order.

## 4. Milestones and task breakdown

### M1 — Postgres desired-state core (P0)

**Tasks**

1. Define versioned YAML/JSON resource schemas for `Agent`, `AgentRelease`, `Environment`, `Fleet`, `AgentDeployment`; reuse current kinds if available.
2. Create the **control database migration chain** (`db/control/migrations`) with its runner configuration, owner role and pgTAP suite; move the `accounts` tables of `feat/goal-manager` into it (ADR 0013, spike 8). Add agents (one draft, versions per ADR-0067), account-scoped FKs, history, release build records, deployment desired spec and history, status and outbox. No `namespaces` unless an ADR adds them.
3. Define the Agent operations as protobuf services with grpc-gateway REST annotations (ADR 0012) and implement `apply/get/list` with optimistic concurrency and declarative replace/update semantics. The CLI and MCP call the same operations.
4. Enforce API auth and resource references; don't hide critical FKs inside JSONB only.
5. Store revision and outbox record in the same transaction as a spec mutation.
6. Add deterministic integration tests with real Postgres.
7. Write the migration plan from the earlier version: map `agents`, `agent_versions`, `active_agent_versions`, `runtime_routing_variants` and the fixed environment catalog onto the new tables; users keep their IDs (ADR 0007 pattern).

**Acceptance tests**

- `apply` then `get` roundtrip with YAML → typed spec.
- Invalid tool reference / cross-tenant reference rejected; entire transaction rolled back.
- Duplicate apply idempotent; stale revision precondition fails.
- Two tenants can use identical resource names without collision.
- Outbox event exists iff transaction committed.

**Exit:** Basic API and persistence are usable independently of a runtime.

### M2 — Immutable releases + direct local reconciliation (P0, first logical vertical slice)

**Tasks**

1. Implement `PublishRelease(agent, expected_resource_version)` with consistent dependency resolution, **compilation to the flat release** (`schema_version`, provenance, secret references only), canonical hashing, immutable insert and FK-backed pins. Golden test per `schema_version`; same inputs give the same digest.
2. Implement `AgentDeployment` desired assignment with valid release/environment references and generation changes.
3. Implement the **release writer**: the fleet agent's activation adapter (a `fleet.Runtime`), which writes `compiled_releases` and `serving_releases` to the data database through a dedicated login role, `robotelos_release_writer` (insert release, update pointer only; pgTAP proves nothing else). Idempotent on `(account, release, digest)`; pointer needs a higher generation. Distribution is by pull (ADR 0013, decision 5): there is no control plane distributor role. Built: `releasestore` and `db/data/migrations`.
4. Implement status writeback with desired generation, observed generation, release digest and `Ready/Degraded` conditions.
5. Add minimal CLI/API path (`apply`, `publish`, `deploy`, `get status`) and deterministic runtime fake (real integration later).

**Dependency:** the E2E test needs the ADR 0002 engine (`runtime/dataplane/engine`, on `feat/goal-manager`) or a fake of its run-start port. M2 includes **execution pinning**: the run stores release id, digest and schema version, and a pointer change does not affect existing runs. It does not wait for M6.

**FIRST E2E TEST — required before continuing:**

```text
Given tenant A, an agent with a valid tool reference, env=dev, fleet=local
When  user applies Agent v1 and publishes release R1
And   user assigns R1 to dev
Then  Postgres contains desired deployment generation 1 → R1
And   the fleet agent writes compiled R1 (exact digest) and the active pointer to the data database
And   the data plane verifies and activates R1 (`Applied`) and a probe step passes (`Ready`)
And   status in the control database converges to observed generation 1 / Ready=True
And   an execution can be started against R1 with the control database stopped
```

Add the negative cases: the data plane rejects an unknown `schema_version` or bad digest → deployment status Degraded, desired state unchanged, previous pointer kept; conflicting digest for an existing release key is rejected.

**Exit:** The first *logical* E2E slice works end to end through API, real Postgres, controller and runtime config boundary. This is a deliberate stepping stone: M3 adds the **required** Kubernetes Operator and tests the complete hybrid infrastructure path before distributed fleet synchronization.

### M3 — Kubernetes RuntimePool Operator + derived CRD projection (P0, selected hybrid path)

**Tasks**

1. Introduce/reuse a typed `RuntimePoolIntent` resource in PostgreSQL (fleet, runtime profile, capacity/scaling, placement, approved image and policies). Make tenant/fleet references relational and validated.
2. Define a narrow `AgentRuntimePool` CRD (`runtime.robotelos.io/v1alpha1`) containing **only infrastructure intent**, with `metadata` provenance fields (`sourceUID`, `sourceGeneration`, `sourceDigest`) and distinct `.status.conditions` / `.status.observedGeneration`.
3. Create the Kubernetes operator with **Kubebuilder/controller-runtime**. Reconcile shared pool intent into `Deployment`, `Service` and (as needed) `HPA`; use controller ownership and scoped RBAC. Do not generate one workload per logical agent.
4. Implement a **single-writer projection adapter** (a test-only local projector in M3; the central control plane never holds Kubernetes credentials, so production projection runs only in the Fleet Agent) that maps Postgres runtime-pool intent → CRD spec; detect/revert spec drift and reject unauthorized edits. Avoid the operator writing the generated spec.
5. Route observed CRD/operator status into a distinct `RuntimeInfraStatus` projection in Postgres, with stale-generation checks. Ensure logical release `Ready` remains separate from infrastructure readiness.
6. Add safe deletion policy: shared pools are removed only by authorized pool deletion after dependency/finalizer checks, never when a single logical agent is deleted.
7. Provide a non-Kubernetes `RuntimeInfrastructureAdapter` contract (no implementation needed beyond fake initially); Kubernetes-specific types do not leak into logical resource/API packages.

**E2E / operator tests**

- `RuntimePoolIntent` applied to real Postgres → CRD created in a test Kubernetes API → operator reconciles required shared Deployment/Service and reports `PoolReady`.
- Two logical agents from different principals share a runtime pool without generating separate Agent Pods; enforce runtime authorization/isolation.
- Updating a pool's capacity changes Kubernetes infrastructure; updating only an AgentRelease does **not** create a new Kubernetes Deployment by default.
- Out-of-band CRD spec edit is reverted/rejected; operator cannot modify Postgres desired state.
- Operator restart, watch duplication and unavailable Kubernetes API recover safely. Missing pool health does not falsely mark AgentDeployment ready.
- Deleting one agent leaves a pool in use by another agent untouched.

**Test infrastructure:** `envtest` for controller reconciliation and a KinD/K3d test (or equivalent cluster-backed E2E) for actual Deployment/Service/Pod behavior. Use disposable real Postgres. Use fake LLM/provider dependencies; avoid production cloud services.

**Exit:** End-to-end **hybrid** path proven across Postgres domain authority, derived CRD, controller-runtime operator and infrastructure-status reporting. Document remaining limitations before M4.

### M4 — Fleet sync and outage recovery (P0)

**Tasks**

1. Integrate the M3 Kubernetes CRD projection into the Fleet Agent so remote fleets apply infrastructure intent locally with narrow Kubernetes credentials; do not route central kubeconfig access to every cluster.
2. Define versioned protocol `Hello`, `DesiredStateAvailable`, `GetSnapshot`, `ApplyStatus`, `Heartbeat`, `Resync` using protobuf/gRPC or compatible typed RPC.
3. Implement Fleet Coordinator that authenticates/authorizes agents scoped to a fleet; accept outbound agent connections; mTLS in production configuration.
4. Generate content-addressed fleet snapshots from desired deployments; snapshot assembly must be internally consistent.
5. Implement local Fleet Agent persistent cache (SQLite or atomic files) and local reconciler using `RuntimeConfigAdapter`.
6. Implement accepted/applied/healthy acknowledgements; status aggregated centrally with no ability for remote status to mutate desired specs.
7. Provide reconnect/full resync (snapshot first, deltas later) and backoff. Add periodic independent drift scans.
8. Implement identity and trust tests; ensure an unauthorized fleet cannot subscribe to another tenant's deployments.

**E2E tests**

- Fleet disconnects while CP changes R1 → R2; during outage it runs R1; after reconnect converges to R2.
- Fleet Agent restarts while CP is unavailable; loads last verified local snapshot and remains operational.
- Controller restarts; stale queued event does not override newer desired generation.
- Duplicate/reordered notifications do not activate an older release.
- Corrupt/missing artifact fails safely; last-known-good remains active.

**Exit:** Remote fleets reconcile both logical release assignments and Kubernetes runtime-pool projections after transient connection loss; old executions stay pinned.

**Done (2026-11-18), with ADR 0015.** The protocol above was built as `FleetSync` (`WaitRevision`, `GetSnapshot`, `ReportStatus`, `ReportPools`), `FleetWatch` (a revision stream) and `FleetObserve` (an observation stream with epochs and sequence numbers), with a WebSocket and an HTTP+SSE fallback for networks where gRPC does not work and automatic failover between the three (both replaced since by the grpc-gateway mapping, ADR 0015, update of 2026-11-18). The coordinator wakes waiting fleets by a database notification: idle fleets cost 0.6 database transactions a second instead of five per fleet. The outage tests of this milestone pass, and the chaos tests (network partition, a slow lossy network, a killed agent pod, a killed operator pod) pass on kind with the agent running as a pod. Not done: `Watch` and `Observe` on the fallback transports, and the independent drift scan beyond the periodic full resync.

### M5 — Promotion across environments (P1)

**Tasks**

1. Add promotion request/resource, evaluation evidence and approval record model.
2. Enforce allowed environment transitions and environment-specific dependency/secret binding checks.
3. On approved promotion: transactionally update target deployment's release reference/generation, promotion status, audit and outbox, with expected-target-generation CAS.
4. Track `Applying`, `Succeeded`, `Failed` based on observed rollout health; approval is not deployment success.
5. Implement rollback by creating a new desired generation targeting previous immutable release.
6. Add policy hooks for environment-specific gates (initially a deterministic fake evaluation adapter).

**E2E tests**

- R2 passes dev gates (and stg gates if the account enabled stg) and the exact digest is promoted to prod.
- Approval denied / evaluation fails → target desired state unchanged.
- Concurrent promotions with stale expected generation → one is rejected.
- Production secret references remain environment-specific.
- Failure in target fleet → promotion Failed, not silently Succeeded; rollback restores stable R1.

**Exit:** Auditable, controlled promotion with no Git repository.

### M6 — Channel-level progressive delivery (P2)

Note of 2026-11-25: built in slices 1 to 5b; slices 6 and 7 are not started. Record: [canary-and-blue-green-plan.md](canary-and-blue-green-plan.md). The tasks below are as first planned.

**Tasks**

1. Extend `ChannelRouting/ChannelRollout` with stable/canary targets and validated weights (reuse existing abstractions).
2. Implement deterministic, sticky release selection for new interactions per tenant/channel/session or execution key.
3. Pin chosen release/digest in execution creation record and retain it through retries/resumption.
4. Add rollout health evaluations and automatic pause/abort rules.
5. Test cases for 0/5/50/100% and rollback, including existing live executions.

**Exit:** Production canaries do not silently switch active executions to a new release.

### M7 — Production hardening (after core works)

- Postgres controller leader/lease semantics and idempotent multi-replica operation; Kubernetes Operator uses controller-runtime leader election where needed.
- Kubernetes CRD lifecycle/conversion upgrades, admission/RBAC hardening, status correctness and ownership-safe garbage collection.
- Separation of logical config rollout health from infrastructure Pod readiness, with per-fleet failure dashboards.
- Fleet agent HA and safe local cache fencing/atomic replacement.
- DB backup/restore; audit retention; migration and data corruption drills.
- Scalable snapshots, pagination, compression and load tests for many fleets/agents.
- Observability dashboards (outbox lag, desired-vs-observed lag, resync count, fleet health).
- Certificate lifecycle and rotation, least privilege, RLS hardening tests, quotas.
- SDK/API docs, operator runbooks, safe rollout and migration of existing resource data.
- Optional Git importer with explicit ownership, but never two competing spec authorities.

## 5. Concurrency, events and three reconciliation loops

**API mutation transaction:** validate policies/references → compare resourceVersion → write spec/generation → append revision/audit → append outbox record → commit. `NOTIFY` may wake a dispatcher but is never authoritative. Poll unprocessed outbox rows and perform periodic full reconciliation.

**PostgreSQL controller algorithm:**

```text
On enqueue(deploymentKey):
  desired = db.readCurrentDesired(deploymentKey)
  observed = db.readCurrentObserved(deploymentKey)
  if not valid(desired): setCondition(Blocked); return
  if observed matches desired generation + digest and healthy: return
  coordinator.publishAvailable(desired.fleetId, latestSnapshotRevision)
  status = fleet observed report (async)
  db.updateObservedIfFresh(status)

On periodic tick:
  scan deployments with desired/observed mismatch or stale status
  enqueue again
```

**Operator algorithm:** reconcile the latest `AgentRuntimePool` CRD spec via `controller-runtime`, compare expected owned Deployments/Services/HPA with Kubernetes observations, apply minimal changes, update only CRD status and requeue on error. The Fleet Agent projection adapter is the sole writer of derived CRD spec; status is sent upstream as observation, never as logical desired state. No direct Kubernetes API access is required from the central Control Plane.

**Scheduling choice:** start with PostgreSQL outbox + small durable worker/periodic scans, using the wakeups pattern of ADR 0002. River is rejected (ADR 0017), and its license (believed MPL-2.0) fails the license check; verify before any reconsideration. Use controller-runtime queues and watches **only for Kubernetes operator reconciliation**. Use Watermill only if multiple transports/consumers justify it. Avoid duplicate independent queues representing the same mutation.

**Safety:** queue messages are hints; every reconcile reads current DB state. The fleet accepts only authenticated, monotonically valid desired revisions and verifies snapshot/digest. On reconnect, compare current digest and fetch full snapshot when necessary. Re-delivery and duplicated ACKs are idempotent.

**Ordering caveat:** do not claim global exactly-once or total order from Postgres outbox + gRPC. Per-fleet snapshot revisions, current desired read, idempotency, and anti-entropy resync provide convergence. If using a global sequence, account for commit-order anomalies rather than assuming `BIGSERIAL` equals commit order.

## 6. Suggested initial schema and indexes

Prefer migration-owned typed tables and account-scoped composite keys. The first block is the **control database**; the compiled release block below is the **data database**.

```sql
-- Illustrative: exact identities/FKs adjusted to existing schema.
CREATE TABLE agent_releases (
  account_id uuid NOT NULL,
  agent_id uuid NOT NULL,
  release_id uuid NOT NULL,
  version text NOT NULL,
  digest text NOT NULL,
  artifact jsonb NOT NULL,
  published_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, agent_id, release_id),
  UNIQUE (account_id, agent_id, version),
  UNIQUE (account_id, agent_id, digest),
  FOREIGN KEY (account_id, agent_id) REFERENCES agents(account_id, id)
);

CREATE TABLE agent_deployments (
  account_id uuid NOT NULL,
  agent_id uuid NOT NULL,
  environment_id uuid NOT NULL,
  target_fleet_id uuid NOT NULL,
  release_id uuid NOT NULL,
  generation bigint NOT NULL DEFAULT 1,
  rollout jsonb NOT NULL DEFAULT '{}'::jsonb,
  PRIMARY KEY (account_id, agent_id, environment_id, target_fleet_id),
  FOREIGN KEY (account_id, agent_id, release_id)
    REFERENCES agent_releases(account_id, agent_id, release_id)
  -- Additional FKs: environment, fleet, tenant constraints.
);
```

Indexes: resource lookups by scoped name/UID; deployments by fleet/environment; status by mismatch/stale update; outbox pending by id/next_attempt_at; promotion by tenant/agent/target/state. Add JSONB indexes only for observed query patterns.

Separate rights for spec and status tables, or enforce privileges through distinct service identities.

Data database (illustrative; no foreign key to the control database):

```sql
CREATE TABLE compiled_releases (
  account_id uuid NOT NULL,
  release_id uuid NOT NULL,
  digest text NOT NULL,
  schema_version integer NOT NULL,
  document jsonb,                 -- flat, self-contained; or object_ref for large parts
  object_ref text,
  inserted_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, release_id, digest)  -- append-only; RLS on account_id
);

CREATE TABLE serving_releases (
  account_id uuid NOT NULL,
  agent_id uuid NOT NULL,
  environment text NOT NULL,      -- dev | stg | prod
  release_id uuid NOT NULL,
  digest text NOT NULL,
  generation bigint NOT NULL,     -- applied only if higher
  state text NOT NULL DEFAULT 'ACTIVE',  -- ACTIVE | REVOKED
  PRIMARY KEY (account_id, agent_id, environment),
  FOREIGN KEY (account_id, release_id, digest)
    REFERENCES compiled_releases(account_id, release_id, digest)
);
```

## 7. Test architecture

- Unit: canonicalization/digest, schema, dependency validation, state machine transitions, generation CAS, routing algorithm.
- Integration: real Postgres in disposable containers/test database, migrations applied from zero, FK/RLS/transaction/outbox tests.
- E2E: Control Plane API + Controller + Fleet Coordinator + Fleet Agent + deterministic RuntimeConfigAdapter + Kubernetes RuntimePool projection; fake LLM and external services only; no test should depend on nondeterministic generation.
- Operator tests: controller-runtime `envtest` for spec/status ownership, CRD schema, finalizers and idempotency; KinD/K3d for real pod/service readiness and shared pool behavior.
- Projection tests: Postgres intent → fleet snapshot → local Kubernetes CRD → Kubernetes resources → observed infrastructure status back to Postgres.
- Fault injection: dropped stream, duplicate event, delayed status, crash after DB commit before outbox dispatch, corrupt cache/artifact, restart controller/agent. **Chaos Mesh** (network partition, delay and loss, pod kill) against a fleet agent running as a pod in a kind cluster, with the control plane on the host: `make test-k8s-chaos`.
- Transport tests: one contract test against gRPC and the HTTP/1.1 gateway (it ran against WebSocket and HTTP+SSE until 2026-11-18) (the same answers, including refusals and the certificate rule), and agents that keep deploying with gRPC broken.
- Load and stability tests of the Platform API and the coordinator, against real PostgreSQL: idle fleets waiting by polling and by notification, many concurrent clients on every endpoint, and a soak with database connections killed and the API restarted (`make test-load`, `make test-soak`). They assert latency limits, recovery, consistent data, no leaks and no drift.
- Local Kubernetes layers: `make test-k8s-envtest` (a real API server, no nodes), `make test-k8s-e2e` (two kind clusters, `robotelos-nonprod` and `robotelos-prod`, the real operator and real agent binaries) and `make test-k8s-chaos`.
- Multi-tenant tests: same names across tenants, denied foreign references, same fleet hosting different principals only under explicit isolation rules.
- Durable execution tests: deployment R1→R2 while R1 execution is suspended/awaiting input; resume uses R1, not R2.
- Distribution tests: duplicate, reordered and replayed writes of the release writer; pointer generation monotonic; the release writer role cannot read or write anything else; control database stopped while runs start and resume; data database restored from backup replays a run without the control database.

Test assertions must include persisted database state, API response, emitted events, actual runtime adapter calls, status and absence of unauthorized side effects.

## 8. Definition of Done per milestone

Each milestone is done only when:

1. Tests were written failing-first and now pass; relevant negative/failure paths covered.
2. Schema migrations documented per chain (control and data). Migrations are forward-only and checksummed; "rollback" means a forward fix or `repair`, not a down migration.
3. Public APIs/events have versioning and examples.
4. Auth/tenant boundaries are tested for new resources.
5. Logs/traces include tenant, resource UID, generation, release digest and correlation ID without exposing secrets.
6. Existing E2E tests remain green; no test-only branches in production logic.
7. ADRs and PRD gap list updated for any architectural deviation; **hybrid authority/projection invariants remain intact**.
8. A concise checkpoint report states implemented, tested, not implemented, blockers and next milestone.

## 9. Reporting template for coding agent

At the end of each milestone provide:

```text
Milestone: M# / short title
Commits/PRs:
Implemented:
Architecture/ADR changes:
Tests added and results (unit/integration/E2E):
Measured behavior (propagation/recovery, if applicable):
Remaining gaps / risks:
Next smallest vertical slice:
```

Do not mark overall implementation complete when only desired state or mocks exist. Distinguish API accepted, fleet applied and runtime healthy.

## 10. Proposed first issue for immediate implementation

**Title:** Hybrid Control Plane — first PostgreSQL release/deployment E2E vertical slice

**Description:** Build the minimum protobuf-first Control API, account-scoped control database schema, release writer (the fleet agent's activation adapter) to the data database, CLI/YAML apply, immutable AgentRelease publication, AgentDeployment assignment, a simple deployment reconciler and a RuntimeConfigAdapter. Start with one deterministic E2E test that applies one agent, publishes release R1, deploys to dev, observes runtime loading R1 and updates status to `Ready` with matching generation/digest. Use real Postgres and deterministic runtime fake. No distributed Fleet Agent, promotion workflow, complex rollout, or agent-specific pod lifecycle until this passes. **Next implement M3 to validate the Kubernetes RuntimePool Operator and single-writer CRD projection.**

**Acceptance:** PRD section 16 criteria relevant to first slice; especially cross-tenant FK rejection, idempotency, release immutability and desired/observed distinction.

## 11. Source-code research checklist and references

- [argocd-agent architecture](https://github.com/argoproj-labs/argocd-agent/blob/main/docs/concepts/architecture.md)
- [argocd-agent synchronization protocol](https://github.com/argoproj-labs/argocd-agent/blob/main/docs/concepts/sync-protocol.md)
- [Kubernetes controllers](https://kubernetes.io/docs/concepts/architecture/controller/)
- [PostgreSQL FK constraints](https://www.postgresql.org/docs/current/ddl-constraints.html)
- [PostgreSQL transactional behavior](https://www.postgresql.org/docs/current/tutorial-transactions.html)

- [Argo CD controller](https://github.com/argoproj/argo-cd/tree/master/controller): review `appcontroller.go`, `state.go`, `sync.go`, `sharding/` and tests
- [Argo CD gitops-engine](https://github.com/argoproj/gitops-engine): evaluate diff/health/sync; do not introduce Git dependency into the logical Control Plane
- [argocd-agent implementation](https://github.com/argoproj-labs/argocd-agent): inspect `agent/`, `principal/`, managed-mode ownership and sync protocol
- [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime) and [Kubebuilder book](https://book.kubebuilder.io/): use for runtime infrastructure operator
- [River](https://github.com/riverqueue/river) and [Watermill](https://github.com/ThreeDotsLabs/watermill): evaluate Postgres controller scheduling, not Kubernetes operator internals
