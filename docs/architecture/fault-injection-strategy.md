# Fault-injection and chaos testing strategy

> Status: TARGET | 2026-11-25 | The five decisions of section 10 were taken on 2026-11-17. Built: phase 0, verified by existence: package `faultkit`, the fault targets of the Makefile, `.github/workflows/flake.yml`. Phases 1 to 3 are open. "Execution engine (not built)" under Scope is out of date: `runtime/dataplane/engine` exists. Path pinned by code.

- **Status when written:** Proposal (draft); the five decisions in section 10 were taken on 2026-11-17; nothing is built
- **Date:** 2026-11-17 (revised the same day: no fault hooks in production code by default)
- **Scope:** The durability layer and what it depends on: the Postgres conversation journal and agent turn queue (built), the
  Execution engine from [ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md) (not built), the Substrate host adapter, and
  the protocol transports that clients resume over.
- **Related:** [features/durable-substrate-slice.md](../../features/durable-substrate-slice.md) (Phase E crash matrix),
  [learnings-dbos-postgres.md](learnings-dbos-postgres.md) (chaos tests in DBOS), [observability.md](observability.md).

## 1. Purpose

Fault injection should answer one question: **does each durability claim still hold when something fails at the worst moment?** It is
not a way to add confidence in general. Every claim we make needs a fault test that could fail.

The claims under test, taken from ADR 0002 and the protocol invariants:

| Claim | Where it is decided |
|---|---|
| A command is applied at most once per `(sender, conversation, command_id)`; a retry returns the same receipt | Protocol command model, `protocol/server/storetest` |
| Events in a conversation form a contiguous sequence; a committed event is never lost or reordered | Journal, `db/migrations/20261113120100_conversations.sql` |
| Exactly one reply per turn, even if the worker dies mid-turn | Turn queue, `TestAgentTurnSurvivesAWorkerCrash` |
| Intent is committed before an external effect; a stable identity is reused on retry | ADR 0002 decisions 3 and 6 |
| A stale epoch cannot commit a decision; a decision made on superseded facts is discarded | ADR 0002 decision 4 |
| An ambiguous external outcome is `UNKNOWN`, never silently `FAILED` or `SUCCEEDED` | ADR 0002 decision 7, Substrate `CRASHED` mapping |
| Tenants cannot read each other's rows, including after a failed transaction | RLS, pgTAP suite |
| A fault after a provider commits but before Robotelos stores the response ends `UNKNOWN`, reconciles by idempotency or evidence, and cannot cause a duplicate effect | PRD acceptance scenario 6, ADR 0002 decision 7 |
| A process restart does not erase accepted work | PRD principle 7 |
| No exactly-once effect is claimed without evidence | AGENTS.md |

Fault tests do not prove the absence of bugs. A passing run means the injected faults in that run did not break an invariant.

## 2. Design rule: no fault code in production binaries

The strategy asks one thing of production code: **reach Postgres, hosts, providers, transports and time only through consumer-defined
interfaces.** AGENTS.md and ADR 0002 already require this, for replaceability. Faults are then injected from outside:

- by wrapping an interface in a test (Tier 0),
- by sitting between processes (proxy, signals, containers, the database itself) (Tiers 1 and 2),
- by acting on the cluster (Tier 3).

Why not a `Faults.Point(name)` hook compiled into the engine: it adds a branch to the commit path of every build, it can ship enabled by
mistake, and it scatters test concerns through the code. It is also less useful than it looks. ADR 0002 makes each step one Postgres
transaction, so the crash points that matter are the **boundaries between transactions**, and each boundary is a call on the store
interface. A hook *inside* a transaction tests nothing: atomicity there is Postgres's job and the integration and pgTAP tests cover it.

A hook is allowed only where no seam reaches the point (section 4, "What we avoid, and when a hook is still justified").

## 3. Fault model

Each class names the layer it attacks and the tiers that cover it (tiers in section 4).

| Fault class | Examples | Layer | Tier |
|---|---|---|---|
| Crash between transactions | Process dies after the decision commit and before dispatch; after dispatch, before the result is recorded | Engine, turn worker | 0 (decorator), 2 (real kill) |
| **Ambiguous commit** | `COMMIT` reaches Postgres, the acknowledgement is lost; the caller sees an error but the data is durable. Target today: `tx.Commit()` in `finish` (`runtime/dataplane/conversations/postgres/store.go`), reached by command handling and by the turn result commit in `protocol/server/server.go` | Store to Postgres | 0 (`after` mode), 1, 2 |
| Process kill | `SIGKILL` of the gateway, engine or worker; coordinator restart | Process | 2 |
| **Zombie worker** | A worker is frozen (`SIGSTOP`) past its lease, another takes over, the first resumes and tries to commit. Target today: the turn lease (`ClaimTurn`, `ExtendLease`, `CompleteTurn` returning `ErrLeaseLost`); target later: engine epochs | Fencing, leases | 2 |
| Database unavailable | Connection cut mid-transaction; Postgres container stopped and restarted; failover | Postgres | 1, 2 |
| Database slow or erroring | Lock wait, `lock_timeout` (`55P03`), constraint failure at commit, `fsync` latency, disk full | Postgres | 1, 3 |
| Network cut, latency, blackhole, reset | Engine to Postgres, client to gateway, engine to Substrate gateway | Transport | 1, 2 |
| Lost response from a provider | Provider completes the operation, the response is dropped | Engine to provider | 0, 1 |
| Provider crash | Substrate actor `CRASHED` or `LOST`; worker pod killed | Host | 3 |
| Clock skew or jump | Engine time vs database time; lease expiry | Time | 0 (fake clock), 3 |
| Duplicate delivery | Same command or same wake-up sent twice | Protocol, queue | 0, 1 |
| Slow consumer | Client stops reading; stream overflow; resume by cursor | Protocol | 1 |
| Resource exhaustion | No WorkerPool capacity; connection pool exhausted | Host, DB | 3 |

