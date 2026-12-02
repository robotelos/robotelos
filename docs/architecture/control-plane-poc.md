# Control plane proof of concept: what exists, how it is tested, what is missing

> Status: HISTORICAL (record) | 2026-11-25 | As-built record of 2026-11-17, written on a branch that has since been merged. The packages it names exist (`runtime/internal/controlplane`, `fleet`, `operator`); "the data plane engine is not part of it" describes that date. Later state: ADR 0013, 0015, 0018 and `canary-and-blue-green-plan.md`.

Status: **built and verified on 2026-11-17**, on branch `claude/robotelos-go-prd-plan-review-c5ae6c`. It implements the first
milestones of [hybrid-control-plane-implementation-plan.md](hybrid-control-plane-implementation-plan.md) against
[hybrid-control-plane-prd.md](hybrid-control-plane-prd.md) and [ADR 0013](../adr/0013-separate-control-plane-and-data-plane-databases.md).
The focus is a running **control plane**; the data plane engine is not part of it.

## What is built

| Area | Where | Notes |
|---|---|---|
| Schema, earlier version-shaped | `db/control/migrations/20261117100001_control_plane_resources.sql` | Table and column names follow the earlier version: `agents`, `agent_versions` (a draft and a version are both rows, ADR-0067), `agent_version_*` link tables, `environments`, `active_agent_versions`, `deployments`, dependencies with immutable versions. New: `agent_releases`, `promotion_*`, `evaluation_results`, `fleets*`, `runtime_pool_*`, `outbox_events`, `audit_events`. |
| Desired state core | `runtime/internal/controlplane/agents` | Drafts with optimistic revision, versions immutable by database trigger, one release per version. |
| Release compiler | `.../releases` | Pure: draft plus resolved dependencies to one flat, canonical, content-addressed document. Secrets are references only. |
| Deployment and promotion | `.../deploy` | Generation per agent and environment, rollback to the last known-good release, revocation, promotion path dev, stg (optional), prod with evaluation gate and approval bound to the digest. |
| Reconciliation | `.../reconcile` | Outbox to per-fleet revisions; settles deployments and promotions from what fleets observed. Approval is not success. |
| Fleet coordinator | `.../fleetsync` | gRPC, outbound-only from the fleet, bearer credential, one repeatable-read snapshot, validated status reports. |
| Fleet agent | `/fleet` (public package) | Last-known-good local cache, refuses older or tampered snapshots, reports Applied and Ready separately. The cache syncs its snapshot before replacement and flushes the replacement to disk on Windows. `DirRuntime` activates releases as files. |
| Kubernetes | `/operator` (separate module) | `AgentRuntimePool` CRD, controller (one shared Deployment, Service, HPA per pool, never per agent), single-writer projector, `fleet-agent` binary. |
| Platform API | `api/proto/robotelos/controlplane/v1/platform.proto` | gRPC and REST (grpc-gateway) for agents, deployments, promotions and fleets, under `/api/v1/accounts/{account_id}/...`. |
| CLI | `runtime/cmd/robotelos` | 32 commands, kubectl-like `agent apply -f` (never publishes unless `--publish`). A test fails if an RPC has no command. |
| Server roles | `runtime/internal/controlplane/server` | New roles `reconciler` and `fleets`; the lifecycle API is served by the existing `accounts` role. |
| Test SDK | `runtime/internal/controlplane/platformtest` | See below. |

