# Learnings from DBOS Transact (Go) about PostgreSQL

> Status: HISTORICAL (record) | 2026-11-25 | Background reading of 2026-11-12; not a decision. Robotelos adopts no external durable engine (ADR 0002) and keeps control plane work on PostgreSQL rows (ADR 0017).

Status: background, 2026-11-12. We do **not** rebuild DBOS workflows and do not depend on it. This document records what its Postgres usage teaches us for the
conversation journal, the agent-turn queue (slice 3, step 4) and the engine (ADR 0002). Source: `github.com/dbos-inc/dbos-transact-golang` (MIT), main branch, 2026-11-12. Second reading: `system_database.go` (all but three gaps of about 117 characters),
`queue.go`, `recovery.go`, `notifier.go`, `retry.go`, `dialect.go`, the relevant parts of `workflow.go`, the migrations 1, 3, 10, 21, 39, 43, 44, 109 to 111, 113, 115, 117 and 122,
and the chaos tests. Not read: the other migrations, the SQLite code, `auto_upgrade.go`, `scheduler.go`, `debouncer.go`, the docs and the last 16 KB of `dbos.go`.
The reading was done through a fetch agent, so some SQL is condensed. Pool settings in the first table come from a summary, not from the code verbatim.

## What it does

| Area | DBOS practice |
|---|---|
| Work claiming | Select candidates with `FOR UPDATE SKIP LOCKED` (`NOWAIT` for shared limits), then a **separate guarded `UPDATE`** (`WHERE status = ENQUEUED`) that sets status, executor id, owner xid, start time and an attempt counter. The transaction **commits only if something was claimed**, to avoid WAL bloat and advancing the transaction id. Returned rows are re-ordered by the candidate order because `RETURNING` order is unspecified. |
| Isolation | `READ COMMITTED` for local limits, `REPEATABLE READ` for shared limits, `SERIALIZABLE` only for global limits on partitioned queues. No retry loop in the dequeue; the caller sees the error. |
| Crash recovery | Pending rows of a dead executor are put back to `ENQUEUED` by executor id; after a maximum number of recovery attempts they become dead-lettered (`MAX_RECOVERY_ATTEMPTS_EXCEEDED`). Deadlines are cancelled by a sweep with `FOR UPDATE SKIP LOCKED`. |
| Error classes | Retryable: connection errors (`08xxx`, `57P01`-`57P03`, idle-in-transaction `25P03`) and network errors, **never** context cancellation or deadline. Transaction retry (`40001`, `40P01`) is opted into per call site. Lock timeouts (`55P03`) are a contention class. Retry policy for system calls: exponential, base 1 s, factor 2, cap 120 s, jitter 0.75 to 1.25. |
| Idempotency | A message id is `<idempotency key>::<destination>` with `INSERT ... ON CONFLICT DO NOTHING`; events are upserts keyed by `(workflow, key)` plus a history row. A comment says to order by the unique id and not by `created_at`, because timestamps can tie within a millisecond. |
| Streams | Primary key `(workflow_uuid, key, offset)`; the offset is computed as `COALESCE(MAX(offset), -1) + 1` inside the `INSERT`; a close sentinel ends the stream; reads are `offset >= $n ORDER BY offset`. Concurrent writers would collide on the key (not verified against tests). |
| `LISTEN/NOTIFY` | Three channels, payload `"id::key"`. One pooled connection `LISTEN`s for its whole life (so it takes a pool slot permanently). The sender coalesces notifications every 10 ms into one `pg_notify(...)` over an `unnest` array, sends **only after commit**, and **drops** a batch that fails. On reconnect it re-acquires with backoff and wakes **all** waiters, which re-query. Waiters always re-check the database after a wake; a 60 s fallback re-check exists; dialects without `LISTEN` poll every second. |
| Time | Timestamps are `bigint` epoch milliseconds, defaulted and compared **with the database clock** (`now()`), including claims, deadlines and completion; a few delays use the application clock. |
| Schema versions | One `dbos_migrations` row with a version number; numbered migrations with gaps; ordinary migrations run in one transaction together with the version bump; **online** ones (`CREATE/DROP INDEX CONCURRENTLY`) run outside a transaction, first drop `INVALID` indexes left by a crash, and must be safe to re-run. |
| Indexes | Partial and covering indexes for the hot path: `WHERE status IN ('ENQUEUED','PENDING')` with `INCLUDE (...)`, partition-aware variants, replaced by build-then-drop. Retention columns and indexes (`retention_timestamp`) exist for a payload sweep. |
| Pool | A separate pool for the system database, bounded connections (20), connection lifetime 1 h, idle 5 min, connect timeout 10 s, `idle_in_transaction_session_timeout` 1 min. |

