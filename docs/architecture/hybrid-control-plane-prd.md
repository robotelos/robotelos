# PRD — Hybrid Agent Control Plane: PostgreSQL + Kubernetes Operators

> Status: TARGET | 2026-11-25 | Architecture selected, by its own status line. Built: parts, see its section 16 and `control-plane-poc.md`; items marked [OPEN] are not decided. When ADR 0014 or ADR 0017 cite "PRD section 13" or "18" they mean this file. Path pinned by a migration.

**Project:** Robotelos (Go-oriented implementation)
**Status:** Architecture selected — HYBRID (PostgreSQL domain authority + Kubernetes runtime operator). **Revised 2026-11-16** after review against Robotelos (`main` and `feat/goal-manager`), the earlier version and the Argo CD sources; the review is not published. Decisions not yet taken are marked **[OPEN]**.
**Date:** 2026-11-16 (status of the build updated 2026-11-18: see §16 and `control-plane-poc.md`)  
**Audience:** Coding agent, tech lead, reviewers  
**Companion:** `hybrid-control-plane-implementation-plan.md`; database split in `docs/adr/0013-separate-control-plane-and-data-plane-databases.md`

> **Agent instruction:** Read `docs/README.md`, `docs/PRD.md` (§5.1 control plane), ADR 0001, 0002, 0003, 0005, 0011, 0012 and 0013, `docs/architecture/deployment-units.md` and `db/README.md` before changing code. ADR 0011 and 0012 are on branch `feat/goal-manager` until merged. The earlier version (sibling repository) is the migration source: read its ADR-0060 (installations and fleets) and ADR-0067 (drafts and immutable versions). `docs/robotelos-target` and `runtime-refactoring` were not found in the earlier version on the branch reviewed; locate them or drop the reference. This document describes the target product behavior, not a claim that the existing repository already implements it. Prefer reuse where it preserves the invariants below. Record deviations and decisions in ADRs.

## 1. Executive summary

**Decision (binding): HYBRID.** Implement a **PostgreSQL-native logical Agent Control Plane** combined with **Kubernetes-native operators for runtime infrastructure**. No Git repository is required to hold desired state, and Kubernetes CRDs are **not** the authoritative store for logical agent definitions or release/promotion relationships.

- **The control database (PostgreSQL) is authoritative** for accounts, AgentDefinitions, dependency references, AgentReleases (build record), Environments, logical AgentDeployments, routing policy, promotion requests, and their desired state.
- **The data database (PostgreSQL, ADR 0013) holds the compiled, flat, immutable release** that the engine reads at run time, the active release pointers, and all conversation and engine state. The two databases never share a transaction or a foreign key; a run pins a release by value (id, digest, schema version).
- **Kubernetes is authoritative within its infrastructure boundary** for native workload objects (`Deployment`, `Pod`, `Service`, `HPA`) and operator-observed infrastructure status. An operator-managed `AgentRuntimePool` CRD is a **derived projection** of centrally authorized runtime-infrastructure intent, not a second independently editable agent database.
- **Kubernetes Operator (Kubebuilder/controller-runtime)** reconciles runtime-pool infrastructure on Kubernetes fleets. It does **not** create a Deployment per AI agent and does **not** own conversation state or AgentRelease promotion.
- **Fleet Agent** makes outbound authenticated connections to the central coordinator; synchronizes last-known-good logical configuration, applies release assignments to Agent Runtime(s), and relays health. It can also project runtime-pool intent into the local Kubernetes API through a scoped adapter. Non-Kubernetes fleets may substitute a different infrastructure adapter.
- **Postgres controllers** handle publishing, promotion and desired-state assignment; immutable releases are promoted unchanged across dev → staging → beta → production.
- **The data plane** (engine with the harness, ADR 0002) performs execution. The engine owns progression and the Operation ledger; the harness is a stateless bounded step. Durable sessions and executions are in the data database, outside the control plane's tables.

**Invariants:** `AgentDefinition != AgentVersion != AgentRollout != AgentExecution` and `AgentRuntimePool != AgentRollout`. A version's compiled artifact (`agent_releases`, one per version) is part of the version, not a separate resource; downstream identity is its digest. **No two independent writers for the same resource specification.**

**Terminology:** in Robotelos the tenant is an **account** (`account_id`, row level security on `robotelos.account_id`). This document used `tenant` in its first version; read `tenant_id` as `account_id`. The word `namespace` is **[OPEN]**: Robotelos and the earlier version have no such level. Remove it, or justify it in an ADR.

**The coding agent must study relevant Argo CD, `argocd-agent`, gitops-engine and controller-runtime source code**, write an adopt/adapt/reject research matrix with concrete file references, and apply useful patterns selectively before substantial implementation. The architecture choice is not an open-ended bake-off: keep hybrid unless a blocking incompatibility is established and documented.

## 1a. Deployable units

Robotelos ships two servers, each one binary with roles (ADR 0011), plus the harness and jobs:

| Unit | Binary | Roles / content | Database |
|---|---|---|---|
| Control plane server | `cmd/robotelos-control-plane` | `accounts` (Control API, OIDC, conversation tokens), `executions` (legacy Runtime API); **new roles proposed here:** `releases` (publish, compile, outbox), `fleets` (the fleet coordinator: gRPC `FleetSync`, `FleetWatch` and `FleetObserve`, and the WebSocket and HTTP+SSE fallbacks; fleets pull their releases from it, ADR 0013 decision 5, ADR 0015), `reconciler` (outbox to per-fleet revisions and settled status) | control database |
| Data plane server | `cmd/robotelos-data-plane` | `gateway` (conversation protocol), `engine` (ADR 0002) | data database |
| Harness | `harness/cmd/harness` | one bounded step per run | none |
| Jobs | `migrate`, `retention` | schema owner; periodic purge | both |
| **Fleet Agent** (new) | `cmd/robotelos-fleet-agent` (runs as a pod or a process) | outbound sync over gRPC (ADR 0015), with the grpc-gateway mapping of the same services on HTTP/1.1 as the fallback (review R8, experiment E5; the WebSocket and HTTP+SSE fallbacks were removed); local cache; infrastructure projection; writes releases into its fleet's data database | local cache; the fleet's data database as `robotelos_release_writer` |
| **Runtime operator** (new) | `cmd/robotelos-operator` | controller-runtime manager for `AgentRuntimePool` | Kubernetes API only |