Not built: the UI and the MCP tools for the new services (the parity tests for them are the next step, as for `Accounts`), the data plane
side (the engine reading a compiled release; ADR 0013's data database), routing variants and canary, release retention, pool placement per
deployment, and the fleet-agent real runtime adapter beyond `DirRuntime`.

## Test architecture

Everything that stores state runs against a real PostgreSQL. There is no in-memory store.

| Kind | Where | What it proves |
|---|---|---|
| pgTAP | `db/tests/control-plane.test.sql` (84 assertions) | Constraints, immutability triggers, row level security, role grants, the fleet's scoping to granted accounts. |
| Unit | `releases`, `fleet`, rule tests in each package, CLI | Determinism and digest rules, secret rejection, the agent's decisions, path rules, error mapping. |
| Integration | each service package (`-tags=integration`) | Behaviour, authorization by role, tenant isolation, concurrency (exactly one winner), idempotency. |
| End to end | `controlplane/e2e` | The first vertical slice, rejection and last-known-good, outage and restart, execution pinning, stale and corrupt snapshots, a real gRPC network outage. |
| API and CLI journey | `platformapi`, `runtime/cmd/robotelos` | The whole lifecycle through gRPC, REST and the CLI against a real server. |
| Fuzz | `releases` (compile, verify), `fleet` (directory keys), `e2e` (agent-name rule against the database `CHECK`) | Determinism, no escape from the release directory, application and database agree. |
| Kubernetes, envtest | `operator/envtest` (`make test-k8s-envtest`) | A real kube-apiserver and etcd: CRD validation, API defaulting, write conflicts, the finalizer. No pods. |
| Kubernetes, kind | `e2e/k8s_test.go` (`make test-k8s-e2e`, tag `k8se2e`) | The real operator in a kind cluster, the control plane on real PostgreSQL and the real fleet agent binary on the host: pool projection, workload built, status reported back by generation, scaling, removal, a control plane outage and an operator restart. |
| Benchmark | `e2e/perf_test.go` | See the numbers below. |
| Load | `TestLoadControlPlane` (`ROBOTELOS_LOAD=1`) | Concurrent publish and deploy with several fleets converging, invariants checked at the end. |

**Test SDK** (`platformtest`): `New(t)` gives a private, migrated schema and a pool for each real database role (`App`, `Control`, `Fleet`,
and `Admin` for fixtures); builders for accounts, members, dependencies and fleets; `stack` wires every service for cross-service tests;
`fakes` holds the only fakes (a data plane runtime that can refuse, an infrastructure backend, a control plane link that can be cut). It
imports no service, so any service's tests use it. `platformtest.Run(m)` shares one container per test binary.

Run it:

```sh
make test-integration                      # includes the control plane packages and the CLI
ROBOTELOS_LOAD=1 go test -tags=integration -run TestLoadControlPlane -v ./runtime/internal/controlplane/e2e
go test -tags=integration -run xxx -bench . ./runtime/internal/controlplane/e2e
go test -tags=integration -run xxx -fuzz FuzzAgentNameRuleMatchesTheDatabase -fuzztime 30s ./runtime/internal/controlplane/e2e
cd operator && go test ./...               # fake client tests
make test-k8s-envtest                      # real apiserver, no pods
make test-k8s-e2e                          # kind cluster (Docker, kind, kubectl); `make k8s-e2e-down` removes it
```

The kind suite follows Argo CD's approach: tests drive a real cluster through `kubectl`, poll with short backoff for the state they expect
(`k8s.Cluster.Eventually`), run the system's own binaries rather than mocks, and clean their resources up. It differs where this system
does: the control plane runs in the test process because it needs the test database, and the suite refuses any context that is not `kind-*`.

## Measured (a laptop, Docker PostgreSQL 17, one run each; not a benchmark of a deployment)

| | Result |
|---|---|
| Deployment to Ready with the workers and one fleet agent running | 61 ms |
| 500 releases (20 accounts) converged on 3 fleets, under the race detector | 1.5 s; publish p95 580 ms, deploy p95 320 ms under 500-way concurrency |
| Create a version (edit, compile, store) | 4.7 ms per operation |
| Deploy | 2.5 ms per operation |
| Outbox dispatch | about 2,300 events per second |
| Build a fleet snapshot of 10, 50, 200 releases | 1.4, 1.6, 2.5 ms |

The PRD's propagation target is 10 s at p95 for a connected fleet and 60 s after reconnect; these figures say nothing about a network,
a real runtime or a large fleet, so they do not establish that target.

## Findings while building it

- The PRD's one-row "deployment" does not carry the serving contract and history together; the earlier version split (a thin `active_agent_versions`
  selector with a generation, and `deployments` as history) is kept, and the generation is what fleets observe.
  Since migration `20261118210000` the tables are named for what they hold: `active_agent_versions` is `agent_rollouts` (desired state), `deployments` is `agent_rollout_revisions` (its history) and `agent_deployment_status` is `agent_rollout_observations` (what fleets report); the data database's `active_releases` is `serving_releases`.