## Deeper reading: how the claim, recovery and step logic really work

**Claim** (`DequeueWorkflows`). The number of rows to claim is the minimum of up to five bounds (worker concurrency minus local running, partition worker concurrency, rate-limit remaining counted as a **sliding window over `started_at`** rather than a token bucket, global concurrency and partition concurrency counted from `PENDING` rows). The isolation level depends on whether a limit is queue-wide: `SERIALIZABLE` for queue-wide limits on a partitioned queue, `REPEATABLE READ` for queue-wide or partition limits, `READ COMMITTED` otherwise. Candidates: `WHERE queue_name = $1 AND status = 'ENQUEUED' ... ORDER BY priority, created_at FOR UPDATE SKIP LOCKED LIMIT n` (`NOWAIT` for shared limits). Claim: `UPDATE ... SET status = 'PENDING', executor_id, owner_xid, started_at, recovery_attempts = recovery_attempts + 1, workflow_deadline = CASE ... WHERE workflow_uuid = ANY($ids) AND status = 'ENQUEUED' RETURNING workflow_uuid`. Commit only if something was claimed.

**Recovery** (`recoverPendingWorkflows`, `ReenqueueForRecovery`). `UPDATE ... SET status = 'ENQUEUED', started_at = NULL, owner_xid = NULL WHERE status = 'PENDING' AND executor_id = ANY(...) AND application_version = $v`, an exact version match. There is **no heartbeat and no lease**: recovery runs when a process with a matching executor id starts. `recovery_attempts` is incremented on every claim; above a maximum (default 100, and 0 means unlimited) the row becomes `MAX_RECOVERY_ATTEMPTS_EXCEEDED`.

**Queue runner** (`queue.go`). A supervisor reconciles one goroutine per queue every second. The polling interval backs off (factor 2, ceiling 120 s) **only on contention errors** (`40001`, `40P01`, `55P03`), with a jitter of ±5 %. Local concurrency is counted from in-memory active executions. Delayed work moves `DELAYED -> ENQUEUED` in a once-per-second sweep without a `LIMIT`.

**Step results** (`RunAsStep`, `RecordOperationResult`, `checkOwner`). Check for a recorded result, run the body, record it: steps are **at-least-once**. Recording first runs `SELECT owner_xid FROM workflow_status WHERE workflow_uuid = $1 FOR NO KEY UPDATE` (a stale owner fails), then `INSERT ... ON CONFLICT (workflow_uuid, function_id) DO NOTHING`; if nothing was inserted it reads the existing row: **identical** means success (a retry after a lost commit acknowledgement), anything else is a nondeterminism error. A transactional step runs inside a `SAVEPOINT` and commits its own writes together with its checkpoint.

**State machine.** Every transition is a guarded `UPDATE`: `PENDING -> SUCCESS/ERROR` needs `status = 'PENDING' AND owner_xid = $4`; `ENQUEUED -> PENDING` needs `status = 'ENQUEUED'`; `PENDING -> ENQUEUED` (recovery) needs the executor and version to match; cancel excludes only terminal states; resume clears `owner_xid`, which fences the running execution. A zero-row result means somebody else moved the row first.

**Retention.** `DeleteWorkflows` deletes three payload tables explicitly and relies on `ON DELETE CASCADE` for the rest; `retention_timestamp` columns and indexes exist for a payload sweep, but I did not find the sweeper.

**Tests.** CI runs `go test -race` against a `postgres:16` service container (no Testcontainers) and isolates tests by schema name. The chaos tests start a database container and a "chaos monkey" that **stops and restarts it** (0 to 2 s down, 5 to 40 s up) while 10,000 workflows run; a cancellation chaos test asserts that recorded steps are never re-executed. `goleak` checks for leaked goroutines.

### Bug-prone or surprising points we should not copy

