# Repository layout and package ownership

> Status: IMPLEMENTED | Updated for the single-module application migration. See the [migration record](monorepo-migration.md) for validation and open work.

This document says where code lives and which package owns what. It does not describe the architecture: for that read
[`robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md`](robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) (agent runtime),
[ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md) (engine and Operation ledger),
[ADR 0011](../adr/0011-two-servers-control-and-data-plane.md) (the two servers) and
[ADR 0013](../adr/0013-separate-control-plane-and-data-plane-databases.md) (the databases and the compiled release).
The word "SDK" has several meanings in this repository; [`sdk-strategy.md`](sdk-strategy.md) says which is which.

## 1. Modules

The repository has one committed Go module at the root, pinned to Go 1.27.5.
The headless console and non-native voice packages participate in the normal Go gate.
`console` enables the Wails GUI and `voice_native` enables LiveKit media commands.
The Hugo build stages its pinned module files under `site/` while Hugo runs.
`ui/` has its own pnpm build.

The conversation protocol has its own version number, negotiated in `initialize`, independent of the module version.

## 2. Top-level directories

| Directory | What it holds |
|---|---|
| `api/` | Protobuf sources (`api/proto/robotelos/<area>/v1`) and generated Go (`api/robotelos/<area>/v1`). Areas: `controlplane` (Control API: accounts, admin, channels, MCP servers, models, platform, prompts, skills, test fixtures, voice catalog), `fleet`, `harness`, `runtime`, `execution`. `api/robotelos/execution` also has hand-written execution contracts. Never hand-edit generated code. |
| `cmd/` | Composition roots for the six named product binaries. |
| `runtime/` | The two planes (`runtime/dataplane`, `runtime/controlplane`, each with its own `internal/`), the code both use (`runtime/internal`: `domain`, `obs`, `persistence`, `platform`, `migrate`, `retention`, test support and suites) and the database tooling (`runtime/app/migratecmd`, `runtime/cmd/{mcpmock,retention}`). Section 4. |
| `cli/` | The `robotelos` command line tool (robotelos/robotelos#690, step 6b). Internals in `cli/internal/{devstack,cliauth,cliconfig,controlagents}`; `cmd/robotelos` is the thin main. |
| `evalkit/` | Evaluation and end-to-end tooling (step 7): the classification package at its root, `e2e`, `e2ecli`, `evals`, `personas`, `trials`, internals in `evalkit/internal/{catalog,judge,simuser,reportstore}`, mains in `evalkit/cmd/{robotelos-eval,robotelos-e2e}`. `internal/architecture/importers_test.go` names who may import it. |
| `mcpserver/` | The MCP server of the Control API (step 5), with the adapter in `mcpserver/mcpapi`; `cmd/robotelos-mcp-server` is the thin main. |
| `mcpmock/` | The mock MCP server for tests and local development (step 8), with its command logic in `mcpmock/app`; `cmd/robotelos-mcpmock` is the released main. Its database mode stays in `runtime/cmd/mcpmock` and `runtime/internal/mcpmock/pgfixtures`. |
| `client/` | Scoped Control API client and request patch helpers. |
| `protocol/` | The conversation protocol (RoboCoP v1): wire types, client, server core, transport bindings, conformance suite, load test. Section 5. |
| `harness/` | Reference harness (prototype of the runtime-to-harness contract with `Start` and `Inspect`). Section 6. |
| `fleet/`, `fleetlink/`, `releasestore/`, `platform/` | Public packages used by the fleet agent and desktop console. Section 7. |
| `operator/` | `AgentRuntimePool` custom resource, Kubernetes controller and projector, and fleet and operator startup. Section 7. |
| `voice/` | Voice gateway, LiveKit transport, speech providers, simulated caller. Section 8. |
| `ims/` | The IMS Application Server: `isc` (the SIP adapter, the only package that imports sipgo, ADR 0051) and `app` (configuration, start, stop, health, counters). |
| `faultkit/` | Fault-injection toolkit for tests; standard library only. |
| `otelsetup/` | Installs the OpenTelemetry SDK for a process (ADR 0006). |
| `db/` | SQL migrations (three chains) and pgTAP tests; `db/embed.go` embeds the migrations for the CLI. Section 9. |
| `internal/architecture/` | Tests that enforce the dependency direction (section 3) and what a release binary may link. |
| `internal/serviceconfig/`, `internal/platform/` | Shared service configuration loading and stateless OIDC verification. |
| `internal/testpki/` | Throw-away certificates for tests. |
| `internal/netaddr/`, `internal/filelock/` | Leaf packages without imports of this module: address checks for the CLI, both planes and the MCP server; an advisory file lock for the local stack and `evalkit/trials`. |
| `internal/modelstest/` | A fake model server for tests. |
| `ui/` | The Robotelos web UI (Next.js, ADR 0012). Everything needed to build it lives here. |
| `apps/console/` | Desktop console for trying the protocol by hand. |
| `site/` | Public documentation site (Hugo). |
| `deploy/` | `dev/` (Docker Compose, Keycloak), `gateway/`, `runtime/`, `harness/` (Dockerfile and Kubernetes manifests each; `harness/substrate`), `helm/` (charts `robotelos-control`, `robotelos-data`). |
| `scripts/` | Check, benchmark, license, Kubernetes and UI end-to-end scripts; `scripts/coveragegate` is the coverage gate command. |
| `features/` | Notes of the first scaffold: `durable-substrate-slice.md` (legacy, see `docs/README.md`) and `local-development.md` (Substrate cluster setup). |
| `tooling/agent-stack/` | Claude Code plugin with agents and hooks for work on this repository. |
| `agent-sdk/` | Early public contract with no consumer. Section 10. `execution-sdk/` was removed on 2026-11-27. |

## 3. Dependency direction

`internal/architecture/architecture_test.go` holds a table of forbidden imports per top-level directory and fails on a
violation (`TestTopLevelPackagesRespectDependencyDirection`). The root rules include:

| Directory | Must not import |
|---|---|
| `api` | `agent-sdk`, `runtime`, `harness`, `protocol` |
| `protocol` | `runtime`, `harness`, `agent-sdk`, `api` |
| `runtime` | `harness` |
| `harness` | `runtime` |
| `fleet`, `fleetlink`, `platform`, `releasestore` | `agent-sdk`, `runtime`, `harness`, `protocol` |
| `faultkit` | `api`, `agent-sdk`, `runtime`, `harness`, `protocol`; and any third-party package (`TestFaultkitUsesOnlyTheStandardLibrary`) |
| `agent-sdk` | `runtime`, `harness`, `protocol` |

`internal/architecture/release_test.go` adds: no main package of the root module links `faultkit` or the control agents
(`cli/internal/controlagents`) unless built with the tag `devtools`.

`internal/architecture/dataplane_layers_test.go` holds the layers of the goal path inside `runtime/dataplane` (section 4.2): for each layer
the other packages of the data plane, and of the protocol, that its files may import. The rules of a goal know nothing, the planner does not
know the engine, and the engine knows no capability and no conversation. A new import between two layers fails until it is added to the
table, with a reason where it is not obvious.

Runtime and harness meet only through `api/robotelos/harness/v1` and `api/robotelos/execution`. Substrate protobuf and Kubernetes
client access stays in the operator subtree. Substrate protobufs stay in `runtime/dataplane/internal/execution/hosts/substrate`.
`.golangci.yml` adds Depguard checks for direct application and public API imports.
The release tests inspect transitive dependencies for Kubernetes clients and persistence.

## 4. `runtime/`

### 4.1 Product entry points and tools

| Command | What it is |
|---|---|
| `cmd/robotelos-control-plane` | Control plane server. Roles in `ROBOTELOS_CONTROLPLANE_ROLES`: `accounts`, `executions`, `reconciler`, `fleets` (`runtime/controlplane/internal/server/roles.go`). |
| `cmd/robotelos-data-plane` | Data plane server. Roles in `ROBOTELOS_DATAPLANE_ROLES`: `gateway`, `engine`, `dispatch`; an empty value means `dispatch` (`runtime/dataplane/roles.go`). |
| `cmd/robotelos` | The command line tool (resources, database migrations, local dev stack, test runs). |
| `cmd/robotelos-mcp-server` | Serves the Control API to MCP clients over streamable HTTP; forwards the caller's token to the gRPC API. |
| `cmd/robotelos-fleet-agent` | Synchronizes releases and optionally projects pool intent. |
| `cmd/robotelos-operator` | Reconciles pool resources in Kubernetes. |
| `cmd/robotelos-participation` | The participation process (logic in `runtime/participation/participationapp`): runs the sweep for calls whose owner stopped and the search for leftovers on the media server, and exports their metrics. No assistant can come in through it, and nothing deploys it yet (no image, no chart). |
| `cmd/robotelos-ims-as` | The IMS Application Server (logic in `ims/`): takes call setups from the IMS core, checks them and hands them back over UDP. No assistant joins a call yet, and it has not run against an IMS core yet. |
| `evalkit/cmd/robotelos-e2e` | Drives scenario specs against a deployed Robotelos over a network transport. |
| `evalkit/cmd/robotelos-eval` | Measures the interpreter against labelled cases on a live model. |
| `cmd/robotelos-arc` | Checks and generates the specification under `architecture/arc`, and creates and tracks GitHub issues and their plans. A developer tool, released in the tools archive; no production binary contains it. |
| `cmd/robotelos-mcpmock`, `runtime/cmd/mcpmock` | A small real MCP server with deterministic tools, for tests and local development. The top-level `mcpmock/` holds the server and `cmd/robotelos-mcpmock` is its released main; `runtime/cmd/mcpmock` is the variant that reads PostgreSQL fixtures (`runtime/internal/mcpmock/pgfixtures`). |
| `cmd/robotelos-migrate` | Applies SQL migrations (logic in `runtime/app/migratecmd`, runner in `runtime/internal/migrate`). |
| `runtime/cmd/retention` | Closes idle conversations and deletes expired ones (ADR 0004). |

### 4.2 Engine, goals and planning (the `goal_task` path)

| Package (`runtime/dataplane/...`; `goals` and `planning/behavior` are in `runtime/dataplane/internal/`) | Owns |
|---|---|
| `engine` | The durable core of ADR 0002: claims with fence epoch and lease, Operations, plan admission, waits, fact changes, replanning, abandon. The provider seam is `engine.Provider` and the typed `engine.OutcomeProvider` (`engine/types.go`). |
| `internal/goals` | Goal lifecycle: propose, activate, achieve, revise criteria, suspend, resume, abandon. |
| `planning/taskplanner` | Planning orchestration; planner output is a proposal until admitted. |
| `internal/planning/behavior` | Lowers an admitted plan to a tree and evaluates it as a pure function; the engine turns its intents into Operations. |
| `planning/inputschema` | The JSON Schema subset in which a capability describes its input, and its validator. |
| `capabilities` | The capabilities the planner can use (id, description, input, evidence, provider). Sub-packages: `agentauthoring` (`agent.create_draft` through the Control API), `platform` (read operations of the Control API as capabilities), `reservation` (HTTP provider contract for bookings), `sandbox` (local restaurant and taxi for the dev stack). |
| `interaction` | Decides what a user's turn is before any work is planned. |
| `narrator` | Writes the agent's messages; the model writes the words, code decides what they may claim. |
| `goalagent` | Connects the conversation protocol to the engine (protocol agent and outcome reporter). |
| `models` | Language models through Genkit Go (ADR 0009); the fake model server for tests is the root `internal/modelstest`. |
| `prompts`, `prompts/files` | The prompts the runtime sends to models, as versioned files. |
| `compose` | Builds the conversation path (protocol agent and engine) from its dependencies; production and tests call the same constructors. |

#### Proposal: packages out of `engine`

Status: PROPOSED (robotelos/robotelos#883). Nothing below is built. `engine` has 67 files and about 15,100 lines without its tests. Three parts
could leave it. The order is by how little each one needs from the rest.

| Part | Files today | What it needs from the engine | What goes with the move |
|---|---|---|---|
| `engine/inbox`: signed observations until they become a hint | `inbox.go`, the store of `observation.go` | the transaction in which an observation wakes the runs that rest on it | Little. First, because it proves the seam. |
| `engine/standing`: the store of standing goals and the pass that makes their rounds | `standing.go`, `standingslot.go`, `standingevent.go`, `standingmanage.go`, `calendar.go` | to add a run under the lock of the conversation (`insertRunAfter`, `conversationFull`) | The transitions are in `internal/goals` already (robotelos/robotelos#882). `plannedstanding.go` stays, because it is a step of a run. |
| `engine/surfaces`: what a report shows, and what a button of it does | `widgets.go`, the reads of `press.go` | the outputs of a run's Operations and the posted reports | The step itself (`pressed`, `withRefresh`) stays: it admits and adopts a plan. |

What stays is the core of ADR 0002: the claim, the step, Operations, waits and plan admission. The rule for each move: the new package takes a
small interface that the engine satisfies, and does not import `engine`; otherwise the move hides the dependency and does not cut it. Every move is
one pull request without a change of behaviour, and adds its package to the table of layers. The questions about missing values (`answers.go`,
`dateanswer.go`, `dayparts.go`) are as large, but they share the state of a run with every step, so they are not proposed.

### 4.3 Data plane

| Package (full path) | Owns |
|---|---|
| `runtime/dataplane` | The data plane server and its roles (`roles.go`, `engine_role.go`, `dispatch.go`, `run.go`). |
| `runtime/dataplane/gateway` | The gateway role: serves the conversation protocol, keeps conversations in PostgreSQL, runs agent turns. `ROBOTELOS_GATEWAY_AGENT` is `goal` (default) or `mock` (`gateway/config.go`). |
| `runtime/dataplane/conversations/postgres` | The protocol's `store.Store` on PostgreSQL. |
| `runtime/dataplane/internal/configprovider` | How the runtime obtains the agent a conversation runs, from the data database only. Admits `goal_task`; refuses `react` until its runtime is wired (`TestAdmissionRefusesReActUntilItsRuntimeIsWired`), after the run-time refusal rules of `split.CheckRunnable` (`TestAdmitRefusesAReactReleaseThatBreaksARunTimeRuleBeforeCachingItAndOnEveryLaterCall`). |
| `runtime/dataplane/internal/split` | Chooses stable or candidate release for a new conversation and keeps the choice. |
| `runtime/dataplane/internal/releasestore` | Integration tests only (the package itself is the root `releasestore/`). |
| `runtime/internal/mcpclient` | The only place that calls a customer's MCP server; network policy and limits. |
| `runtime/internal/retention` | Retention passes (ADR 0004). |
| `runtime/dataplane/inspect` | Read-only counts of what a conversation set in motion, for tests and operators. |

### 4.4 Control plane (`runtime/controlplane/` and `runtime/controlplane/internal/`)

| Group | Packages (bare names are under `runtime/controlplane/` or `runtime/controlplane/internal/`; others are full paths) |
|---|---|
| Server and API adapters | `server` (the process and its roles), `apiserver` (gRPC server and interceptor chain), `platformapi`, `accountapi` (adapt services to the protobuf Control API), `bearerauth`, `apiaccess`, `api/scopes` (root `api/`), `signingkeys`, `signingkeys/openbao` |
| Shared kernel | `core` (errors, actor, account-scoped transaction with the RLS context, outbox and audit writers), `core/page` (paging), `runtime/internal/domain/selector` (labels and selectors) |
| Authored resources | `agents`, `models`, `prompts`, `client/promptpatch`, `skills`, `client/skillpatch`, `mcpservers`, `channels`, `testfixtures` (personas and mock users), `voicecatalog`, `authoring` (the list of authoring services every surface must reach) |
| Release and rollout | `releases` (pure compiler of the release document, ADR 0013), `deploy` (what is active where, promotions), `reconcile` (level-based worker), `fleetsync` (control plane side of the fleet protocol), `fleets`, `fleetstatus`, `fleetevents` |
| Accounts and administration | `accounts`, `audit`, `platformadmin`, `keycloakadmin`, `conversationaccess` |
| Secrets | `secretstore`, `secretintake` (ADR 0005, 0016), `credentialseal` (AES-256-GCM sealing of tenant credentials with a key from a file; development key provider of ADR 0005) |
| Moved out | `apiidentity`, `delegation` (ADR-MA-009) and `executions` are in `runtime/internal/domain/`; `dispatch` is in `runtime/dataplane/internal/dispatch` (section 10; repository-structure-plan step 3) |
| Tests | `platformtest/stack` (public), `internal/platformtest/{fakes,k8s,oracle}`, `runtime/internal/testsupport/platformtest` (the Test SDK root on a real PostgreSQL, section 4.5), `e2e` (control plane end to end), `obstest` |

Besides these: `web/auth` (browser OIDC login), `promptcontract` and `entityname` are in `runtime/controlplane/internal/`; `client/apiclient` (narrow-scope tokens for CLI and MCP) is outside `runtime/`.
The MCP adapter of the Control API is `mcpserver/mcpapi`; `cliauth` and `cliconfig` are in `cli/internal/` (section 2).

### 4.5 Evaluation and test support

Most of this left `runtime/` in robotelos/robotelos#690. Paths are from the repository root.

| Package | Owns |
|---|---|
| `evalkit/evals` | Scenario specs, the simulated user, transcripts, checks, the pass^k metric, recorded model calls. |
| `evalkit` (root) | Classification measurements against labelled cases, with baselines. |
| `evalkit/e2e`, `evalkit/e2ecli` | The end-to-end runner (specs under `evalkit/e2e/testdata`) and the logic of the `robotelos-e2e` command. |
| `evalkit/internal/catalog` | The manifest of the acceptance scenarios (S1 to S50 and the extra ones). It is not a capability catalog. |
| `evalkit/internal/judge`, `evalkit/internal/simuser` | The judge of transcripts and the simulated user. |
| `evalkit/trials` | The job directory of `robotelos test run` (resumable trials). |
| `evalkit/internal/reportstore`, `evalkit/internal/reportstore/reportstoretest` | Stored end-to-end reports and the store's conformance suite. |
| `cli/internal/controlagents` | Negative controls: protocol agents that are wrong on purpose (devtools builds only). |
| `cli/internal/devstack` | A complete local instance for testing (`robotelos dev up`). |
| `mcpmock`, `mcpmock/app` | MCP mock server (top level since step 8). `runtime/internal/mcpmock/pgfixtures` loads the PostgreSQL fixtures of `runtime/cmd/mcpmock` and stays there (production code of that command). |
| `runtime/internal/testsupport/{pgtest,testkit,obstest}` | PostgreSQL for integration tests, the test kit, and the bounded-attribute checks of ADR 0006 (moved by PR 825 of #690). `runtime/controlplane/internal/obstest` is a different, control-plane helper and stays. |
| `runtime/internal/suites/{dashboards,pgtap,migraterace}` | The dashboard checks, the pgTAP runner and the migration race test (moved by PR 820 of #690). |
| `runtime/internal/suites/scenarios` | End-to-end scenarios of the goal, planner and behavior-tree work, in process with PostgreSQL. Moved by step 9b of robotelos/robotelos#690. PR 561 is still open and must move its new file when it rebases. |
| `runtime/internal/testsupport/platformtest` | The Test SDK root on a real PostgreSQL. It is built and in use (moved here by step 10b of robotelos/robotelos#690). Its family, also built, is `runtime/controlplane/platformtest/stack`, `runtime/controlplane/internal/platformtest/{fakes,k8s,oracle}`; `stack` stays outside `runtime/internal/` because `cli/platformcmds_integration_test.go` imports it. |
| `runtime/internal/migrate`, `runtime/internal/retention`, `runtime/app/migratecmd` | The migration runner, its command logic and the retention pass. They stay under `runtime/` by owner decision (step 8b, robotelos/robotelos#690, comment 7892872906). |
| `runtime/internal/obs` | Shared OpenTelemetry attribute names (ADR 0006). |
| `runtime/internal/platform/{config,httpserver,roles,shutdown}` | Process configuration, HTTP server with graceful shutdown, the role runner (ADR 0011). |
| `internal/{netaddr,filelock,modelstest}` | Address checks, the advisory file lock, and the fake model server (root `internal/`). |

## 5. `protocol/`

| Package | Owns |
|---|---|
| `protocol` | Wire types of RoboCoP and the reducer that builds a client view; no I/O, standard library only. |
| `client`, `client/dial`, `client/robotelos` | Go client, one-call connector, and the friendly client on top. |
| `server`, `server/serve`, `server/auth`, `server/diag` | Server core (written against `transport.Conn` and `store.Store`), one-call listener, authentication, profiler listener. |
| `server/store`, `server/memstore`, `server/storetest`, `server/faulttest` | The store seam, the in-memory store, its conformance suite and its fault suite. |
| `transport`, `transport/httpsse`, `transport/websocket`, `transport/grpcbind`, `transport/lane` (`lanetest`) | The transport seam and its bindings; `lane` is the binding for a WebRTC data channel. |
| `conformance`, `protocoltest`, `e2e` | Conformance SDK, Test SDK, and the scenarios every transport passes. |
| `loadtest` | Load measurement of the delivery path ([`measurement-design.md`](measurement-design.md)). |
| `mockagent` | Deterministic agent for tests and demos. |
| `schema` | JSON Schema of the wire types, generated from the Go types and checked by a test. |
| `telemetry` | OpenTelemetry instruments and attribute names (API only). |
| `cmd/robotelos-chat`, `cmd/robotelos-load` (logic in `protocol/app/loadcmd`), `cmd/robotelos-mockserver`, `cmd/protocol-schema` | Terminal client, load driver, in-memory test server, schema writer. |

## 6. `harness/`

The harness contract in code is `api/proto/robotelos/harness/v1/harness.proto` with `Start` and `Inspect`. The bidirectional
stream of ADR 0002 (`Model`, `Invoke`, `Emit`, `Yield`) is not built; ADR 0021 decides how that message set is used.
`harness/AGENTS.md` applies to every file here.

| Package | Owns |
|---|---|
| `internal` | The contract's core logic without transport; `grpc.go` and `client.go` carry it over gRPC. |
| `operations` | The operations shipped with the reference harness. |
| `conformance` | Transport-independent test suite of the contract. |
| `wasmhost` | Runs the harness compiled to WASI inside wazero and exposes it as a generated client. |
| `cmd/harness`, `cmd/harness-wasm` | The harness as a gRPC process and as a WASI module. |

## 7. Fleet, release distribution and operator

| Package | Owns |
|---|---|
| `fleet` | The fleet protocol and the agent that runs next to a fleet: dials out, fetches one verified snapshot, caches it, activates the compiled releases. `fleet.ReleaseStrategy` reads the strategy a release pins. |
| `fleetlink` | How a fleet agent reaches the coordinator: gRPC, or the HTTP/1.1 mapping of the same services. |
| `releasestore` | The data plane's side of release distribution (ADR 0013): a writer for the fleet agent, a reader that admits a run. |
| `platform` | Go client of the Platform API and the read model every management surface shows. |
| `operator/api/v1alpha1` | The `AgentRuntimePool` custom resource (ADR 0014). |
| `operator/internal/controller` | Reconciles a pool into a Deployment, a Service and, for an elastic pool, an autoscaler. |
| `operator/projector` | Single writer of `AgentRuntimePool.spec` in a fleet. |
| `operator/app/fleetagent`, `operator/app/operator` | Startup packages for the two independently built processes. |
| `operator/envtest`, `operator/test/stubruntime` | Tests against a real kube-apiserver; a stand-in runtime worker. |

## 8. `voice/`

| Package | Owns |
|---|---|
| `voice` | The core: speech of a person in a call to conversation messages and back. A client of the conversation protocol; no domain model. |
| `gateway`, `app/gatewaycmd`, top-level `cmd/voice-gateway` | The control API that starts a voice session, and its command (logic in `app/gatewaycmd`, the thin main in the top-level `cmd/`). |
| `livekit`, `datalane`, `bridge` | The LiveKit transport, the protocol lane over LiveKit data packets, and the bridge to the Robotelos server. |
| `agent`, `agent/grant`, `agent/agenttest` | The worker side of LiveKit's agent dispatch in Go, its one-conversation credential, and a fake server endpoint. |
| `provider`, `inference`, `speaches` | Choice of the speech provider (`ROBOTELOS_VOICE_PROVIDER`); LiveKit Inference client; Speaches or any OpenAI-compatible local speech server. |
| `caller`, `cmd/voice-caller`, `cmd/voice-fakeinference`, `inference/inferencetest`, `lktest` | Simulated caller for the end-to-end suite and the fakes it needs. |
| `scripts` | The local voice chain (`chain-e2e.sh`) and its specs. |

## 9. `db/`

Three migration chains with their pgTAP tests (`db/README.md`, ADR 0013). `db/AGENTS.md` applies. An applied migration is
never edited: the runner refuses a changed checksum (`runtime/internal/migrate`).

| Chain | Migrations | Tests | Holds |
|---|---|---|---|
| Engine | `db/migrations/` | `db/tests/` | conversations, executions, goals, presence, the agent turn queue |
| Control plane | `db/control/migrations/` | `db/control/tests/` | identity and accounts, agents and versions, rollouts, promotions, fleets, outbox, audit |
| Data | `db/data/migrations/` | `db/tests/data/` | compiled releases, serving pointers, conversation pins |

## 10. Scaffold and empty packages

These predate ADR 0002. Do not extend them. The cleanup record, with inbound references, is
[`robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md`](robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md). Only its items D1 to D11 were removed, on 2026-11-27; the paths below still exist.

| Path | State on 2026-11-25 | Importers |
|---|---|---|
| `agent-sdk/robotelos/agent` | One file, 47 lines: `Agent` entrypoint and checkpoint ports. Not a supported surface until the remote harness defines code authoring (owner decision O5). | none |
| `runtime/internal/domain/executions`, `dataplane/dispatch`, `persistence`, `persistence/postgres`, `admission`, `execution/hosts`, `execution/hosts/substrate` | The first execution slice: command and query API (`api/robotelos/runtime/v1`), dispatch outbox on `robotelos_executions`, the `ExecutionHost` contract and its Substrate adapter. Still compiled and wired: the control plane role `executions` and the data plane role `dispatch` use them. | `controlplane/server`, `dataplane`, `devstack`, `cmd/robotelos`, `cmd/migrate` |


## 11. Build and verification

Run `make binaries` to build all six product executables and `make images` to build their
containers. Use `make binary-<name>` and `make image-<name>` for individual targets.
`make check` runs `generate-check`, `build`, `coverage`, `vet` and `lint`.
On Windows without GNU Make, `./scripts/check.ps1` runs build, test, vet, and lint.
`make test-integration` requires PostgreSQL or Docker. `make test-k8s-envtest` uses a real
Kubernetes API server. See the [voice instructions](../../voice/README.md) for native builds.