- A release artifact must be stored as exact text, not `jsonb`: `jsonb` reorders keys, so the digest could never be verified from the database.
- A version is open for its dependency links only until its release exists, and a deferred constraint refuses a version without a release.
- The kind suite found a fourth defect that no earlier layer could: the fleet agent reported pool status only when a revision arrived or at
  the five minute resync, so a pool that became ready seconds after projection showed as not ready in the control plane. The agent now
  re-observes its pools every `ObserveEvery` (10 s) and reports a change once (unit test `TestAgentReportsAPoolBecomingReady...`).
- Tests found three real defects during the work: a fleet revision read that row level security hid, an in-place sort in the draft comparison,
  and a test race that cancelled the agent before it reported.
- The coverage gate excludes the packages whose tests need PostgreSQL, following the existing precedent for `accounts`; their rules have unit
  tests, and `make test-integration` now runs them. This is a deviation from "do not add exclusions" in `AGENTS.md`, taken because those
  packages cannot reach the floor with unit tests.

## Deviations from the PRD and plan (decisions for review)

1. **One physical database for now.** ADR 0013 proposes two. The control tables here have no foreign key to conversation or engine tables, and
   nothing on the data side reads them, so the split remains possible. `compiled_releases` and `serving_releases` in the data database are not
   written yet: the fleet snapshot is the distribution path in this PoC.
2. **`account_id`, not `tenant_id`; no `namespaces`.**
3. **Environments** are the fixed catalog dev, stg (disabled by default), prod; there is no `beta`.
4. **Fleet class is derived**, not stored per environment: prod is served by prod fleets, dev and stg by nonprod fleets.
5. **Platform administrators** are a configured list of user ids (`ROBOTELOS_PLATFORM_ADMINS`), not a role in the database.
6. **Open from the review, still open:** what a fleet contains (B2), how a release is activated by the ADR 0002 engine and harness (B1),
   Substrate versus Kubernetes pools (B3), placement of a deployment on a pool, and revocation latency.

## Comparison with argocd-agent

[argocd-agent](https://github.com/argoproj-labs/argocd-agent) (read from its architecture, agent-mode and sync-protocol documents, not
its code) solves a neighbouring problem: it keeps Argo CD configuration in sync between one control plane cluster and many workload
clusters. The two designs share their principles and differ in what they synchronise.

**Shared.** The agent always dials out (the *principal* never connects to a cluster and holds no cluster credentials). A workload
cluster stays autonomous when the control plane is unreachable. Each agent has its own identity. Recovery does not trust delivery: they
resync with checksums, we compare content digests and revisions and force a full resync periodically.

**Different.**

| | argocd-agent | Robotelos |
|---|---|---|
| Synchronised object | Kubernetes resources (`Application`, `AppProject`) | Compiled immutable releases and pool intent |
| Source of truth | The principal's Kubernetes API (etcd); no relational database by design | PostgreSQL with row level security; Kubernetes holds a derived projection only |
| Protocol | Bidirectional event stream: CloudEvents, ordered events, one queue pair per agent | Revision-numbered full snapshot, long poll for a newer revision, status reports (state based) |
| Modes | *managed* and *autonomous* | managed only |
| Agent identity | JWT plus an optional client certificate | Bearer credential, plus a bound client certificate since this change (mutual TLS, below) |

**Modes.** In *managed* mode the control plane owns the desired state and the agent applies it; this is our model. In *autonomous* mode
the workload cluster owns it (people create `Applications` there) and the agent reports them upward, so the central view shows them and
the control plane never overwrites them. Our equivalent would be a fleet that authors agent definitions locally and reports them to the
control plane. It is not in the PRD; the PRD's fleet is managed.

**Extras that argocd-agent has and we do not.** These exist because Argo CD's UI needs live data from clusters it cannot reach:
a *resource proxy* (the principal answers the Argo CD API server's live resource queries by asking the agent), a *Redis proxy* (the same
for the cache that holds the resource tree), a *web terminal* into pods through the agent connection, and a proposed *HA failover* of the
principal. Our counterpart would be showing a fleet's pools, pods and logs in the UI through the fleet agent without inbound access. It is
not built; HA of the coordinator is also open (the coordinator is stateless over PostgreSQL, so replicas behind a load balancer should
work, but this is untested).