1. The default executor id is `"local"`; two processes with defaults could recover each other's work (not confirmed at the call site).
2. No liveness signal: a dead executor's `PENDING` rows keep counting against concurrency until a process with that id restarts. **We use leases.**
3. Claimed but unrunnable work is not reverted (the registry misses): it stays `PENDING`. **A lease that expires puts it back.**
4. Cancel can overwrite a dead-lettered row (it excludes only three terminal states). **Our guards name every allowed source state.**
5. Resume accepts `PENDING` rows and fences a live execution whose earlier side effects still happen.
6. `WithMaxRecoveryAttempts(0)` means unlimited, not zero.
7. FIFO for messages is promised but not guaranteed: all rows of one transaction share one `now()`, and the consume query orders by that column alone. **We order by `seq`.**
8. Concurrent writers to one stream key can collide on the primary key; the error is not retryable. **Our row lock serializes them.**
9. A crash between commit and the notifier flush leaves event waiters on a 60 s fallback.
10. `TransitionDelayedWorkflows` runs in every process every second without a limit, and I found no index for `DELAYED`.
11. A failed dead-letter update leaves the claim in place.
12. The deletion documentation is broader than the code.

## Can we copy the code?

**Legally**, probably yes: the repository is MIT licensed, which allows use in an Apache-2.0 project as long as the copyright and licence notice stay with the copied code. If we ever copy a function or a larger SQL block, add the notice (a `THIRD_PARTY_NOTICES` entry and a licence marker on that file for the REUSE check) and keep the origin in a comment. AGENTS.md asks to check upstream licences before copying; I read the licence as MIT from the repository, but I did not open the `LICENSE` file itself.

**Practically**, mostly no. The code is built around its own schema (`workflow_status`, `operation_outputs`, executor and application-version columns), supports SQLite and CockroachDB through a dialect layer, and models a different domain. What we need for slice 3 is much smaller: a claim query for agent turns, a lease, recovery by lease expiry and a bounded retry. The valuable parts are patterns and a handful of SQL clauses, and we adapt those. The one thing worth taking nearly as is, with attribution, is the idea of the guarded claim (`SKIP LOCKED` candidates, then `UPDATE ... WHERE status = ...`) and the retry classification.

## What we took over now

| Learning | In our store |
|---|---|
| Do not commit a transaction that changed nothing | `finish` rolls back instead: a rejected command spares the database a commit, a transaction id and WAL. Waiters are not woken either. |
| Signal waiters only after the commit | `Update` and `Create` call `signal` after `COMMIT`. |
| Bound lock waits | `SET LOCAL lock_timeout` (default 10 s, `WithLockTimeout`). A stuck holder fails a waiter with `55P03`, which is retryable, instead of blocking it. Tested. |
| Use the lightest lock that serializes writers | `FOR NO KEY UPDATE` instead of `FOR UPDATE`: it does not block the key-share locks that the foreign keys take. |
| A hot row needs room for heap-only updates | `robotelos_conversations` has `fillfactor = 70`, because `head_seq` changes with every command. |
| Order by a unique sequence, not by a timestamp | Order is `seq`; `created_at` is informational. |
| Waiters re-read the database after every wake; a lost signal costs latency only | `Wait` polls (default 100 ms) in addition to the in-process wake. |
| Serialize tries of the same command | An advisory transaction lock keyed by the command, then a receipt lookup, then the work (`Create`); a unique primary key on receipts is the backstop. |

## Taken over since (steps 3 to 5)

| Learning | Where |
|---|---|
| Guarded claim: `SKIP LOCKED` candidate, then the `UPDATE`, in one statement; nothing is written when nothing is claimed | `ClaimTurn` |
| Ownership guard on completion; a stale owner fails | `CompleteTurn` (`ErrLeaseLost`), tested |
| A lease judged by the **database clock**; recovery when the lease expires; a bounded number of attempts, then a failed outcome (the dead letter) | `robotelos_agent_turns`, `MaxTurnAttempts` |
| A claim index that covers only claimable rows | `robotelos_agent_turns_claim_idx` |
| Post-commit, coalesced `NOTIFY`; a dedicated `LISTEN` connection; reconnect with backoff and wake every waiter; the poll remains | `WithNotify`, tested including a killed listener |
| Chaos tests: break the database while work runs, check invariants | `TestChaosDatabaseCutsWhileClientsWrite` (a connection-cutting proxy instead of restarting a container, so the address stays stable) |
| Version table, one transaction per migration with its version row, online migrations outside a transaction, an advisory lock | `runtime/internal/migrate` |
| Distinguish infrastructure failures from refusals; retry the former | a failed commit is a retryable error, not a `REJECTED` receipt |

The chaos test paid off at once: it found an infrastructure error (a failed history read) that the server had reported as an agent failure.

## Backlog, by slice