### Crash matrix (to be derived, not guessed)

The engine is not built, so the list of crash points below is derived from ADR 0002 and is a starting point, not a specification. Each
row is one transaction boundary and becomes one Tier 0 test, plus one Tier 2 test where a real kill adds something:

| Boundary | What must hold after recovery |
|---|---|
| After claim (epoch issued), before the decision | A new epoch takes over; the old one cannot commit |
| After the decision commit (intent recorded), before dispatch | The intent is dispatched once, under the same key |
| After dispatch (the provider may have committed), before the result is recorded. This is PRD acceptance scenario 6 | The Operation is not re-dispatched; after the deadline it becomes `UNKNOWN`; reconciliation finds the effect by its stable key; no second effect |
| After the result is recorded, before the wake-up is consumed | The execution progresses; the fact is not lost |
| After a fact is recorded while a decision is in flight | The decision is discarded and re-evaluated (`fact_seq` mismatch) |
| Stale epoch retries a commit it already made | `ALREADY_COMMITTED`, not `STALE_EPOCH` |

## 4. Injection mechanisms

Prefer the lowest tier that can reach the fault. Higher tiers are slower and less reproducible.

### Tier 0: decorators on existing seams (in-process, test code only)

A wrapper around the store, host adapter, agent port, `transport.Conn` or `Clock` interface, written in a `_test.go` file or a shared
`testsupport` package. It counts calls and, on a chosen call, does one of:

| Mode | Effect | Models |
|---|---|---|
| `before` | The call is not executed; an error is returned | Crash before the transaction |
| `after` | The call is executed, then an error is returned | Lost response, ambiguous commit at the interface level |
| `stall` | The call blocks until the context ends | Hung dependency, lease expiry |
| `error` | A fixed error (serialization failure, `55P03`) | Infrastructure failure vs business failure |

- Write each scenario once, against the store and provider interfaces, so it runs on the in-memory store, the Postgres store and the
  deterministic local provider (PRD acceptance scenario 7), the way `protocol/server/storetest` already runs one suite on both stores.
- A "crash" in this tier means the step stops and the engine instance is **rebuilt from the database**, which is what a restart does.
  In-process state in the old instance is dropped. It is not a process death; Tier 2 covers that.
- Keep the decision logic free of I/O (state and facts in, decision out). It can then be tested with random event sequences and no fault
  mechanism at all, and the decorators only need to cover the commit boundaries.

### Tier 1: network, database and time

- **Proxy.** A shared test helper, extracted from `chaosProxy` in
  [resilience_integration_test.go](../../runtime/dataplane/conversations/postgres/resilience_integration_test.go), with `cut`, `latency`,
  `blackhole` (accept, never answer) and `reset`, plus a **one-way cut**: forward the client's bytes, drop the server's reply. The Tier 0
  `after` mode covers the logical ambiguous commit (the transaction is durable, the caller gets an error). The one-way cut covers what a
  wrapper cannot: how the real driver, pool and store classify a connection lost during `COMMIT`, which must be a retryable infrastructure
  error, never a rejection (see [learnings-dbos-postgres.md](learnings-dbos-postgres.md)). Triggering on `COMMIT` needs a small reader for
  the Postgres wire protocol (or a trigger by byte count); how the driver sends `COMMIT` has to be checked first.
- **Postgres-level faults, set up from a second session in a test schema** (never in a migration):
  - a deferred constraint trigger that raises at `COMMIT`, to test a failed commit at the real transaction boundary;
  - `pg_terminate_backend` on the engine's session, to kill a connection mid-transaction;
  - a second session holding a row lock, to force `lock_timeout` (`55P03`).
  These need the owner role in the test schema, which `pgtest` already provides (`Schema.Admin` is the superuser URL); not yet tried
  against the RLS roles (`robotelos_app`, `robotelos_worker`).
- **Time.** Fake clocks through an injected `Clock` interface where a time-based rule matters (lease expiry, retry backoff). Use
  `testing/synctest` (standard library; present in the pinned Go 1.27.4 toolchain, checked with `go doc testing/synctest`) for code that
  only waits on timers and goroutines. Its documentation says to avoid the network and external processes in a bubble, so tests that
  touch real sockets or Postgres stay on the proxy.

### Tier 2: real process and container faults (integration tag)

- **Kill at an observed state.** Run the engine or worker as a subprocess (`os/exec`). The test waits for a journal row, receipt or turn
  state that marks the boundary, then sends `SIGKILL`. Timing comes from the data, so no code inside the engine is needed.
  `TestAgentTurnSurvivesAWorkerCrash` currently calls `srv.Close()`, which is a clean shutdown, not a crash; the subprocess variant is the
  honest version of the same test.
- **Zombie worker.** `SIGSTOP` a worker holding a lease, wait past the lease, let a second worker take over and commit, then `SIGCONT`
  the first. It must not commit a decision (stale epoch), and facts it recorded after waking must still be accepted (ADR 0002 decision 4).