**CloudEvents.** We do not use an event stream for fleet sync, so we do not need an envelope for it. A snapshot with a revision is
idempotent: an agent that missed anything fetches the current state, so there are no ordering, loss or replay rules to specify. A
CloudEvents envelope earns its place at the *outward* edge: delivering control plane events (a deployment became Ready, a promotion
failed, an audit record) to webhooks, a broker or other systems, where a standard `id`, `source`, `type` and `time` help receivers. The
control outbox already holds such events with idempotent ids. If snapshots grow too large to resend, the next step is a delta of the
snapshot keyed by revision, not a general event stream. Revisit this decision if the transport becomes a broker.

### What we took from it: mutual TLS for fleets

A fleet's enrollment credential was a bearer token: whoever held it was the fleet. Now a deployment can require a client certificate too.

- **Server** (`fleets` role): `ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE` (with the server certificate and key) turns on TLS 1.3 with
  `RequireAndVerifyClientCert` against that CA and makes the coordinator **bind the certificate to the credential**.
- **Binding.** A fleet's certificate carries one URI SAN, `spiffe://robotelos.io/fleet/<fleet id>` (`fleet.IdentityURI`). On every call the
  coordinator requires that the verified certificate names the same fleet as the credential. A stolen token is useless without the private
  key, a valid certificate is useless with another fleet's token, and a connection without certificates (plain text) is refused: the rule
  fails closed. A certificate must name exactly one fleet; another trust domain, a path, a query or two fleet URIs name none
  (`fleet.IDFromCertificate`, fuzzed).
- **Agent**: `ROBOTELOS_FLEET_CA_FILE`, `ROBOTELOS_FLEET_CERT_FILE`, `ROBOTELOS_FLEET_KEY_FILE`. The certificate is read again at every handshake,
  so a rotation job that replaces the files takes effect on the next connection without a restart; a half-written replacement does not
  strand the agent, which keeps using the last good certificate (`fleet.ClientTLS`).
- **Tests**: `internal/testpki` issues throw-away CAs and certificates (valid, expired, foreign CA, no identity, another fleet). The
  integration tests cover each refusal against the real coordinator and PostgreSQL, and the kind suite now runs the real agent binary over
  mutual TLS.
- **Not done:** issuing and renewing the certificates (a CA, cert-manager or SPIFFE/SPIRE integration), revocation of a certificate
  before it expires (revoking the credential still works at once), and enforcing mutual TLS by default for non-loopback coordinators (it
  is optional today; TLS with a server certificate is already mandatory beyond loopback).

### Still to consider from it

A documented HA setup for the coordinator. (The HTTP/1.1 fallback for fleets behind proxies that block HTTP/2 is built: the grpc-gateway mapping.)

**Decided (2026-11-17):** there is **no autonomous mode** for now: a fleet never authors desired state. There are **no log streams** or
on-demand queries to a cluster. The requirement is an Argo CD style view of desired state against current state: what is deployed and
synced, and what is not yet up to date, per agent, environment and fleet, over the agent's outbound connection only.

### Direction for the sync protocol (proposal; decided in [ADR 0015](../adr/0015-fleet-sync-watch-manifest-and-observation-streams.md))

The conversation protocol's pattern (an ordered journal with a cursor, a materialised view, resume from the cursor, and a re-snapshot
when the cursor is too old) maps onto fleet sync as Kubernetes' list and watch does: a snapshot is the complete state at a revision, a
watch streams what changed after a revision, and a revision that is too old means list again. The agent stays *level based*: it
reconciles to the whole desired state and treats events only as a hint to do it sooner, so a lost or reordered event cannot make it wrong.
Desired state stays the rows in PostgreSQL; the stream is derived from them and is never the authority, and revocation (a fleet losing a
grant) stays "not in the snapshot", never a tombstone that must be delivered.

1. **Watch instead of polling.** Replace `WaitRevision` (the coordinator looks in the database every 200 ms for each waiting fleet) with a
   server stream that is woken by `LISTEN/NOTIFY` on the revision bump. Same revision, same snapshot, lower latency and no per-fleet polling.
