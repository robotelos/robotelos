# Stress test plan: fuzz, race, load, soak and data-integrity checks for the control plane and the data plane

Status: plan for agreement, 2026-11-25. **Nothing in this plan is built, and no test was run to write it.** Every statement about
existing code comes from reading the tree at `e84bd5ac` (`origin/main`). Statements about the test and eval platform come from
the branch `feat/goal-agent-unified`, which is not merged (read at `a0b531fc`; sections 7.4 to 7.9 at `a69cbf64`). What was not
checked is in section 13.

Status of the work, 2026-11-26: ST1 (#72), ST2a (#73) and ST3a (#74) are open pull requests and not merged; nothing else is
started. Sections 8.6 to 8.9 and the slices ST12 to ST16 (closing the loop) were added on 2026-11-26 and are proposed only.

It extends, and does not replace: `measurement-design.md` (levels of evidence, `robotelos-load`, the control plane row "CP"),
`benchmarks.md` (how numbers are recorded), `fault-injection-strategy.md` (fault tiers, oracles, the flake workflow) and
`test-pyramid.md` (the layers). Where this plan and one of them disagree, that document wins until the owner decides otherwise.

## Contents

0. [Summary](#0-summary)
1. [Purpose, scope and non-goals](#1-purpose-scope-and-non-goals)
2. [What the suite protects](#2-what-the-suite-protects)
3. [What exists today](#3-what-exists-today)
4. [Taxonomy: five kinds of test](#4-taxonomy-five-kinds-of-test)
5. [Coverage matrix](#5-coverage-matrix)
6. [Named tests for the highest risks](#6-named-tests-for-the-highest-risks)
7. [Environments and runners](#7-environments-and-runners)
8. [Reporting: the run record, where it is kept, how it is viewed](#8-reporting-the-run-record-where-it-is-kept-how-it-is-viewed),
   and from 8.6 [closing the loop: from a run to a finding and a fix](#86-closing-the-loop-three-ways-to-stand-in-for-the-model)
9. [Relation to the test and eval platform](#9-relation-to-the-test-and-eval-platform)
10. [Delivery plan](#10-delivery-plan)
11. [Risks and mitigations](#11-risks-and-mitigations)
12. [Decisions needed from the owner](#12-decisions-needed-from-the-owner)
13. [Facts checked and assumptions](#13-facts-checked-and-assumptions)

## 0. Summary

**The state.** More exists than the first survey said, and less of it gates anything.

- 35 Go fuzz targets in 22 files. Two make targets run 29 of them (`test-fuzz-control` 25, `fuzz` 4); 6 run in no fuzz target. No
  `testdata/fuzz` directory exists, so no corpus and no crasher was ever committed.
- The control plane has 4 load tests and 1 soak, all in process over gRPC, covering about 20 of the 126 RPCs. They check data
  invariants at their end, which is their real value. Their numbers go to the test log only.
- The data plane has `robotelos-load` with 4 scenarios over 4 bindings, a sequence check, a result file and a suite. Two designed
  scenarios (`slow-consumer-mix`, `token-churn`) are not built, no run has a duration in hours, and the baseline run on a Linux
  host (M5) has not happened.
- Fault tests with two oracles (`faulttest.CheckJournal` for the conversation journal, `engine_oracle_test.go` for the engine) are
  the strongest part. A nightly workflow repeats them 20 times.
- Missing everywhere: load through the REST gateway, a body size limit on that gateway, an isolation check over every RPC, one
  oracle that every run ends with, one result format, thresholds kept in the repository, and any way to look at a result other
  than reading a log.

**The plan.** Five kinds of test with a clear border: (A) fuzz, (B) race and concurrency, (C) load, (D) soak, and (E) a
data-integrity oracle that runs after every B, C and D run. Fuzz is its own track and can be built in parallel with the rest.

**Reports.** One JSON run record (`robotelos.stressrun/1`) per run, in a run directory next to a `report.md`, benchmark-format lines for
`benchstat`, and the raw evidence. First slice: files only, viewed in the terminal, as Markdown, and through `benchstat`; a long
soak can also be watched in the Grafana container that `make test-telemetry` already uses. Target state: stress runs are uploaded
to the result store of the test and eval platform and shown on its pages, once that store exists. No own tables, no own UI.

**The test and eval platform was found.** It is a proposal with ten built slice steps on an unmerged branch (section 9). The stress
suite takes its verdict words, exit codes, safety rules and directory layout, and depends on none of its code until that branch is
on `main`.

**Local and against environments, with one code path** (sections 7.4 to 7.9). Test code gets a target and never knows where it
runs: a stack the run started, or dev, stg or prod described by addresses, an expected environment, token sources and caps. A guard
asks the target what it is and refuses what its class does not allow: everything on a stack the run started; races, load within
caps and soak without faults on dev and stg; on prod only a read-only smoke, the oracle through the API and, if the owner allows
it, a tiny capped load. Faults and process kills stay local. The oracle has a SQL mode (local) and an API mode (remote), and a rule
that cannot be judged remotely says so. The guard's model is built on the eval branch for the gateway; the control plane cannot
state what it is yet, and one control plane serves the fleets of every environment, so a remote Control API counts as production
until that changes.

**Closing the loop** (8.6 to 8.9). A run that ends with numbers only gives developers nothing to do. Proposed: every run is
marked in the telemetry, judged by fixed queries against the stored baseline of its environment, and only a regression is
investigated, by an AI agent that reads Grafana through `mcp-grafana`. The report then names what moved, the evidence with trace
links, a suspected cause and a proposed change; the developer decides, and a fix leaves a threshold or a call budget behind. Load
on the agent path uses a fake model server with set latency, tokens and errors; a real model appears only in a small periodic run.
The signals this needs are mostly missing today: calls and tokens per turn for calls made outside the process that runs the turn, a span per SQL statement, Go runtime
metrics, and any dashboard file.

**Order.** ST1 fuzz hygiene (S), ST2 gateway and parser fuzz (M), ST3 race, isolation and the control oracle (M), ST4 the run
record and control plane load over REST (M), ST5 the capacity profile (M, needs the Linux host), ST6 data plane load and soak (L),
ST7 engine under load (M, needs the eval branch), ST8 scheduled runs (S), ST9 viewing in the platform (M, later), ST10 the target,
the guard and `robotelos-load` against a remote gateway (M), ST11 the Control API and the oracle against an environment (L). For the
loop: ST12 signals (M, next after the open pull requests), ST13 a fake model server and agent load (M), ST14 a pinned Grafana stack
with dashboards as files (S to M), ST15 judging a run by fixed queries (M), ST16 the AI investigation (M).

**Where it runs.** GitHub Actions is reported as blocked by billing, so nothing here assumes it. The gate is `make check` on the
developer machine; everything longer is a make target started by hand or by a timer on the Linux host. The same targets fit a
workflow later. A runner is nothing more than these commands pointed at a target.

**Three findings that need no test to state** (each from reading, none confirmed by a run):

1. `FUZZTIME` is set twice in the `Makefile` with `?=` (line 119: `10s`, line 207: `20s`). The first assignment wins, so `make fuzz`
   runs 10 seconds per target although its comment says about 20.
2. No `http.MaxBytesReader` was found on the REST path of the Control API (`cp/apiserver/gateway.go`, `runtime/controlplane/internal/web/auth/controlapi.go`,
   `cp/server/accounts.go`, with `cp/` for `runtime/internal/controlplane/`); only `secretintake` limits a body. A large body is probably read whole before any limit applies.
3. The package `controlplane/deploy` holds six concurrency tests and is not in `make test-race-control`, so its races never run
   under the race detector.

## 1. Purpose, scope and non-goals

**Purpose.** Find load problems, concurrency problems and data problems in both planes before a customer does, with tests whose
result can be compared from one commit to the next.

**In scope.**

- The Control API: 19 services and 126 RPCs in `api/proto/robotelos/controlplane/v1`, each with an HTTP binding, reached over gRPC
  and over the REST gateway (grpc-gateway).
- The Conversation API of the data plane (RoboCoP): the message layer in `protocol/`, its bindings (WebSocket, HTTP and SSE, gRPC,
  the lane for data channels), the gateway role in `runtime/dataplane/gateway` on PostgreSQL, and the engine role behind it.
- What lies between the planes as far as a stress run touches it: fleet sync, the release store, the outbox and the reconciler.
- The oracle, the run record, and how a run is looked at.

**Not in scope.**

- Voice media quality and the speech chain: `voice-quality-test-plan.md`. Only the lane binding is covered here.
- Model quality, simulated users, judges: the test and eval platform (section 9).
- Browser tests of the web UI and of the console.
- Substrate and Kubernetes cluster faults beyond what exists (`make test-k8s-chaos`). Substrate behaviour stays an assumption
  (`AGENTS.md`).
- A capacity promise. The suite produces numbers; what Robotelos promises is a product decision.
- New product features. A test that needs one (a protocol cancel command, an idempotency key on the Control API) is listed as
  blocked, not designed around.

## 2. What the suite protects

Each row is an invariant or a risk, its source, and the oracle rule or check that would notice a break. Rule ids are used in the
rest of the document.

| Id | What must hold | Source | Noticed by |
|---|---|---|---|
| T1 | No caller reads or changes another account's data, on any RPC, under any load | `PRD.md` section 3 item 8 and section 6; INV-10 | Isolation property test (B); account markers in every load response (C); pgTAP |
| T2 | The tenant setting of a transaction never leaks to the next user of a pooled connection | `PRD.md` section 6, rule 3 | Two accounts in every load mix; a response with a foreign marker fails the run |
| L1 | Of N changes built on one version, exactly one wins; the others are `ABORTED` and carry the current version | `platformapi/locking_constraints_test.go` (24 locked requests); the slice documents | Race tests (B); `CP-V1` |
| L2 | A save without a change stores no version | The slice documents (`prompts-slice.md` and the others) | `CP-V2` |
| G1 | Rollout generations of an agent and environment are contiguous from 1; the rollout row is at its newest revision | ADR 0018; `e2e/api_load_test.go:236-247` | `CP-G1`, `CP-G2` |
| F1 | A stale epoch or a stale lease owner commits nothing | ADR 0002 decision 4 | Engine oracle; frozen-worker tests |
| I1 | Dispatch intent is committed before the effect; the idempotency key is stable (`run_id/op_key`) | `AGENTS.md`; ADR 0002 decision 3 | Engine oracle (`DP-E`) |
| U1 | An ambiguous outcome is `UNKNOWN`, is never sent again blindly, and no run completes while one is open | `PRD.md` section 3 item 6; ADR 0002 decision 7 | Engine oracle; effect count at the sandbox provider |
| D1 | Accepted work survives a process restart and a lost connection | `PRD.md` section 3 items 3 and 7; INV-08 | Kill and restart during load; `DP-J3` |
| C1 | Within a conversation the sequence is contiguous; a snapshot and the frames after it share one boundary | INV-02, INV-03 | `DP-J1`; `loadtest.SequenceChecker` |
| C2 | The same `command_id` and payload give the original receipt; a different payload is a conflict | INV-05 | `DP-J2`; the retry storm scenario |
| C3 | Resume after a reconnect loses nothing and repeats nothing; an expired cursor gives a resnapshot | INV-03, INV-15 | Final view of every follower against the journal (`DP-F1`) |
| C4 | Ephemeral frames are never stored and never replayed | INV-12 | `DP-P1` |
| B1 | A slow follower does not slow the others and loses nothing | `realtime-delivery-design.md`; `measurement-design.md` 3.2 | `slow-consumer-mix`: lag of fast followers; final views |
| B2 | A principal above its rate or its limits is refused and does not starve another | `measurement-design.md` section 5, rows 4 and 5 | `flood-vs-quiet`: p99 of the quiet principal |
| O1 | Every outbox event is handled exactly once and the outbox drains after load | `reconcile/reconcile_test.go`; `e2e/api_load_test.go:317-319` | `CP-O1` |
| R1 | No goroutine, heap, connection or descriptor leak; no drift of latency over time | `e2e/api_load_test.go:433-456` | `RES-*` series and slopes (D) |
| S1 | No token, credential or profile leaves the machine through a result | `AGENTS.md`, Secrets | Rules of section 7; a test on the record writer |

## 3. What exists today

Counted with `grep` on `e84bd5ac`. Paths are relative to the repository root; `cp/` stands for `runtime/internal/controlplane/`.

### 3.1 Fuzz

35 targets (`^func Fuzz`) in 22 files.

| Where | Targets | Runs in |
|---|---|---|
| `cp/agents` 5, `cp/mcpservers` 4, `cp/models` 3, `cp/releases` 3, `cp/prompts` 2, `cp/secretstore` 2, `cp/skills` 1, `cp/promptpatch` 1, `cp/skillpatch` 1, `cp/core/page` 1 | 23 | `make test-fuzz-control` (`Makefile:117-133`) |
| `runtime/controlplane/internal/entityname` 1, `runtime/controlplane/internal/promptcontract` 1 | 2 | `make test-fuzz-control` |
| `protocol` 1, `protocol/server` 1, `protocol/client` 1, `protocol/e2e` 1 | 4 | `make fuzz` (`Makefile:205-213`) |
| `cp/selector` `FuzzSelectorSQLMatchesItsArguments` (no build tag, no database) | 1 | no fuzz target |
| `cp/e2e/perf_test.go` `FuzzAgentNameRuleMatchesTheDatabase` (tag `integration`, PostgreSQL) | 1 | no fuzz target |
| `fleet` 2, `platform` 1 | 3 | no fuzz target |
| `operator/projector` 1 (the operator is its own module) | 1 | no fuzz target |

- Seeds: `go test ./...` runs the seed inputs of the 33 untagged targets of the root module as ordinary tests; `make coverage`
  (`-tags=integration`) adds the one in `cp/e2e`. The operator module has no job in `.github/workflows/ci.yml`.
- Corpus: none committed. The comment at `Makefile:117-118` asks to commit a failing input with its fix; none exists.
- Surfaces of the data plane with no fuzz target: packet decoding and reassembly of the lane (`protocol/transport/lane`), the SSE
  reader (`readEvents` in `protocol/transport/httpsse/server.go`), the gRPC codec (`protocol/transport/grpcbind`), the hand-written
  JWT and JWKS verification (`protocol/server/auth/jwt.go`), the discovery document, and the engine's operation keys. WebSocket
  framing belongs to the library; the message layer above it is covered by `FuzzSessionMessages`. A "ticket" was searched for in
  `protocol/`, `runtime/dataplane/gateway`, `cp/conversationaccess` and `voice/` and **not found**.
- Surfaces of the control plane with no fuzz target: the REST gateway as a whole (see 3.3), and the request messages of Accounts,
  PlatformAdmin, Channels, VoiceCatalog, Personas, MockUsers, Deployments, AgentRollouts, Promotions and Fleets.

### 3.2 Race and concurrency

- `make test-race-control` (`Makefile:109-115`) runs 13 packages with `-tags=integration -race`: `agents`, `models`, `prompts`,
  `skills`, `mcpservers`, `secretintake`, `secretstore`, `platformapi`, `releases`, `apiserver`, `core/page`, `mcpapi`,
  `promptcontract`.
- Not in that target although they hold concurrency tests: `cp/deploy` (`TestConcurrentAppliesOnOneGenerationLetOneWin`,
  `TestConcurrentRolloutsOfOneEnvironmentNeverLoseAGeneration`, `TestConcurrentPromotionsOfOneTargetGenerationLetOneWin`,
  `TestConcurrentRequestsForProductionLeaveExactlyOneWaitingPromotion`, `TestConcurrentApprovalsOfOnePromotionApplyItOnce`,
  `TestAStepAdvancesOnceWhenReconcilersRunTogether`), `cp/reconcile` (`TestConcurrentWorkersHandleEveryEventExactlyOnce`) and
  `cp/fleetsync`. They run in `make test-integration` and `make coverage`, without the race detector.
- Registries that a property test can walk: `lockedRequests` (24 request messages with `expected_version`,
  `platformapi/locking_constraints_test.go`), `lockOps` (`locking_parity_integration_test.go`) and `paginatedLists` (12 paged lists,
  `list_registry_test.go`). A test fails when an RPC is missing from them.
- Data plane: `go test -race ./...` in CI covers `protocol/server` (`TestConcurrentSubscribesShareOneRead`,
  `TestSubscribeAndLeaveChurnLeavesNoFeed`, `TestOneFloodingPrincipalDoesNotStarveAnother`), `protocol/e2e`
  (`TestConcurrentWritersKeepSequenceContiguous`, `TestConcurrentRetriesOfOneCommandCommitOnce`,
  `TestConcurrentCreatesOfOneCommandMakeOneConversation`). `testing/synctest` is used in 10 test files for lease, expiry and
  keepalive timing.
- Cluster level: `make test-k8s-chaos` (`TestChaosFleetSyncSurvivesNetworkAndPodFaults`, kind and Chaos Mesh) for fleet sync.

### 3.3 Load and soak

| Test | File | What it drives | What it requires |
|---|---|---|---|
| `TestLoadPlatformAPIEndpoints` | `cp/e2e/api_load_test.go:268` | 6 operations (ListAgents, CreateAgent+Publish, Deploy, GetDeploymentStatus, ListPromotions, Overview), 24 workers, 10 s | No failure that is not a business outcome; p95 ceilings of 1 to 6 s; at least 100 calls per second; generations and agent counts afterwards |
| `TestLoadWebSlices` | `cp/e2e/webslices_load_test.go:272` | 14 operations on models, prompts, skills and MCP servers, with stale edits, 8 s | As above; p95 at most 3 s; version counter equals version rows; every acknowledged change stored once |
| `TestLoadControlPlane` | `cp/e2e/perf_test.go:163` | Publish and deploy for 8 accounts on 3 fleets until converged | Convergence and invariants; percentiles logged |
| `TestLoadIdleFleetsPollingAgainstNotifications` | `cp/e2e/watch_load_test.go:187` | Idle fleets waiting by polling and by notification | Logged comparison |
| `TestStabilityPlatformAPISoak` | `cp/e2e/api_load_test.go:328` | The mix for `ROBOTELOS_SOAK_SECONDS` (default 40) while database sessions are terminated and the API server restarts | Recovery within 10 s; no failure outside a fault window; drift, goroutines, heap, connections bounded; invariants |

- All five are opt-in (`ROBOTELOS_LOAD`, `ROBOTELOS_SOAK`; `make test-load`, `make test-soak`), in process, over gRPC, on PostgreSQL from
  Testcontainers. They are closed-loop (a worker sends its next call when the last one answered), so their latency is a collapse
  detector, as their own comments say, and not a measurement.
- Through the REST gateway: no load. One seeded mutation test exists, `TestNoBodyAndNoQueryMakesTheRESTGatewayAnswerWithA5xx`
  (`platformapi/boundary_integration_test.go`): 120 mutated creates and updates, odd bodies, ids and queries for models, prompts,
  skills and MCP servers; it requires no 5xx. It is not a fuzz target and covers 4 of 19 services.
- Paging under writes: `TestRowsCreatedAndDeletedWhilePagingNeverRepeatARow` (`platformapi/lists_integration_test.go:485`) changes
  rows between two pages of one list, in a fixed order. No concurrent writer, one list of twelve.
- Data plane: `protocol/loadtest` and `cmd/robotelos-load` (M1 to M3 of `measurement-design.md`). Scenarios `fanout`,
  `many`, `idle`, `reconnect`; bindings `pipe`, `ws`, `grpc`, `sse`; open-model sender with intended send times; a sequence check per
  follower; suites `baseline` and `smoke`; server metrics and profiles of a server in another process. Not built: `slow-consumer-mix`,
  `token-churn`. No scenario replays a `command_id`, none runs for a set duration, none dials the lane. The interleaved runner (M4)
  is not wanted. The baseline run (M5) waits for a Linux host.

### 3.4 Faults and oracles

- `make test-faults` (`Makefile:96-107`): `faultkit`, `protocol/e2e`, the memstore, the conversation store on PostgreSQL (chaos,
  killed and frozen worker processes, lost commits, refused commits) and the engine scenarios (frozen engine, superseded facts, lost
  acknowledgements, two engines). `.github/workflows/flake.yml` repeats these 20 times every night and keeps the evidence of a
  failure.
- Oracle for the conversation journal: `faulttest.CheckJournal` (`protocol/server/faulttest/oracles.go`): contiguous sequence, no
  duplicate event or command, expected outcome count. It runs on the memstore and on PostgreSQL.
- Oracle for the engine: `runtime/internal/scenarios/engine_oracle_test.go`: snapshot rules as SQL, history rules by a watcher,
  tested against 13 corruptions. It is a `_test.go` file of the package `scenarios`, so no other package can call it.
- Oracle for the control database: none as a unit. The rules live inside two load tests (`checkInvariants`, the end of
  `TestLoadWebSlices`).
- `fault-injection-strategy.md` section 16 lists the engine cases that have no test because the feature is not built (timers, waits,
  several Operations in flight). This plan refers to that list and does not repeat it.

### 3.5 Benchmarks and recorded numbers

13 benchmarks: `protocol/server` 5, `cp/e2e/perf_test.go` 4, `runtime/dataplane/conversations/postgres` 3, `operator/projector` 1.
`make bench`, `bench-save` and `bench-compare` cover `./protocol/server/` only. Numbers are recorded by hand in `benchmarks.md`
and `control-plane-poc.md`, each marked as one run on a laptop. No benchmark has a threshold; the count gate
`TestDeliveryReadsStayWithinCeiling` is the one check of work done.

### 3.6 Where it runs

| What | `ci.yml` (push to `main`, pull request) | `flake.yml` (nightly) | Only by hand |
|---|---|---|---|
| Unit tests with `-race`, seed inputs of 33 fuzz targets | yes | | |
| Integration tests (13 packages), without `-race` | yes | | |
| `make coverage` (all tests, integration tag) | yes | | |
| Fault tests with `-race`, 20 times | | yes | `make test-faults` |
| Fuzzing beyond seeds | | | `make fuzz`, `make test-fuzz-control` |
| `make test-race-control` | | | yes |
| Load, soak, benchmarks, `robotelos-load` on a host | | | yes |

GitHub Actions being blocked by billing is what the owner reports; the repository cannot confirm it. If it holds, the first two
columns do not run either, and `make check` on the developer machine is the only gate.

### 3.7 Corrections to the earlier survey

| The survey said | What the tree shows |
|---|---|
| The `ExpectedGeneration` of deployments has no race test | `ApplyRollout`, promotions and approvals have six concurrency tests at service level in `cp/deploy`. What is missing: the race detector for that package, a test through the API, and any concurrent test for `Deploy`, `Rollback` and `RevokeAgentRollout` |
| No pagination test under writes | One exists, sequential, for one list (3.3) |
| No fuzz through the REST gateway | A seeded mutation test exists for 4 resources (3.3); no fuzz target, no other service |
| Nothing of fuzz, race or load runs in CI | Seed inputs run with every `go test`; `flake.yml` runs the fault tests under `-race` nightly; fuzzing, `test-race-control`, load and soak do not run |
| Two control plane fuzz targets are outside the make target | Correct, and four more outside the control plane (`fleet` 2, `platform` 1, `operator` 1) |

## 4. Taxonomy: five kinds of test

The border between the kinds is what a failure means and how long a run may take.

| | A Fuzz | B Race and concurrency | C Load | D Soak and stability | E Integrity oracle |
|---|---|---|---|---|---|
| Question | Does any input make it crash, hang, answer 5xx or accept what it must refuse? | Do concurrent callers break a rule? | Does it hold a rate, and where does it bend? | Does it stay healthy for hours and recover from faults? | Is the stored data still right? |
| A failure is | A reproducible input | An interleaving that broke a rule | A missed objective or an error rate | A leak, a drift, a failed recovery | A rule with offending rows |
| Runs alone | Yes | Yes | Yes | Yes | No: it ends every B, C and D run |
| Furthest it may go (7.6) | A stack the run started; dev and stg only as a replay of committed inputs | dev and stg, in the run's own accounts | dev and stg within caps; prod only as a tiny capped load | dev and stg without faults; with faults only a stack the run started | Everywhere: SQL mode locally, API mode remotely |
| Length | Replay: seconds. Short: 10 s per target. Long: 5 min per target | Seconds to minutes; 20 repeats nightly | 1 to 15 minutes per case | 2 hours nightly, 8 hours weekly; 40 s to 10 min on a developer machine | Seconds |

### A. Fuzz

- **Surface.** Pure functions that take outside input (validators, normalisers, parsers, digests), and whole request paths where
  the value is in the combination (the REST gateway, a protocol session).
- **Tooling.** The standard library (`testing.F`). No property-testing dependency: the one usually named, `pgregory.net/rapid`, is
  MPL-2.0 as far as I remember, and MPL is not on the allowed list of `scripts/dependency-licenses.ps1`. Seeded generators use
  `math/rand/v2`.
- **Where.** Replay of seeds and committed inputs: every `go test`, so `make check`. Short run of every target: developer machine,
  before a pull request that touches a fuzzed package. Long run: nightly on the Linux host.
- **Pass or fail.** No crash, no hang, no 5xx, and the property of the target (a round trip, an equivalence with the database, "only a
  token signed in this test is accepted").
- **No flakiness.** A target is deterministic for a given input: no clock, no network, no shared state between inputs. A target that
  needs PostgreSQL runs each input in a transaction that is rolled back, as `FuzzAgentNameRuleMatchesTheDatabase` does. Every
  failing input is committed under `testdata/fuzz/<Target>/` with the fix.

### B. Race and concurrency

- **Surface.** Every operation with a lock (`expected_version`, `expected_generation`), every uniqueness rule, every claim with a
  lease, every list that pages, every per-account boundary.
- **Tooling.** `go test -race`; `testing/synctest` for anything that waits on time; a held row lock or advisory lock as a barrier
  where the order must be forced (the pattern of `TestAChangeThatWaitsForTheRowLockIsAVersionConflictWhenTheVersionMoved`); seeded
  schedules. Property tests walk the registries of 3.2 so a new RPC is covered or the test fails.
- **Levels.** In process on real PostgreSQL (most tests). Several processes on one database (two API servers, two reconcilers, two
  gateways, two engines; the existing pattern of `TestTwoEnginesPollingTheSameRuns`). Cluster: `make test-k8s-chaos` as it is.
- **Where.** Developer machine with a C toolchain (the race detector needs cgo; where it is missing, in a Linux container or on the
  Linux host). Nightly 20 repeats on the Linux host.
- **Pass or fail.** The race detector is silent; exactly one caller wins where one must; the oracle (E) is clean.
- **No flakiness.** No sleep as synchronisation. Assertions on counts and final state, never on timing. A new test is repeated 20
  times before it is trusted. A test that fails once in twenty is fixed or quarantined with an issue, never retried (the rule in
  `flake.yml`).

### C. Load

Two shapes, because they answer different questions.

| | C1 Correctness under load | C2 Capacity |
|---|---|---|
| Question | Is the data right when many callers work at once? | What rate holds the objective, and where is the knee? |
| Generator | Go, in the test process, closed loop, knows what was acknowledged | Open model with intended send times |
| Control plane | The existing load tests, extended to REST and to two accounts | Vegeta against REST and `ghz` against gRPC, as programs (`measurement-design.md` 3.6, row CP) |
| Data plane | `robotelos-load` scenarios against the in-process server (the smoke) | `robotelos-load` against a gateway on PostgreSQL |
| Pass or fail | No failure that is not a business outcome; the oracle is clean. Latency only as a generous ceiling | Error rate and p99 under the objective at the target rate; the run is usable (generator kept its schedule) |
| Where | Developer machine and nightly | The Linux host, where numbers are recorded; a run is judged the same wherever it is made |

- **Tooling and licences.** `protocol/loadtest` (histogram `hdrhistogram-go`, MIT, already a dependency). Vegeta is MIT according to
  `measurement-design.md`; it runs as a program and stays out of `go.mod`, as decided there. `ghz` and k6 were not checked by me:
  `ghz` is Apache-2.0 and k6 is AGPL-3.0 as far as I remember. k6, Locust and Gatling are not used, for the reasons already given in
  `measurement-design.md`. A tool that is run and not linked is outside `scripts/dependency-licenses.ps1`; its licence is still
  recorded where it is first used.
- **No flakiness.** C1 gates on correctness only. C2 never gates a pull request; a C2 run marked "not usable" is reported as
  inconclusive and never as a pass or a regression (the rule of `robotelos-load`).

### D. Soak and stability

- **Surface.** The control plane API server with reconciler and fleet agents; the gateway with its store; later the engine role.
- **Tooling.** The load mixes of C at a moderate rate, plus faults on a seeded schedule from what exists: `pg_terminate_backend`,
  a server restart, `faultkit/proxy` between a process and PostgreSQL (cut, latency, dropped replies), `faultkit/proc` to kill a
  child process. All fault code stays in test code (`fault-injection-strategy.md` section 2).
- **What is recorded.** Per window of the run: latency percentiles per operation, error counts by code, goroutines, heap in use,
  database connections, open subscriptions, queue depth, and on Linux resident memory and open descriptors of each server process.
- **Pass or fail.** Recovery after each fault within a bound; no failure outside a fault window; no upward slope of the resource
  series after warm-up; the last third not slower than the first third; resources back at the baseline after the clients left;
  the oracle is clean.
- **Where.** Short on a developer machine. Hours on the Linux host only, with the servers and the generator in separate processes:
  today's soak shares one process, so its heap and goroutine numbers include the generator.
- **No flakiness.** Slopes over many windows instead of one end-against-start comparison; a fault window is excluded from the
  latency check by its recorded time, as the existing soak does.

### E. Integrity oracle

- **What it is.** A set of rules, each an id, a sentence and a query that returns one line per offending row: the format
  `engineViolations` already has. Plus client-side accounting: what the generator was told (acknowledged, refused, ambiguous).
- **Rule sets.**

| Set | Rules | Exists as |
|---|---|---|
| Control database | `CP-G1` generations contiguous; `CP-G2` rollout at its newest revision; `CP-V1` version counter equals version rows (models, prompts, skills, MCP servers, and every other versioned table); `CP-V2` two neighbouring versions never have the same content; `CP-A1` every acknowledged create is stored, and stored rows are at most acknowledged plus ambiguous; `CP-O1` the outbox is drained; `CP-T1` no row refers to a row of another account | `CP-G1`, `CP-G2`, `CP-A1`, `CP-O1` in `api_load_test.go`; `CP-V1` in `webslices_load_test.go`; `CP-V2` and `CP-T1` are new |
| Conversation journal | `DP-J1` sequence contiguous per conversation; `DP-J2` no duplicate event or command; `DP-J3` every acknowledged command is in the journal once, no refused command is; `DP-T1` at most one reply per turn; `DP-F1` every follower's final view equals the journal; `DP-P1` no ephemeral frame stored | `DP-J1`, `DP-J2` in `faulttest.CheckJournal`; `DP-F1` in `loadtest` (sequence check, `verifyTimeline`); the rest new |
| Engine | `DP-E`: the snapshot and history rules of `engine_oracle_test.go`, plus: every `UNKNOWN` Operation has an open reconciliation wait or a paused run; effects at the sandbox provider per idempotency key are at most one | The rules exist; the count at the provider exists in the end-to-end runner |
| Resources | `RES-G` goroutines, `RES-H` heap, `RES-C` database connections, `RES-F` descriptors, `RES-S` subscriptions and feeds back to zero | Partly in the soak test and in `TestSubscribeAndLeaveChurnLeavesNoFeed` |

- **Where it can run.** Against a database the run itself started, with a read-only role. Never against a shared environment. This
  is the rule the eval proposal sets for its database oracle (its section 9.3).
- **How it is tested.** Each rule is checked by corrupting a clean database and requiring the rule to name the corruption, as the
  engine oracle is (13 cases). A rule that was never seen failing is not trusted.

## 5. Coverage matrix

Cells: what exists with its place, or "none", then the slice that fills the gap. `cp/` is `runtime/internal/controlplane/`. Counts
in brackets are fuzz targets or concurrency tests. **Every cell describes a run on a stack the test itself starts.** Nothing in
either table runs against dev, stg or prod today, except that `robotelos-load --url` and `robotelos-e2e --url` can dial any address.
Which kinds may go to which environment is the table of 7.6; the slices that make it possible are ST10 (the Conversation API
rows) and ST11 (the Control API rows and the oracle column).

### 5.1 Control API

| Surface (RPCs) | Fuzz | Race | Load | Soak | Oracle |
|---|---|---|---|---|---|
| Accounts (10) | none; ST2 | none, package not in `test-race-control`; ST3 | none; ST4 | none; ST4 | none; ST3 |
| Models (8) | `cp/models/fuzz_test.go` (3); REST mutation test | `models_race_integration_test.go` (3), `models_concurrency_integration_test.go` (1) | `TestLoadWebSlices`, gRPC | none; ST4 | `CP-V1` inside the load test; ST3 |
| Prompts (7) | `cp/prompts` (2), `cp/promptpatch` (1), `promptcontract` (1); REST mutation test | `prompts_race_integration_test.go` (4), `prompts_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| Skills (7) | `cp/skills` (1), `cp/skillpatch` (1); REST mutation test | `skills_race_integration_test.go` (4), `skills_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| McpServers (18) | `cp/mcpservers/fuzz_test.go` (4); REST mutation test | `mcpservers_race_integration_test.go` (7), `mcpservers_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| Agents (11) | `cp/agents/fuzz_test.go` (5), `cp/releases` (3), `entityname` (1); `FuzzAgentNameRuleMatchesTheDatabase` in no target; no REST test; ST1, ST2 | `agents_test.go` (2), `agents_authoring_integration_test.go` (3) | `TestLoadPlatformAPIEndpoints`, `TestLoadControlPlane` | `TestStabilityPlatformAPISoak` | `CP-A1` inside the load test; ST3 |
| Deployments (9), AgentRollouts (4), Promotions (6) | `cp/selector` (1) for the canary match, in no target; no request fuzz; ST1, ST2 | `cp/deploy` (6) at service level, without `-race`; none through the API; none for Deploy, Rollback, RevokeAgentRollout; ST3 | Deploy, GetDeploymentStatus, ListPromotions, Overview in `TestLoadPlatformAPIEndpoints` | same mix in the soak | `CP-G1`, `CP-G2` inside the load test; ST3 |
| Fleets (10), AccountFleets (1), FleetEvents (1) | `fleet` (2), in no target; ST1 | `cp/reconcile` (1), `cp/fleetsync` (2), without `-race`; ST3 | `TestLoadIdleFleetsPollingAgainstNotifications`, `TestLoadControlPlane` | fleet agents run inside the soak; `TestChaosFleetSyncSurvivesNetworkAndPodFaults` on kind | `CP-O1` as a wait in the load tests; ST3 |
| Permissions (1), Audit (1) | none; ST2 | not applicable (reads) | none; ST4 | none | none |
| PlatformAdmin (11) | none; ST2 | none; ST3 | none; ST4 | none | none; ST3 (it crosses accounts by design, so T1 needs its own cases) |
| Channels (5) | none; ST2 | lock parity only (`locking_parity_integration_test.go`); ST3 | none; ST4 | none | none; ST3 |
| VoiceCatalog (4) | none; ST2 | none; ST3 | none; ST4 | none | none |
| Personas (6), MockUsers (6) | none; ST2 | lock parity only; ST3 | none; ST4 | none | none; ST3 |
| REST gateway, all 126 bindings | `refuseInvalidText` unit test; seeded mutation test for 4 resources; no fuzz target; ST2 | not applicable | none; ST4, ST5 | none; ST4 | not applicable |
| Request body size and slow bodies | none; no limit found; ST3 | | | | |
| Paging (12 paged lists) | `cp/core/page` (1) | one sequential test, one list; ST3 | ListModels, ListPrompts, ListAgents in the load mixes | none | none; ST3 |
| Tenant isolation over all RPCs | not applicable | per resource: 13 tests found by name; no test over all RPCs; ST3 | one account per load test; ST4 | one account; ST4 | pgTAP suites; `CP-T1` ST3 |
| Secret store | `cp/secretstore/fuzz_test.go` (2) | `TestConcurrentRotationsLeaveOneWholeValue` | none; ST4 through model and MCP credentials | none | none |
| Secret intake (HTTP, one-time links) | none; ST2 | in `test-race-control` | none | none | none |

### 5.2 Conversation API and data plane

| Surface | Fuzz | Race | Load | Soak | Oracle |
|---|---|---|---|---|---|
| Message layer, server (`protocol/server/session.go`) | `FuzzSessionMessages` | `protocol/server` and `protocol/e2e` under `go test -race` | every `robotelos-load` scenario | none; ST6 | `faulttest.CheckJournal`; `loadtest.SequenceChecker` |
| Client decoder and view (`protocol/client`, `protocol/view.go`) | `FuzzClientDecodesServerMessages` | as above | `robotelos-load` uses the client | none | final view check in `reconnect` |
| Command digest and content | `FuzzCommandDigestIgnoresFormatting`, `FuzzSubmitMessageContent` | | | | |
| WebSocket binding | none of its own; the library frames; read limit set (`websocket.go:157`) | conformance over every transport | `--transport ws` | none; ST6 | as message layer |
| HTTP and SSE binding | none (`readEvents`); ST2 | conformance | `--transport sse` | none; ST6 | as message layer |
| gRPC binding | none (codec); ST2 | conformance | `--transport grpc` | none; ST6 | as message layer |
| Lane for data channels (`protocol/transport/lane`, `voice/datalane`) | none (packets, reassembly); ST2 | 15 and 6 tests, loss and gap included | none, no dialer in `robotelos-load`; not planned | none | `ErrGap` breaks the connection, the client resumes |
| Authentication (`protocol/server/auth`: JWT, JWKS, identity token) | none; ST2 | 22 tests, none concurrent | `token-churn` designed, not built; ST6 | none; ST6 | not applicable |
| Resume and replay | covered by the session target | `TestResumeAfterDisconnect`, feed tests | `reconnect` | none; ST6 (periodic storms) | `DP-F1` |
| Idempotent commands (`command_id`) | digest target | `TestConcurrentRetriesOfOneCommandCommitOnce`, `TestConcurrentCreatesOfOneCommandMakeOneConversation`; `faulttest` scenarios | none, no scenario replays a command; ST6 | none; ST6 | `DP-J2`, `DP-J3` |
| Slow consumers and back-pressure | not applicable | `TestSlowFollowerFallsBackToPullingAndLosesNothing`, `TestSlowConsumerOverflowResumesFromCheckpoint` | `slow-consumer-mix` designed, not built; ST6 | none; ST6 | `DP-F1` |
| Limits and rate limiting | not applicable | `protocol/server/limits_test.go`, `TestGatewayEnforcesTheLimitsPerPrincipal` | 2 benchmarks; the quiet principal's latency is not measured; ST6 | none | not applicable |
| Connection churn | not applicable | `TestSubscribeAndLeaveChurnLeavesNoFeed` | `idle`; no churn scenario; ST6 | none; ST6 | `RES-S` |
| Ephemeral frames and presence | none | `protocol/e2e/ephemeral_test.go`, `ephemeral_cluster_test.go` | none; not planned first | none | `DP-P1`; ST6 |
| Interrupt and cancel | none | none | none | none | none. **Blocked:** no cancel command exists in the protocol on `main` (slice 6 of `protocol-slices.md`); cancelling is a message the goal agent interprets (`engine/abandon.go`); ST7 |
| Conversation store on PostgreSQL (`runtime/dataplane/conversations/postgres`) | none | `TestConcurrentWritersOnPostgres`; chaos, killed and frozen workers, lost and refused commits; nightly 20 times | 3 benchmarks with the tag `integration` | none; ST6 | `faulttest.CheckJournal` |
| Gateway process (`runtime/dataplane/gateway`) | config validation tests | 36 tests, most with the tag `integration`, over three bindings | `robotelos-load --url`; the host run is open (M5) | none; ST6 | none of its own |
| Engine progression (`runtime/dataplane/engine`, `runtime/internal/scenarios`) | none (operation keys); ST2, low priority | 9 crash-matrix rows, two engines, superseded facts | none; ST7 | none; ST7 | `engine_oracle_test.go`, not callable from outside |
| Effects and `UNKNOWN` | not applicable | lost acknowledgement and kill-after-effect tests, one run at a time | none; ST7 | none; ST7 | engine oracle; provider count |
| Fleet sync and release store on the data plane (`fleet`, `fleetlink`, `dataplane/releasestore`) | `fleet` (2), in no target; ST1 | 41 and 13 tests, none found concurrent by name | `TestLoadControlPlane` (convergence) | chaos on kind | `CP-O1` |
| Telemetry (`otelsetup`, `protocol/telemetry`, `runtime/internal/obs`) | none | none | metric deltas in `robotelos-load` results | `make test-telemetry` is one functional test; cardinality over hours unchecked; ST6 | not applicable |

## 6. Named tests for the highest risks

Each is one test or one scenario with its design in a line. "Red first" names what is expected to fail today, from reading; a run
has to confirm it.

### A. Fuzz

| Name | Design | Slice |
|---|---|---|
| `TestEveryFuzzTargetIsInAMakeTarget` | Walk the tree for `func Fuzz`, compare with the lists in the `Makefile`; a target in no list fails. Red first: 6 targets | ST1 |
| `FuzzGatewayREST` | The real gateway mux and the real validation interceptor over stub services, no database. Input: an index into the table of all HTTP rules read from the descriptors, path values, query, body. Property: no panic, never a 5xx except the stub's "not implemented", a JSON error body with a code, 400 for whatever validation refuses. A second test requires the table to have 126 rows | ST2 |
| `TestNoBodyAndNoQueryMakesTheRESTGatewayAnswerWithA5xx`, widened | The existing mutation test with a database, from 4 resources to every service that takes a body | ST2 |
| `FuzzLanePackets` | Arbitrary packet sequences into the receiver: no panic, memory bounded by the message limit, the result is a whole message or an error that is also `transport.ErrClosed`. Second property: split then reassemble returns the message for any size and packet limit | ST2 |
| `FuzzJWTAuthenticate` | Arbitrary strings, seeded with valid tokens whose header, claims and signature are mutated, `alg` none and a swapped algorithm among them. Property: a principal is returned only for a token the test signed itself, unexpired, for this audience | ST2 |
| `FuzzSSEReadEvents`, `FuzzGRPCCodec`, `FuzzDiscoveryDocument` | Arbitrary bytes into each reader: no panic, no endless loop, bounded memory | ST2 |

### B. Race and concurrency

| Name | Design | Slice |
|---|---|---|
| `TestOfEightCallersOnOneVersionExactlyOneWinsOnEveryLockedOperation` | For each entry of `lockedRequests`, through gRPC and REST: 8 callers with the same `expected_version`; one succeeds, seven are `ABORTED` with the current version in the error; one version more is stored | ST3 |
| `TestConcurrentDeployRollbackAndRevokeOnOneGenerationLetOneWin` | Deploy and Rollback of the Deployments service and `RevokeAgentRollout` with the same `expected_generation`, 12 mixed callers; one wins; `CP-G1` and `CP-G2` hold. Also: add `cp/deploy`, `cp/reconcile`, `cp/fleetsync` and the untested service packages to `test-race-control` | ST3 |
| `TestNoPrincipalReachesAnotherAccountThroughAnyRPC` | Two seeded accounts. For each of the 126 RPCs (table from the descriptors, complete or the test fails) and each foreign principal (owner of the other account, member of the other account, a user with no membership): the call names the victim's ids, also with the caller's own account id and the victim's resource id. Property: never OK, never 5xx, no victim value in the answer, the victim's rows unchanged by fingerprint. PlatformAdmin has its own expected answers | ST3 |
| `TestAWalkOverEveryPagedListUnderConcurrentWritesRepeatsNothingAndSkipsNothingThatStayed` | For each of the 12 `paginatedLists`: seeded writers create and delete while a reader pages with sizes 1 to 7. Property: no row twice; every row that existed before the walk and was not touched during it appears once | ST3 |
| `TestABodyAboveTheLimitIsRefusedBeforeItIsRead` | 64 MiB to a create route over real HTTP: answered 413 or 400 quickly, heap growth far below the body size. A second case sends a body one byte per second and requires the connection to end. Red first: no limit was found | ST3 |
| `TestARetriedCreateAfterALostAnswerStoresOneRow` | `faultkit/proxy` drops the reply of a create; the client retries: `ALREADY_EXISTS`, one row. The Control API has no idempotency key, so the name is the only guard; the test states that and pins it | ST3 |
| `TestTwoAPIServersAndTwoReconcilersOnOneDatabaseKeepEveryRule` | The load mix of C1 split over two server processes and two reconcilers; `CP-*` hold | ST4 |

### C and D. Load and soak

| Name | Design | Slice |
|---|---|---|
| `TestLoadControlAPIOverREST` | The mixes of `apiLoad` and `webLoad` over a real HTTP listener in front of the gateway, two accounts whose rows carry a marker; any answer with the other marker fails (T1, T2); the oracle at the end; a run record | ST4 |
| Capacity profile `cp-rest` | Vegeta at stepped rates per class of endpoint (get, list, write with unique bodies from a seeded targets file, deploy), `ghz` for the same calls over gRPC, a fresh database of a fixed seed size; p50, p95, p99 and error rate per step as benchmark lines | ST5 |
| `slow-consumer-mix` | `robotelos-load` scenario from `measurement-design.md` 3.2: most followers fast, a few read slowly. Property: the fast followers' lag stays under the objective, the slow ones fall back to pulling and their final view is complete | ST6 |
| `token-churn` | From 3.2: connections refresh their token on a schedule; a refresh never drops an event, a connection past expiry and grace ends | ST6 |
| `retry-storm` | Every command is sent 1 to 4 times with one `command_id`, at once and after forced disconnects. Property: one event per command, equal receipts (`DP-J2`, `DP-J3`) | ST6 |
| `flood-vs-quiet` | One principal sends above its rate, another at a normal rate. Property: the flooder gets `rate_limited` with a retry hint, the quiet one's p99 holds | ST6 |
| `churn` | Connections subscribe and leave continuously while one conversation is written. Property: followers present for an event receive it once; feeds and subscriptions return to zero (`RES-S`) | ST6 |
| `TestSoakGatewayUnderFaults` | The gateway as a child process on PostgreSQL behind `faultkit/proxy`; a mix of `fanout`, `many`, `reconnect` and `churn` for the set duration; seeded faults: process kill and restart, database sessions terminated, cut and latency on the proxy; series recorded per window; the journal oracle at the end | ST6 |
| `TestEngineKilledUnderLoadAccountsForEveryEffect` | Many runs in flight against sandbox providers, the engine process is killed and restarted several times. Property: every run ends completed or paused with a reason; `UNKNOWN` Operations are counted and each has a wait; effects per idempotency key at the provider are at most one; the engine oracle is clean | ST7 |
| Cancel and interrupt storm | Many cancel requests against runs in flight, also twice and after completion. Blocked until a way exists to cancel without a model in the loop, or a scripted model is in the stack | ST7 |

## 7. Environments and runners

Sections 7.1 to 7.3 are about stacks a run starts itself. Sections 7.4 to 7.9 are about running the same tests against dev, stg
and prod.

### 7.1 What needs what

| Run | Needs | Developer on Windows | Linux host |
|---|---|---|---|
| A, targets without a tag | Go | yes | yes |
| A, targets with PostgreSQL | Docker (Testcontainers) or `ROBOTELOS_TEST_DATABASE_URL` | yes, with Docker Desktop (`DOCKER_HOST` as in `AGENTS.md`) | yes |
| B | Docker; a C toolchain for `-race` | yes if cgo works; otherwise in a Linux container | yes |
| C1 | Docker | yes | yes |
| C2 control plane | The control plane binary on PostgreSQL; Vegeta and `ghz` installed | not for recorded numbers | yes |
| C2 data plane | The data plane binary with the gateway role on PostgreSQL; `robotelos-load` | not for recorded numbers | yes (this is M5) |
| D short | Docker | yes; the `SIGSTOP` tests are not built on Windows | yes |
| D long | Separate processes for servers and generator | no | yes |
| E | A database the run started, a read-only role | yes | yes |
| Keycloak | Needed only when a run uses real tokens: the capacity profile of the control plane, so that token verification is in the number. `deploy/dev/docker-compose.yaml` has PostgreSQL 17.6 and Keycloak 26.8.2. Every in-process run uses the test authenticator (`user:<id>`, `platformtest/stack/api.go`) | optional | yes for ST5 |

Recorded numbers come from the Linux host only (`measurement-design.md` 3.4; the Windows clock steps by about half a millisecond).
What a developer on Windows runs before a pull request: `make check`, the short fuzz run for the packages touched, and
`make test-race-control` when a locked operation or a list changed.

### 7.2 What runs where, without GitHub Actions

| When | What | How |
|---|---|---|
| Every change | Replay of all fuzz inputs (inside `make check`); unit and integration tests | By hand; the pre-push hook builds, vets and lints but runs no tests |
| Before a pull request that touches a fuzzed, locked or paged surface | `make test-fuzz-short` for those packages; `make test-race-control` | By hand; the commands and results go into the pull request text |
| Nightly on the Linux host | Long fuzz; B 20 times; C1; the short capacity suite; D for 2 hours; E after each | A timer (cron or systemd) that calls the make targets and keeps the run directories |
| Weekly on the Linux host | D for 8 hours; the full capacity suites | The same timer |
| When Actions works again | The same make targets in a scheduled workflow, the run directory as an artifact (the shape of `flake.yml`) | No change to the tests |

A self-hosted runner on the Linux host would give back the pull request view. Whether it works while billing is blocked was not
checked; the plan does not need it.

### 7.3 Limits, data, secrets, determinism

- **Resource limits.** State them in the run record: pool size (`WithMaxConns` is 16 and 32 in today's tests), PostgreSQL
  `max_connections`, `GOMAXPROCS`, and on Linux the descriptor limit. A thousand connections need a raised `ulimit -n`; a churn
  scenario can run out of local ports, which shows as a generator that fell behind and makes the run "not usable", not failed.
- **Test data.** An in-process run gets its own database from Testcontainers and its own accounts (`env.NewAccount()`), so nothing
  is left. A run against a served stack starts from a fresh database of a fixed seed size (`measurement-design.md` 3.6) and names
  its accounts after the run id. Until the target and the guard of 7.5 and 7.6 exist (ST10), a runner dials only what the run
  itself started or a loopback address; after that, a shared environment is reached only through the guard.
- **Secrets.** Tokens come from the environment (the `ROBOTELOS_LOAD_TOKEN` pattern), never from a flag, and never enter a record. A
  Vegeta targets file holds a token per target: it is written to a temporary directory, never stored as an artifact, and removed
  after the run. Profiles hold memory and stacks (`measurement-design.md` section 9): a profile of anything but a local stack is
  not copied off the host. A test of the record writer requires that no value of a known token appears in any file of a run.
- **Determinism.** Every run takes a seed and writes it into the record; a failed run prints the command that repeats it
  (`FAULTKIT_SEED` already works this way). Fuzz inputs live under `testdata/fuzz/<Target>/` of the package and are committed.
  `REUSE.toml` has no rule for such files today (they have no extension); ST1 adds one.

### 7.4 Remote environments: what the eval platform does today

Read on `feat/goal-agent-unified` at `a69cbf64`. Paths are on that branch unless `main` is named.

| Piece | Where | Status |
|---|---|---|
| The target states what it is: `environment` (`local`, `dev`, `stg`, `prod`) and `effects_mode` (`sandbox`, `real`) in `/.well-known/robotelos` | `protocol/discovery.go`; gateway settings `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_GATEWAY_EFFECTS` (`runtime/dataplane/gateway/config.go:278-286`); `robotelos dev up` states `local` and `sandbox` (`runtime/internal/devstack/devstack.go:422-423`) | Built there. On `main` the document has protocol versions and transports only |
| The guard before any run (`verifyTarget`): it refuses a target that states nothing (treated as production), one that states `prod`, an `--environment` that differs from the statement, a `--discovery-url` document that does not list the target's own address, and real or unstated effects with more than one run per spec | `runtime/internal/evalkit/e2ecli/verify.go` | Built there. `robotelos-e2e` on `main` trusts its `--environment` flag and refuses `prod` (`runtime/cmd/robotelos-e2e/main.go:118-123`) |
| A target is described by flags: `--url`, `--transport`, `--token-env` (the name of a variable, never a value), `--agent`, `--environment`, `--discovery-url`, `--inspect-url`, `--effects-url`, `--parallel` | `runtime/internal/evalkit/e2ecli/e2ecli.go:80-120` | Built there |
| Exit codes 0 to 5 and the verdict `INCOMPLETE` | `e2ecli.TestCodes` (`e2ecli.go:43`), `e2ecli/codes.go` | Built there |
| Thresholds per environment (`--budgets`); reports filed under suite, profile with the stated environment, and channel | `runtime/internal/evalkit/e2e/budget.go`; `e2ecli.go:260` with `runtime/internal/evalkit/reportstore` | Built there |
| `robotelos test run`, `lint`, `controls`; development tools only with the tag `devtools` | `runtime/cmd/robotelos/testcmds.go`, `controlscmd_devtools.go`, `internal/architecture/release_test.go` | Built there |
| Any run against production (`prod-safe` scenarios, one run, no faults, a synthetic account) | proposal, section 10 | Proposed. Production is always refused today |
| Job file and job directory with intent before contact, resume; `robotelos test upload` | proposal 5.2 and 7.4, slices S3 and S5 | Proposed |
| Stored targets (an agent and an environment, a logical credential name); `robotelos test worker --pool`, leases, schedules, quotas | proposal 5.3 and 10, slices S7, S8, S11 | Proposed |
| Runner identity: a token bound to one account, pool and environment | proposal, section 10 | Proposed; the proposal itself found no design for machine tokens |
| Runner placement: pods in the non-production cluster for dev and stg, outside the production cluster for prod | proposal 5.5 | Proposed; no chart, policy or scaler exists |

Two facts of `main` shape what follows.

- **The CLI already names an instance.** `runtime/internal/cliconfig` reads `~/.robotelos/config` (or `ROBOTELOS_CONFIG`), shaped like a
  kubeconfig: a cluster has `server` (the Conversation API), `api` (the Control API over gRPC), `web` (the accounts server over
  HTTP) and the issuer; a user has `token-file`, `token-env` or `login`; a credential is never inline.
- **Only the gateway can say what it is.** The control plane serves no such document (the only well-known path found there is
  `/.well-known/jwks.json`), and one control plane serves the fleets of every environment: a nonprod fleet for dev and stg and a
  prod fleet both dial the same control plane (`deploy/helm/README.md`). So "the Control API of dev" exists only where Robotelos
  runs a separate installation for testing. How the owner's own dev, stg and prod are laid out is not in the repository.

### 7.5 One target, local or remote

Test code takes a target and nothing else. The same fields are filled by whatever started a local stack, or read from a file for
a remote environment.

| Field | A stack the run started | dev, stg, prod |
|---|---|---|
| Addresses of the Conversation API (ws, sse, grpc) and of the Control API (REST base, gRPC) | Written by what started it: the in-process stack builds the target in code; a script or `robotelos dev up` writes it beside its state | A context of `~/.robotelos/config`: `server`, `api`, `web` |
| Environment and effects mode | Read from the target; a local stack states `local` and `sandbox` | Read from the target. The file holds only what the runner **expects** |
| Principals by role (owner, member, outsider, platform administrator) | Test tokens made for the run | A name per role that points to `token-env` or `token-file`; the values are in the runner's environment or secret store |
| Caps: calls per second, connections, duration, rows created | Flags only | In the file; they can lower the policy's caps and never raise them |
| Oracle access (7.8) | SQL, with the database address in a named variable | API |
| Observation (7.9) | Metrics address and the diagnostics listener on loopback | A metrics address if the runner can reach one; otherwise the time window of the run |
| Process control (kill, freeze, proxy) | Yes | Never |

- The target file lives on the runner (`ROBOTELOS_STRESS_TARGETS`, default `~/.robotelos/stress-targets.yaml`) and is not committed; an
  example with placeholder hosts is. It holds no secret, only names of variables and files, which is the rule `cliconfig` has.
- Built in ST15b1 for `robotelos-load` only: the loader of the target file lives in `protocol/loadtest/targets.go`, because
  `protocol/` must not import the runtime (`cliconfig` is not reused). Per target: `environment`, `url`, `token-env` or
  `token-file`, `disposable`, `grafana` (`url`, `token-env` or `token-file`); the example is `stress/targets.example.yaml`. The
  discovery check, the guard, the policy, principals and caps are **not** built (ST10).
- In Go it is one struct with the clients a test needs, next to `loadtest.Result`. The in-process stack and the file loader both
  produce it. The one interface is the oracle access, because it has two real implementations.
- A test is remote-capable when it uses only the target's clients and the oracle access. `robotelos-load` nearly is (`--url`,
  `ROBOTELOS_LOAD_TOKEN`). The control plane load tests are not: they take clients from `stack.New` and read SQL directly.

### 7.6 What may run where: classes, the guard, the stop

Three classes. **Started**: the run started the stack. **Non-production**: the target states `dev` or `stg` and `sandbox`.
**Production**: the target states `prod`, or states nothing, or its effects are real or not stated, or it is a remote Control API
(which cannot state anything yet).

| Kind of run | Started | Non-production | Production |
|---|---|---|---|
| A: fuzzing with new inputs | yes (the targets run in process) | no | no |
| A: replay of the committed inputs through the gateway, a fixed number of requests | yes | yes | no |
| B: lock races, the paging walk, the retried create | yes | yes, in the run's own accounts | no |
| B: the isolation test | yes | yes, between two test accounts | only its reads, between two test accounts |
| B: body limit and slow body | yes | single requests | no |
| C1: correctness under load | yes | yes, within caps | no |
| C2: capacity, stepping up to the knee | yes | only in a window reserved for it | never |
| Read-only smoke: discovery, lists, gets, one round trip with the mock agent | yes | yes | yes |
| Canary load: a fixed small rate with a hard cap (for example one call per second, five connections, five minutes), reads on the Control API, the mock agent on the Conversation API | yes | yes | only if decision 7 allows it |
| D: soak without faults | yes | yes, at a moderate rate | no |
| D: faults (kill, freeze, proxy, terminated database sessions) and the engine kill of ST7 | yes | no; an environment a job created and will delete counts as started | never |
| Cluster faults (Chaos Mesh) | kind only (`make test-k8s-chaos`) | a cluster made for tests only; unverified, also for Substrate | never |
| E: oracle in SQL mode | yes | no | never |
| E: oracle in API mode | yes | yes | yes; it reads only the run's own accounts |

**The guard** is one pure function with a table test; the table above and the caps per class are a committed file
(`stress/policy.json`). It follows the eval guard and adds the kinds.

1. Ask the target (discovery, five seconds). Unreachable is a technical error (exit 4). No statement is production.
2. Two keys: the environment the target file expects must equal what the target states. Neither alone opens a class. The file
   can also pin an address to the production class whatever it states.
3. A kind the class does not allow is refused before any command is sent (exit 2), naming the rule. A suite is reduced to the
   allowed kinds, and the record lists what was left out.
4. Caps are the minimum of the policy, the target file and the flags. The open-model schedule cannot send faster than the cap, and
   a wall-clock deadline is checked before every step, as the eval proposal does for a runner that wakes up late.
5. In the production class nothing changes serving state: no deploy, rollout, promotion or fleet call, and no account is created.
6. No model in the loop anywhere. A target that offers no mock or scripted agent cannot run the conversation part.

**The stop.**

- The operator ends the process: it stops sending, drains, cleans up and exits 5.
- The environment's side revokes the test principals' tokens or disables the test accounts. The runner treats a 401 or 403 on its
  own principals as a stop order and does not retry it. This is the remote kill switch, and it needs no new server feature.
- The runner stops itself when the share of `429`, `rate_limited`, `5xx` or `UNAVAILABLE` in a window passes the policy's limit,
  when p99 passes an abort limit, or when the target's statement changes during the run.
- A stop directive from a server (the heartbeat of the eval proposal) is proposed there and is used once it exists.

**Accounts and what is left behind.**

- Non-production: new team accounts per run, named `stress-<run_id>-<n>`, created by a dedicated test user (`CreateAccount`).
  Production: fixed test accounts set up beforehand. Never a real tenant, not even as the victim of the isolation test.
- Cleanup is a step of the run with its own line in the record: every resource the run created, then the account
  (`DeletePlatformAccount`, which refuses an account that still owns something and so checks the cleanup).
- A leftover is listed in the record and the run cannot be `PASS`. The runner then marks the target as quarantined: the next run
  first sweeps what carries the `stress-` prefix in the test user's own accounts and is older than a day, and refuses to start if
  the sweep fails.
- Conversations cannot be deleted through the protocol. They stay in the test accounts until retention removes them
  (`runtime/cmd/retention`; what it removes for such accounts was not checked). Nothing marks test traffic for billing or
  analytics today; `voice-quality-test-plan.md` section 10 proposes such a traffic class.

### 7.7 Runners

A runner is a process with three things: this repository's tools built at a known commit, a target file, and secrets in its
environment. It dials out only. It has no database access except to a stack it started, and no cluster permissions (the rules of
the eval proposal, 5.5).

| Started by | Fits | Target and secrets |
|---|---|---|
| A developer | Local; dev with a personal login | `~/.robotelos/config` and the target file; `robotelos login` or variables |
| A timer on the Linux host | Nightly runs against dev and stg | A file of variables readable by the service user only |
| A self-hosted CI runner | The same commands in a workflow | The CI secret store, as variables. Not verified while billing is blocked |
| A scheduled job in a cluster, later a worker of the eval platform | dev and stg from inside the non-production network; prod from outside the production cluster | Kubernetes secrets, as variables. Proposed in the eval proposal; nothing exists |

- **What it runs.** `robotelos-load --target NAME`; compiled test binaries (`go test -c`) with `ROBOTELOS_STRESS_TARGET=NAME`, where an
  unset variable means "start your own stack", which is today's behaviour; later `robotelos test stress --target NAME`.
- **How a result is tagged.** The record gains `target` (name, class, stated environment and effects mode, addresses without
  credentials, the target's own build if it states one), `runner` (id, kind, where it runs), the caps that applied, and `cleanup`
  with its leftovers. The discovery document states no build today, so a remote record says "unknown" for it.
- **Where a result goes.** The run directory on the runner. Baselines and objectives are kept per environment
  (`stress/baselines/<environment>/`, objectives keyed by environment, as the eval budgets file is). Upload is
  `robotelos test upload` once the eval slice S5 exists; until then a timer copies run directories to one place the owner names.

### 7.8 The oracle, local and remote

A rule reads the system through an access. There are two, and a rule says which it can use.

```go
// Access is how a rule reads the system under test.
type Access interface{ Mode() string } // "sql" or "api"
```

SQL mode is a read-only role on a database the run started. API mode acts as the run's own principals through the Control API,
the protocol and the inspection, so it sees only what the run created. A rule with no implementation for the mode is
`NOT_APPLICABLE` when the policy marks it as local-only for that class, and `NOT_JUDGED` otherwise, which makes the run
`INCOMPLETE` (the two statuses of the eval proposal, 6.1).

| Rule | SQL | API |
|---|---|---|
| `CP-G1`, `CP-G2` generations | yes | yes: `ListAgentRolloutRevisions` and `GetAgentRollout` for the run's agents |
| `CP-A1` acknowledged creates | yes | yes: the lists of the run's accounts against the generator's accounting |
| `CP-V1` version counter | yes | partly: prompts, skills and agents have version lists; models and MCP servers have no such RPC |
| `CP-V2` no version without a change | yes | no |
| `CP-O1` outbox drained | yes | no. Its remote stand-in: every acknowledged deploy reaches its status within a bound (`GetDeploymentStatus`) |
| `CP-T1` no reference across accounts | yes | no. The isolation test is the remote check of T1 |
| `DP-J1`, `DP-J2`, `DP-J3`, `DP-T1`, `DP-F1`, `DP-P1` | yes | yes: the client reads its own conversations from the first sequence, asks for receipts, and compares views |
| `DP-E` engine | all rules | counts only, through the inspection (runs, goals, operations and waits by state), with a diagnostic principal: "every run is completed or paused", "how many are `UNKNOWN`". Epoch, fence and digest rules stay SQL |
| Effects per idempotency key | the provider's record | the sandbox's `GET /v1/effects` where the runner can reach it; not in production |
| `RES-S` subscriptions back to zero | metric | the metric `robotelos.subscriptions.active`, if a metrics address is reachable |
| `RES-G`, `RES-H`, `RES-F`, `RES-C` | pprof, the process, `pg_stat_activity` | no: no export of Go runtime metrics was found in `otelsetup`, and the diagnostics listener is for loopback |

A read-only database role limited to the test accounts would bring more rules to dev and stg. It is not built and not planned
here.

### 7.9 Observing the target and comparing environments

- **Correlation.** The run id is in the account names, in the W3C baggage of every call (member `robotelos.load.run.id`, not the `traceparent`; the client sends it from the context,
  `protocol/client/trace.go`, and the server puts it on the request span as the attribute `robotelos.load.run.id`; the load tool sets it
  per case in `measure`), and in the user agent of REST calls. The
  record holds start and end in UTC and the trace ids of the slowest calls. The `robotelos.turn` span of the turns it queues carries it too (issue #126), so a trace search by run id finds both.
- **Metrics.** Started: scrape before and after, and profiles, as `robotelos-load` does today. Remote: the environment's own
  telemetry backend, queried for the run's window and the service's resource attributes (`service.name`,
  `OTEL_RESOURCE_ATTRIBUTES`); a scrape only where the runner can reach an endpoint; never a profile.
- **The path.** A remote latency includes the network. The runner measures the round trip of the discovery document before and
  after the run and records it with where it ran.
- **Comparing.** The same suite, parameters and seed in every environment. A regression is judged only inside one environment,
  against that environment's baseline (the eval branch files its reports per environment for the same reason). Across
  environments the report shows the numbers side by side and gives no verdict. A remote run that shared the environment with
  other traffic is marked so: it can be checked against objectives and cannot become a baseline.

## 8. Reporting: the run record, where it is kept, how it is viewed

### 8.1 What tests emit today

| Source | Output | Kept where |
|---|---|---|
| Load and soak of the control plane | A table and lines through `t.Log` | Nowhere |
| `robotelos-load`, one run | JSON on stdout (`loadtest.Result`: scenario, params, seed, env, usable, steady phase with percentiles, server metric deltas, process cost); one benchmark line with `--bench` | A file the caller names |
| `robotelos-load --suite` | `report.md`, `all.txt` (benchmark lines), `runs/<case>.<n>.json`, `environment.txt` | The `--out` directory |
| Benchmarks | Go benchmark text; `make bench-save` writes `bench/<name>.txt`; `benchstat` compares | `bench/`, ignored by git; chosen numbers by hand in `benchmarks.md` |
| Fault tests | Seed, journal and turns of a failed test | `fault-artifacts/`, ignored by git; uploaded by `flake.yml` |
| Fuzz | A failing input | `testdata/fuzz/` of the package, to be committed |
| End-to-end runner (`robotelos-e2e`) | A report in the kit's JSON format | `reportstore` (file store), by suite, profile and channel |
| Servers | OpenTelemetry metrics, traces and logs; Prometheus text when `OTEL_METRICS_EXPORTER=prometheus`; pprof on the gateway's diagnostics listener | Whatever backend is attached; `make test-telemetry` checks the path into `grafana/otel-lgtm` |

Not found: a Grafana dashboard file in the repository; a diagnostics listener for the control plane; a package
`internal/telemetry` (telemetry is in `otelsetup/`, `protocol/telemetry/` and `runtime/internal/obs/`); any page for test results in
`ui/` (its `tests` folder holds Personas and Mock Users only) or in `apps/console`.

### 8.2 The run record

One record per run of a suite, written by every runner of B, C, D and by the fuzz wrapper. It is an envelope: the tested formats
that exist (`loadtest.Result`, benchmark lines) stay as they are and are referred to as artifacts.

```json
{
  "schema": "robotelos.stressrun/1",
  "run_id": "20261125T101500Z-e84bd5ac-cp-load-rest",
  "suite": "cp-load-rest", "category": "load", "plane": "control",
  "started_at": "2026-11-25T10:15:00Z", "duration_ns": 600000000000,
  "git": {"commit": "e84bd5ac", "dirty": false},
  "build": {"go_version": "go1.27.4", "race": false, "tags": ["integration"]},
  "environment": {
    "name": "linux-host-1", "os": "linux", "cpu": "…", "gomaxprocs": 16, "memory_bytes": 0,
    "postgres": "17.6", "pool_max_conns": 32, "transport": "rest",
    "generator_shares_process": true
  },
  "target": {"name": "local", "class": "started", "stated_environment": "local", "effects_mode": "sandbox",
             "control": "in-process", "conversation": "in-process", "build": "unknown", "shared": false},
  "runner": {"id": "linux-host-1", "kind": "timer", "location": "same host"},
  "caps": {"calls_per_s": 0, "connections": 0, "duration_ns": 0, "rows": 0},
  "cleanup": {"done": true, "leftovers": []},
  "seed": 1,
  "params": {"workers": "24", "accounts": "2"},
  "objectives": {"file": "stress/objectives.json", "sha256": "…",
                 "applied": [{"metric": "latency", "op": "ListAgents", "quantile": "p99", "max_ns": 250000000}]},
  "metrics": [{"name": "latency", "op": "ListAgents", "unit": "ns", "count": 12034,
               "p50": 0, "p90": 0, "p95": 0, "p99": 0, "p999": 0, "max": 0, "rate_per_s": 0,
               "outcomes": {"OK": 12001, "ABORTED": 33}, "failures": 0}],
  "series": [{"name": "goroutines", "process": "gateway", "unit": "count", "interval_ns": 10000000000, "values": []}],
  "faults": [{"at_ns": 0, "kind": "pg_terminate_backend", "recovered_after_ns": 0}],
  "oracle": [{"rule": "CP-G1", "status": "PASS", "violations": 0, "sample": []}],
  "fuzz": [{"package": "…", "target": "FuzzGatewayREST", "fuzztime_ns": 0, "execs": 0,
            "crashers": [{"corpus_path": "testdata/fuzz/FuzzGatewayREST/…", "summary": "…"}]}],
  "generator": {"usable": true, "max_schedule_lag_ns": 0},
  "verdict": "PASS",
  "artifacts": [{"kind": "bench", "path": "all.txt", "sha256": "…"}]
}
```

- **Verdict.** `PASS`, `FAIL`, `INCOMPLETE` (the run cannot say: the generator fell behind, or a rule could not be judged) and
  `TECHNICAL_ERROR` (the run could not be carried out). The words, and the exit codes 0 to 5 that go with them, are those of the
  eval proposal (its sections 5.3 and 6.2), so a later upload needs no translation. An oracle rule that could not run is
  `NOT_JUDGED` and makes the run `INCOMPLETE`, never `PASS`.
- **`robotelos-load` writes one record per case** (ST15b1): a suite writes one for each of its cases, over all runs of the case
  (medians over the usable runs, faults over all), not one for the suite; a single run with `--out` writes one. The record names
  the case (`case`). `target.stated_environment` is only what a server states; what the user says is
  `target.expected_environment`. On a disposable target `cleanup.data_left_on_disposable` says that data stayed.
- **The agent of the load.** `load.agent` names the agent the conversations were created with (`mock` unless `--agent` names
  another). `robotelos-load` always writes it; a record or baseline written before it existed has none, which reads as `mock`.
  The agent is part of the load that a baseline must match.
- **Where the types live.** In `protocol/loadtest`, next to `Result`: the runtime may import the protocol and not the other way
  round, and both planes' runners must write the same record.
- **Closed-loop numbers.** The records of the existing control plane load and soak tests hold closed-loop numbers (a worker sends
  its next call when the last one answered, `generator=closed-loop`), so their latency does not show what a caller at a fixed rate
  would see.
- **How it is tested.** A golden file for the writer; `benchstat` reads the benchmark lines; a record with a failed rule, a missed
  objective or an unusable generator gets the right verdict and exit code; no token value appears in any file.

### 8.3 Where a run is kept

```
stress-runs/<run_id>/            (ignored by git, like bench/ and fault-artifacts/)
  run.json                       the record
  report.md                      what a person reads first
  all.txt                        benchmark-format lines, for benchstat
  go-test.json                   raw `go test -json`, when the runner is a Go test
  runs/                          per-case results (the files `robotelos-load --suite` writes today)
  evidence/                      seeds, journals, failing inputs, profiles of a local stack
```

Committed to the repository: the objectives (`stress/objectives.json`, one file, as `measurement-design.md` 3.1 asks), and per
suite and environment the accepted baseline (`stress/baselines/<env>/`, a few kilobytes), so a later run can be compared
without the old directory. `<env>` is the environment the target states, or `local` for a stack the run started, never a host
name or an operating system; a job-created environment that counts as "started" (7.6) and states none is therefore keyed
`local` (ST15). The numbers a person should read stay in `benchmarks.md`, as today.

### 8.4 How a run is viewed: options

| Option | What the owner gets | Cost | Weakness |
|---|---|---|---|
| 1. Files: terminal summary, `report.md`, `benchstat` against the baseline | A verdict, a table per operation, the oracle rules, the comparison with p-values. Works on Windows and on the host, without any server | S | No history at a glance; someone has to open a file |
| 2. Grafana for a running soak: the servers export to `grafana/otel-lgtm`, one dashboard file in the repository | Live curves of latency, goroutines, heap, queue depth and subscriptions while a soak runs for hours | S to M (no dashboard file exists) | Shows metrics, not verdicts; the data ends with the container unless a volume is kept |
| 3. A trend page: a small generator turns the run records of a directory into one static HTML or Markdown page | History per suite and metric on the host | M | A second viewer to maintain; the eval platform plans compare and trend pages |
| 4. A report per run published under `docs/` or on the Hugo site | Linkable history | M | Measured data in git grows the repository, and the site is public: host details would be published |
| 5. Run records in PostgreSQL, behind the Control API, listed in the web UI, the console and the CLI | The product view | L | Duplicates the result store of the eval proposal (its slice S5), which is not built; a second store for the same kind of thing |
| 6. CI artifacts and a job summary | Results on the pull request | S once Actions runs | Blocked today |

**Recommendation for the first slice: option 1**, and option 2 for everything the servers measure about themselves: since
2026-11-26 the owner plans the Grafana stack for the OpenTelemetry data, so it is no longer an opt-in for soaks only (ST14, and
8.6 to 8.9 for what is done with it). The run directory stays the contract; everything else reads it.

**Recommendation for the target state: the result store and pages of the test and eval platform** (its slice S5: upload of a
finished job, read-only pages for jobs, a job, a trial, compare). A stress run is uploaded as a job of its own kind, its record and
its artifacts go with it, and the trend view is built once, there. Until that store exists the stress suite adds no table, no API
and no page (option 5 is rejected as long as it would be a second store). Option 3 is the fallback if S5 slips beyond the first
scheduled runs. Option 6 is added when Actions works.

### 8.5 Trends and regressions

- **Counts first** (`measurement-design.md` section 2): a regression in work done is caught by a count gate in `go test`, not by a
  timing.
- **Timings:** `benchstat` of the committed baseline against the new `all.txt`, at least six usable runs per side; a difference
  counts only below a p-value of 0.05; "not usable" runs are left out and named.
- **Objectives:** absolute limits per suite, operation and quantile in `stress/objectives.json`; the record names the file's hash.
  A missed objective is `FAIL` wherever the run was made: Windows and Linux runs are judged the same, only environments
  differ (owner, 2026-11-26).
- **Soak:** slopes of the resource series over the run, and the last third against the first third.
- **Oracle and fuzz:** any violation and any crasher is a failure on any machine. These are the only parts that gate everywhere.
- **Raising a baseline** is a commit with the new lines and one sentence of reason, reviewed like code.

### 8.6 Closing the loop: three ways to stand in for the model

The owner's requirement of 2026-11-26: load tests are there to optimise from, so each run must end with findings and proposed
improvements, and the OpenTelemetry data goes to the Grafana stack. Sections 8.6 to 8.9 are proposed; nothing in them is built.

Load on a platform that calls language models needs three layers, and each answers a different question.

| Layer | The model is | Answers | Costs | Today |
|---|---|---|---|---|
| a | absent: `protocol/mockagent` | The capacity of the platform itself: delivery, store, gateway, Control API | nothing | Every load test and `robotelos-load` scenario |
| b | a **fake model server** with set latency, token counts, errors and rate limits | The agent path under load: how many turns hold when a call takes two seconds, what a throttled or failing provider does to the queue, calls and tokens per turn at scale | nothing | Missing. `internal/modelstest` (at `runtime/internal/models/modelstest` when this was written) answers at once, states fixed token counts and needs a `*testing.T` |
| c | real, in a small periodic run | Real latency, tokens and cost per turn, and a provider that drifts | money, so few runs | `robotelos-eval` and `models/live_planner_test.go` measure the quality of answers, not load |

Load never runs against a real model: it costs, it hits the provider's limits, and it is not repeatable. And one common aim needs
no load at all: **fewer model calls is a property of a path, and a scenario test can assert it.** One does already:
`runtime/dataplane/goal_path_integration_test.go:51` requires one interpreter call, one planner call and at least two
narrator calls. ST13 makes that a stated budget per scenario path, in calls and in tokens (tokens are counted since 2026-12-13, #464).

### 8.7 The signals the loop needs, and what is missing

Read in the tree on 2026-11-26. Each row is a question a developer asks after a run and the evidence that answers it.

| Question | Evidence | Today | Slice |
|---|---|---|---|
| Can a turn do with fewer model calls or tokens? | Calls and tokens per turn, by role | Totals only: `robotelos.model.calls` and `robotelos.model.duration` by role, provider and result (`runtime/dataplane/models/telemetry.go`). Model spans carry `gen_ai.operation.name` and `gen_ai.request.model`; no `gen_ai.usage.*` exists anywhere, and the client reads no token count from a response (2026-12-13: now read and recorded per call, `gen_ai.usage.*` and `gen_ai.client.token.usage`, #464) | ST12 |
| Would a cache help? | The same input asked again, seen by a digest of the request on the span, never by its content. A keyed digest, so it cannot confirm a guess of the text | Nothing | ST12 |
| Would goroutines help? | Independent waits that run one after another: sibling spans of one turn that do not overlap although neither needs the other's result | Spans for request, command, store operation, turn and model call. No span per SQL statement | ST12, query in ST15 |
| Is the database the cost? | Statements per turn, one statement repeated within a trace, slow statements, waits for the pool and for locks | `robotelos.store.*` spans, `robotelos.store.operation.duration`, `robotelos.store.lock.wait`, `db.client.connection.wait_time`. No pgx query tracing | ST12 |
| Is it CPU, memory or a lock? | Go runtime metrics; CPU and mutex profiles; profiles over the whole run | Runtime metrics "are not enabled yet" (`observability.md`, "What differs from the first proposal"). pprof on demand through `protocol/server/diag`, gateway only. Continuous profiling only of the gateway in the nonprod kind installation (`deploy/helm/README.md`, "Profiles"), not persisted; none elsewhere | ST12, ST14 |
| Which run was this? | A run id on the telemetry and a mark on the time axis | Nothing. `robotelos.run.id` is the engine's run, so the stress run needs another name | ST12, ST14 |
| Where do I look? | Dashboards, rules and provisioning as files | None. `deploy/dev/docker-compose.yaml:43` and `runtime/dataplane/gateway/telemetry_e2e_test.go:36` use `grafana/otel-lgtm:latest`, unpinned | ST14 |

Two rules of `observability.md` bind these additions. No content (principle 3): a statement span has no arguments, a model span
no prompt. Bounded metric attributes (principle 4): the run id is never a metric attribute. On a stack the run started it is a
resource attribute set at start (`OTEL_RESOURCE_ATTRIBUTES`, no code change); on a shared environment the run is found by its
window, its test accounts and the baggage member on the request spans (7.9). The loader tags request spans only, and only as a span attribute.

### 8.8 The loop of one run

1. **Mark.** The run id of the record goes onto the telemetry as above, and the runner writes a Grafana annotation at the start
   and the end with run id, suite, commit and target. The record keeps the window.
2. **Judge, without a model.** A committed set of queries with a tolerance each (latency per operation, error share, calls and
   tokens per turn, statements per turn, pool and lock wait, slopes of goroutines and heap, the share of a turn spent in waits
   that did not overlap) runs over the window after the run and is compared with the stored baseline of the same environment
   (8.3, 7.9). The verdict keeps the plan's words: `PASS`; `FAIL` for a regression beyond tolerance or a missed objective;
   `INCOMPLETE` when a query returned no data, because a missing signal is not a pass; `TECHNICAL_ERROR` when the backend could
   not be asked. The judging is by queries over the run's window and not by live alerts: an alert compares with a fixed threshold
   at wall-clock time and pages someone, a run needs "this window against that baseline" and must be repeatable afterwards.
3. **Investigate, only a regression.** An AI agent with `mcp-grafana` and a read-only service account gets the record, the failed
   queries with both values, the window and the commits since the baseline, and may query metrics, logs, traces and profiles
   within a budget of time and queries. A run that passed starts no investigation and costs nothing.
4. **Report.** `report.md` gains a section "Findings". A finding has what moved (the numbers against the baseline), the evidence
   (links to traces and panels for the window), a suspected cause that says how sure it is, a proposed change, and the check
   that would have caught it. A finding without evidence is dropped. Without step 3 the section still lists what moved and the
   links; that is ST15 (the numbers in ST15a, the links in ST15b).
5. **Decide.** A developer accepts, rejects or files the finding. A fix lands with a threshold in `stress/objectives.json`, a
   count gate or a call budget in a scenario test, so the same regression fails without any of this next time
   (`measurement-design.md`: lower the ceiling in the same commit).

**A data-protection decision goes with step 3.** It sends telemetry to a model provider: metric names and values, span names
and attributes, the ids of accounts and conversations, log lines. Our model spans record no content (the comment in
`models/telemetry.go`; principle 3), but the log lines were not read one by one for this plan. Decision 10 asks where this is
allowed. Steps 1, 2, 4 and 5 do not depend on it.

### 8.9 Grafana: what is local, what is Cloud, and the licences

External facts, researched on 2026-11-26 and handed to this plan; I did not open the pages. They may change.

| Fact | Source |
|---|---|
| Assistant Investigations is a Grafana Cloud feature | https://grafana.com/whats-new/2026-07-29-assistant-investigations-is-now-generally-available-in-grafana-cloud/ |
| Grafana Assistant on a self-managed Grafana (13.1 or later) needs a Cloud stack, sends prompts and query context there, and has no Investigations | https://grafana.com/docs/grafana-cloud/platform/grafana-assistant/get-started/self-managed/ |
| A local Grafana stack offers provisioning of dashboards and alert rules from files, annotations, exemplars, TraceQL metrics and Pyroscope; going from a trace to a profile needs extra setup | Grafana documentation |
| `mcp-grafana` is Apache-2.0, works against a local Grafana (9 or later) with a service account token, has tools for Prometheus, Loki, Tempo and Pyroscope; its Sift tools were removed in v2.0.0 | https://github.com/grafana/mcp-grafana |
| The OpenTelemetry conventions for generative AI are still in status "Development" | https://github.com/open-telemetry/semantic-conventions-genai |
| Grafana, Tempo, Loki, Pyroscope and k6 are AGPLv3 | https://grafana.com/licensing/ |

What follows for the plan:

- Step 3 of the loop does not use Grafana's own assistant: locally it has no Investigations and would send data to a Cloud stack.
  It uses an agent of our choice with `mcp-grafana`, which works against the local stack.
- The `gen_ai.*` names may change. They stay behind constants in one file, as the two that exist are.
- The AGPL tools run as separate programs in containers. They are never linked into Robotelos's code and are no Go dependency, so
  `scripts/dependency-licenses.ps1` does not see them. This is not legal advice: the use is to be checked against the project's
  licence rules (`AGENTS.md`, ADR 0008), and no dashboard or configuration file is copied from upstream without checking its
  licence.

## 9. Relation to the test and eval platform

### 9.1 What was found

| Piece | Where | Status |
|---|---|---|
| Scenario format (`evals.Spec`), criteria, verdict, simulated user (scripted only) | `runtime/internal/evalkit/evals` | On `main` |
| End-to-end runner over the protocol, 15 specs | `runtime/internal/evalkit/e2e`, `runtime/cmd/robotelos-e2e`, `runtime/internal/evalkit/e2e/testdata/specs` | On `main` |
| Evaluation kit for interpreter, planner and narrator against a model | `runtime/internal/evalkit`, `runtime/cmd/robotelos-eval` | On `main` |
| Report store (immutable reports by suite, profile and channel; memory and file) | `runtime/internal/evalkit/reportstore` | On `main`; used by `robotelos-e2e` only |
| Inspection of a conversation's runs (counts only) | `runtime/dataplane/inspect`, gateway route | On `main` |
| Personas and Mock Users: Control API (12 RPCs), CLI, MCP tools, pages | `test_fixtures.proto`, `cp/testfixtures`, `ui/app/workspace/[account]/tests` | On `main` |
| `Evaluation` as evidence for a promotion (`RecordEvaluation`) | `platform.proto` | On `main` |
| Test SDK and conformance suite for the protocol | `protocol/protocoltest`, `protocol/conformance` | On `main` (this is the "Test SDK" of `sdk-strategy.md`: an in-memory server for testing a client or an agent) |
| Voice chain with spec files | `voice/scripts/chain-e2e.sh`, `chain-specs`, `chain-specs-voice` | On `main` |
| **The platform proposal** | `docs/architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md` | Branch `feat/goal-agent-unified` only; proposal, owner decisions D1, D4, D6 taken |
| Verdict rule with `INCOMPLETE` (S1a); spec lint (B1); preflight (B2); effect bounds (B3); `runtime/internal/evalkit/e2ecli` (B4a); `robotelos test run` and `robotelos test lint` with exit codes 0 to 5 (B4b); the target states `environment` and `effects_mode` in the discovery document (B5a, B5b); build tag `devtools` (S2a); `robotelos test controls` with four wrong-on-purpose agents (S2b) | `runtime/cmd/robotelos/testcmds.go`, `runtime/internal/evalkit/e2ecli`, `runtime/internal/controlagents`, `protocol/discovery.go`, `internal/architecture/release_test.go` | Built on that branch (82 commits ahead of `main`); not on `main` |
| Job directory, resume, regrade, diff, HTML report (S3); personas as files (S4); upload and result pages with `test_jobs`, `test_trials`, `test_scores`, `test_artifacts` (S5); provider faults and `robotelos test oracle` (S6); stored definitions, workers, judges, schedules (S7 to S11) | the proposal, sections 11, 12 and 16 | **Proposed only.** No table, API or page for test results exists on any branch I read |

So the extensions the owner mentions are: the CLI (`robotelos test run`, `lint`, `controls`), the data plane (the discovery statement,
two gateway settings, the inspection) and, on `main`, the control plane (Personas and Mock Users). A stored test run does not
exist yet.

### 9.2 What the stress suite shares with it

| Shared | How |
|---|---|
| Verdict words and exit codes | Same vocabulary in the run record (8.2) |
| Safety rules | Unknown is production; no faults on a shared environment; the oracle only on a local database; tokens by environment variable name |
| The directory as the contract and the outbox | `stress-runs/<run_id>/` now; uploaded as it is later |
| The environment statement of a target and the guard | The runner reads `environment` and `effects_mode` once B5a is on `main`; the guard of 7.6 is the eval guard (`verifyTarget`) with kinds and caps added |
| The way a target and its credentials are named | A context of `~/.robotelos/config` and the name of a variable for each token, as `--token-env` does (7.5) |
| Thresholds and stored results per environment | Objectives and baselines keyed by environment, as the eval budgets file and its report key are (7.7, 7.9) |
| Runners | The same rules (dials out only, no database, no cluster permissions); later its workers and schedules instead of a timer (7.7) |
| The engine oracle as a library | One extraction, used by the Go tests, by the stress suite and by `robotelos test oracle` |
| Sandbox providers and the effect count per conversation | For ST7 |
| The CLI as the front door | `robotelos test stress` and `robotelos test oracle` under the tag `devtools`, after the branch is merged; no new binary (owner decision D4 there) |
| Result store and pages | The target state of 8.4 |
| Personas and Mock Users | As data for a load mix that speaks through a goal agent, later; not needed for ST1 to ST6 |

### 9.3 What stays separate

- **The generators.** A scenario of the eval platform is a conversation judged by criteria, run k times. A load scenario is a rate
  and a shape, judged by percentiles and an oracle. `protocol/loadtest` stays the load tool; `evals.Spec` is not stretched to carry
  rates.
- **The grading.** Load has no judge and no simulated user. The oracle rules are deterministic SQL.
- **Trial semantics.** A trial attempt is never repeated blindly there. A load case is repeated six times on purpose, for the
  statistics.

### 9.4 What the stress suite must not depend on while that work is unfinished

- No import of `runtime/internal/evalkit/e2ecli`, `controlagents` or anything else that exists only on the branch.
- No `robotelos test` verb in ST1 to ST6: make targets, `go test` and `robotelos-load` are the front door until the merge.
- No table, migration, proto or page for results.
- No use of the discovery statement before it is on `main`; until then the loopback rule of 7.3. ST10 is the first slice that
  needs it, and it needs those two files only (`protocol/discovery.go`, the gateway settings), not the rest of the branch.
- No job directory contract, upload, stored target, worker, schedule or machine token: all proposed there and none built. A
  remote stress run works with a file, variables and a timer until they are.
- No model in the loop by default: a stress run uses the mock agent or a scripted one, so it costs nothing and is
  deterministic. A run against a real model (`robotelos-load --agent NAME` against a server that hosts that agent) is allowed
  only as a case of its own: its baseline is its own file in an `<agent>` directory, and it is never compared with a baseline
  of the mock. Each run record names its agent (`load.agent`, 8.2). The production class rule of 7.6 ("No model in the loop
  anywhere") is unchanged.

The seam, if the platform changes shape: the run directory and `robotelos.stressrun/1`. Whatever stores results later reads that.

## 10. Delivery plan

Sizes: S is up to a day, M two to four days, L one to two weeks. Each slice is test first (the named test is seen red), ends with
`make check`, and gets the separate review pass that the repository's workflow asks for. The prefix is ST because S, B, M, F, Q and
P are taken by other plans.

| Slice | Content | Size | Needs |
|---|---|---|---|
| **ST1** | Fuzz hygiene: every target in a make target, one `FUZZTIME`, committed inputs, the registry test | S | nothing |
| **ST2** | Gateway and parser fuzz: `FuzzGatewayREST`, the widened mutation test, lane, JWT, SSE, codec, discovery | M | ST1 |
| **ST3** | Race, isolation, paging, body limit, and the control oracle as a package | M | nothing |
| **ST4** | The run record and `report.md`; the control plane load and soak over REST with two accounts, writing it | M | ST3 (oracle) |
| **ST5** | Capacity profile of the Control API with Vegeta and `ghz` on the Linux host; first baseline and objectives | M | ST4; the host; decision 3 |
| **ST6** | Data plane: five scenarios, the soak driver with faults, the journal oracle, the baseline run (M5) | L | ST4; the host for the numbers |
| **ST7** | Engine under load: kill and restart with `UNKNOWN` accounting; cancel storm | M | ST6; the eval branch on `main`; decision 5 |
| **ST8** | Scheduled runs on the host, retention of run directories, the nightly summary | S | ST4; the host |
| **ST9** | Upload to the platform's result store and its pages | M | eval slices S3 and S5 |
| **ST10** | The target, the policy and the guard; `robotelos-load` against a local or a remote gateway through them | M | ST4 (record); the discovery statement on `main` (eval slice B5a); decision 7 |
| **ST11** | The Control API and the oracle against an environment: the control plane states its class, the load mixes run on a target, API mode of the oracle, accounts and cleanup, the first runs against dev | L | ST3, ST4, ST10; decisions 8 and 9 |
| **ST12** | Signals: token counts, calls and tokens per turn, a request digest, a span per SQL statement, Go runtime metrics, the run id | M | nothing |
| **ST13** | A fake model server as a program; the agent load scenario; a model-call budget per scenario path | M | ST12; ST4 for the record |
| **ST14** | A pinned local Grafana stack with dashboards, rules and provisioning as files; run annotations | S to M | ST12 |
| **ST15** | Judging a run by fixed queries against the baseline of its environment; findings in `report.md`, without AI | M | ST4, ST12, ST14 |
| **ST16** | The AI investigation of a regression through `mcp-grafana` | M | ST15; decision 10 |

The five loop slices were handed to this plan as L1 to L5. They are numbered ST12 to ST16 here because L1 to L4 are already the
levels of evidence in `measurement-design.md`. They add no second report and no second verdict: ST14 takes over the dashboard
item that ST6b had, and ST15 extends the record and `report.md` of ST4 and the comparison of 8.5.

### Checklist and status

Updated 2026-11-26. A box is ticked when the change is merged into `main`; an open pull request is not done. Update this list in
the pull request that delivers an item.

- [ ] **ST1** fuzz hygiene: open, [PR #72](https://github.com/robotelos/robotelos/pull/72)
- [ ] **ST2** gateway and parser fuzz
  - [ ] ST2a `FuzzGatewayREST`, route table, 405 and trailing-body fixes: open, [PR #73](https://github.com/robotelos/robotelos/pull/73), on #72
  - [ ] ST2b protocol parser fuzz (lane, SSE, gRPC binding, JWT, discovery)
  - [ ] ST2c mutation test for every service that takes a body
- [ ] **ST3** race, isolation and the control oracle
  - [ ] ST3a oracle package and wider race list: open, [PR #74](https://github.com/robotelos/robotelos/pull/74)
  - [ ] ST3b lock race, deploy/rollback/revoke race, paging walk, retried create
  - [ ] ST3c tenant isolation over every RPC
  - [ ] ST3d REST body limit and read deadline
- [ ] **ST4** run record and control plane load over REST
- [ ] **ST5** capacity profile (waits for the Linux host)
- [ ] **ST6** data plane load and soak (numbers wait for the Linux host)
- [ ] **ST7** engine under load (waits for the eval branch)
- [ ] **ST8** scheduled runs (waits for the Linux host)
- [ ] **ST9** upload and result pages (waits for the eval platform)
- [ ] **ST10** target, policy and guard (waits for the discovery statement on `main`)
- [ ] **ST11** Control API and oracle against an environment
- [ ] **ST12** signals (next after the open pull requests)
- [ ] **ST13** fake model server and agent load
- [ ] **ST14** pinned Grafana stack and dashboards as files
- [ ] **ST15** judging a run and reporting findings: ST15a (the pure judge), ST15b1 (run record), b2 (`--judge`) and b3 (3a accepting a baseline, 3b confirming a slow timing, 3c Grafana links and the devtools store delay, with a count limit of baseline max plus spread and `limit` as a number in the run record) are merged. Open: the acceptance run of 3c. The slowed build gives FAIL with a trace link; six unchanged runs giving PASS were not repeated since the count rule (the series before it gave 20 PASS and 4 FAIL, the FAILs in `reconnect-followers-2` counts and in two timings of `many-conversations-2` and `idle-connections-3`, the latter two unexplained)
- [ ] **ST16** AI investigation

Outside the slices:

- [ ] Soak test: excuse failures only between a fault and its recovery plus a grace (branch `fix/soak-failure-window`, on #74)
- [ ] Follow-up: a limit on excused failures per kind of fault, and a tighter recovery limit than 10 s
- [ ] Follow-up: the gateway fuzz probe should check which RPC a route reaches
- [ ] Follow-up: an `Allow` header on 405 answers
- [ ] Follow-up: the load throughput floor (100 calls/s) is tight on the Windows developer machine

### ST1. Fuzz hygiene (S)

- **Content.** One list of all 35 targets with their module and tags; `make test-fuzz-short` (every target for `FUZZTIME`, default
  10 s) and `make test-fuzz-long` (default 5 min); `test-fuzz-control` and `fuzz` stay as subsets. One `FUZZTIME` definition. A
  small committed input set per target, taken from a first long run (at most 50 files per target). A `REUSE.toml` rule for
  `**/testdata/fuzz/**`.
- **First failing test.** `TestEveryFuzzTargetIsInAMakeTarget` in `internal/architecture`: red with six names.
- **Accepted when.** The test is green; `make test-fuzz-short` runs 35 targets and exits 0; a deliberately broken validator makes
  its target fail and leaves an input under `testdata/fuzz`; `go test ./...` replays the committed inputs.
- **Verify.** `go test ./internal/architecture -run TestEveryFuzzTargetIsInAMakeTarget -count=1`; `make test-fuzz-short`;
  `pwsh scripts/license-headers.ps1`; `reuse lint` if installed; `make check`.
- **Not in it.** Any new target.

### ST2. Gateway and parser fuzz (M)

- **Content.** The targets of section 6 A. `FuzzGatewayREST` first, without a database, so its seeds run in every `go test`.
- **First failing tests.** `TestTheRESTRouteTableHasEveryHTTPRule` (red until the table is derived from the descriptors). Each new
  target is shown to work by a mutation: remove the check it guards (the UTF-8 refusal, the lane's size limit, the signature
  check) and see the target fail.
- **Accepted when.** Each target runs five minutes without a crasher, or its crashers are fixed and committed; the mutation test
  covers every service that takes a body.
- **Verify.** `make test-fuzz-short`; `go test -tags=integration -count=1 ./runtime/controlplane/platformapi`;
  `make check`.
- **Not in it.** Fixes larger than the crasher at hand; they become issues.

### ST3. Race, isolation and the control oracle (M)

- **Content.** The tests of section 6 B except the two-process one. The package list of `test-race-control` grows by `deploy`,
  `reconcile`, `fleetsync`, `accounts`, `channels`, `testfixtures`, `voicecatalog`, `platformadmin`, `fleets` and `selector`. The
  rules `CP-*` move out of the two load tests into one package under `platformtest` that both call.
- **First failing tests.** `TestTheControlOracleNamesEveryCorruption` (one corruption per rule; red until the rule exists).
  `TestABodyAboveTheLimitIsRefusedBeforeItIsRead` (expected red against today's gateway). `TestTheRPCTableOfTheIsolationTestIsComplete`.
- **Accepted when.** The four property tests pass 20 times in a row under `-race`; each was seen failing against a deliberate
  break (the lock check removed, an account predicate removed, the page token compared by count); the two load tests use the oracle
  package and still pass.
- **Verify.** `make test-race-control COUNT=20`; `ROBOTELOS_LOAD=1 make test-load`; `make check`.
- **Not in it.** Load through REST; any result file.

### ST4. The run record and control plane load over REST (M)

- **Content.** The record types, the writer, `report.md` (8.2, 8.3). The five existing load and soak tests write a run directory
  when `ROBOTELOS_STRESS_OUT` names one, and keep logging otherwise. `TestLoadControlAPIOverREST`. The soak takes its length in
  minutes or hours, records series per window, and judges slopes. `TestTwoAPIServersAndTwoReconcilersOnOneDatabaseKeepEveryRule`.
- **First failing tests.** The golden file of the writer; `TestARunWithAFailedRuleIsFAILAndExitsOne`;
  `TestAnAnswerWithAnotherAccountsMarkerFailsTheRun` (with a deliberately shared row).
- **Accepted when.** `ROBOTELOS_LOAD=1 ROBOTELOS_STRESS_OUT=stress-runs make test-load` leaves one directory per test with a record, a
  report and benchmark lines that `benchstat` reads; the REST run passes with two accounts; a ten-minute soak leaves series and a
  verdict.
- **Verify.** `go test ./protocol/loadtest -count=1`; the command above; `ROBOTELOS_SOAK=1 ROBOTELOS_SOAK_SECONDS=600 make test-soak`;
  `make check`.
- **Not in it.** Vegeta; objectives beyond the ceilings already in the tests.

### ST5. Capacity profile of the Control API (M)

- **Content.** The row CP of `measurement-design.md`: a seeded targets generator, the Vegeta and `ghz` calls, the conversion of
  their reports to benchmark lines, the record. A diagnostics listener for the control plane like the gateway's
  (`protocol/server/diag`), off by default, so a regression can be profiled. Six runs per case; the first baseline and
  `stress/objectives.json`.
- **First failing tests.** The converter against a recorded Vegeta report (golden file); the targets generator gives the same file
  for the same seed and never the same write body twice.
- **Accepted when.** One command on the host produces a run directory for `cp-rest` and for `cp-grpc`, with the knee per class of
  endpoint; the numbers are in `benchmarks.md` with the environment; the baseline lines are committed.
- **Verify.** The Go tests of the generator and converter; the run on the host, reported with its directory.
- **Not in it.** Streaming endpoints (none exist in the Control API; fleet watch is measured by the existing fleet load test).

### ST6. Data plane load and soak (L)

Three parts, each its own change.

- **ST6a, scenarios (M).** `slow-consumer-mix` and `token-churn` as designed; `retry-storm`, `flood-vs-quiet`, `churn`. Each runs
  against the in-process server in `go test`, as `fanout` does, and gates on correctness only. First failing tests per scenario:
  injected loss, a duplicate, a starved quiet principal and a feed that is not removed must each fail the run.
- **ST6b, the soak driver (M).** `TestSoakGatewayUnderFaults` (tag `integration`, opt-in by environment variable, like the control
  plane soak). The journal rules as SQL beside `faulttest.CheckJournal`; each tested by a corruption. A running soak is watched
  on the stack of ST14. Accepted when a ten-minute run on a developer machine with three faults ends with a
  clean oracle and a record, and a deliberately leaked goroutine per reconnect turns the verdict to `FAIL`.
- **ST6c, the host runs (S once the host exists).** The M5 baseline of `benchmarks.md` for `ws`, `grpc` and `sse`; a two-hour soak;
  objectives for the data plane.
- **Verify.** `go test ./protocol/... -count=1`; `go test -tags=integration -run TestSoakGatewayUnderFaults ...` with its
  variable; `make test-faults`; `make check`; the host runs reported with their directories.
- **Not in it.** The lane as a load binding; voice; the engine.

### ST7. Engine under load (M)

- **Content.** `TestEngineKilledUnderLoadAccountsForEveryEffect`; the cancel storm if a way to cancel without a model exists by
  then. Needs the engine oracle as a library and the sandbox providers, both of which the eval branch changes.
- **Accepted when.** 200 runs in flight, five kills: every run is completed or paused with a reason, no provider key has two
  effects, the oracle is clean, 20 repeats.
- **Until then.** The single-run engine fault tests of `make test-faults` are the cover; the gap is stated in the matrix.

### ST8. Scheduled runs (S)

- **Content.** Two make targets (`stress-nightly`, `stress-weekly`) that run the suites in order and write one summary line per run
  to `stress-runs/index.md`; a timer unit for the host; run directories older than 30 days removed except those of a failure. A
  workflow file with the same two targets, ready for when Actions works.
- **Accepted when.** Three nights in a row leave three summaries; a deliberately failing suite makes the target exit non-zero and
  is the first line of the summary.

### ST9. Viewing in the platform (M, later)

- **Content.** Upload of a run directory as a job; a stress job on the jobs list, its record on the job page, compare of two runs.
- **Needs.** The eval slices S3 (job directory) and S5 (upload and pages), and decision 1.

### ST10. The target, the guard, and `robotelos-load` against an environment (M)

The smallest slice that makes one existing tool run locally and remotely on the same path.

- **Already built by ST15b1:** `--target`, `--targets` and a loader of the target file in `protocol/` (no `cliconfig` context).
  Still open here: the discovery check, the guard, the policy, principals, caps, the stop rules and the `canary` and `readonly`
  suites.
- **Content.** The target struct and the loader of the target file over a `cliconfig` context (7.5). `stress/policy.json` and the
  guard as a pure function (7.6). `robotelos-load --target NAME` in place of `--url` and `ROBOTELOS_LOAD_TOKEN`; without `--target` it
  starts a server on loopback as today. Caps enforced by the schedule and a wall-clock deadline. The stop rules. A `canary` and a
  `readonly` suite next to `smoke` and `baseline`. The record fields `target`, `runner`, `caps`.
- **First failing tests.** `TestATargetThatStatesNothingIsProduction`. `TestAKindAboveTheClassIsRefusedBeforeAnyCommandIsSent`
  (a fake gateway counts what reaches it: nothing). `TestTheFileAndTheTargetMustAgreeOnTheEnvironment`.
  `TestTheRateNeverPassesTheCapWhateverTheFlagsSay` (virtual clock). `TestARevokedTokenStopsTheRunAndIsNotRetried`.
- **Accepted when.** One command runs the `smoke` suite against `robotelos dev up` through the target path. The same command against
  a second local gateway started with `ROBOTELOS_GATEWAY_ENVIRONMENT=stg` runs with the non-production caps applied and written in
  the record. Against one that states `prod`, or nothing, only `readonly` runs (and `canary` if decision 7 allows it); every other
  suite exits 2 with the rule. No real dev or stg is needed to accept the slice.
- **Verify.** `go test ./protocol/... -count=1`; the three commands above; `make check`.
- **Not in it.** The Control API; account creation; the oracle in API mode beyond what `robotelos-load` already checks on the client
  side (`DP-J1`, `DP-F1`); any upload.

### ST11. The Control API and the oracle against an environment (L)

Two parts, each its own change.

- **ST11a (M).** The control plane states its class: an additive, unauthenticated statement like the gateway's, set by
  configuration (decision 9). The control plane load mixes take their clients from the target instead of `stack.New`. Accounts
  per run, the cleanup step, leftovers and the quarantine. The oracle's API access for `CP-G1`, `CP-G2`, `CP-A1`, the part of
  `CP-V1` that has version lists, the deploy convergence check, and the journal rules. First failing tests:
  `TestTheSameMixPassesOnAStartedStackThroughTheAPIAccess` (both accesses must agree on a clean and on a corrupted database);
  `TestALeftoverMakesTheRunIncompleteAndQuarantinesTheTarget`; `TestNoDeployIsSentToAProductionClassTarget`.
- **ST11b (M, needs a dev environment and its test identities).** The read-only smoke and the isolation probe for the production
  class. The runner recipe: the compiled test binaries, `robotelos-load`, the target file, the variables. Timer entries for dev and
  stg. The first run against dev, reported with its run directory; then the first baseline per environment.
- **Accepted when.** `ROBOTELOS_STRESS_TARGET=dev` runs the REST load mix within caps, ends with a clean API-mode oracle and an
  empty leftover list, and the record names the environment, the runner and the caps. Unset, the same binary starts its own stack
  and passes with the SQL-mode oracle.
- **Not in it.** Faults of any kind against a remote target; capacity runs without a reserved window; workers, stored targets
  and schedules of the eval platform.

### ST12. Signals (M)

- **Content.** Token counts read from the provider's answer: `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` on the
  model span and a token counter by role, provider and direction. Model calls and tokens per turn, recorded when a turn ends. A
  keyed digest of the request on the model span. A span per SQL statement under the store span, with the statement and without
  its arguments, as a `pgx.QueryTracer` of our own. Go runtime metrics switched on. A resource attribute for the stress run on a
  stack the run starts. The catalog in `observability.md` is updated in the same change.
- **First failing tests.** `TestAModelCallRecordsItsTokensAndNeverItsContent` (beside `models/telemetry_test.go`).
  `TestATurnRecordsItsModelCallsAndTokens`. `TestAStatementIsASpanWithoutItsArguments`.
  `TestTwoEqualRequestsShareADigestThatDoesNotGiveTheTextAway`. The list of expected names in `TestTelemetryReachesGrafana`
  (`telemetry_e2e_test.go:196-199`) grows by the runtime and token metrics and is red first.
- **Accepted when.** One turn through the goal path with a scripted model shows, in the backend, its tokens, its calls per turn,
  statement spans under the store spans and the goroutine count; `make test-telemetry` passes; no attribute holds content.
- **Not in it.** Dashboards; continuous profiling; any change of what a span may contain.

### ST13. A fake model server and agent load (M)

- **Content.** A program beside `runtime/cmd/mcpmock` that speaks what the model client speaks (the Ollama shape first, the
  Azure shape second) with a seeded latency distribution, token counts in its answers, a share of throttled, failed and timed-out
  calls, and a rate limit. Its scripted answers are those of `modelstest`, moved to where a program can use them. A scenario
  `agent-turns`: conversations with the goal agent at a set rate, turn latency from the intended time, calls and tokens per
  turn, and what a throttled model does to the turn queue. A stated call budget for every scenario path.
- **First failing tests.** `TestTheFakeModelAnswersAfterItsSetLatencyAndStatesItsTokens` (virtual clock).
  `TestAThrottledModelSlowsTurnsAndLosesNone`. `TestEveryScenarioPathStatesItsModelCallBudget`.
- **Accepted when.** Fifty conversations at once against a fake model that takes two seconds end with every turn answered and a
  record that shows calls and tokens per turn; a second narrator call added on purpose fails the budget test.
- **Open.** How much of the goal agent path a load scenario can use on `main` (it runs in `goal_path_integration_test.go`), and
  whether the program sits behind the tag `devtools`, which follows the eval decision D4.
- **Not in it.** A real model. The periodic real-model run is a schedule entry of ST8 over the eval kit, within decision 11.

### ST14. A pinned Grafana stack with dashboards as files (S to M)

- **Content.** A pinned image in `deploy/dev/docker-compose.yaml` and in the telemetry test. Provisioning files for data
  sources, dashboards (delivery, store and database, model calls and tokens, runtime) and the rules of a soak's live view. A make
  target that starts the stack. The runner's annotations. Pyroscope only if profiles over a whole run are wanted; it is not
  needed for the judgement of ST15.
- **First failing test.** `TestEveryDashboardQueriesOnlyMetricsOfTheCatalog`: it reads each dashboard file, takes the metric names
  out of its queries and requires each in the list the telemetry test checks. A second test refuses the tag `latest`.
- **Accepted when.** After a smoke load every panel has data and the run's annotation is on the time axis. That is looked at by a
  person and reported as such.

### ST15. Judging a run by fixed queries (M)

Split in two. ST15 is done when both are; ST15a alone judges nothing in a real run.

**ST15a: the pure judge** (no network, no model; `protocol/loadtest/judge.go`, `stress/queries.json`). Decisions:

- No operating system or machine changes a verdict. A missed objective is `FAIL` everywhere; `Objectives.Enforced` is removed.
  The schema stays `robotelos.stressrun/1` and older records still decode.
- A query has a name, an expression, a kind (`timing` or `count`), a non-empty list of suites and, for a timing, a tolerance of
  zero or more. A count may omit the tolerance, and one it states is ignored. The file states `export_interval_ns`. The run
  window is written `$__range` in an expression; ST15b2 substitutes it.
- A query whose suites do not list the run's suite is `NOT_APPLICABLE`: not judged, and no `INCOMPLETE`.
- The baseline key is the environment name only (8.3; since ST15b1 the expected environment comes first). Without one and with a class other than `started` the run
  is `INCOMPLETE`. Different keys are not compared.
- A baseline holds, per query and label set, median, min, max and n, and per query the hash (SHA-256 of kind and expression) and
  the commit. The commit is informational and blocks nothing; another hash is not compared (`INCOMPLETE`).
- `INCOMPLETE`: no baseline, n below 6, no data (empty, NaN, Inf), a series of the baseline missing from the run or the reverse.
- A timing fails only above max times (1 + tolerance). A count fails above max + (max - min); below min it passes and is
  noted as an improvement. A regression is `FAIL` in every environment.
  - Why: some counts vary between unchanged runs (baseline 139..144, unchanged runs gave 146 and 148). A constant count
    (min = max) stays strict.
  - Trade-off: in a count that varies in the baseline, a small extra consumption or a few extra faults go unnoticed
    (baseline 0..3: a run with 6 passes).
- A backend that cannot be reached, or any query error, is `TECHNICAL_ERROR`; `FAIL` still wins.
- Judging before the end of the run plus one export interval is refused with the time to retry, and records no verdict.
- The record holds one result per query and label set; `report.md` derives "Findings" from them. The judge itself gives numbers
  only; the links are added after it (b3, part 3c).
- Tests: `protocol/loadtest/judge_test.go` against recorded Prometheus answers, `runtime/internal/dashboards/queries_test.go`.
- Known gaps: the tolerances are first guesses. The queries were run against a local stack with ST15b2 before
  `claim_turn` was excluded from `store-operations`; the changed expression has not been run against a Prometheus. The suites
  they list are those of `robotelos-load` (records since ST15b1); no query lists a `cp-*` suite.

**ST15b: asking and accepting** (open), in three steps:

- **b1: records and targets** (built, review pending). `robotelos-load` writes a run record for a single run with `--out` and for
  each case of a suite, exits with the code of the record, takes `--target` and `--environment`, and does not send a token in
  plain text to another host. The baseline key is the expected environment, else the stated one, else `local` for a started
  stack; expected and stated that differ are not compared. Usage: `benchmarks.md`, "Records, targets and exit codes".
- **b2: fetch and judge** (built): `robotelos-load --judge` asks the queries of `stress/queries.json` of Prometheus through
  Grafana's datasource proxy (`protocol/loadtest/promql.go`), compares with the baseline and writes the findings. Decisions:
  - A single run and each case of a suite are timed alike: warm-up (the scenario at a small size), quiet 2E, S, load,
    W = S + max(measured, 60 s), quiet until T = W + E. The queries are asked at T over R = ceil(W - S + 2E) seconds;
    `run.json` holds S, W, T and R under `window`. E (`export_interval_ns`) is 15 s: a 5 s export of the server plus a
    margin for ingest. All records are judged after the last T and written once.
  - A count is `max_over_time - min_over_time` over R, not `increase()`; a counter reset in the range gives no data.
  - The count `store-operations` excludes `claim_turn`: it is the idle poll of a worker, so its count grows with elapsed
    time, not with load. Successful claims are dropped too, because `claim_turn` reports `ok` for an empty and for a
    successful poll (labelling empty claims is a possible later change). The p99 timing `store-operation-p99` is unchanged:
    it measures how long an operation takes, not how often it runs, and still covers `claim_turn`.
  - A query lists `except_scenarios` (delivery lag with `idle`), checked against the scenario names and not part of the hash.
  - A single run is judged as suite and case `<scenario>`: `stress/baselines/<env>/<scenario>/<scenario>.json`. In general
    the baseline is `stress/baselines/<env>/<suite>[/<agent>]/<case>.json`; the `<agent>` directory is there only for an
    agent other than `mock` (issue 321), so the files of the mock keep their place. The agent is part of the load: a run of
    one agent is not compared with the baseline of another (`INCOMPLETE`).
  - A judged run only reads baselines (3a writes them). A cancel marks every record not yet judged as cancelled.
  - Local stack and usage: `benchmarks.md`, "Judging a run".
  - Known gaps: a server restart under OTLP starts new series (another `instance`), which `resets()` does not see, so
    the counts of that window are too low and can pass. The target must serve nobody else during the run, and its clock
    must agree with the runner's. A timing series without an observation in the window has no number (`INCOMPLETE`).
- **b3, part 3a: accepting a baseline** (built, review pending): `robotelos-load --accept-baseline DIR...`, a developer tool with
  no MCP or UI counterpart. Decisions:
  - `run.json` states `load` (scenario, scenario parameters, warm-up, runs, transport) and each query result the `hash` of the
    unfilled query; both are optional, the schema stays `robotelos.stressrun/1`. The warm-up is 0 for `idle` and `reconnect`,
    which send none, and is not in `params`, which name the benchmark lines.
  - A baseline states its load. Another load, or none, is not compared (`INCOMPLETE`).
  - At least six records per environment, suite and case; one refusal writes nothing. The list of refusals and how to replace
    a baseline after an intended regression: `benchmarks.md`, "Judging a run". No committed baseline exists yet.
  - A record without a commit is refused (a plain `go run` records none); `judged-stack.ps1` prints `go run -buildvcs=true`.
  - Paths that differ only in case are refused before anything is written. All baselines are written to temporary files
    before the first is renamed; a failed rename names which were replaced and which were not.
  - Known gaps: the commit identifies the load generator only (`Target.Build` is `unknown`, the server's tree is not
    checked). Duplicate rows of one query and series in a hand-edited record are not refused. There is no atomicity across
    several baseline files. A series that the old baseline has and a run lacks blocks until the old file is deleted. The
    stored verdict is not read; the fields it comes from are. The records are trusted as files: nothing signs them. Not tried
    with records of a real stack and Prometheus.
- **b3, part 3b: confirmation** (built, review pending): with `--judge`, a timing above its limit is confirmed by running the
  whole case twice more. Developer tool, no MCP or UI counterpart. Decisions:
  - FAIL only when the median of the three values is above the limit of the first judgement; else PASS, "above the limit once,
    not confirmed". Counts are never confirmed. Order: judge all, confirm, close the target, write each record once.
  - A missing value is INCOMPLETE, a query error or unreachable Grafana a technical error. A repetition that fails or is
    cancelled, or a suite that ended early, ends all confirmations; what is unconfirmed is NOT_JUDGED, never FAIL.
  - A repetition is held to the same metric, objective, generator, error and cancel rules as the first run.
  - Accepting takes a record with an unconfirmed (PASS) timing, with its first value only, and prints a note.
  - Each slow case adds at least 2 x 105 s. Rules and record fields: `benchmarks.md`, "Judging a run".
  - Known gaps: not tried against a real stack and Prometheus. The report of a suite (`report.md` beside its cases) does not
    mention repetitions.
- **b3, part 3c: links and acceptance** (code built, review pending; the "Accepted when" below has not been run). Developer
  tool, no MCP or UI counterpart.
  - Each finding (FAIL or NOT_JUDGED) gets an Explore link for the window of the first run; a series of a query with a `trace`
    block also two Tempo searches for `robotelos.store.<operation>`: one under the request spans that carry the run id
    (`{ span.robotelos.load.run.id = "<id>" } >> { name = "robotelos.store.<operation>" ... }`, only with a valid run id) and the
    time-window search. Links change no verdict. Limits: the store spans of a turn are in a trace of their own, linked to the request span (issue 126), so the run-id search does not find them. The judge's own warm-up (before the measured window) is not tagged; the warm-up events a scenario sends itself are tagged with the id of the case. The link text is tested, the search result is not verified: whether Tempo accepts the `>>` operator with an unquoted dotted attribute name has not been checked on a live stack.
  - `scripts/judged-stack.ps1 -StoreDelay "update=250ms"` runs a `devtools` build whose store operation waits inside the
    measured operation. Rules and how to run it: `benchmarks.md`, "Judging a run".
  - Known gaps: the links were not opened in a real Grafana. Only the gateway role reads the delay, not the engine. A record
    does not say that its server was slowed.

- **Smoke send intervals** are 100 ms for `fanout-followers-2` and `many-conversations-2`. The generator sends one command at
  a time, so the interval must be longer than one send; at 2 and 3 ms every local run was not usable. The benchmark names
  of both cases changed with the parameter, so older results do not compare.
- **Usability limit** is 5 ms of schedule lag for all environments, transports and suites (before: 1 ms, close to normal
  timer jitter). Indicative figures (one Windows development machine, single runs, 100 ms send interval, raw records not
  kept in the repository): quiet machine, 3 of 80 paced runs above 1 ms (max 1.37 ms, median 0.67 ms); with other builds
  and tests running, 9 of 40 fanout runs above 1 ms, 7 of them above 5 ms. Records judged under the 1 ms limit keep their
  recorded verdict (not judged again; rerun them). 5 ms is half of the default `--interval` of 10 ms and a full interval in
  the documented 5 ms runs, so at such rates "usable" is a weak claim.

- **Content of both.** The committed queries with their tolerances. A step after the run that asks the data sources through Grafana's
  proxy for the run's window (the telemetry test already reads Prometheus this way), compares with the baseline of the same
  environment, and writes the findings into the record and `report.md`. For a remote environment the read-only token of its
  Grafana comes from the runner's secrets (7.7).
- **First failing tests** (ST15a), against recorded answers: `TestARegressionBeyondToleranceIsFAILWithTheQueryAndBothValues`.
  `TestAQueryWithoutDataIsINCOMPLETE`. `TestRunsOfDifferentEnvironmentsAreNotCompared`.
- **Accepted when** (ST15b). A build with one store operation slowed on purpose gives `FAIL`, names that query and links a trace; the
  unchanged build run six times gives `PASS` six times, which shows the tolerances are not too tight.
- **Not in it.** Any model; live alerting; a trend page.

### ST16. The AI investigation (M)

- **Content.** The investigation step of 8.8: its inputs, its budget of time and queries, a pinned `mcp-grafana` with a read-only
  service account, the form of a finding with evidence required, and a dry run that prints what would be sent, for the
  data-protection review. It runs only after a `FAIL`.
- **First failing tests.** `TestAFindingWithoutEvidenceIsDropped`. `TestAPassingRunStartsNoInvestigation`.
  `TestNothingIsSentWhereTheEnvironmentForbidsIt`.
- **Accepted when.** For the regression seeded in ST15 the report names the slowed operation as the suspected cause, with a
  trace link, in three runs of three; for a clean run nothing is sent. Seeded regressions with a known cause stay as the
  controls of this step, as the wrong-on-purpose agents are for the eval specs.

### Recommended order, and why

1. **ST1** first: a day of work that closes a known hole and makes every later fuzz target count.
2. **ST3** next, before more fuzz: the risks it covers (another account's data, a lost update, an unbounded body) cost the most if
   they are real, and it needs neither the host nor the eval branch. It also produces the oracle that ST4 and ST6 end with.
3. **ST2** in parallel with ST3 if a second person or agent is free: fuzz shares nothing with the stress track but the make target.
4. **ST12** next after the three open pull requests, as the owner asked: without token counts and statement spans a load run can
   say that something got slower and not why. It needs nothing else and is useful without any load test. **ST14** follows it
   closely, small, so the new signals can be seen.
5. **ST4** before any capacity work: without the record, every later run is a log again.
6. **ST15** as soon as ST4, ST12 and ST14 exist: from then on every run ends with findings. **ST13** beside it, because the
   agent path is where the owner expects the gains.
7. **ST6a** next, because it runs everywhere and closes two gaps the agreed measurement design already names.
8. **ST5, ST6b, ST6c and ST8** when the Linux host exists. ST6b can be built and run short on a developer machine before that.
9. **ST10** as soon as the discovery statement is on `main`, and before the host runs if that comes first: the baseline run of
   ST6c then already goes through the target and the guard, and a remote gateway is only another target file.
10. **ST11** after ST3, ST4 and ST10: it is the first slice that touches a shared environment, so the oracle, the record and the
    guard must exist and have been used locally first. ST11b waits for the test identities (decision 8).
11. **ST16** after ST15 has run for a while and decision 10 is taken: the investigation is worth building once there are real
    regressions to try it on.
12. **ST7** and **ST9** follow the eval branch.

## 11. Risks and mitigations

| Risk | Mitigation |
|---|---|
| No Linux host: no time number is recorded in `benchmarks.md` | The parts that find data and concurrency defects (A, B, C1, E, short D) need no host. Judging does not depend on the machine or its operating system (8.5) |
| Actions stays blocked: nothing runs by itself | Make targets and a timer on the host; `make check` by discipline; the workflow file is ready |
| The eval branch (82 commits ahead) changes the `Makefile`, the CLI, the discovery document and the engine tests | ST1 to ST6 touch test files, new packages and the `Makefile` only; no CLI verb; Makefile edits are small and additive; the oracle extraction is agreed first (decision 5) |
| A stress test that fails now and then is ignored | 20 repeats before a test is trusted; counts and final state, not timings; quarantine with an issue; a mutation check for every test and every rule |
| The oracle reports false breaks after faults (a create that timed out may have committed) | Bounds instead of equality where the outcome is ambiguous, as `checkInvariants` already does; ambiguous outcomes are counted and shown |
| A fuzz target with a database is slow or unstable | The database-free target first; database targets roll back per input; long runs only on the host |
| The soak measures its own generator | Separate processes on the host; the record says whether the generator shared the process |
| The tests find real defects (body limit, missing read timeout, a race) in the middle of a slice | The test is the failing test of a fix that gets its own change; larger fixes become issues and the test is marked as a known failure with the issue number, never deleted |
| A run directory holds a token or a profile | The rules of 7.3 and the writer's test |
| Committed fuzz inputs and baselines grow the repository | Caps: 50 small files per target, one baseline per suite and environment |
| Vegeta and `ghz` are not installed, or their licence is not what is assumed | Pin the versions in the host recipe; record the licences when first used; C1 does not need them |
| The race detector is unavailable on the Windows machine | Run B in a Linux container or on the host; say so in the pull request instead of claiming a race-clean run |
| Substrate and cluster behaviour is assumed | Not part of this plan's claims; cluster faults stay with `make test-k8s-chaos` and are unverified for Substrate |
| **Remote runs.** Noisy neighbours: other traffic bends our numbers, and our load slows other people | Caps per class; capacity runs only in a reserved window; the automatic stop on error share and p99; a shared run is marked and never becomes a baseline |
| A misconfigured target states the wrong environment (production that says `dev`) | Two keys (the file's expectation and the statement); a remote Control API is production until it can state its class; the operator's file can pin an address to the production class whatever it states |
| Shared tenants: a test touches a real account | Only accounts the run created or fixed test accounts; the isolation test uses two test accounts; the oracle in API mode sees nothing else |
| Rate limits: the Conversation API limits each principal, so one test principal measures the limiter; the Control API has no rate limit that was found, so nothing but the runner protects it | Several test principals for a load mix, and `flood-vs-quiet` to test the limiter on purpose; the cap is enforced in the generator and cannot be raised by a flag |
| Cost and billing: model calls, test usage counted as customer usage, alerts that page someone | The mock agent only; test accounts excluded from billing by whatever marks them (no traffic class exists; to be decided with decision 8); runs announced or scheduled in a known window |
| Data protection | Synthetic content only; no scenario built from a real conversation; a record holds ids, counts and numbers, no message text; records of production hold host names and are not published |
| Leftovers in a shared environment; conversations that cannot be deleted | Cleanup as a judged step, quarantine and sweep (7.6); test accounts' conversations left to retention, which is to be checked in ST11 |
| Test tokens on a runner are a way in | Tokens of test users only, the least role each test needs, rotated; variables and files, never a flag, a record or the target file |
| The target's build is unknown remotely, so a number cannot be tied to a commit | The record says "unknown"; ST11a can add the build to the statement |
| **The loop.** New signals cost: a span per statement and runtime metrics add volume, and a careless attribute adds series without bound | The rules of `observability.md` (no content, bounded attributes); sampling by the standard `OTEL_*` settings; the count gates of the delivery path must not move in the change that adds a signal |
| An AI finding sounds sure and is wrong, or developers stop reading the reports | The verdict never comes from the model; a finding needs evidence links and a check that would have caught it; seeded regressions measure the step before it is trusted; a run that passed produces no text |
| Telemetry sent to a model provider holds more than expected | Decision 10 per environment; the dry run of ST16 shows what would be sent; a read-only token; synthetic data on the stacks where it is allowed |
| The Grafana tools are AGPLv3 and the `gen_ai` names are not stable | Separate programs, never linked, checked against the licence rules before use (8.9); names behind constants |

## 12. Decisions needed from the owner

**Status 2026-11-25.** The owner took decisions 1, 2, 4, 5, 6, 7, 8 and 9 as recommended below. Decision 3 (the Linux host) is open; the slices that wait for it (ST5, ST6c, ST8) stay blocked. Work starts with ST1.

1. **The result store.** Files now; later stress runs go into the result store of the test and eval platform (its S5) as jobs of
   their own kind; no own tables and no own pages. Recommended: yes.
2. **The front door.** `make`, `go test` and `robotelos-load` until the eval branch is on `main`; then `robotelos test stress` and
   `robotelos test oracle` under the tag `devtools`, with no new binary. Recommended: yes.
3. **The Linux host.** Which machine, from when, and whether it runs a timer or a self-hosted runner. ST5, ST6c and ST8 wait for it,
   as M5 already does.
4. **Two generators for the control plane.** Keep the Go generator for correctness under load (it knows what was acknowledged) and
   use Vegeta and `ghz` as installed programs for the capacity numbers, as `measurement-design.md` designed. Recommended: yes. The
   alternative is one Go generator on `loadtest.Pace` for both, with no external tool and less comparability with other projects.
5. **The engine oracle.** Extract `engine_oracle_test.go` into a library once, on `main`, in a small change of its own, so that the
   stress suite and `robotelos test oracle` use one copy; or wait for the eval slice S6. Recommended: extract once, now.
6. **Objectives.** Record the baseline first and set each objective from it (for example p99 at the target rate plus a margin), or
   set product objectives up front. Recommended: baseline first; until then only the oracle, crashers and the existing generous
   ceilings fail a run. With this goes the body limit of the Control API: 4 MiB, the default receive limit of gRPC, unless a
   resource needs more.
7. **Production.** Is anything allowed against production at all, and with what cap? Recommended: the read-only smoke and the
   oracle in API mode, in fixed test accounts; the canary load only after it has run on stg for some weeks, with a cap written in
   the policy file (the example in 7.6: one call per second, five connections, five minutes). Never faults, capacity or account
   creation.
8. **Test identities and runner secrets.** Who the test users are in each environment (one user per role, created in that
   environment's identity provider, with a platform administrator for the cleanup), where their tokens live on a runner (a
   variables file on the host, the CI secret store, Kubernetes secrets), where remote run directories are collected, and how test
   accounts are kept out of billing. Machine tokens have no design yet. Recommended: test users per environment, a variables file
   readable by the runner's service user, and the host's disk until the upload exists.
9. **The environment statement.** Bring the gateway's statement (eval slice B5a) to `main` ahead of the rest of that branch, and
   give the control plane the same, so a separate test installation can say it is one. Until then every remote Control API is the
   production class. With this goes a fact only the owner has: whether dev and stg have their own control plane or share one with
   production. Recommended: yes to both additions.

Open since 2026-11-26, with the loop of 8.6 to 8.9:

10. **Telemetry to a model provider.** May the investigation step (8.8, step 3) send metrics, span attributes, ids and log lines
    of a run to a model provider, and for which environments? Recommended: yes for stacks a run started and for dev, where the
    data is synthetic; no for stg and prod until the log lines have been checked for content and the owner says so. The loop
    works without it up to the findings of ST15.
11. **Real-model runs.** Which model and what budget for the small periodic run of layer c (8.6), and how often. Recommended: the
    local model the eval kit already uses (Ollama) nightly at no cost, and a provider model weekly with a fixed number of turns
    and a cost ceiling written next to the objectives; never under load.

## 13. Facts checked and assumptions

**Checked by reading the tree at `e84bd5ac`** (no command of the project was run, no test, no make target):

- The fuzz counts and lists of 3.1; that no `testdata/fuzz` directory exists; the two `FUZZTIME` lines.
- The packages of `test-race-control` and the concurrency tests named in 3.2; the three registries.
- The five load and soak tests, their operations, limits and end checks; the REST mutation test; the paging test.
- `protocol/loadtest` and `robotelos-load`: scenarios, flags, result fields, suites; that no scenario replays a command id.
- The two oracles and where they live; `make test-faults`; `flake.yml`; the jobs of `ci.yml`.
- 19 services and 126 RPCs with 126 HTTP bindings and no streaming RPC in the Control API; `expected_version` in 24 requests;
  `expected_generation` in five; no idempotency key in the Control API protos.
- No `http.MaxBytesReader` on the Control API's REST path; one in `secretintake`; read limits on the WebSocket, SSE and gRPC bindings
  of the protocol.
- No cancel or interrupt command in `protocol/wire.go`; `engine/abandon.go` exists.
- The allowed licences in `scripts/dependency-licenses.ps1` (Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC, MIT, 0BSD, Unlicense,
  Zlib).
- The eval proposal and the commit subjects of its slices on `feat/goal-agent-unified`; that `e2ecli`, `controlagents` and the
  discovery fields are absent from `main`.

**Not found.** A "ticket" in the data plane's authentication; a package `internal/telemetry`; a Grafana dashboard file; a
diagnostics listener in the control plane; `goleak` in the control plane or gateway tests; any stored test run, result table or
result page; `docs/development/concurrent-worktrees.md`, which `docs/README.md` links.

**Assumptions and unverified statements.**

- That GitHub Actions is blocked by billing, and whether a self-hosted runner would work meanwhile: reported, not checked.
- Everything marked "red first" or "expected finding": derived from reading. The body-limit finding in particular rests on a
  `grep` and on how grpc-gateway decodes JSON as I remember it.
- That `make fuzz` runs 10 seconds per target: from the semantics of `?=`, not from a run.
- The licences of `ghz`, k6 and `pgregory.net/rapid`: from memory. Vegeta's is taken from `measurement-design.md`.
- That the race detector is unavailable on the Windows development machine without cgo: from the repository's own notes; the
  machine was not examined.
- That `FuzzGatewayREST` can run without a database by registering stub services behind the real interceptors: a design to be
  confirmed in ST2. If the gateway cannot be built that way, the target takes the tag `integration`.
- That every versioned table lets `CP-V2` compare neighbouring versions (a fingerprint or the content itself): to be checked per
  table in ST3.
- The status of the eval slices is taken from the proposal's own text and from commit subjects; that code was not run or reviewed.
- Anything about Agent Substrate, Kubernetes pools or a live cluster is unverified, as `AGENTS.md` requires, and no slice of this
  plan depends on it.
- For sections 7.4 to 7.9, read and not run: on the eval branch at `a69cbf64` the files `protocol/discovery.go`,
  `runtime/internal/evalkit/e2ecli/verify.go`, `codes.go` and the flags of `e2ecli.go`, `runtime/cmd/robotelos/testcmds.go`, the two gateway
  settings and the two lines of `devstack.go`; on `main` `runtime/internal/cliconfig/config.go`, the inspection's count names,
  the RPC lists of Accounts, PlatformAdmin, Models and McpServers, and `deploy/helm/README.md`. The budgets file and the report key
  were seen by name and line only.
- Not found for those sections: a statement of environment or of build by the control plane; a rate limit in the Control API
  server; an export of Go runtime metrics; a marker for test traffic; a design for machine tokens; any chart, job or policy for
  runners.
- Assumed for those sections: how the owner's dev, stg and prod are laid out and whether they share a control plane; that a
  production gateway offers a mock or scripted agent; that a platform administrator's test user may exist in each environment;
  that `traceparent` sent by the runner reaches the environment's trace backend; what retention deletes for a test account; that
  a second local gateway stating `stg` is enough to accept ST10. Runner placement in clusters and cluster faults are unverified.
- For sections 8.6 to 8.9, checked by reading on 2026-11-26: `runtime/dataplane/models/telemetry.go` (the two metrics, the two
  `gen_ai` attributes, no content), that no `gen_ai.usage` and no token field is read anywhere in `runtime/dataplane/models`, that
  no pgx tracer is set, the line on runtime metrics in `observability.md`, the `latest` tag in two places, `modelstest` (answers
  at once, no token fields, takes a `*testing.T`), the call counts asserted in `goal_path_integration_test.go`, and with `gh`
  that pull requests 72, 73 and 74 are open. (2026-12-13: token counts are now read and recorded, and `modelstest` states them, #464.)
- Not verified for those sections: every Grafana, `mcp-grafana`, OpenTelemetry and licence fact of 8.9 (handed over, pages not
  opened by me); the token field names of the providers' answers; whether the model client streams; that Grafana's proxy gives
  Tempo and TraceQL the way the telemetry test uses it for Prometheus; whether log lines hold content; how well an AI agent finds
  a cause, which ST16 measures with seeded regressions before anyone relies on it.
- `fault-injection-strategy.md` says "nothing is built" in its header and lists built phases below; this plan follows the phase
  notes. `test-pyramid.md` says the coverage gate counts unit tests only; `AGENTS.md` says it counts integration tests too. Neither
  was corrected here.