- **Postgres faults.** Stop, kill and restart the Postgres container through Testcontainers, keeping the host port stable (the DBOS
  "chaos monkey" pattern, see [learnings-dbos-postgres.md](learnings-dbos-postgres.md)). Pause (`docker pause`) simulates a hung database
  without closing connections, which is a different failure from a cut.
- **Network faults between processes.** Toxiproxy (section 7) or the Tier 1 proxy in front of the subprocess.

### Tier 3: cluster faults (opt-in, Kubernetes)

- Chaos Mesh in a dedicated kind cluster for the Substrate crash matrix (Phase E in `features/durable-substrate-slice.md`): PodChaos on the
  coordinator, actor host and WorkerPool; NetworkChaos between engine, Postgres and the Substrate gateway; IOChaos on the Postgres pod;
  TimeChaos for clock skew.
- Runs only against a cluster the test owns. It never runs against the shared `ate-system` cluster without an explicit decision, and it
  is never part of `make check`.

### What we avoid, and when a hook is still justified

- **Runtime failpoint calls in shipped code** (a `Faults` interface, or `pingcap/failpoint` markers): see section 2.
- **Runtime patching libraries** (such as `gomonkey`): they depend on compiler and inlining behavior and break across Go versions.
- **Chaos Mesh for logic faults:** random timing rarely hits a commit boundary. Use it for infrastructure faults only.
- **A hook is justified** only for a point inside a step that no interface, signal or database fault reaches (for example between writing
  a file and calling `fsync`). Then use a build-tagged pair: a production file with a no-op, and a file with `//go:build faulthooks` (tests need no tag of their own: Tier 2 tests use the `integration` tag) that
  replaces it, so release binaries contain no hook. Each use names the crash-matrix row that needs it in a comment.

## 5. Test tiers and where they run

| Tier | Command (proposed) | Runs in | Must be |
|---|---|---|---|
| Unit and Tier 0 | `make check` (`go test -race ./...`) | Every PR | Deterministic, under a second per test |
| Tier 1 (proxy, fake clock) | `go test -race ./...`, integration tag for Postgres faults | Every PR | Deterministic; no sleeps |
| Tier 2 (subprocess, container) | `make test-faults` (tag `integration`, Docker required; the `SIGSTOP` and `SIGKILL` process tests are not built on Windows) | Nightly and on demand | Seeded; failures keep artifacts |
| Tier 3 (Chaos Mesh) | `make test-chaos-k8s` (opt-in) | Manual, against a test cluster | Documented runbook; evidence bundle |

Each Tier 2 and Tier 3 test takes a seed. The seed, the fault schedule and the event journal are written to the test's output directory on
failure, so a failing run can be replayed.

## 6. Oracles: what to assert after a fault

A fault test passes when the invariants hold after recovery, not when the operation succeeded. Shared checks, written once and used by every
fault test:

1. **Journal shape.** Sequence numbers are contiguous from 1; no gaps and no duplicates per conversation.
2. **Exactly-once replies.** For each turn key, at most one reply event, and the turn is `done` once the reply is committed.
3. **Receipts.** A retried command returns the same disposition and event ids as the first attempt, including after an ambiguous commit.
4. **Operations (once ADR 0002 lands).** Every Operation is terminal or `UNKNOWN` with an open reconciliation wait; no two rows share an
   effect identity with different inputs; no execution completes while an `UNKNOWN` write is open.
5. **Fencing.** A commit with an older epoch is rejected unless it is a replay of its own receipt (`ALREADY_COMMITTED`).
6. **Isolation.** Each tenant's view is unchanged by another tenant's faults (existing pgTAP suite, rerun after a fault).
7. **Linearizability of command outcomes.** Record each client's invocations and responses (including timeouts and resets as "info", not
   failures), then check the history against a sequential model of the conversation with porcupine (section 7). This catches a
   duplicated command that both clients observe as accepted.

## 7. Go libraries

Licenses were checked against third-party listings, not the upstream `LICENSE` files, so each row needs a confirmation before its first
import. `scripts/dependency-licenses.ps1` allows only permissive licenses (Apache-2.0, BSD-2/3, ISC, MIT, 0BSD, Unlicense, Zlib); anything else
needs a recorded decision.

| Library | What it does | License (verified how) | Recommendation |
|---|---|---|---|
| `testing/synctest` (standard library) | Fake time and deterministic goroutine scheduling in a bubble | Go standard library | **Use** for Tier 1 timer and lease logic |
| `testing.F` fuzzing (standard library) | Coverage-guided fuzzing; already used in `protocol/` | Go standard library | **Use** for random operation sequences, with the oracles in section 6 |
| `testcontainers-go` (already a dependency) | Starts and stops containers, including Postgres | MIT (already in use) | **Use** for Tier 2 Postgres faults; add `Stop`/`Start` and `pause` helpers |
| `go.uber.org/goleak` | Fails a test that leaks goroutines | MIT (pkg.go.dev and licenses.dev listings; confirm with the license script before importing) | **Adopt** in integration tests for the engine, turn worker and proxy |
| `github.com/anishathalye/porcupine` | Linearizability checker over a recorded history with a sequential model | MIT (pkg.go.dev listing; `LICENSE.md` in the repo) | **Adopt in Phase 2** for section 6, item 7 |
| `github.com/Shopify/toxiproxy/v2` | TCP proxy with toxics (latency, bandwidth, timeout, reset, slicer); Go client in `.../v2/client`. The server is a separate process (`toxiproxy-server`) with an HTTP control API; no supported in-process server API was found | MIT (licenses.dev and aggregator listings) | **Maybe in Phase 2**, only if the in-house proxy lacks toxics we need; test-only, run as a container (`testcontainers-go` has a toxiproxy module) |
| `github.com/pingcap/failpoint` | Compile-time failpoints rewritten by `failpoint-ctl` | Apache-2.0 (multiple registries; PingCAP copyright per Debian review) | **Do not adopt.** Decorators and kill-at-state cover the matrix without a code generator or production markers. Snyk rates it inactive |
| `pgregory.net/rapid` | Property-based and state-machine testing | **MPL-2.0** (module page and Guix packaging); a third-party advisor marks it non-permissive | **Do not adopt without a decision.** It is outside the allowed list. `testing.F` with the oracles covers the same ground |
| Chaos Mesh (not a Go library) | Kubernetes fault injection (Tier 3) | Apache-2.0 (CNCF TOC proposal and project mirrors); CNCF Incubating since 2022-02-16 (CNCF blog); confirm the upstream `LICENSE` | **Adopt only for Tier 3**, as a test-cluster tool, not a Go dependency |