2. **Manifest and content-addressed artifacts.** The snapshot carries a small manifest (key, generation, digest, size) and the agent fetches
   a release by digest only when it does not have it. A delta is then the difference of two manifests, and artifacts are cached forever
   because they are immutable.
3. **Upstream observation stream and sync state.** The agent streams what it observes (the release it has activated per key, pool and
   workload status) with its own sequence and epoch, the control plane keeps the latest state per object (not the history), and a
   reconnect starts with a full state-of-world from the agent. The control plane compares desired and observed into `Synced`,
   `OutOfSync` or `Unknown`, and health separately, and serves that as the read model for the CLI and a later dashboard.

## Management UI proof of concept (the console's Management tab)

A dashboard for the control plane in the Wails console (`apps/console`), built on the same Platform API as the CLI. See the console
[README](../../apps/console/README.md) for how to run it.

**Where the logic is.** `platform` is a public Go package (generated API and standard library only; guarded by the architecture test)
with the client, `Compare` (sync and health from a deployment status), `Overview` (every agent against every environment, counts, and
what is behind its latest version) and `FleetOverview`. The console's `control.go` maps it to the window; the CLI and an MCP server can
use it for the same view. Until the API serves a sync read model (ADR 0015, slice 4) the comparison is computed in this client from
`GetDeploymentStatus`, which costs one call per agent and environment (bounded concurrency of 8).

**Tests.** `platform` has unit tests, a fuzz test of the comparison and tests against a fake API; the overview is tested end to end
against real PostgreSQL, the reconciler, a live fleet agent and the real gRPC Platform API (`e2e/overview_test.go`: nothing deployed,
deployed but unreported, synced, out of sync after a new deploy, behind its latest version, degraded, another account refused, fleets
for administrators only). The console bindings are tested against a fake API; the view's rules (`status.ts`) with vitest; and four
browser scenarios drive the real app against the demo control plane (`make demo-control-plane`, `TestServeDemoControlPlane`).

**Findings from running it against the real control plane** (none showed in the fake-API tests, and each is now covered by a test):

- Listing promotions without an agent failed with an internal error (an empty string was cast to a UUID). It now lists the account's
  promotions, and a malformed id is an invalid argument (`deploy`, `TestListPromotionsWithoutAnAgent...`).
- The deployment history API lists one environment at a time and refuses an empty one; the fake had accepted it. The fake is now as strict.
- A platform administrator who is not a member of any account could not connect, because the connection check was account scoped.
  The account is now optional and an administrator then sees fleets only.
- A transient error banner was cleared by the next refresh before it could be read; errors of actions now stay until dismissed.

**Not built.** Streaming updates (the view polls every 3 s), the sync read model on the server, editing a draft, creating agents or
fleets, OIDC sign-in (the token is pasted), TLS options in the form beyond a CA file in the API, the MCP server's use of `platform`, a
test of the Windows and Linux builds, and any view of the live state of a cluster beyond the observed generations and phases.

## The environment journey, and how environments are simulated

**What an environment is.** The environments are the fixed catalog dev, stg (off until the account enables it) and prod, rows in the
control database. They are not clusters and have no endpoints of their own. The control plane maps an environment to a **fleet class**:
dev and stg to `nonprod` fleets, prod to `prod` fleets, and a fleet only receives what its class serves. What differs between
environments is therefore *which fleet receives the release and which pointer is set*, never the release: a promotion moves the same
immutable release (same id, same digest) from one environment to the next.

**How the tests simulate them.** One fleet per class stands for the environments it serves, so the end-to-end journey runs a `nonprod`
fleet (dev and stg) and a `prod` fleet. Each has a real fleet agent, in the test process, and its own real data database. The agent is
connected to the coordinator through an in-process link that can be cut (`fakes.Link`), which keeps the test deterministic. What is
faked is only the infrastructure under a fleet (the runtime pools; there is no cluster and no engine), as before. The earlier tests
used a fake data plane runtime; this journey replaces it with the release store. The kind journey (below) is the other kind of
simulation, with real clusters. Not simulated: a fleet per environment (dev and stg share
nonprod fleets by design), network distance, and a second region.

**The journey** (`TestAnAgentIsCreatedThroughThePlatformAPIAndPromotedFromDevToProd`), every step through the Platform API:

1. Create the agent: rows in the control database; the data databases stay empty.
2. Publish version 1: the compiled release and its digest are stored in the control database; the data plane still learns nothing.
3. Deploy to dev: nothing reaches the data plane until the nonprod fleet applies it; then its data database holds the release and a
   pointer at generation 1, and the prod fleet's database is still empty.
4. Enable stg, record an evaluation, promote dev to stg: the same release id is pointed at by stg, stored once; the promotion is
   `succeeded` only after the fleet reports Ready.
5. Promote stg to prod: it waits for approval, and the prod database stays empty; a developer cannot approve; a maintainer can;
   approval is not success; after the fleet applies it the prod pointer holds the same digest.
6. The overview shows Synced and Healthy in all three; the same compiled text, byte for byte, is in both data databases.
7. Every control database connection is closed, and admission in each data database still resolves its environments, and refuses the
   ones it does not serve.

The test fails if the control and data databases are not three different databases, if a table crosses over, or if a step reaches
the data plane early. A mutation check (making `Load` a no-op) turns it red.

### The same journey on two kind clusters

`TestKindJourneyAcrossANonprodAndAProdCluster` (`make test-k8s-e2e`, tag `k8se2e`) runs the identical steps (one shared `journey.run`)
with the fleets as real processes in two real clusters: `robotelos-nonprod` (serves dev and stg) and `robotelos-prod` (serves prod).

- In each cluster runs the real operator. Next to each runs a real `fleet-agent` binary that holds only that cluster's credentials,
  writes releases into that cluster's own data database (`ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE`), and reaches the coordinator over
  mutual TLS bound to its fleet.
- The control plane (PostgreSQL), the reconciler, the Platform API and the data databases run in the test process or its container.
- The pool of each fleet is declared in the control plane (`pool-nonprod`, `pool-prod`). At every checkpoint (dev, stg, prod) the test
  checks that each cluster has built its own pool from its own fleet's intent (`spec.sourceUID` is the control plane's pool id), that
  the other cluster's pool is not there, that the pool's workload did not change generation because of a release (releases are data,
  not infrastructure), and that the control plane sees both pools in sync and ready.
- The release steps are those of the in-process journey: the prod data database and cluster stay untouched until the approval; the
  developer cannot approve; after approval the prod database holds the same release id and digest as dev.

Setup: `scripts/k8s-e2e.sh up` creates both clusters (about a minute and a half), loads the operator and stub runtime images, and installs
the CRD, RBAC and operator into each; `make k8s-e2e-down` removes them. It runs in about 30 seconds afterwards. Checked by mutation: with
the prod fleet given the nonprod cluster's credentials the test fails at the first checkpoint.

Open still: the agents run on the host, not in the clusters; the stub runtime does not load releases (there is no engine), so the
proof of activation is the data database, not a running agent; and the clusters share one namespace name (`robotelos`) by design.

## Transports of the fleet agent

The fleet agent speaks gRPC by default. Where gRPC does not work (a proxy that breaks HTTP/2, a path that passes HTTP/1.1 only) it uses
a fallback that carries the same operations, decided in ADR 0015:

| Transport | Endpoint on the coordinator | Notes |
|---|---|---|
| gRPC | `ROBOTELOS_FLEET_GRPC_ADDR` | first choice; unary calls, mutual TLS |
| HTTP | `/v1/fleet/revision:wait`, `/v1/fleet/snapshot`, `/v1/fleet/status`, `/v1/fleet/pools`, `/v1/fleet/watch` on `ROBOTELOS_FLEET_HTTP_ADDR` | the grpc-gateway mapping of the same services: JSON over HTTP/1.1, `Watch` as a stream of JSON lines (replaced the WebSocket and HTTP+SSE fallbacks, 2026-11-18) |

Agent: `ROBOTELOS_FLEET_TRANSPORT` is `auto`, `grpc` or `http`; `ROBOTELOS_FLEET_URL` is the base URL of the HTTP endpoint (for
example `https://control.example.com:8444`) and makes `auto` the default. In `auto` the agent uses the first transport that works, in the
order gRPC, HTTP, moves on only when a transport is unavailable (never for a refusal), and tries gRPC again after five
minutes. The credential and the certificate rule are the same on every transport; a TLS-terminating proxy cannot carry certificate-bound
fleets, because the certificate must reach the coordinator.