**Step 4, durable agent turns**
- Claim with `FOR UPDATE SKIP LOCKED` on candidates plus a guarded `UPDATE ... WHERE status = 'ENQUEUED'` that records an owner id, a lease and an attempt count; commit only if something was claimed.
- Use the **database clock** (`now()`) for leases and deadlines, so replicas with skewed clocks agree.
- Partial, covering index for the claim query (`WHERE status IN ('ENQUEUED','CLAIMED')`).
- Recovery by owner: a turn claimed by a dead worker goes back to the queue when its lease expires; after a bounded number of attempts it ends as a `failed` outcome (dead letter).
- Keep the **unique `(conversation_id, trigger_event_id, kind)`** so that a racing or recovered worker commits one reply.

**Step 5, wake-up across replicas**
- **Correction of an earlier version of this document, which recommended `NOTIFY` inside the committing transaction.** DBOS added a per-row `NOTIFY` trigger on its streams table (migration 39) and **removed it again** (migration 43) because a transaction that sends a notification takes a global lock on the notification queue at commit, which serializes commits; it moved events off the write path the same way (migration 44). So: no per-row triggers and no per-transaction `NOTIFY` on the hot path. Use a **post-commit, coalesced sender** like theirs (a batch every few milliseconds with `SELECT pg_notify($1, p) FROM unnest($2::text[])`), accept that a crash between commit and flush loses the wake-up, and rely on the poll. Measure before choosing between this and polling only.
- Use a **dedicated connection** for `LISTEN`, not one from the pool, so it does not take a slot permanently.
- On reconnect, back off, then wake every waiter so they re-read; keep the poll fallback; treat a missed notification as latency, never as loss.
- Payload is only the conversation id; payloads are limited to 8000 bytes.

**Errors and retries**
- Classify store errors: connection loss, `57P0x`, `40001`, `40P01` and `55P03` become retryable; context cancellation never does. Map them to a retryable protocol error so `client.Reliable` retries. Retry policy with jitter, as above.
- Set `idle_in_transaction_session_timeout` on the pool so a client that stalls inside a transaction cannot hold a conversation lock. The participation store (`runtime/dataplane/participationstore`) sets it for each of its transactions to half the owner's lease (robotelos/robotelos#750). Done for every pool built through `internal/pgdsn` (robotelos/robotelos#754): `ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT`, default 10 s, as a startup parameter; see section 8 of `lock-and-shutdown-audit.md` for the pools not covered.

**Schema management**
- Add a version table before the next migration; run index builds on big tables as online migrations (`CONCURRENTLY`, outside a transaction, clean up `INVALID` indexes). Our runner still executes every file on each run and relies on idempotent DDL.

**Retention (later)**
- A retention timestamp column and index per table that grows (events, receipts) and a sweeper ordered by it; decide redaction and retention rules first (open in the proposal).

## What we deliberately do differently

- **Row lock instead of computing the next sequence inside the `INSERT`.** The `COALESCE(MAX(...)) + 1` pattern (their streams) lets concurrent writers collide on the key; our per-conversation row lock serializes them and the primary key remains a safety net.
- **`json` (text) for events**, not `jsonb`, so the bytes of an event survive; `jsonb` reorders keys.
- **One transaction for events, receipt and agent work**, which is the point of ADR 0002; DBOS keeps workflow state and step results in its own system tables for its own purposes.
- **No dialect abstraction.** They support SQLite and CockroachDB; we target PostgreSQL only.

## Testing note

They test most of their database layer with a fake rows type and keep integration tests elsewhere (not read). We use Testcontainers for a real PostgreSQL, and the
conformance suite in `protocol/server/storetest` runs against both the in-memory and the PostgreSQL store. See `features/local-development.md` for running the
integration tests with Docker or Podman.

## Exception recorded 2026-11-18: two notifications sent inside a transaction

The advice above holds for a table written at a high rate. Two control-plane tables notify from inside the committing transaction, on purpose, because their write rate is that of a person's actions and what they announce must reach listeners only if the change commits: `fleet_revisions` (one notification per fleet revision, `robotelos_fleet_revision`) and `outbox_events` (one per statement that inserts events, `robotelos_outbox`, which wakes the reconciler). A transaction that sends a notification takes a lock at commit that serializes it with the others that do, so these two stay off any path that runs per conversation or per turn. The data database notifies the same way for `serving_releases` (`robotelos_serving_releases`), which changes only when an environment's release changes. Each notification is a hint: the listener also runs on a timer, and the table stays the truth.