Not evaluated in this draft: fake-clock packages such as `benbjohnson/clock` (the in-house `Clock` interface is enough at the start).

## 8. Stabilizing the existing tests

The fault tests will only be useful if the tests are stable. Current tests show three sources of flakiness:

- **Sleeps and polls.** `TestAgentTurnSurvivesAWorkerCrash` ends with `time.Sleep(600 * time.Millisecond)` to show that a duplicate would
  appear, and `waitFor` polls with a deadline. Replace the sleep with a wait for an explicit condition (for example "the turn row is
  `done` and the journal has been read again at the same sequence") and keep one bounded poll as a fallback.
- **In-process close used as a crash.** `srv1.Close()` shuts down cleanly. Keep it as a unit-level test, and add the subprocess variant
  (Tier 2) so the crash case is actually tested.
- **Shared state between tests.** Schemas are per test (`newSchema`), which is good. Confirm that every integration test also runs under
  `goleak` so leaked goroutines from proxies and listeners fail the run.

CI today runs `go test -race -count=1 ./...` and the integration job (`.github/workflows/ci.yml`). Add a **flake job** that runs the
integration and fault packages with `-count=20` nightly and records failures, so a test that fails one run in twenty is found before it is
trusted. A test that is found flaky is fixed or quarantined with an issue; it is never simply retried.

## 9. Phases

| Phase | Work | Needs | Exit evidence |
|---|---|---|---|
| 0 (now, no new dependencies) | Extract the proxy into a stdlib-only package at the repository root (first `internal/faultnet`, now `faultkit/proxy`), and add the one-way cut. The location matters: `protocol` tests may not import `runtime` (enforced by `internal/architecture`) and `runtime/internal/...` is not visible outside `runtime`, so a package under either could not serve the Phase 2 protocol tests. Production code never imports it; add `goleak`; replace the worker-crash test's sleep; add a subprocess kill and a zombie-turn-worker test against the **existing** turn queue (lease, heartbeat, `ErrLeaseLost`); add an `after`-mode ambiguous-commit test on `Store.Update`; add the nightly flake job | Nothing new | The existing integration tests pass 20 times in a row in CI; the new tests fail when the lease check or the receipt lookup is removed (mutation check) |
| 1 (with the Execution engine slice) | Store decorators for each boundary in the crash matrix; the Phase 0 kill and zombie tests repeated for engine epochs; shared invariant checks in section 6. Consider a small model of fencing and `fact_seq` before the code is written | Engine slice behind interfaces | Every matrix row has a passing oracle; one bug found or a recorded "no bug found" |
| 2 (protocol and gateway) | **Amended 2026-11-17:** no `porcupine` for now. The sequential specification of a conversation's commands is a set of idempotent command ids, and the guarantees it would check (an acknowledged command is in every later snapshot, exactly once, and a snapshot's head never goes back) are checked directly in `faulttest`'s random scenario by a reader that snapshots while writers fail, at less cost than a dependency. Revisit when a richer model appears (ordering across participants, the approval state machine). Toxiproxy for resume tests if the in-house proxy lacks a toxic | Phase 1 harness | The reader check fails when an acknowledged command is not applied (mutation: report a failed commit as accepted: it fails at once) |
| 3 (Substrate) | Chaos Mesh on a local kind cluster for the Phase E crash matrix (E2 to E6); first, a `make` target that brings up kind and runs the existing Kubernetes tests locally | kind running Substrate locally (not yet verified), Chaos Mesh installed in that cluster | Runbook and evidence bundle, per `features/durable-substrate-slice.md` |

**Phase 0 status (2026-11-17).** Built:
- `faultkit/proxy` (first built as `internal/faultnet`): cut, latency, one-way reply drop, and a one-shot cut triggered by a client statement (`CutAfterClientBytes("commit", ...)`); tested, under `goleak`.
- The Postgres chaos test uses it and no longer shares one `rand.Rand` between goroutines (a data race `-race` found).
- The worker-crash test no longer sleeps.
- `protocol/e2e/ambiguous_commit_test.go`: Tier 0 `after` mode on `Store.Update`.
- `process_faults_integration_test.go`: a real worker process killed with `SIGKILL` (`TestTurnSurvivesASigkilledWorkerProcess`); a real worker frozen with `SIGSTOP` past its lease whose late commit must be rejected (`TestFrozenWorkerCannotCommitAfterItsLeaseIsTaken`); a `COMMIT` lost on the wire between the store and Postgres (`TestCommitLostOnTheWireDoesNotDuplicateTheCommand`).
- `.github/workflows/flake.yml`: nightly, `-count=20`.