The Fleet Agent and the operator hold cluster credentials and release on their own cadence, so they pass the four-question test of `deployment-units.md` and are separate programs. They do not fit "exactly two servers" in ADR 0011: **[OPEN]** amend ADR 0011 or record them as non-server agents in a new ADR. Role names above are proposals.

## 2. Problem

Current/planned agent management requires dynamic configuration, tenant isolation, dependency references, and promotion across environments. A Git-only source of truth makes atomic relationship validation, interactive updates, and resource queries cumbersome. Direct Control Plane → Runtime mutation also creates coupling and complicates offline/remote fleets. Purely custom Postgres reconcilers would duplicate mature Kubernetes infrastructure-control logic, while a CRD-only logical-agent model would weaken transactional multi-resource integrity.

The platform needs:

1. One authoritative, queryable desired state with referential integrity.
2. A declarative resource API, not a collection of imperative deployment scripts.
3. Immutable, reproducible releases that can be promoted without rebuilding.
4. Environment-specific bindings and controlled rollout policies.
5. Reconcilers that repair drift and recover after disconnects/restarts.
6. A Data Plane independent of Control Plane availability during existing executions.
7. Reliable multi-tenant authorization and auditable changes.
8. Reuse native Kubernetes controllers for runtime infrastructure without using Kubernetes as the authoritative database for AgentDefinitions.
9. One-way projection and feedback between Postgres logical desired state and Kubernetes infrastructure actual state.

## 3. Goals / measurable outcomes

### P0: end-to-end vertical slice

- A user `apply`s an `Agent` via CLI/API; it is validated and persisted in Postgres.
- A publish operation creates a content-addressed immutable `AgentRelease` with pinned dependencies.
- An `AgentDeployment` assigns that release to an environment/fleet.
- The fleet agent pulls the snapshot and writes the compiled release and the active pointer into its fleet's data database. The engine starts a run pinned to that release (use a deterministic model and harness fake in tests; the real harness sits behind its existing interface).
- Observed status independently converges to the requested generation/release (`Accepted`, `Distributed`, `Applied`, `Ready`, see §10).
- Restarting the controller or temporarily disconnecting the fleet does not corrupt desired state; reconnect reconciles to current state.
- A second agent from a distinct principal can be deployed concurrently without identity/configuration leakage.
- For a Kubernetes-backed fleet, an operator reconciles an `AgentRuntimePool` into a shared Runtime Deployment/Service; multiple logical agents can use that pool without creating per-agent Pods. The first small E2E slice may temporarily use a local runtime adapter; the operator integration is a required follow-on P0 milestone.

### P1: controlled multi-environment promotion

