# PostgreSQL locking, migration coordination and graceful shutdown: audit

> Status: IMPLEMENTED | 2026-12-06 | Audit of issue #175 read in the code at the paths named below on 2026-12-06 and not re-read since; the four fixes are covered by the tests named in section 3. Not verified: live-cluster termination behaviour, pgx cancel internals beyond the integration tests, `runFleets` and `runDispatch` end to end.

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
| Executions role (`executions.go:55-73`) | `GracefulStop` bounded at 10 s, then `Stop` | correct |
| Fleets role (`fleets.go`) | `GracefulStop` without a bound while `FleetWatch` streams were open: the role never reached HTTP shutdown | **bug, fixed** |
| Dispatch role (`dataplane/dispatch.go`) | returned on cancel without awaiting the outbox worker and the HTTP goroutine; deferred closes could run under `DispatchOne` | **bug, fixed** |
| Fleet agent (`operator/app/fleetagent/main.go`) | telemetry `Shutdown` on `context.Background()`; pool and coordinator closes unbounded | **bug, fixed** |
| Charts | no `terminationGracePeriodSeconds`; the gateway's 30 s drain plus its 5 s telemetry flush already exceeded the default | **bug, fixed** |
| Accounts role (`server/accounts.go:156-190`) | `/healthz` always 200 and no drain step; `pool.Close` unbounded; background goroutines not awaited; native gRPC `stopNative` is an unbounded `GracefulStop` | risk |
| Operator (`operator/app/operator/main.go`) | relies on the controller-runtime shutdown timeout; its default was not read | not checked |
| Migration | not a Job: an init container of the control plane and the gateway (`controlplane.yaml:48-54`, `gateway.yaml:69-75`) | correct |

## 3. What this change fixed, and the evidence

| Fix | Test | Red before the fix |
|---|---|---|
| Fleets: `stopFleetServers` runs `GracefulStop`, waits up to `fleetsDrainBound` (10 s), then `Stop`, then shuts HTTP down; the error path uses it too | `TestShutdownIsBoundedWhileAFleetWatchStreamIsOpen` (`server/fleets_shutdown_test.go`): a real gRPC watch stream stays open; shutdown must return after the bound and the client must see an error | yes, behaviour: "an open watch stream blocks the drain" |
| Dispatch: `superviseDispatch` cancels and awaits the worker and the HTTP server before the deferred closes, gives up after `dispatchShutdownBound` (20 s) with an error | three tests in `dataplane/dispatch_test.go` (waits for the worker, gives up after the bound, returns the first error) | compile-level only when written; the reviewer later confirmed that putting the old return-on-cancel back makes two of the three tests fail, while `ReturnsTheFirstError` also passes on the old logic |
| Fleet agent: telemetry flush bounded to 5 s, pool and coordinator closes bounded to 5 s and logged by name on timeout | `operator/app/fleetagent/shutdown_test.go` tests the two helpers (`shutdownTelemetry`, `closeWithin`) | compile-level only; the three `defer` lines in `main.go` that use the helpers are covered by build and vet only, so reverting them would pass every test |
| Charts: `terminationGracePeriodSeconds` is a value of each chart (control 45, data 60) on the control plane pod and every data plane Deployment; `scripts/helm-check.sh` fails when a rendered Deployment of the data chart lacks it | `make helm-check` renders the default settings, which contain only the fleet agent and the operator; the gateway and engine Deployments were rendered by hand (60 s) and `dataplane.yaml` was not rendered | the check was written together with the setting |

Exit code: the dispatch role now returns the first error. A shutdown error of the HTTP server (`platform/httpserver/server.go:53-56`) or the 20 s bound timeout ends a SIGTERM with exit code 1; before it ended with 0. A clean stop still exits 0.

Not changed on purpose: the context of `Release` and `Complete` in `domain/executions/service.go:137,150` and `persistence/postgres/store.go:331`. On a cancelled context the claim stays `LEASED` until `lease_until`. Re-dispatching a stale `LEASED` claim is safe because the harness deduplicates by DispatchID (`runtime/internal/dataplane/dispatch/dispatch.go:43`, read; whether the dedup holds under every ambiguous outcome was not tested). Whether a claim should be released on a detached context is a decision under ADR 0002 and is left to the owner.

## 4. Shutdown budget

The bounds a role may use, in seconds, before the 5 s telemetry flush:

| Process | Bound | Source |
|---|---|---|
| Executions, fleets | 10 | `executions.go`, `fleets.go` |
| Dispatch | 20 | `dispatch.go` (`dispatchShutdownBound`) |
| Gateway | 30 drain + 2 gRPC grace | `gateway/config.go:231`, `serve.go:306-313` |
| Fleet agent | 5 + 5 + 5 | `fleetagent/shutdown.go` |
| Engine | up to 20 for the progress emitter (not bounded as a whole) | `progress.go:70-74` |

The roles of one process run in parallel, so the bound of a pod is the largest role plus the flush: 37 s for the gateway. The charts therefore set 60 s for the data plane and 45 s for the control plane, a margin for the unbounded pool closes. The engine's emitter wait has no overall deadline (see section 5).

## 5. Deferred risks and follow-ups

No issue has been filed for these; drafts only until the owner allows filing. Each is a plausible failure path, none was reproduced.

1. **Bounded by #215 at the sites listed in section 7; the other `FOR UPDATE` sites were not reviewed.** Row-lock waits (`FOR UPDATE`, about 20 statements by grep, e.g. `engine.go:716`, `agents.go:788`, `deploy.go:211`) were bounded only by the request context; the control plane set no `lock_timeout`. A connection-level `lock_timeout` (section 7) now bounds them on every production pool.
2. `engine/submit.go:106` derives its advisory key with `hashtext` (32 bit) while all others use `hashtextextended`; a collision only causes waiting.
3. **Bounded by #215 (per-batch transaction with the retention bound; no `SKIP LOCKED` because the role has only SELECT and DELETE).** The retention sweep `DELETE` (`retention.go:262-276`) had no `lock_timeout` and no `SKIP LOCKED`; an open transaction holding a row blocks a pass until its context ends.
4. **Bounded by #215 for the DDL after the lock is granted (60 s, `--lock-timeout`); the advisory-lock wait itself stays bounded by the caller context on purpose, so a second migrator keeps waiting.** Migration DDL (`migrate.go:301-327`) waits for `ACCESS EXCLUSIVE` without `lock_timeout` and queues later runtime queries on that table; the 2 minute migration timeout is the only bound.
5. **Bounded by #215.** `ExtendLease` (`conversations/postgres/store.go:823`) was a plain update without `lock_timeout`.
6. Accounts role: `/healthz` stays 200 during shutdown, background goroutines are not awaited, `pool.Close` and native gRPC `GracefulStop` are unbounded.
7. Engine: `/readyz` does not turn 503 on SIGTERM; the progress emitter wait is bounded only per line (20 s), not as a whole.
8. Gateway `Close` calls an unbounded `pgxpool.Close`; the shared 5 s telemetry flush context can be spent by the first exporter.
9. Release and Complete on a cancelled context (section 3), an ADR 0002 decision.
10. **Done in #215: `migrate.LockName`.** The lock key string `robotelos.migrate` exists as a literal in four places; a shared constant would remove the duplication.

## 6. Runbook

- Termination: set `terminationGracePeriodSeconds` in the chart values (`deploy/helm/robotelos-control/values.yaml`, `deploy/helm/robotelos-data/values.yaml`) at least to the largest role bound of section 4 plus 5 s. `scripts/helm-check.sh` (`make helm-check`) verifies that the pods set it.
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