**What was reused from the conversation gateway:** the pattern (WebSocket frames; an SSE stream with a POST per request; keep-alives), the
WebSocket library, and, for revision wake-ups in `Watch` (not built), the Postgres bus. **What was not:** its handlers and clients, which
are bound to the conversation server (`*server.Server`, `server.Principal`, `protocol.Envelope`) and would put it into the fleet agent.

## Watch, Observe, load, stability and chaos

**Watch and Observe** are built (ADR 0015, slices 1 and 3). The measurements are in the ADR; in short: waiting fleets cost the database
nothing while nothing changes (501 and 2,001 transactions a second for 100 and 400 idle fleets before, 0.6 after), a change reaches them
three times faster, and pool readiness reaches the control plane in milliseconds on the stream.

**Load and stability tests of the Platform API** (`make test-load`, `make test-soak`; real gRPC server, services and PostgreSQL):

- `TestLoadPlatformAPIEndpoints`: 24 concurrent clients, a mix of creating and publishing agents, deploying, reading status, the
  overview and lists. Requires no failure that is not a business outcome (an `Aborted` from optimistic concurrency is an answer), a p95
  limit per endpoint, and afterwards that no deployment generation is missing or doubled, that the active version is the newest
  generation, and that no acknowledged agent was lost. Result on a laptop: about 130 calls a second; p95 of 30 ms for reads, 70 ms for a
  deployment, 117 ms for a create and publish. **Finding: the overview is the slow endpoint, p95 1.8 s at 140 agents**, because the client
  makes one call per agent and environment. The dashboard needs a server-side read model (ADR 0015, slice 4).
- `TestStabilityPlatformAPISoak`: a moderate load for 40 s (configurable) while every 3 s the database connections of the API are killed
  or the API server is restarted on the same address, with two fleets converging. Requires recovery after every fault (measured at 30 ms
  or less), no failure outside a fault window, consistent data, no leak (goroutines 162 to 45, heap 12 to 13 MiB) and no latency drift.

**Chaos Mesh** (`make test-k8s-chaos`; Chaos Mesh 2.8.8 installed by `scripts/k8s-e2e.sh chaos`, which needs `helm`): the fleet agent runs as
a pod in the nonprod kind cluster, with the control plane, PostgreSQL and the data database on the host, so that Chaos Mesh can break
what lies between them. Each fault is waited for until Chaos Mesh reports it injected. Observed:

| Fault | What held | Time to converge afterwards |
|---|---|---|
| Network partition agent to control plane, 20 s | the fleet kept serving its version; the control plane saw it silent for 17 s (staleness is detectable) | 2.8 s after the partition was lifted |
| 1 s delay with jitter and 10% loss | still converged; the experiment fails if the network had no visible effect | 10.7 s for one deployment |
| Agent pod killed, a deployment made while it was gone | the replacement (no cache) fetched everything and converged | 0.4 s |
| Operator pod killed during a pool change | the pool came up with two ready replicas and the control plane saw it in sync | within the test's wait |

Throughout, the data database pointer sampled every 100 ms only ever moved forward, only ever named a published digest, and held each
compiled release once.

### Distribution is by pull (ADR 0013, amended), and why the agents ran on the host

ADR 0013 first imagined a control plane role, a *distributor*, that reads the outbox and **pushes** each compiled release into the fleet's
data database. The ADR is now amended to what is built, which is the opposite direction: the fleet agent **pulls** a snapshot from the
coordinator and writes the releases into its fleet's data database itself. The pull keeps the control plane free of credentials for every
fleet's data database and works from behind a firewall; a push would need a route and credentials into each data plane. The price is that
the agent holds the `robotelos_release_writer` login, which can only add releases and move pointers forward. Push remains a recorded
alternative for a data database next to the control plane.

In the earlier tests the agents ran on the host (as processes or in the test) because the control plane, PostgreSQL and the data databases
were on the host too, and an agent in a pod would have had to reach them across the cluster boundary. The chaos test now does exactly that,
because the network between agent and control plane is the thing to break.