Mutation checks done (each change reverted afterwards): with the owner check removed from `CompleteTurn` the zombie test fails with two replies; with expired leases never claimable the `SIGKILL` test times out waiting for the reply; with the receipt lookup in `protocol/server/commands.go` disabled, the store-wrapper test fails with two messages in the journal and the lost-`COMMIT` test fails (it times out in its retry).
Also built: database-side faults in `pgfaults_integration_test.go` (a deferred constraint trigger that refuses `COMMIT`, after which nothing of the transaction remains and the retry is applied once; `pg_terminate_backend` of the engine's connections while clients write); failure evidence (`keepEvidence`: seed, journal and turns, written to `t.ArtifactDir()` and uploaded by the flake workflow, whose `upload-artifact` version was not checked against this repository's pinning style); `make test-faults`; `goleak`'s licence read from the module cache (MIT). `proxy.DropRepliesFor` (a fault that ends by itself) and `Proxy.Active()` (a fault test waits for `false` before asserting invariants, like Chaos Mesh's `AllRecovered`); `goleak` runs for the whole `protocol/e2e` and Postgres integration suites (it found test clients that were never closed in `protocol/e2e`, now closed).
The zombie worker's heartbeat is made blind in the child (a test-only store wrapper), because otherwise the server cancels the late commit itself and the test would not reach the owner check.

**Store fault scenarios (2026-11-17).** `protocol/server/faulttest` is the fault companion of `storetest`: `faulttest.Store` decorates any
`store.Store` (modes `Before`, `After`, `Stall`; ops update, create, claim, extend, release), `faulttest.Run(t, newStore)` runs four scenarios on a
real server over the store you give it (ambiguous command commit, ambiguous turn-result commit, refused command, seeded random faults, with
`FAULTKIT_SEED` to replay), and `faulttest.CheckJournal` is the shared oracle (contiguous sequence, no duplicate event or command, expected
outcome count). It runs on the in-memory store (`memstore_test.go`) and on Postgres (`TestFaultScenarios`). The earlier memory-only e2e test was
removed: a scenario that only the in-memory store runs proves little. Mutation checks: with the receipt lookup disabled, the ambiguous-command
and random scenarios fail on both stores; with `CompleteTurn` dropped from the turn commit, the turn-result scenario fails on both stores
(two replies).

**Lease timing under a fake clock (2026-11-17).** `protocol/server/lease_time_test.go` runs the turn lease in a `testing/synctest` bubble, so half a minute of lease and four minutes of turn cost no real time: a live worker keeps its turn with heartbeats while a second worker polls for eight lease periods (it never takes it), and a stopped worker loses its turn after its lease and not before, with one reply. No `Clock` seam was needed: the in-memory store reads `time.Now`, which the bubble replaces. Mutation checks: with the heartbeat's `ExtendLease` removed, the first test fails (the rival takes the turn); with expired leases never reclaimed, the second fails. The bubble cannot reach PostgreSQL, which decides expiry with the database clock; those cases stay in the integration tests. A turn may not run past 5 minutes (the server's limit), which bounds the test.

Still open: the section 14 SDK decisions, Phase 1 to 3. The nightly workflow also runs once on a pull request that changes it (count 2), and `upload-artifact` is pinned to `v7.0.2`, the latest release. The
process tests are not built on Windows (`SIGSTOP`); they passed 20 repeats of all five process and database-side tests (100 runs, 324 s) locally.

**Phase 1 status (2026-11-17).** The engine of ADR 0002 is in `runtime/dataplane/engine` (epochs, `progress_version`, `fact_seq`, Operations with
intent before dispatch and `UNKNOWN` resolved by evidence). It has crash hooks (`Hooks.AfterIntent`, `Hooks.AfterDispatch`, nil in production) and
`runtime/internal/suites/scenarios` already covers three single-crash rows with them (S1: after the intent, after the dispatch, during planning).
`runtime/internal/suites/scenarios/fault_test.go` adds the rows those cannot show, against PostgreSQL:

| Crash-matrix row | Test | What it proves |
|---|---|---|
| Frozen engine wakes after its lease was taken | `TestEngineFrozenPastItsLeaseIsFenced` | the stale epoch's commit is refused; a finished Operation stays finished; no third send |
| Fact arrives while a decision is made | `TestDecisionOnSupersededFactsIsMadeAgain` | the commit is refused, the decision is made again; a non-retry-safe unknown Operation pauses and is never sent again |
| Dispatch mark committed, acknowledgement lost | `TestLostAcknowledgementOfTheDispatchMark` | no blind send; the next epoch asks for evidence, finds none, sends once |
| Result committed, acknowledgement lost | `TestLostAcknowledgementOfTheRecordedResult` | the durable result is found; nothing is sent again |
| Intent commit refused by the database | `TestRefusedCommitOfTheIntentLeavesNothingAndIsRetried` | nothing remains and nothing is sent; the retry creates the Operation once |
| Sessions terminated mid-run | `TestEngineConnectionsTerminatedDuringARun` | the run ends once |
| Real process killed after the effect | `TestEngineProcessKilledAfterTheProviderActed` | the evidence is found in the shared provider; the provider is called once |
| Whole process frozen (`SIGSTOP`), run finished by another, process resumed | `TestEngineProcessFrozenThenResumed` | the resumed process changes nothing: same epoch, same `fact_seq`, one invocation, one booking |
| Two engines poll the claim query | `TestTwoEnginesPollingTheSameRuns` (8 runs) and `TestIdleEngineDoesNotTakeARunThatIsBeingWorkedOn` (1 run, long lease) | every run is claimed by one engine at a time and each effect happens once; an idle engine never takes a leased run |

