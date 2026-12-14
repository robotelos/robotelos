# PostgreSQL locking, migration coordination and graceful shutdown: audit

> Status: IMPLEMENTED | 2026-12-11 | Audit of issue #175, read in the code on 2026-12-06; updated for issue #216 slice 1 (bounded shutdown of the control plane pod). Re-read against the code on 2026-12-11: section 2 (rows accounts, executions, fleets), section 3 (row fleets), section 4, section 5 item 6 and the Termination bullet of section 6. Not re-read since 2026-12-06: section 1, the other rows of sections 2 and 3, the other items of section 5, the other bullets of section 6. Not verified: live-cluster termination behaviour, kubelet probe timing and endpoint removal, pgx cancel internals beyond the integration tests, `runDispatch` end to end.

Scope: advisory and row locks, the migration job, transaction ownership, and the shutdown of the control plane, data plane, fleet agent and operator. Out of scope, owned elsewhere: RoboCoP realtime delivery (#151) and the CLI release architecture (#139).

Classes: **correct** (read and found sound), **bug** (a defect read in the code and fixed here; section 3 says per fix how far a test proves it), **risk** (a plausible failure path, no fix in this change, listed in section 5).

## 1. Locks

Result: no defect that corrupts data. The migration advisory key `robotelos.migrate` is taken only by `runtime/internal/migrate/migrate.go:151-156` and `repair.go:93-98`; no runtime request path takes it, so a migration cannot block runtime work through that lock. The migration command bounds the whole run with a 2 minute timeout (`runtime/internal/migratecmd/run.go:124`).

| Site | Kind | Class | Evidence |
|---|---|---|---|
| `migrate.go:146-156`, `repair.go:93-98` | session advisory lock on one `db.Conn`, unlock on a context that survives cancellation | correct | `runtime/internal/migrate/lock_integration_test.go`: held lock, cancelled wait, `pg_locks` checked from a separate session with idle pool connections kept |
| `voicecatalog.go:76-89` | session advisory lock on a pool connection | correct | `runtime/internal/controlplane/voicecatalog/lock_test.go`, same sequence |
| `accounts.go:107`, `agents.go:240`, `lifecycle.go:131`, `deploy.go:326`, `prompts.go:531`, `skills.go:548`, `conversations/postgres/store.go:674` | `pg_advisory_xact_lock` inside the transaction that needs it | correct | scope ends at commit or rollback; waits are bounded by the request context; the conversation store also sets `lock_timeout` (default 10 s) |
| `agents.go` via `core.InTx` (`core.go:148-153`) | retry on 40001 and 40P01, four tries, no backoff | correct | bounded; the lock is taken again on each try |
| `conversations/postgres/store.go:796`, `retention.go:211-231`, `persistence/postgres/store.go:239-245`, `reconcile.go:199,432`, `engine.go:115-131` | `FOR UPDATE SKIP LOCKED` claims | correct | held to commit, or one autocommit statement with an epoch fence |

Observation behind the two lock tests. The first version of the check, run right after a cancelled wait, saw advisory-lock entries of the cancelled connections. They disappear within 2 s: pgx closes the client connection on cancel, but the server backend, blocked in the lock wait, notices only when it wakes, may be granted the lock for an instant and exits, which releases it. The tests therefore assert that no entry remains after 2 s, not instantly. How long an orphaned backend can live was not measured; it could briefly delay another migrator. A test for a failing unlock was not written (no seam to kill the backend between lock and unlock).

## 2. Shutdown

Each process is told to stop with SIGTERM. Kubernetes sends SIGKILL after `terminationGracePeriodSeconds`; the charts set none before this change, so the default of 30 s applied (assumed from Kubernetes behaviour, not run on a cluster).

| Process | Finding | Class |
|---|---|---|
| Gateway (`runtime/internal/gateway/gateway.go:234-256`, `protocol/server/serve/serve.go:293-323`) | `/readyz` turns 503 before `http.Shutdown`; 30 s drain, then 2 s gRPC grace and `Stop`. Agent turns are not cancelled; leases expire | correct |
| Gateway pool close (`gateway.go:212-231`) | `pgxpool.Close` blocks until connections return | risk |
| Engine (`runtime/internal/dataplane/engine_role.go`, `engine.go:289-311`) | a cancelled pass releases its claim on a detached 5 s context | correct |
| Engine readiness | `/readyz` checks the database only and does not turn 503 on SIGTERM | risk |
| Executions role (`runtime/controlplane/internal/server/executions.go:36,57-79`) | on SIGTERM `GracefulStop` bounded at 10 s (`executionsGRPCBound`), then `Stop`; on a serve error the `GracefulStop` at line 62 is unbounded; `store.Close` runs in a `defer` without a deadline, although the budget counts the close bound for it | gRPC stop on SIGTERM: bounded; error-path `GracefulStop` and close: risk (section 5, item 6) |
| Fleets role (`runtime/controlplane/internal/server/fleets.go:153-255`) | #175: `GracefulStop` without a bound while `FleetWatch` streams were open: the role never reached HTTP shutdown. #216: one bounded stop sequence (`stop_sequence.go`): the loopback HTTP gateway close and the HTTP Shutdown share 10 s, then gRPC 10 s, then both pools under 5 s | **bug, fixed** |
| Dispatch role (`dataplane/dispatch.go`) | returned on cancel without awaiting the outbox worker and the HTTP goroutine; deferred closes could run under `DispatchOne` | **bug, fixed** |
| Fleet agent (`operator/app/fleetagent/main.go`) | telemetry `Shutdown` on `context.Background()`; pool and coordinator closes unbounded | **bug, fixed** |
| Charts | no `terminationGracePeriodSeconds`; the gateway's 30 s drain plus its 5 s telemetry flush already exceeded the default | **bug, fixed** |
| Accounts role (`runtime/controlplane/internal/server/accounts.go:94-254`) | #216: `/readyz` turns 503 at SIGTERM and the role keeps serving for the 3 s drain pause; `/healthz` stays 200 on purpose; then HTTP Shutdown 10 s, native gRPC 8 s, then both pools and the in-process Control API gRPC under 5 s. Left: the in-process gRPC stop runs asynchronously, background goroutines are not awaited (section 5, item 6) | fixed; gaps: risk |
| Operator (`operator/app/operator/main.go`) | relies on the controller-runtime shutdown timeout; its default was not read | not checked |
| Migration | not a Job: an init container of the control plane and the gateway (`controlplane.yaml:48-54`, `gateway.yaml:69-75`) | correct |

## 3. What this change fixed, and the evidence

| Fix | Test | Red before the fix |
|---|---|---|
| Fleets: in #175 a bounded `GracefulStop` then `Stop`. Replaced in #216 by the role's stop sequence (`runtime/controlplane/internal/server/stop_sequence.go`, `roleStop`), used on every return path: loopback gateway close and HTTP Shutdown (10 s), gRPC (10 s, `shutdown.StopGRPC`), then the pools (5 s) | `stop_run_integration_test.go`: `TestFleetsRoleExitsCleanAtItsBoundWithAnOpenWatchStream`, `TestFleetsRoleExitsCleanWithAnOpenHTTPWatch`, `TestFleetsRoleStopsWhatItStartedWhenALaterStepFails`; `stop_sequence_test.go` (unit; `TestRoleStopFreesAGRPCListenerThatWasNeverServed` and `TestRoleStopFreesAnHTTPListenerThatWasNeverServed` failed before the listeners were registered as close steps). The #175 test `fleets_shutdown_test.go` was removed with `stopFleetServers` | #175: yes ("an open watch stream blocks the drain"); for the #216 replacement not re-checked by reverting |
| Dispatch: `superviseDispatch` cancels and awaits the worker and the HTTP server before the deferred closes, gives up after `dispatchShutdownBound` (20 s) with an error | three tests in `dataplane/dispatch_test.go` (waits for the worker, gives up after the bound, returns the first error) | compile-level only when written; the reviewer later confirmed that putting the old return-on-cancel back makes two of the three tests fail, while `ReturnsTheFirstError` also passes on the old logic |
| Fleet agent: telemetry flush bounded to 5 s, pool and coordinator closes bounded to 5 s and logged by name on timeout | `operator/app/fleetagent/shutdown_test.go` tests the two helpers (`shutdownTelemetry`, `closeWithin`) | compile-level only; the three `defer` lines in `main.go` that use the helpers are covered by build and vet only, so reverting them would pass every test |
| Charts: `terminationGracePeriodSeconds` is a value of each chart (control 45, data 60) on the control plane pod and every data plane Deployment; `scripts/helm-check.sh` fails when a rendered Deployment of the data chart lacks it | `make helm-check` renders the default settings, which contain only the fleet agent and the operator; the gateway and engine Deployments were rendered by hand (60 s) and `dataplane.yaml` was not rendered | the check was written together with the setting |

Exit code: the dispatch role now returns the first error. A shutdown error of the HTTP server (`platform/httpserver/server.go:53-56`) or the 20 s bound timeout ends a SIGTERM with exit code 1; before it ended with 0. A clean stop still exits 0.

Not changed on purpose: the context of `Release` and `Complete` in `domain/executions/service.go:137,150` and `persistence/postgres/store.go:331`. On a cancelled context the claim stays `LEASED` until `lease_until`. Re-dispatching a stale `LEASED` claim is safe because the harness deduplicates by DispatchID (`runtime/internal/dataplane/dispatch/dispatch.go:43`, read; whether the dedup holds under every ambiguous outcome was not tested). Whether a claim should be released on a detached context is a decision under ADR 0002 and is left to the owner.

## 4. Shutdown budget

### 4.1 Control plane pod (issue #216, slice 1)

The roles of one process stop in parallel; the steps of one role run one after the other, so a role's bound is the sum of its steps (`roleBound` in `runtime/controlplane/internal/server/shutdown_config.go`). The accounts, fleets and reconciler roles (`accounts.go:95`, `fleets.go:154`, `fleets.go:52`) each register what they open in one stop sequence (`roleStop`, `runtime/controlplane/internal/server/stop_sequence.go`) that runs on every return path of that role: steps that must end before HTTP, each HTTP Shutdown, each gRPC stop (`shutdown.StopGRPC`, `runtime/internal/platform/shutdown/stop.go`), then all closes at once under the role's one close deadline (`shutdown.CloseAll`). Every listener such a role opens (the fleets gRPC and HTTP listeners, the native API listener) is registered as a close step right after `net.Listen`: a start that fails before `Serve` has taken the listener otherwise leaves it to `Serve`, which closes it only after the role returned (`GracefulStop` finds no listener; `http.Server.Shutdown` does not know it), so the address stayed bound past the return (seen in CI on Linux). The close runs after the server stops, and a listener the server already closed is no error. The executions role uses no `roleStop`: it stops its gRPC server itself (`executions.go:57-74`) and closes its store in a `defer` (`executions.go:36`). After all roles stopped, `runtime/controlplane/app/main.go` flushes telemetry under its own bound.

| Part | Steps, in seconds | Bound |
|---|---|---|
| Accounts | 3 drain pause (`/readyz` 503, still serving) + 10 HTTP Shutdown + 8 native gRPC + 5 closes | 26 |
| Fleets | 10 HTTP Shutdown (the loopback HTTP gateway close shares this first deadline) + 10 gRPC + 5 closes, so 20 before the closes | 25 |
| Executions | 10 `GracefulStop` + 5 close; the close is counted but not enforced (`store.Close` has no deadline) | 15 |
| Reconciler | 5 closes | 5 |
| Telemetry flush | after all roles | 5 |
| Fixed margin | process exit, scheduling, a slow node (`shutdownMargin`) | 10 |
| **Pod** | longest role 26 + 5 + 10 | **41 of 45** (`terminationGracePeriodSeconds`) |

Settings (Go durations, read once at startup for all roles, whichever run; `deploy/helm/robotelos-control/values.yaml`, `shutdown.*`):

| Environment variable | Helm value | Default |
|---|---|---|
| `ROBOTELOS_SHUTDOWN_READINESS_DELAY` | `shutdown.readinessDelay` | 3s; 0 turns the pause off |
| `ROBOTELOS_SHUTDOWN_ACCOUNTS_HTTP_TIMEOUT` | `shutdown.accountsHTTPTimeout` | 10s |
| `ROBOTELOS_SHUTDOWN_NATIVE_GRPC_TIMEOUT` | `shutdown.nativeGRPCTimeout` | 8s |
| `ROBOTELOS_SHUTDOWN_CLOSE_TIMEOUT` | `shutdown.closeTimeout` | 5s |
| `ROBOTELOS_SHUTDOWN_FLEETS_GRPC_TIMEOUT` | `shutdown.fleetsGRPCTimeout` | 10s |
| `ROBOTELOS_SHUTDOWN_FLEETS_HTTP_TIMEOUT` | `shutdown.fleetsHTTPTimeout` | 10s |
| `ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT` | `shutdown.telemetryTimeout` | 5s |
| `ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS` | `terminationGracePeriodSeconds` (the chart passes the pod's value) | unset = 45 |

The executions gRPC bound (10 s) is a constant, not a setting. The process refuses to start (exit 2) on a value that is not a duration, a bound under 100ms, a negative readiness delay, a grace period that is not a positive whole number, and when the longest role plus the telemetry flush plus the 10 s margin exceeds the grace period. The chart renders any values; `scripts/helm-check.sh` checks the defaults (41 of 45) and that an over-budget value is detected, and the process refuses it at startup.

Exit status of the roles that use `roleStop` (accounts, fleets, reconciler): a gRPC server that had to be stopped hard is logged by name and is not an error (exit 0; a fleet watch stream lives as long as its agent, so a forced stop is the normal end of a rollout). An HTTP Shutdown that runs out of its bound (its connections are then cut with `Close`), a before-HTTP step that is abandoned (such as the fleets loopback HTTP gateway close; `CloseAll` at `stop_sequence.go:93,99` joins it into the error) and a close that is abandoned are returned as wrapped errors, and the process exits 1. The executions role does not follow these rules: its forced `Stop` (`executions.go:71-72`), the unbounded `GracefulStop` on a serve error (`executions.go:62`) and its `store.Close` (`executions.go:36`) log nothing, and after `ctx.Done` it never reads the error of its HTTP Shutdown (`executions.go:50,57-74`; `platform/httpserver/server.go:53-56`), so an HTTP expiry there does not make the process exit 1.

Findings, each labelled by how it is known:

- Measured (integration tests on this branch, `-tags=integration`, Docker on Windows; see the PR for the run): the accounts role answers `/readyz` 200 and then 503 from SIGTERM while requests still succeed during the drain pause, stops what it opened on every early return, and stops an open native gRPC stream at its bound (`accounts_stop_integration_test.go`); the fleets role exits cleanly at its bound with an open gRPC or HTTP watch, stops what it started when a later step fails, and the accounts role fails when its HTTP Shutdown runs out of time (`stop_run_integration_test.go`).
- Read in source (Go 1.27.4 `net/http/server.go`): a request read on a connection after `Shutdown` started is dropped without a response (`c.server.shuttingDown()` in the serve loop, about line 2080), which is why readiness turns 503 before the Shutdown and not with it; and `closeIdleConns` treats a new connection that sent no request as idle only after 5 s (about line 3335), so an idle fresh TCP connection holds `Shutdown` for about 5 to 6 s of the 10 s accounts bound.
- Not verified: whether the kubelet sees the 503 within the 3 s pause (the default probe period is 10 s, so a short pause often goes unseen); whether endpoints are removed on pod deletion before the pause ends; any of it on a live cluster.

Known gaps of slice 1: the in-process Control API gRPC server behind the REST gateway (`runtime/controlplane/internal/web/auth/controlapi.go`) is stopped by a cancel whose `GracefulStop` runs asynchronously, outside the bounded sequence; the executions `store.Close` is outside the budget it is counted in; `roles.Run` cancels all roles when one fails, so accounts also takes its drain pause then; the executions role has the same listener race as fleets had: when its HTTP server fails at once, the `GracefulStop` at `executions.go:62` can run before `Serve` (`executions.go:53`) takes the listener of `executions.go:41`, and the address stays bound until that goroutine runs, after the role returned (the bounded path at `executions.go:68` has the same window).

### 4.2 Other pods

| Process | Bound, in seconds | Source |
|---|---|---|
| Dispatch | 20 | `runtime/dataplane/dispatch.go` (`dispatchShutdownBound`) |
| Gateway | 30 drain context, which contains the 2 s gRPC grace, + 5 telemetry = 35; issue #216 slice 3 | `runtime/dataplane/gateway/config.go`, `protocol/server/serve/serve.go:298-313` |
| Fleet agent | 5 + 5 + 5 | `operator/app/fleetagent/shutdown.go` |
| Engine | up to 20 for the progress emitter (not bounded as a whole); unchanged, issue #216 slice 2 | `runtime/dataplane/engine/progress.go` |

The data plane chart sets 60 s. The engine's emitter wait has no overall deadline (see section 5).

## 5. Deferred risks and follow-ups

No issue has been filed for these; drafts only until the owner allows filing. Each is a plausible failure path, none was reproduced.

1. **Bounded by #215 at the sites listed in section 7; the other `FOR UPDATE` sites were not reviewed.** Row-lock waits (`FOR UPDATE`, about 20 statements by grep, e.g. `engine.go:716`, `agents.go:788`, `deploy.go:211`) were bounded only by the request context; the control plane set no `lock_timeout`. A connection-level `lock_timeout` (section 7) now bounds them on every production pool.
2. `engine/submit.go:106` derives its advisory key with `hashtext` (32 bit) while all others use `hashtextextended`; a collision only causes waiting.
3. **Bounded by #215 (per-batch transaction with the retention bound; no `SKIP LOCKED` because the role has only SELECT and DELETE).** The retention sweep `DELETE` (`retention.go:262-276`) had no `lock_timeout` and no `SKIP LOCKED`; an open transaction holding a row blocks a pass until its context ends.
4. **Bounded by #215 for the DDL after the lock is granted (60 s, `--lock-timeout`); the advisory-lock wait itself stays bounded by the caller context on purpose, so a second migrator keeps waiting.** Migration DDL (`migrate.go:301-327`) waits for `ACCESS EXCLUSIVE` without `lock_timeout` and queues later runtime queries on that table; the 2 minute migration timeout is the only bound.
5. **Bounded by #215.** `ExtendLease` (`conversations/postgres/store.go:823`) was a plain update without `lock_timeout`.
6. Control plane, after #216 slice 1 (section 4.1): the in-process Control API gRPC stop is asynchronous and outside the bounded sequence; accounts background goroutines are not awaited; the executions `store.Close` is not bounded and its error-path `GracefulStop` is unbounded; the executions gRPC listener (`executions.go:41`) is not closed by the role itself, so a stop that runs before `Serve` takes it leaves the address bound after the role returns (moving the role onto `roleStop` would close it); `roles.Run` cancels all roles when one fails, so accounts also pauses then.
7. Engine: `/readyz` does not turn 503 on SIGTERM; the progress emitter wait is bounded only per line (20 s), not as a whole.
8. Gateway `Close` calls an unbounded `pgxpool.Close`; the shared 5 s telemetry flush context can be spent by the first exporter.
9. Release and Complete on a cancelled context (section 3), an ADR 0002 decision.
10. **Done in #215: `migrate.LockName`.** The lock key string `robotelos.migrate` exists as a literal in four places; a shared constant would remove the duplication.

## 6. Runbook

- Termination: set `terminationGracePeriodSeconds` in the chart values (`deploy/helm/robotelos-control/values.yaml`, `deploy/helm/robotelos-data/values.yaml`) at least to the largest role bound of section 4 plus the telemetry flush and, for the control plane, the fixed 10 s margin (section 4.1); the control plane refuses to start otherwise. `scripts/helm-check.sh` (`make helm-check`) verifies that the pods set it. In the roles that use `roleStop` (accounts, fleets, reconciler; not executions), a step that ran out of its bound logs one of three lines, each with the step's name in the attribute `step`: `a shutdown step did not end within its bound` (`shutdown.CloseAll`, `runtime/internal/platform/shutdown/shutdown.go:30`) for a close step and for a before-HTTP step such as `fleet HTTP gateway`; `an HTTP server did not shut down within its bound; its connections are cut` (`stop_sequence.go:104`); `a gRPC server did not drain within its bound and was stopped hard; cut calls have an unknown outcome for their clients` (`runtime/internal/platform/shutdown/stop.go:59`).
- Listener close: separate from those three bound overruns, the same roles (accounts, fleets, reconciler; not executions) log `a listener did not close`, with the listener's name in `step` and the error in `error` (`stop_sequence.go:80`), when closing a listener they registered with `roleStop.listener` fails with an error other than `net.ErrClosed`. Today accounts registers its native gRPC listener (`native.go:132`, when the native API is on) and fleets its gRPC and HTTP listeners (`fleets.go:198,212`); the reconciler opens no listener. It is a close error, not a bound overrun: it does not fail the role and does not change the exit status. A listener the server already closed is not logged.
- A stuck migration: the advisory key is `robotelos.migrate`. List holders with `SELECT pid, granted FROM pg_locks WHERE locktype = 'advisory'`. After a cancelled migration, entries of the cancelled connection can remain for up to a few seconds; a longer-lived entry is a real holder.
- A role that does not stop: look for the log lines of the bounded stops (`dispatch role did not stop in time`, the fleet agent's close timeout by resource name).

## 7. Lock bounds added for issue #215 (what is and is not covered)

- Mechanism (final form): `lock_timeout` is a **connection-level** setting sent as a startup parameter in the database URL (`internal/pgdsn.WithLockTimeoutDSN`, integer milliseconds), not a `set_config` per transaction. The per-transaction variant cost one extra round trip per transaction (the round-trip scenario test went from 15/29 to 20/38 `Exec` calls); the startup parameter costs none. `pglock.Classify` turns SQLSTATE 55P03 into an error with `errors.Is(err, pglock.ErrLockTimeout)`.
- Setting: `ROBOTELOS_DB_LOCK_TIMEOUT` (Go duration, default `10s` = `pglock.DefaultBound`; `0` or less than 1 ms is refused at startup because 0 means "wait forever"). It is read by the control plane server (accounts, reconciler, fleets), the data plane (engine, dispatch, gateway, intake: `ROBOTELOS_INTAKE_DATABASE_URL` in `runtime/dataplane/intake_role.go`), the executions role, retention and the fleet agent. The default is a choice of this change, not an owner decision. A pooler in transaction mode between a service and PostgreSQL could drop startup parameters; no pooler is in the repository and this is unverified.
- Where it applies: every pool opened by the roles above; `core.InTx` never retries a lock timeout. Retention and `ExtendLease` additionally keep their own configured per-transaction bound (existing configuration; values of 1 µs to 999 µs would make every batch fail, no production caller sets them).
- Exemptions on purpose: **migrations** run without the pool default; the session sets `lock_timeout = 0` before taking the advisory lock (a `pg_try_advisory_lock` loop with backoff), then 60 s after it is granted (`migrate.WithLockTimeout`, `--lock-timeout`), reset before the unlock, and the connection is discarded if reset or unlock fails. The wait for the advisory lock itself is **not** bounded (a second migrator queued behind a long migration must keep waiting, contract of `migrate.Apply`), so the issue line "a second migrate run returns a lock error within the bound" is deliberately not implemented. **Voice sync** holds a session advisory lock across a network call; a second sync gets a classified lock timeout (REST 503) instead of waiting.
- Engine `recordTx` (the outcome write after an external call): it now takes the run row first, as `commit` does. Before, it updated the operation row and then the run row, the reverse order, which deadlocked in a test (SQLSTATE 40P01, red before the fix). It retries up to 3 attempts (50 ms, 100 ms) on a lock timeout or a deadlock. **Trade-off:** the recording wait was unbounded and is now bounded (up to about 3 x the lock bound). When all attempts fail, a model operation returns to `AUTHORIZED` and is asked again; a capability goes `DISPATCHING` to `UNKNOWN` and is reconciled; reconcile may ask a retry-safe capability again under the same key when its lookup finds nothing. A known SUCCEEDED result can therefore fall back to UNKNOWN.
- Error mapping: `platformapi.toStatus` maps a lock timeout to `Unavailable` (REST 503). The accounts service is not called through `platformapi`: `bearerauth.AuthFunc` and `web/auth/oidc.go` still turn a `ProvisionIdentity` lock timeout into Internal and HTTP 500. Mapping it is a follow-up in those two packages.
- Locks kept after review (a lock-reduction study): the engine run-row lock (it is the fence), the submit open-goals lock, the `SKIP LOCKED` claims, the migrate and voice session locks, the prompt and skill name locks (they serialise the naming in `Duplicate`; removing them breaks the concurrent-duplicate test), the account identity lock (the upsert is `ON CONFLICT DO UPDATE`, so a unique key would raise no error) and the conversation command-key lock (removing it turns an idempotent replay into an error unless the store replays the receipt after a 23505). Lock-free designs for the last three are possible follow-ups, not done here.
- Not changed: the submit key (`hashtext`) stays, because changing it breaks mutual exclusion during a rolling update; a rollout-safe design is needed first (issue #215).
- Not covered: the other `FOR UPDATE` sites that are not listed above (the count of sites in item 1 was a grep count, not a reviewed list), other writes that follow an external call (the conversation reply append, the persistence store) which were not examined against the 10 s default, the lock waits of cancelled contexts (not tested), the gRPC mapping in the fleetsync observation call (`Internal`), and the `devstack`, `cli/run.go`, `gateway/devstore` and `migratecmd/roles.go` openers.