- Promote **the same release ID/digest** dev → stg (if the account has enabled it) → prod. The environment catalog is fixed and platform-managed (the earlier version's ADR-0060); there is no `beta`. Promotion stays inside one platform installation; only the software artifact moves between installations.
- Required evaluations/approvals are checked before modifying the target desired deployment.
- Rollback reassigns an earlier known-good release (no mutable artifact rewrite).
- Status distinguishes `Accepted`, `Distributed`, `Applied` and `Ready` (§10); `Healthy` is not a separate state.

### P2: progressive delivery

- Support stable/canary version assignments and channel/tenant-specific traffic routing.
- Pin running conversations/executions to the selected release unless an explicit, safe migration exists.
- Evaluate agent-specific health gates before increasing canary traffic.

Success thresholds for propagation, freshness, and recovery must be established by benchmark in the implementation; initial targets are **connected staging fleet converges within 10 seconds p95** and **reconnected fleet converges within 60 seconds p95** for small configurations. These are proposed test targets, not existing guarantees.

## 4. Non-goals

- Git as a mandatory persistent desired-state source.
- Replacing Kubernetes, Helm, Argo CD or Argo Rollouts for physical infrastructure deployment. A small dedicated **Kubernetes RuntimePool Operator is in scope** for managing Robotelos runtime pools.
- Treating all logical agents, tools, skill versions and promotion requests as Kubernetes CRDs, or requiring a Pod/Deployment per logical agent.
- Allowing live edits to operator-generated Kubernetes specifications to become an alternate source of truth.
- Deploying one Kubernetes pod per logical AI agent.
- Moving conversational messages, task/goal state, execution logs, or user approvals into Control Plane configuration tables.
- Implementing full GitOps import/export, sophisticated UI, service mesh routing, cross-region HA, or general-purpose event sourcing in the MVP.
- Migrating every existing runtime component before the first E2E test works.

## 5. Users and scenarios

| Persona | Job to be done |
|---|---|
| Platform admin | Register fleets, define environments, policies and operator permissions |
| Agent author | Create/edit/publish an agent and see validation errors |
| Release manager | Promote exactly one tested release; approve/reject/rollback |
| Tenant admin | Allow or deny tools, credentials, capabilities and deployment targets |
| Operator | Observe desired vs actual revisions, health, drift and failure reasons |
| Data Plane | Obtain verified configuration and keep functioning through temporary disconnection |

**Primary user journey:** `edit draft → create version (publish) → deploy to dev → validate → promote to stg (if enabled) or prod → approve prod → progressive rollout → observe → rollback if needed`.

## 6. Terminology and resource ownership

| Resource / concept | Meaning | Writer/authority |
|---|---|---|
| `Agent` (`AgentDefinition` internally) | Mutable logical agent source spec (instruction, model policy, skills, tool refs) | Control Plane API |
| `AgentRevision` | Append-only audit history of draft edits. **Edits never create a release** (the earlier version's ADR-0067): one mutable draft per agent, and publish is the only snapshot boundary. Keep the record-revision counter (optimistic concurrency) apart from the release number. | Control Plane API |
| `AgentVersion` | An immutable, numbered snapshot of an agent's draft, with status `preview` (a test build, runs in dev only), `published` or `retired`, and its compiled artifact: a **flat** document with pinned dependency versions, provenance and a digest (`agent_releases`, exactly one per version). The artifact is part of the version, not a resource of its own; downstream, its identity is the digest. Built in the control plane, stored in the data database (ADR 0013). | Release publisher (control), fleet agent's activation adapter (data) |
| `Environment` | Fixed platform-managed catalog: `dev`, optional `stg`, `prod`; draft is an authoring state, not a target. Maps to a fleet class (nonprod, prod). Missing mapping fails closed. | Platform admin |
| `Fleet` | Registered execution capacity / endpoint grouping; not inherently one cluster | Platform admin |
| `AgentRollout` | Desired state per agent and environment: the stable version, and during a canary or blue/green a candidate with its strategy, step and split (ADR 0018). Its history is `agent_rollout_revisions`; what fleets report is `agent_rollout_observations`. | Deployment API / promotion controller |
| `ChannelRouting` | Which eligible deployment/version receives new interactions on tenant/channel/subset | Routing controller |
| `PromotionRequest` | Requested change of target environment's release assignment, with gates/approval/audit | Promotion controller |
| `FleetStatus` | Connection, applied revision, runtime health and observations | Fleet Agent / controllers |
| `AgentExecution` | Instance of running goal/task/interaction, with independent durable lifecycle | Data Plane execution store |
| `RuntimePoolIntent` (logical) | Centrally approved desired capacity/profile/placement for shared runtime infrastructure | PostgreSQL Control Plane API |
| `AgentRuntimePool` (Kubernetes CRD) | Projection of runtime-pool intent in one Kubernetes fleet; operator drives Deployments, Services, autoscaling | Fleet projection controller writes spec; Kubernetes Operator reports status |
| `RuntimeInfraStatus` | Observed Kubernetes pool generation, capacity, readiness, failure conditions | Local Kubernetes Operator → Fleet Agent → Control Plane status projection |

**Naming guideline:** Avoid conflating `Fleet Agent` (infrastructure sync daemon) with `Agent` (AI behavior definition).

## 7. Architectural invariants

1. **The control database is authoritative** for *logical* Control Plane desired state and runtime-pool intent. Kubernetes API holds derived CRDs and infrastructure state; Git is not required.
2. **Declarative API:** clients submit desired specs; they do not bypass validation to write tables or directly command production runtimes.
3. **Single resource-spec writer:** only authorized API/controller mutations change desired specs. Status writers may only write observed state.
4. **Tenant isolation:** all tenant-owned identities and relations include tenant scope; shared resources require explicit policy.
5. **Pinned releases:** released prompts, model behavior policies, tool contracts, skills, dependency versions and artifact digests cannot mutate in place.
6. **Environment assignment ≠ release:** publishing does not deploy; promotion alters an environment's desired release reference only.
7. **Runtime independence:** the data plane holds every distributed compiled release and its active pointers in the data database. With the control plane (or the control database) down, existing releases keep serving and new runs start. Publishing, editing and promotion are unavailable. Propagation of revocations has a documented, measured delay.
8. **Execution pinning:** an active execution's release does not silently change when deployment desired state changes.
9. **Eventual convergence:** DB transaction commits desired state, not remote deployment completion.
10. **Idempotent reconciliation:** processing duplicates, restarts or reconnects must be safe.
11. **Observed state is not truth for desired state:** timestamps, conditions and acknowledgements are tracked separately.
12. **Control/data plane separation:** configuration events and rollout status are separate from durable conversation/task event streams.
13. **Single writer per specification:** the Fleet Agent or projection adapter owns generated `AgentRuntimePool.spec`; the local Kubernetes operator owns its `.status` and generated child resources. Manual edits to derived specs are rejected or overwritten.
14. **Bounded authority:** the Kubernetes Operator never modifies agent releases, tenant bindings, promotion decisions, or Postgres desired specs.
15. **No per-agent Pod invariant:** one shared runtime pool may host multiple logical agents/principals while preserving their authorization and execution boundaries.
16. **Platform independence:** Kubernetes is the primary runtime-infrastructure implementation; non-Kubernetes runtime targets remain possible through a small adapter interface.
17. **Two databases (ADR 0013):** no query, foreign key or transaction crosses between the control and data databases. Cross-boundary links are pinned values. Account lifecycle across both is by idempotent event.
18. **Compiled release:** publish is the only operation that reads the normalized authoring graph. The data plane reads only the compiled release; its `schema_version` is checked, and an unknown version is refused.
19. **Per-environment bindings are outside the digest** so one digest can be promoted unchanged. Releases hold secret references only (ADR 0005).

## 8. High-level architecture and authority boundaries

```mermaid
flowchart TD
  API[CLI / UI / MCP / Automation] --> CP[Control Plane API + Admission + Auth]
  CP --> PG[(Control database: desired state / FKs / release build records / promotion / outbox)]
  PG --> DC[Domain controllers: Release / Promotion / Deployment]
  DC -->|compiled release + pointer| DD[(Data database: compiled releases / pointers / engine / conversations)]
  DC --> FC[Fleet Coordinator: revisioned desired snapshots]
  FC <-->|outbound authenticated stream| FA[Fleet Agent: durable cache + local reconciliation. Which fleets need a data database of their own is OPEN]
  FA --> RA[Logical Runtime Config Adapter]
  RA --> RT[Engine + Harness: reads pinned compiled release]
  RT --> DD
  FA --> IA[Runtime infrastructure projection adapter]
  IA --> CRD[AgentRuntimePool CRD: derived infrastructure intent]
  CRD --> OP[Kubernetes Operator: controller-runtime]
  OP --> K8S[K8s Deployments / Pods / Services / HPA]
  OP -. Kubernetes conditions .-> FA
  RT -. loaded release + health .-> FA
  FA -. observed status .-> FC
  FC -. status only .-> PG
```

**Where state lives.** The control plane never reads the data database for desired state, and the engine never reads the control database on the hot path. The fleet agent's activation adapter is the only writer of compiled releases and pointers in a fleet's data database; its login role (`robotelos_release_writer`) can do nothing else. Distribution is by pull, not by a control plane role pushing (ADR 0013, decision 5). Observed state returns as events and is stored in control status tables keyed by the generation it refers to.

**Three distinct convergence loops:**

1. **Control Plane logical reconciliation:** Postgres desired state → current per-fleet revision. The authoritative resource IDs and release references never originate in Kubernetes.
2. **Fleet-level logical reconciliation:** Fleet Agent compares its locally accepted snapshot against versions actually loaded in Agent Runtime(s). It can continue with its last verified snapshot during a Control Plane outage.
3. **Kubernetes infrastructure reconciliation:** a dedicated operator watches a **derived** `AgentRuntimePool` CRD and maintains the required runtime Deployments/Services/HPA. It does not interpret prompts, agent tools or customer executions.

**Projection contract:** PostgreSQL holds the desired `RuntimePoolIntent` (or equivalent typed resource) and a content digest/generation. The Fleet Agent writes/updates an `AgentRuntimePool` CRD with `sourceUID`, `sourceGeneration`, and `sourceDigest`. Only that projector may write the generated spec; the operator writes CRD status and owns generated workload resources. Status flows upstream. A Kubernetes outage must not mutate Postgres desired state. Later reconciliation repairs projection drift. Use finalizers, ownership labels and deletion policy to avoid deleting shared pools in response to agent removal.

**Target scope:** Kubernetes-backed fleets use `controller-runtime`; non-Kubernetes fleets may implement `RuntimeInfrastructureAdapter` without pretending to expose a Kubernetes CRD.

## 9. Configuration model and referential integrity

**Pattern:** relational resource identity/dependencies + JSONB for extensible typed configuration. Do not use only a generic untyped `resources` table.

**Two databases (ADR 0013).** Everything in the list below is in the **control database** unless marked *(data)*. Foreign keys in this section are inside the control database. Links to the data side are pinned values.

Minimum entities:

- `accounts`, `principals`, memberships and resource permissions: reuse the existing control plane `accounts` tables on `feat/goal-manager`. `namespaces` is **[OPEN]**.
- `agents` (tenant, namespace, UID, name, schema version, spec JSONB, generation, resource_version).
- `tools`, `skills`, `model_policies`, `capabilities`, `integrations` as appropriate to existing architecture.
- `agent_dependency_refs` (typed, tenant-scoped, FK-enforced where relational resources exist).
- `agent_revisions` (append-only history, author, normalized spec, hash).
- `agent_releases`: the compiled artifact of exactly one version (`UNIQUE (agent_version_id)`): digest, `schema_version`, pinned dependency IDs, published_at; immutable. Downstream identity is the digest.
- *(data)* `compiled_releases` (account, release id, digest, schema_version, flat document or pointer to object storage; append-only, RLS on `account_id`) and `serving_releases` (account, agent, environment, release id, generation, state `ACTIVE`/`REVOKED`).
- *(data)* engine runs carry `release_id`, `release_digest`, `release_schema_version` as values.
- `environments`, `fleets`, `fleet_registrations`, `runtime_pool_intents` (desired shared runtime infrastructure).
- `agent_deployments` (unique agent × environment × target; FKs to correct release and fleet; generation, rollout policy).
- `deployment_status` / `fleet_status` / `runtime_infra_status` (logical config health separately from Kubernetes pool readiness).
- `promotion_requests`, `promotion_approvals`, `evaluation_results`.
- `outbox_events`, `audit_events` (control). The data database has its own wakeups (ADR 0002).

**Constraints:**

- Composite FK `(account_id, agent_id, release_id)` assures a deployment cannot reference another agent's release (control database).
- The activation adapter's insert is idempotent on `(account_id, release_id, digest)`; a different digest for an existing key is an error. Pointer updates apply only with a higher `generation`; the pointer write checks the release exists in the same transaction.
- Composite FK tenant scope where relevant; shared system resource access must be explicit, not an accidental cross-tenant FK.
- `UNIQUE` resource name per `(tenant, namespace, kind)` or typed equivalent.
- `ON DELETE RESTRICT` for resources required by releases/deployments; support deprecation/tombstones instead of cascaded deletion.
- Validate references in JSONB at the API layer and **materialize important dependency edges into FK-backed tables**.
- Use transactional writes for spec + incremented generation + revision + audit + outbox.
- Immutable release constraint must be enforced in service permissions and DB (e.g. deny UPDATE to artifact columns / trigger / append-only ownership).
- Use migrations; no manual schema drift. Two chains (control and data), both forward-only and checksummed (`db/README.md`). Any new table with `account_id` needs a row level security policy in either database; the pgTAP suite fails otherwise.

## 10. Desired, observed, and execution state

**A. Desired state (control database):** spec, selected release, target fleet/environment, rollout weights, desired generation, policies. Only API/approved controllers mutate it.

**B. Observed state (status projection in the control database):** fleet connected/disconnected, last accepted revision, release loaded, health, observed generation, status conditions, error messages. May lag behind desired state. Never infer readiness merely from delivery ACK.

**C. Local fleet state (durable local cache):** last verified desired snapshot, content digests, applied revision, runtime inventory, pending reconciliation. Used during outages. Local state is a cache of central authority in managed mode; never silently overwrite central desired state.

**C2. Kubernetes infrastructure state (Kubernetes API):** projected `AgentRuntimePool.spec` (derived from Postgres intent), operator-owned CRD `.status`, managed Deployment/Service/HPA and workload readiness. Kubernetes is authoritative for its *observations and native child resources*, not for logical agents or promotion. Track `sourceGeneration/sourceDigest` and `status.observedGeneration` to reject stale/out-of-order reports.

**D. Execution/interaction state (data database, engine and conversations):** active executions, conversations, goals, tasks, pending approvals, progress, input-required signals, replay cursors. Separate lifecycle and schemas. Each execution pins `agent_release_id/digest` and relevant policy snapshot references. Running executions must not be overwritten by release promotion.

**E. Promotion workflow state:** requested → validating → awaiting approval → approved → applying → succeeded/failed/cancelled. This is workflow state, not deployment readiness; an approved promotion can later fail to converge.

**Status vocabulary (one set, used everywhere):** lifecycle stages `Accepted` (committed in the control database), `Distributed` (compiled release and pointer written to the data database or received by the fleet), `Applied` (the data plane verified the exact digest and activated it), `Ready` (a probe step ran and health passed). Conditions: `Validated`, `Progressing`, `Degraded`, `Blocked`, `Disconnected`; out-of-sync is `Progressing` with `observedGeneration` behind. Two answers are kept apart (ADR 0015, decision 5): **sync** is `Synced`, `OutOfSync` or `Unknown`, and **health** is `Progressing`, `Applied`, `Ready` or `Degraded`. `Applied` requires that the data plane's pointer holds the exact `(control_epoch, generation, digest)`. Logical conditions: infrastructure `PoolReady`, `CapacityAvailable`, `OperatorReconciling`, `InfrastructureDegraded`; include `reason`, `message`, `lastTransitionTime`, `observedGeneration`. Never call a logical AgentRollout Ready just because a Kubernetes Deployment has ready Pods; the exact release must be loaded and routing readiness must be verified.

## 11. Resource lifecycle and API

Operations are defined once as protobuf services and exposed as gRPC and, through grpc-gateway, REST (ADR 0012); web, CLI and MCP call the same operations. The paths below are the REST shape under `/api/v1/accounts/{account_id}/`, to be expressed as proto `google.api.http` annotations. The earlier `/api/v1/accounts/{account_id}/` form is dropped.

- `PUT /api/v1/accounts/{account_id}/agents/{name}` (declarative apply with resourceVersion / ETag preconditions)
- `GET /api/v1/accounts/{account_id}/.../agents/{name}` and `GET /api/v1/accounts/{account_id}/.../agents/{name}/revisions`
- `POST /api/v1/accounts/{account_id}/.../agents/{name}:publish` → immutable `AgentRelease`
- `PUT /api/v1/accounts/{account_id}/.../environments/{env}/deployments/{agent}` → desired release/fleet assignment
- `POST /api/v1/accounts/{account_id}/.../promotions` → workflow object
- `POST /api/v1/accounts/{account_id}/.../promotions/{id}:approve` or `:reject`
- `GET /api/v1/accounts/{account_id}/.../deployments/{agent}/status`
- `GET /api/v1/accounts/{account_id}/.../events?cursor=...` (optional bounded control-event stream; never confuse with execution events)
- `PUT /api/v1/accounts/{account_id}/.../runtime-pools/{name}` → runtime-pool intent and scaling policy in PostgreSQL; not direct Kubernetes CRD modification
- `GET /api/v1/accounts/{account_id}/.../runtime-pools/{name}/status` → projected CRD generation, actual capacity and operator conditions

`robotelos apply -f agent.yaml` must preserve kubectl-like UX, but `apply` should not secretly publish/redeploy unless explicitly configured. Resource `apiVersion/kind/metadata/spec/status` conventions should be documented. `.status` is server-owned.

## 12. Release publication

On `publish`:

1. Read a consistent version of the Agent definition and dependencies.
2. Resolve/authorize all references and required capabilities/tool contracts.
3. Validate schema, compatibility, secret references and deployment constraints.
4. Canonicalize the release artifact and compute content digest.
**Who compiles:** the publish operation in the control plane (`releases` role), once, at publish time. The fleet agent's activation adapter copies the compiled document verbatim, and the data database refuses text that does not hash to its digest; the deployment reconciler only moves the active pointer and records status. Nothing downstream recompiles.

5. Persist the immutable `AgentRelease` build record and dependency pins atomically in the control database, with an outbox row for the reconciler, which advances the revision of each fleet that must receive it. The canonical artifact **is** the compiled flat release (ADR 0013): self-contained, with `schema_version`, source version and resolved dependency IDs as provenance. Large parts may go to object storage referenced by digest.
6. Never copy raw credential values into the release; keep environment-scoped secret references.
7. Return release ID, exact digest, version and validation report.

A release is **Published** or **Withdrawn/Deprecated**; metadata/status may change, but the release artifact itself cannot. Deleting published artifacts requires strict retention/reference policy.

## 13. Reconciliation and fleet synchronization

**Central controller:** observes database changes via the transactional outbox (ADR 0017: rows and reconcilers, with per-event backoff and parking, a progress deadline and retention; no River, which is MPL-2.0, and no DBOS); reads desired state; computes per-fleet revisioned snapshot; notifies fleet coordinator; updates status after actual observations. Use `LISTEN/NOTIFY` only as a wakeup hint and periodic scans for recovery. Implement Go reconcilers with a small interface on the wakeups/outbox pattern of ADR 0002. **River is not used:** ADR 0002 decided a thin `wakeups` table is enough, and River's license (to be verified, believed MPL-2.0) fails `scripts/dependency-licenses.ps1`. Keep controller-runtime confined to the Kubernetes operator. Do not run two unrelated authoritative queues for the same mutation.

**Epoch and local reconciliation (built, review R6 and R11):** every snapshot carries a `control_epoch` and every data pointer remembers the epoch that wrote it. Revisions and generations are compared only within one epoch; an operator rotates the epoch after restoring the control database, and fleets and pointers then take the restored numbers. The fleet agent re-applies the snapshot it accepted on a local timer whether or not the control plane is reachable. A canary step advances only when its pause has elapsed and every serving fleet reports the current generation Ready at the desired split; Degraded pauses the rollout. A canary promotion succeeds when the candidate became the stable release.

**Kubernetes operator:** built with Kubebuilder/controller-runtime, uses scoped RBAC and watches `AgentRuntimePool` plus owned Deployments/Services/HPA. Reconciliation must be level-based, idempotent and keyed to current CRD spec. Validate source provenance and admission constraints; report pool health via CRD status. Do not use the Kubernetes API as the logical agent release database.

**Fleet connection:** outbound mTLS, agent identity + authorization to specific tenant/fleet/environment scopes. The Fleet Agent has a narrow Kubernetes service account for projecting approved runtime infrastructure intent and reading observed infrastructure state; it does not need central cluster-admin credentials. Bidirectional gRPC/ConnectRPC stream is an implementation option. Never require central inbound connectivity to every runtime/cluster.

**Minimum protocol:**

- `Hello(fleet_id, instance_id, capabilities, last_accepted_revision, last_applied_revision, digest)`
- `DesiredStateAvailable(revision, snapshot_digest)`
- `GetDesiredSnapshot(revision?)` → immutable consistent snapshot + artifact refs
- `ApplyStatus(accepted_revision, applied_revision, loaded_release_digests, health, errors)`
- `Heartbeat` / `ResyncRequest`

Semantics:

- At-least-once delivery tolerated; revisions and idempotency keys prevent duplicate side effects.
- Source-of-truth snapshot and digest reconciliation after reconnect; deltas may be optimization, not sole recovery path.
- Local snapshot written atomically after verification; keep last-known-good release and bounded artifact cache.
- ACK for message receipt, ACK for locally accepted config, and `Ready` based on actual runtime are different states.
- Unsupported runtime capabilities cause `Blocked`/`Degraded` conditions, not silent fallback.
- Kubernetes `AgentRuntimePool` must converge to its expected `sourceGeneration/sourceDigest`; infrastructure readiness and release activation readiness are independent status dimensions.
- Changing a **configuration-only** AgentRelease does not create or restart a Pod: the fleet agent writes a new compiled release and pointer into the data database, and the engine reads it for new runs. A release that pins a harness image or customer code **does** need that image present, so pool capacity and image availability are part of `Applied`. The release declares which kind it is. Pool placement of a deployment is **[OPEN]** (see §18).
- **Built (2026-11-18), ADR 0015.** The coordinator wakes a waiting fleet by a database notification instead of polling, with a slow safety read; `Watch` is that wait as a gRPC stream; `Observe` is the agent's stream of what it observes (epoch, state of the world, changes with rising sequence numbers, heartbeats), kept as the latest state per object and applied to the same status tables. The minimum protocol above maps onto it: `Hello` is the observe hello (epoch), `DesiredStateAvailable` is a watch event, `GetDesiredSnapshot` is `GetSnapshot`, `ApplyStatus` is `ReportStatus` or an observe change, `Heartbeat` is the observe heartbeat, and a resync is a new epoch with the state of the world. Where gRPC does not work the agent falls back to WebSocket and then HTTP+SSE, which carry the same operations with the long poll and unary reports. Over the three transports the same handlers run, so authentication and the mutual TLS rule (a client certificate that names the same fleet as the credential) are identical.
- Policy-defined stale-config behavior during extended outage; revocations requiring immediate effect need an explicit limitation documented.

## 14. Promotion and rollout

Promotion changes the **target environment's desired release reference** after validation. It does not copy mutable specs from dev, copy secrets, migrate customer data, or rewrite an existing release.

- Promotion request binds `{agent_id, release_id, source_environment, target_environment, expected_target_generation}`.
- Validate that referenced release is approved/tested and dependencies exist or are compatible in target environment.
- Approval and evaluation gates are policy-driven (P1). Record actor, decision, evidence, time and exact digest.
- Apply promotion transaction: update deployment reference/generation + write audit/promotion status/outbox atomically.
- A promotion only becomes *Succeeded* when configured rollout/health criteria are met, not when database transaction commits. For a progressive strategy that means the rollout reached `complete` and that generation is `Ready` on every serving fleet. A canary step advances only when its pause has elapsed **and** every serving fleet reports the current generation `Ready` at the desired split; `Degraded` pauses the rollout. A revision fails on a `Degraded` report only after the environment's progress deadline (five minutes to begin with).
- Rollback is a new assignment to a previous immutable release.
- Canary/blue-green (P2) uses multiple release references with controlled weights, metrics and session-level stickiness. Existing executions retain their pinned release unless explicitly migrated. *Note (2026-12-29, [ADR 0063](../adr/0063-one-assistant-address-and-the-release-it-follows.md) decision 1, [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): not for goals and standing goals. They move to the eligible release at the start of a step; one step never mixes two releases, and a revoke wins. Not built yet for goals. Today only the chat of a personal assistant's direct conversation moves, at the next turn.*

## 15. Security and governance

- TLS/mTLS fleet identity and least-privilege authorization, including certificate lifecycle/rotation.
- API-level RBAC/ABAC by tenant, principal, namespace, resource, environment and action (`publish`, `promote`, `approve`, `rollback`).
- Composite account-scoped FKs; PostgreSQL RLS is **mandatory** on every table with `account_id` in both databases (transaction-scoped `robotelos.account_id`), tested for bypass by the pgTAP suite.
- Audit all spec writes, publish/promote/rollback, policy decisions and denied attempts where appropriate.
- Credentials live in a secret manager; use environment-specific bindings, never snapshot secret values into releases.
- Model/tool provider grants are evaluated per tenant, environment and principal.
- Protect against a compromised fleet modifying central desired specs; status inputs are validated and scoped.

## 16. Acceptance criteria (must be automated)

1. Invalid `toolRef` or wrong-tenant reference is rejected; no partial write or orphan relation.
2. Applying the same resource with the same input is idempotent; conflicting stale `resourceVersion` is rejected.
3. A published release is immutable, reproducible, and retains exact pinned dependencies.
4. Desired deployment v2 with observed v1 reports `Progressing/OutOfSync` until runtime confirms v2 healthy.
5. With the control plane and control database unavailable, the data plane serves every already distributed release, existing runs continue, new runs start against the active pointer, and publishing is refused with a structured error.
6. After reconnection or controller restart, inventory/snapshot resync converges without missing final desired revision.
7. Promotions reuse the exact digest, never overwrite environment secrets, and record approval evidence.
8. A failed rollout does not silently claim success; rollback produces new desired generation and eventually restores stable routing.
9. Two agents owned by different accounts run concurrently with no leakage; two principals of one account are covered by a separate authorization test.
10. An active execution remains pinned to its original release while a deployment changes. *Note (2026-12-29, [ADR 0063](../adr/0063-one-assistant-address-and-the-release-it-follows.md) decision 1, [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): not for goals and standing goals. They move to the eligible release at the start of a step; one step never mixes two releases, and a revoke wins. Not built yet for goals. Today only the chat of a personal assistant's direct conversation moves, at the next turn.*
11. All critical spec/status/outbox writes have transactional and failure-injection tests.
12. All APIs/protocols have versioned schema, structured errors and traceable status.
13. A runtime-pool change in Postgres creates/updates the expected Kubernetes CRD projection, and the operator reconciles native workload resources. Manual CRD spec drift is detected/reverted; Kubernetes status cannot modify Postgres desired state.
14. Multiple AgentReleases loaded into one shared RuntimePool do not produce one Pod per logical agent; pool readiness does not falsely imply release readiness.
15. Kubernetes operator restart, duplicate reconcile, delayed watch and unavailable Kubernetes API converge safely without losing Postgres intent or the fleet’s last-known-good logical config.
16. Deleting/deprecating a logical agent does not garbage-collect a shared RuntimePool used by other agents.
17. The release writer role (`robotelos_release_writer`) can insert compiled releases and update pointers and can read or write nothing else (pgTAP).
18. Re-publishing identical content yields the same digest; a conflicting digest for an existing release key is rejected and alerted.
19. A run replays on a data database restored from backup with the control database unavailable.
20. A data plane that does not know a release's `schema_version` refuses it and keeps the previous pointer.
21. A revoked pointer stops new runs within the documented delay; existing runs follow the stated policy.
22. A poison outbox event is backed off and parked without blocking others; a deployment that cannot be settled does not block the rest.
23. A degraded canary step never advances.
24. A restored control database (lower revisions and generations) converges after the epoch is rotated (`robotelos-control-plane rotate-epoch --yes`, reading `ROBOTELOS_CONTROL_DATABASE_URL`).
25. `Ready` is never reported unless the pointer holds the exact desired release.
26. A preview is refused outside dev by the database.

**Status of the criteria (2026-11-18).** *Covered*: automated against real PostgreSQL and passing. *Partly*: the main path is covered, a stated part is not. *Not yet*: no test. The tests are described in `control-plane-poc.md`.

| # | Status | Where, or what is missing |
|---|---|---|
| 1, 2, 3 | Covered | agent, draft and release tests; pgTAP constraints and triggers; release compiler tests and fuzzing |
| 4 | Covered | `OutOfSync`/`Progressing` in the overview and deployment status tests |
| 5 | Partly | admission from the data database with every control connection closed (the journey); not covered: publishing refused with a structured error while the control plane is down |
| 6 | Covered | outage, restart and corrupt-snapshot e2e tests; the chaos partition and pod-kill tests |
| 7 | Partly | same digest and approval evidence covered; environment-specific secrets not covered (no environment binding yet) |
| 8, 9, 10, 11 | Covered | rollback and failure e2e, tenant isolation (RLS) and role tests, execution pinning, failure injection |
| 12 | Partly | versioned protobuf APIs and structured errors; tracing of status not covered |
| 13, 14 | Covered | envtest and the kind tests, including two clusters: releases never change a pool's workload |
| 15 | Partly | operator restart and duplicate reconcile covered (kind, Chaos Mesh); an unavailable Kubernetes API not covered |
| 16 | Not yet | deleting an agent must not remove a shared pool |
| 17, 18 | Covered | pgTAP of the data chain; releasestore tests (conflicting digest refused) |
| 19 | Not yet | replay on a data database restored from backup |
| 20 | Partly | the agent reports `Blocked` for a newer schema version and keeps the previous release; the data database itself does not refuse it |
| 21 | Not yet | revocation latency is not measured |
| 22 | Covered | `TestAPoisonEventIsBackedOffAndParkedWithoutBlockingTheOthers`, `TestADeploymentThatCannotBeSettledDoesNotBlockTheOthers` (reconcile) |
| 23 | Covered | `TestACanaryStepWaitsForReadyFleetsAndAnUnhealthyFleetPausesIt` (reconcile) |
| 24 | Covered | `TestAFleetFollowsARestoredControlDatabaseOnceItsEpochIsRotated` (e2e), the pointer and agent epoch tests |
| 25 | Covered | `ErrSuperseded` of the release store; `TestAgentReportsTheDigestThatServesWhenALoadIsRefused` |
| 26 | Covered | `TestTheDatabaseRefusesAPreviewOutsideDevAndInAPromotion` (deploy) |

## 17. Architectural decision and mandatory upstream source-code study

**Selected approach: hybrid; do not re-litigate as an equal three-way comparison.** The coding agent should verify the integration with the existing code and raise a blocking ADR only if an invariant cannot be met. Required source review (read actual implementations and tests, not just README files):

| Project / paths | What to learn | Applicability |
|---|---|---|
| [Argo CD](https://github.com/argoproj/argo-cd): `controller/appcontroller.go`, `controller/state.go`, `controller/sync.go`, `controller/sharding/` | Desired/observed comparison, refresh/resync, status and sharded reconciliation | **Adapt** domain reconciliation and health; avoid Git/repo-server coupling |
| [Argo CD gitops-engine](https://github.com/argoproj/gitops-engine) / Argo CD's gitops-engine module | Diff, health, sync sequencing, idempotent Kubernetes reconciliation | **Evaluate reuse** only for Kubernetes objects; avoid duplicating operator work |
| [argocd-agent](https://github.com/argoproj-labs/argocd-agent): `agent/`, `principal/`, `docs/concepts/sync-protocol.md` | Outbound connection, bidirectional configuration/status, managed ownership, checksum resync, reconnect | **Adapt** for Fleet Agent; do not equate delivery ACK to runtime readiness |
| [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime), [Kubebuilder](https://github.com/kubernetes-sigs/kubebuilder) | Reconcile contract, watches, cache, manager, status, finalizers, leader election, envtest | **Adopt** for Kubernetes runtime-pool operator only |
| [River](https://github.com/riverqueue/river), [Watermill](https://github.com/ThreeDotsLabs/watermill) | Durable Postgres jobs / outbox dissemination | **Reject River** (MPL-2.0, verified; ADR 0017). Watermill only if several transports justify it. |

Deliver `UPSTREAM-CONTROLLER-RESEARCH.md` with actual file/line or commit references where available, concise code-level findings, an **adopt / adapt / reject matrix**, known tradeoffs and license/dependency checks. Do not blindly copy upstream source. Decisions go into numbered ADRs under `docs/adr/`: 0013 (database split, drafted), and new ADRs for fleet contents, the release and environment model, and the pool infrastructure target. Source research must not turn into an indefinite investigation; stop when enough is known to implement the vertical slice.

### 17.1 Findings from the source study (2026-11-16, argo-cd `b01f112`, argocd-agent `5918fe4`)

| Pattern | Where | Verdict | Use |
|---|---|---|---|
| Refresh levels (compare with recent vs latest, force resolve) with soft and hard expiry; every refresh logs its reason | `controller/appcontroller.go:96-102`, `needRefreshAppStatus` `:2477` | Adapt | Reconciler records why it re-evaluated; soft and hard resync intervals |
| Compare desired with live yields sync status and health status separately | `controller/state.go:124-128`, `CompareAppState` `:682` | Adapt | Supports `Applied` vs `Ready` |
| Operation state separate from spec; bounded revision history with ID, start, end, initiator | `appcontroller.go:1071`, `:1817`; `state.go:1352` | Adapt | Promotion workflow state, deployment generation history |
| Controller sharding by cluster (round-robin, consistent hashing with bounded loads) | `controller/sharding/sharding.go:85-203` | Adapt later | Only for many fleets; not P0 |
| Agent always dials out; per-agent queue pair; CloudEvents envelope | `argocd-agent` `docs/concepts/sync-protocol.md` | Adapt | Fleet protocol; a plain protobuf stream may be lighter |
| Resync by checksum over sorted resource keys, then fetch differences | same | Adopt idea | Snapshot first, deltas later. The checksum covers identity (kind, name, UID), not content: keep a content digest |
| Source UID annotation and a mismatch policy (`recreate`, `upsert`) | same | Adopt idea | `sourceUID/Generation/Digest` on the CRD; define the mismatch policy |
| Managed vs autonomous modes | `docs/concepts/agent-modes.md` | Adapt | Only managed mode is in scope: one writer |
| Active/passive principal HA across regions | `docs/concepts/ha.md` | Reject now | Postgres replication (ADR 0003); revisit in M7 |
| gitops-engine diff and sync of Kubernetes objects | gitops-engine | Reject for logical layer | controller-runtime covers operator children |

Both repositories are Apache-2.0. Patterns only; no source is copied. Check the license of every added dependency with `scripts/dependency-licenses.ps1`, and check ADR 0008 (platform license proposal on `feat/goal-manager`) before importing any code.

## 18. Open integration details to resolve during M0

**State of the build (2026-11-18).** The proof of concept takes a position on some of these without closing them: a fleet is a class (nonprod serves dev and stg, prod serves prod) with an agent, a pool and, optionally, a data database of its own (B2 is therefore still **[OPEN]** as an ADR); pools are Kubernetes Deployments behind `AgentRuntimePool` (B3, Substrate still open); a fleet's identity is a bearer credential bound to a client certificate (issuing, renewing and revoking certificates are still open, item 7). Items 2, 4, 5 and 6 are untouched.

**Blocking decisions [OPEN]:**

1. **Fleet contents (B2).** Is a fleet a regional stack with its own data database, or compute behind `ExecutionHost` only? Defines what "control plane down" means for a remote fleet.
2. **Release to engine mapping (B1).** Definition of `Applied` against the ADR 0002 engine and harness image pinning; configuration-only vs image releases.
3. **Pool infrastructure target (B3).** Direction decided: shared pools, no workload or ConfigMap per agent, dedicated pools as a placement profile (ADR 0014). `AgentRuntimePool` drives Kubernetes Deployments, Substrate `WorkerPool` / `ActorTemplate`, or both behind two adapters; reconcile shared pools with ADR 0001's one actor per run default. Evaluate kagent and AX per `docs/PRD.md` §8.
4. **Placement.** Link from a deployment to its pool, and release to pool compatibility.
5. **Installations (the earlier version's ADR-0060).** Is the control plane global or per installation?
6. **Ownership of fleets, environments and pools** (platform-owned, shared across accounts) and the explicit account grants.
7. **Fleet bootstrap identity** and rotation; revocation delay target.

**Other details:**

- Actual existing `Agent/Channel/ChannelRouting/ChannelRollout` types and mapping to releases and deployments.
- Current tenant/principal model, sharing grants and auth boundaries.
- Whether runtime-pool intent already exists; prefer reuse over a second resource type.
- Operator API (`AgentRuntimePool` name/fields), CRD versioning/conversion, ownership and controlled deletion.
- Fleet Agent deployment and local Kubernetes service-account scope; local cache durability.
- Runtime config adapter and exact execution pinning API.
- Postgres job scheduling: decided in ADR 0017 (outbox and reconcilers; a `control_jobs` table when the first finite job is built).
- Optional future Git importer with a single-writer ownership rule.

## 19. Reference concepts

- [Kubernetes controllers](https://kubernetes.io/docs/concepts/architecture/controller/)
- [Kubernetes API conventions](https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md)
- [argocd-agent architecture](https://github.com/argoproj-labs/argocd-agent/blob/main/docs/concepts/architecture.md)
- [argocd-agent synchronization protocol](https://github.com/argoproj-labs/argocd-agent/blob/main/docs/concepts/sync-protocol.md)
- [PostgreSQL constraints](https://www.postgresql.org/docs/current/ddl-constraints.html)
- [PostgreSQL LISTEN/NOTIFY](https://www.postgresql.org/docs/current/sql-listen.html)

- [Kubebuilder book](https://book.kubebuilder.io/)
- [controller-runtime repository](https://github.com/kubernetes-sigs/controller-runtime)
- [Argo CD application controller source](https://github.com/argoproj/argo-cd/blob/master/controller/appcontroller.go)
- [Argo CD GitOps engine](https://github.com/argoproj/gitops-engine)
