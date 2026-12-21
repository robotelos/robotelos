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
| `runtime/` | CLI, MCP, and plane composition in `runtime/app`, with implementations in `runtime/internal`. Tooling commands stay under `runtime/cmd`. |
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
| `cmd/robotelos-ims-as` | The IMS Application Server (logic in `ims/`): takes call setups from the IMS core, checks them and hands them back over UDP. No assistant joins a call yet, and it has not run against an IMS core yet. |
| `evalkit/cmd/robotelos-e2e` | Drives scenario specs against a deployed Robotelos over a network transport. |
| `robotelos-eval` | Measures the interpreter against labelled cases on a live model. |
| `mcpmock` | A small real MCP server with deterministic tools, for tests and local development. |
| `migrate` | Applies SQL migrations. |
| `retention` | Closes idle conversations and deletes expired ones (ADR 0004). |

### 4.2 Engine, goals and planning (the `goal_task` path)

| Package (`runtime/internal/...`) | Owns |
|---|---|
| `engine` | The durable core of ADR 0002: claims with fence epoch and lease, Operations, plan admission, waits, fact changes, replanning, abandon. The provider seam is `engine.Provider` and the typed `engine.OutcomeProvider` (`engine/types.go`). |
| `goals` | Goal lifecycle: propose, activate, achieve, revise criteria, suspend, resume, abandon. |
| `planning/taskplanner` | Planning orchestration; planner output is a proposal until admitted. |
| `planning/behavior` | Lowers an admitted plan to a tree and evaluates it as a pure function; the engine turns its intents into Operations. |
| `planning/inputschema` | The JSON Schema subset in which a capability describes its input, and its validator. |
| `capabilities` | The capabilities the planner can use (id, description, input, evidence, provider). Sub-packages: `agentauthoring` (`agent.create_draft` through the Control API), `platform` (read operations of the Control API as capabilities), `reservation` (HTTP provider contract for bookings), `sandbox` (local restaurant and taxi for the dev stack). |
| `interaction` | Decides what a user's turn is before any work is planned. |
| `narrator` | Writes the agent's messages; the model writes the words, code decides what they may claim. |
| `goalagent` | Connects the conversation protocol to the engine (protocol agent and outcome reporter). |
| `models` | Language models through Genkit Go (ADR 0009); the fake model server for tests is `internal/modelstest`. |
| `prompts`, `prompts/files` | The prompts the runtime sends to models, as versioned files. |
| `compose` | Builds the conversation path (protocol agent and engine) from its dependencies; production and tests call the same constructors. |

### 4.3 Data plane

| Package | Owns |
|---|---|
| `dataplane` | The data plane server and its roles (`roles.go`, `engine_role.go`, `dispatch.go`, `run.go`). |
| `gateway` | The gateway role: serves the conversation protocol, keeps conversations in PostgreSQL, runs agent turns. `ROBOTELOS_GATEWAY_AGENT` is `goal` (default) or `mock` (`gateway/config.go`). |
| `conversations/postgres` | The protocol's `store.Store` on PostgreSQL. |
| `dataplane/configprovider` | How the runtime obtains the agent a conversation runs, from the data database only. Admits `goal_task`; refuses `react` until its runtime is wired (`TestAdmissionRefusesReActUntilItsRuntimeIsWired`), after the run-time refusal rules of `split.CheckRunnable` (`TestAdmitRefusesAReactReleaseThatBreaksARunTimeRuleBeforeCachingItAndOnEveryLaterCall`). |
| `dataplane/split` | Chooses stable or candidate release for a new conversation and keeps the choice. |
| `dataplane/releasestore` | Integration tests only (the package is `releasestore/` at the root). |
| `mcpclient` | The only place that calls a customer's MCP server; network policy and limits. |
| `retention` | Retention passes (ADR 0004). |
| `inspect` | Read-only counts of what a conversation set in motion, for tests and operators. |
| `credentialseal` | AES-256-GCM sealing of tenant credentials with a key from a file (development key provider of ADR 0005). |

### 4.4 Control plane (`runtime/controlplane/...`)

| Group | Packages |
|---|---|
| Server and API adapters | `server` (the process and its roles), `apiserver` (gRPC server and interceptor chain), `platformapi`, `accountapi` (adapt services to the protobuf Control API), `bearerauth`, `apiaccess`, `scopes`, `signingkeys`, `signingkeys/openbao` |
| Shared kernel | `core` (errors, actor, account-scoped transaction with the RLS context, outbox and audit writers), `core/page` (paging), `selector` (labels and selectors) |
| Authored resources | `agents`, `models`, `prompts`, `promptpatch`, `skills`, `skillpatch`, `mcpservers`, `channels`, `testfixtures` (personas and mock users), `voicecatalog`, `authoring` (the list of authoring services every surface must reach) |
| Release and rollout | `releases` (pure compiler of the release document, ADR 0013), `deploy` (what is active where, promotions), `reconcile` (level-based worker), `fleetsync` (control plane side of the fleet protocol), `fleets`, `fleetstatus`, `fleetevents` |
| Accounts and administration | `accounts`, `audit`, `platformadmin`, `keycloakadmin`, `conversationaccess` |
| Secrets | `secretstore`, `secretintake` (ADR 0005, 0016) |
| Moved out | `apiidentity`, `delegation` (ADR-MA-009) and `executions` are in `runtime/internal/domain/`; `dispatch` is in `runtime/dataplane/internal/dispatch` (section 10; repository-structure-plan step 3) |
| Tests | `platformtest` (Test SDK on a real PostgreSQL; `fakes`, `k8s`, `stack`), `e2e` (control plane end to end), `obstest` |

Outside `controlplane/`: `web/auth` (browser OIDC login), `mcpapi` (the MCP adapter of the Control API), `client/apiclient` (narrow-scope
tokens for CLI and MCP), `cliauth`, `cliconfig`, `promptcontract`, `entityname`.

### 4.5 Evaluation and test support

| Package | Owns |
|---|---|
| `evalkit/evals` | Scenario specs, the simulated user, transcripts, checks, the pass^k metric, recorded model calls. |
| `evalkit` (root) | Classification measurements against labelled cases, with baselines. |
| `evalkit/e2e`, `evalkit/e2ecli` | The end-to-end runner (specs under `evalkit/e2e/testdata`) and the logic of the `robotelos-e2e` command. |
| `scenarios` | End-to-end scenarios of the goal, planner and behavior-tree work, in process with PostgreSQL. |
| `catalog` | The manifest of the acceptance scenarios (S1 to S50 and the extra ones). It is not a capability catalog. |
| `evalkit/trials` | The job directory of `robotelos test run` (resumable trials). |
| `evalkit/reportstore`, `evalkit/reportstore/reportstoretest` | Stored end-to-end reports and the store's conformance suite. |
| `controlagents` | Negative controls: protocol agents that are wrong on purpose (devtools builds only). |
| `devstack` | A complete local instance for testing (`robotelos dev up`). |
| `mcpmock`, `testsupport/pgtest`, `pgtap`, `migrate` | MCP mock server; PostgreSQL for integration tests; the pgTAP runner; the migration runner. |
| `obs`, `testsupport/obstest` | Shared OpenTelemetry attribute names and the bounded-attribute checks (ADR 0006). |
| `platform/config`, `platform/httpserver`, `platform/roles` | Process configuration, HTTP server with graceful shutdown, the role runner (ADR 0011). |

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