Mutation checks (by text pattern, each reverted): without the epoch fence in `commit` the zombie test fails; without the `progress_version`/`fact_seq`
check the stale-decision test fails; without the evidence lookup in `reconcile`, the zombie, stale-decision and real-kill tests fail; without the
state guard on recording a result, the frozen-process test fails (the resumed process bumps `fact_seq`); without the lease check in the claim
query, the idle-engine test fails 3 times in 3. The 8-run test alone did not catch that mutation reliably (both engines are usually busy with other
runs), which is why the one-run test exists.

On the hooks: section 2 says production code should carry no fault hooks. The engine's two hooks are an exception that already existed. They are what
lets a test stop the engine exactly between two transactions, and the Phase 1 tests use them only for the single crash before the zombie runs. The
remaining boundaries are reached without hooks (a provider that blocks, a proxy in front of the database, a trigger, session termination, a real
kill). Whether to keep the hooks or replace the last uses by those means is a decision for the engine's owner.

Not covered yet: several Operations in flight, and timers and waits (the engine has none yet; see section 16).

**The engine's invariants (oracle).** `runtime/internal/suites/scenarios/engine_oracle_test.go` is the engine's counterpart of `faulttest.CheckJournal`. A rig starts it with
every test (`watchEngine`), and the scenario world of `scenario_test.go` too, so a new scenario is checked without writing the rules again:
- *Snapshot rules* (`engineViolations`, checked at the end of the test): a paused run has a reason; a completed run has no wake-up, only succeeded Operations (progress lines
  excepted) and an ACHIEVED goal; goal and plan come together; an owner comes with a lease; `fact_seq` is at least the number of succeeded Operations; no Operation was
  dispatched by a later epoch than the run's; a succeeded Operation has a result, a digest and at least one attempt; a DISPATCHING one has an epoch; the idempotency key is
  `run_id/op_key`; every fact comes from a succeeded Operation.
- *History rules* (the watcher, polling every 5 ms): epochs, `progress_version`, `fact_seq` and attempts never go back; a completed run never changes again; a succeeded
  Operation never changes again.
- The oracle is tested by corrupting a finished run in 13 ways and requiring each to be named, and a mutation that no other test sees (a result recorded without its digest)
  is caught by it, also in the older S1 scenarios. All existing engine scenarios pass under it.
- A finding on the way: when an engine's context ends just after a run completes, `process` returns from `load` without releasing the claim, so the row can keep its lease
  until it expires. That is safe (the lease is the liveness mechanism) and the owner/lease rule accounts for it.

A mutation check is part of each phase: remove the protection on purpose (the dedupe, the fence check, the `UNKNOWN` branch) and confirm the
fault test fails. A fault test that passes against broken code tests nothing.

## 10. Decisions

Decided by the project owner on 2026-11-17:

1. **`pgregory.net/rapid` (MPL-2.0): do not use.** The permissive-only rule stays; `testing.F` with the section 6 oracles covers the need.
2. **Chaos Mesh: use it, on a dedicated kind cluster owned by the test runner**, on the condition that the Kubernetes tests can also run
   locally with kind. Until local kind runs work, Tier 3 stays a plan. It never targets the shared `ate-system` cluster.
3. **Privileged chaos daemon: accepted for local test clusters.** Start using Chaos Mesh in local kind runs first; any shared or CI
   cluster needs its own decision.
4. **Toxiproxy: later**, at Phase 2, once the in-house proxy shows which toxics it lacks.
5. **Build-tagged hooks: accepted** only where no seam reaches the point, with a comment per use naming the crash-matrix row.

## 11. What this strategy does not do

- It does not make the engine correct; it checks whether the engine's stated invariants survive the faults we inject.
- It does not replace the protocol conformance suite, the pgTAP tests or the Substrate e2e test. It runs alongside them.
- It does not claim exactly-once effects. Where a fault leaves an outcome unknown, the test expects `UNKNOWN` and a reconciliation path.

## 12. What Chaos Mesh teaches us (from its documentation)

Read: [run a chaos experiment](https://chaos-mesh.org/docs/run-a-chaos-experiment/), [inspect chaos experiments](https://chaos-mesh.org/docs/inspect-chaos-experiments/), [workflows](https://chaos-mesh.org/docs/create-chaos-mesh-workflow/) and the documentation index (Dashboard, Schedule, StatusCheck). The Dashboard page itself returned 404, so Dashboard facts come from the index only.

| Chaos Mesh idea | What we take |
|---|---|
| An experiment is a declarative YAML resource (`kind`, `selector`, `mode`, `action`, `duration`); the spec cannot be edited after creation | A fault scenario is data: seed, fault schedule and target, written to the run's output and replayable. A failing nightly run is reproduced from its record, not from memory |
| Faults have a deadline (`duration`); omit it and the fault stays until someone pauses or deletes it, which the docs flag as needing oversight | Every `faultnet` fault needs a bound. `Cut` has one; `DropReplies` and `SetLatency` do not (they end with the test). Add an optional auto-heal deadline so a forgotten fault cannot outlive its step |
| One-shot faults (`pod-kill`, `container-kill`) ignore pause and duration | Classify our faults the same way: one-shot (kill, `CutAfterClientBytes`) and sustained (latency, drop replies). One-shot faults need no recovery step, sustained ones do |
| Status conditions `Selected`, `AllInjected`, `AllRecovered`; a long "Injecting" step means the selector matched nothing | A fault test must prove the fault happened (`Triggered() == 1`, as the new tests assert) and was recovered, **before** it checks invariants. A test whose fault never fired must fail, not pass |
| Workflows: serial and parallel nodes, per-node `deadline`, `StatusCheck` nodes, `abortWithStatusCheck` | Compose scenarios from steps (inject, wait, recover, check). The section 6 oracles are our status checks; a violated oracle aborts the run and keeps the evidence |
| Event timeline per experiment (`kubectl describe` Events; Dashboard shows only the main phase, details via `kubectl`) | Each run writes one timeline: faults injected and recovered, turn claims and lease losses, journal commits. Keep it as a test artifact on failure |
| Chaos Dashboard: web UI and HTTP API to design, run, pause and archive experiments; RBAC; admission webhooks validate resources | We should not build a dashboard. We already have OpenTelemetry (see [observability.md](observability.md)) and a Grafana stack for `make test-telemetry`. Emit faults as span events or annotations and chart the nightly job's pass rate and seeds there. Revisit only if people need to start experiments by hand |
| Selectors by namespace and label limit the blast radius; the daemon is privileged by default | Matches decisions 2 and 3: a dedicated kind cluster, targets chosen by label, nothing near shared clusters |

## 13. Is there something comparable for Go projects?

Nothing combines everything Chaos Mesh does for Go processes. The pieces are separate. This is based on one search and the documentation read above, not on trying the tools; licenses and maintenance need checking before any adoption.

| Need | Option | Fit |
|---|---|---|
| Cluster faults on Kubernetes | Litmus (CNCF, Apache-2.0 per the search) | Same class as Chaos Mesh. No reason to run both |
| Container faults without Kubernetes | Pumba (Docker containers, Apache-2.0 per a secondary listing) | Worth a look for local Docker-only runs, since decision 2 depends on kind working locally. Testcontainers already covers stop, kill and pause |
| Network faults | Toxiproxy (MIT), `faultkit/proxy` | Decision 4: Toxiproxy later |
| In-process fault wrappers for Go | `ag4r/chaotic` (wraps `http.RoundTripper`, `database/sql`, gRPC interceptors), `rom8726/chaoskit` (build-tagged failpoints, Toxiproxy integration) | Small projects, maturity unknown. Their approach is the one section 2 rejects (code in production paths), apart from wrappers around interfaces |
| Failpoints | `pingcap/failpoint`; etcd's `gofail` (not researched) | Section 2 and decision 5 |
| History checking | `porcupine` | Phase 2 |
| Deterministic simulation (FoundationDB style, Antithesis) | Not researched | Possible later for the engine's decision logic if it is written as pure state transitions |

The practical answer: the Go equivalent of "run a chaos experiment and inspect it" is a small harness of our own (processes, signals, a proxy, containers) plus the oracles, which is what this strategy builds; Chaos Mesh is added only for Kubernetes-level faults.

## 14. A reusable fault-injection SDK

Decided by the project owner on 2026-11-17: build it as proposed. Built the same day, as follows.

The pieces built in Phase 0 are not specific to one test. Someone who writes a store, a transport, or an agent on Robotelos needs to show that it
survives a lost acknowledgement or a killed worker. [sdk-strategy.md](sdk-strategy.md) names two homes: the Test SDK
(`protocol/protocoltest`) and the Conformance SDK. Three layers, so the generic part has no Robotelos dependency:

| Layer | Content | Depends on |
|---|---|---|
| `faultkit` (top level, standard library only; `internal/architecture` enforces both) | `proxy`: the TCP proxy (was `internal/faultnet`). `proc`: run the test binary as a child worker with `Kill`, `Stop`, `Continue`, `Send`, `Expect` (not `Stop` and `Continue` on Windows). `wait`: `Eventually` and `Consistently`. `record`: `Seed` (`FAULTKIT_SEED` replays) and `KeepOnFailure` (evidence in the artifact directory) | nothing of ours |
| Robotelos adapters (in `protocol`) | `protocol/server/faulttest`: `Store`, a decorator over `store.Store` (modes `Before`, `After`, `Stall`), the scenarios `Run(t, newStore)` and the `CheckJournal` oracle. `protocoltest.WithFaults()` and `Env.Faults()`: an application test breaks its own store | `faultkit/record`, `protocol/server/store` |
| Fault scenarios | `faulttest.Run` is the contract a new store must pass; it runs on the in-memory store and on Postgres. `protocol/conformance` has two more, seen by an application through the friendly client (`AmbiguousCommitIsAppliedOnce`, `RefusedCommandIsRetriedAndAppliedOnce`): they run when the target sets `Target.Faults` (a `faulttest.Store` under the server) and are skipped otherwise. `Target.Faults` is an interface (`LoseNextCommitAck`, `RefuseNextCommands`, `Fired`), so each target breaks its storage its own way: the in-memory server wraps its store (`faulttest.Store`), and the Postgres gateway reaches the database through `faultkit/proxy` (a lost acknowledgement is a connection cut right after the client's `COMMIT` is forwarded; a refusal is a short cut), so the gateway carries no fault code. They run on the in-memory server, the four transport bindings and the Postgres gateway over WebSocket and gRPC. Mutation check: with the receipt lookup disabled, `AmbiguousCommitIsAppliedOnce` fails on all five in-memory targets and on the Postgres gateway over both transports (`RefusedCommand...` is protected by atomicity, not receipts, and does not fail) | adapters |

Decisions: (1) top-level `faultkit`, with the architecture test forbidding any import of ours and any third-party import except `goleak` in its
tests. (2) **Public but experimental**: the package documentation says names and signatures may change until the engine's fault tests exist
(Phase 1); this replaces "internal first". (3) The process helper re-executes the test binary (Go workers only); a worker in another language or a
container needs another `proc`, later.

Traps found while building the conformance scenarios: counting copies right after the agent's reply misses a duplicate that commits later, so the scenarios send a barrier message and wait for its own answer (`Ask` returns the first message that somebody else writes after the question, which can be the reply to an earlier message); and a mutation by line number silently stopped working after a rebase, so mutations are made by text pattern.

A trap found while building `protocoltest.WithFaults`: `protocoltest.WithFaults` needs a slow agent in a test that arms a fault on the next update, or the agent's reply commit
takes the fault instead of the command. The test uses `mockagent.Agent{Delay: time.Hour}` for that reason, and a mutation check (receipt lookup disabled)
confirms it fails when the protection is gone.

## 15. Chaos Mesh is already in a local kind cluster (found 2026-11-17)

Another session (branch `claude/robotelos-go-prd-plan-review-c5ae6c`, not merged) has built part of Phase 3 for the fleet sync, and Chaos Mesh is running in
`kind-robotelos-nonprod`:

- `scripts/k8s-e2e.sh chaos` installs Chaos Mesh 2.8.8 from the official chart into the `chaos-mesh` namespace (dashboard off, containerd socket set for
  kind). Observed: 3 controller managers, the daemon and the DNS server running, 23 `chaos-mesh.org` CRDs.
- `make k8s-chaos-up` and `make test-k8s-chaos` bring the clusters up and run `TestChaosFleetSyncSurvivesNetworkAndPodFaults` (build tags `integration k8se2e`):
  the fleet agent runs as a pod and Chaos Mesh cuts, slows and kills what lies between it and the control plane on the host. `platformtest/k8s/chaos.go`
  holds the helpers.

So decision 2's condition (Kubernetes tests run locally with kind) is met for that subsystem, and Phase 3 does not need its own install: reuse that script and
those helpers once the branch is merged. What it does not cover is this strategy's original Phase 3 target, the Substrate crash matrix (E2 to E6), which
needs Substrate on the cluster; the engine and the Postgres tests do not run in Kubernetes yet, so Chaos Mesh would have nothing of the durability layer to
attack. Two things to settle when that changes: the existing setup uses the shared local clusters `robotelos-nonprod` and `robotelos-prod` rather than a dedicated
one (decision 2 asked for a dedicated cluster owned by the test runner; for local kind clusters that is a small difference), and the `kubectl` context of a
developer's machine may point at a real cluster (here `dot-np`, an EKS cluster), so every command must name its `--context kind-...`.

## 16. Checklist for engine features that are not built yet

The engine does one Operation at a time and has no timers, waits or interactions (`engine/types.go`: they "come with the scenarios that need them"). A test written
before the feature would fix a guess, so these are the questions to turn into tests **together with** each feature, using `faultRig`, `engineViolations` and the
watcher. Extend the oracle first: a rule it cannot state is a rule nobody will notice breaking.

**Timers (a run that sleeps until a time)**
- A timer fires exactly once when the engine dies before, during or after the commit that fires it (kill at each point, as for an Operation).
- A timer set by one epoch is still due, neither earlier nor later, under the next epoch; it is durable, not in memory.
- Time is the database's (`now()` in the claim query). A skewed engine host must change nothing: check with Chaos Mesh `TimeChaos` once Phase 3 runs there, and with `UPDATE ... wake_at` in the past or future in a PostgreSQL test for the rest.
- Many timers due at once: each fires once, spread over the engines that poll (extends `TestTwoEnginesPollingTheSameRuns`).
- Cancel while the timer sleeps, and the timer firing after the cancel: nothing happens.
- Oracle rule to add: a RUNNING run with no `wake_at` and no open wait is stuck (a liveness rule, which the engine has no way to state today).

**Waits and interactions (a run that waits for a person or a provider)**
- The answer arrives while no engine runs: the run wakes after the restart and continues once.
- The answer arrives while a decision is being made: `fact_seq` discards the decision (extends `TestDecisionOnSupersededFactsIsMadeAgain`).
- The same answer twice, a late answer after cancel or expiry, an answer for a run another account owns: one answer wins, the rest are refused.
- While a run waits it holds no lease: an engine crash during the wait loses nothing, and no engine is occupied by a sleeping run.
- A lost wake-up (the notification, not the data): the poll still wakes the run.

**Several Operations in flight**
- Crash with two Operations dispatched: each is resolved on its own evidence; an UNKNOWN one does not hide the other's result.
- Two results recorded at once: both facts are recorded, in a defined order, and a decision computed between them is discarded.
- Idempotency keys are distinct per Operation and stable per Operation across epochs (the oracle already checks the form).
- The frozen-engine and real-kill tests with two Operations: the new epoch sends only what was not sent.

**Harness stream** (when it exists): a stream cut mid-step, resumed from `(last_op_key, chain)`, repeats nothing and loses nothing (ADR 0002 decision 8); the existing proxy (`faultkit/proxy`) and `proc` apply unchanged.
