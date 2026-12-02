# Queues and schedulers on PostgreSQL

> Status: PROPOSED | 2026-11-25 | The agent-turn queue it describes is built (table `robotelos_agent_turns`). The delayed-job and schedule tables are a proposal: no such table exists in the migrations. Control plane background work: ADR 0017.

Status: assessment, 2026-11-12. The agent-turn queue (below) is built; the generic delayed-job and schedule tables are a proposal.

## What Supabase and DBOS offer

| | Queue | Scheduler |
|---|---|---|
| **Supabase** (from my own knowledge, not re-read for this document) | *Queues*, built on the **pgmq** extension: SQL functions to send, read with a visibility timeout, archive and delete messages; at-least-once; claims with `SKIP LOCKED`. | *Cron*, built on the **pg_cron** extension: SQL or HTTP calls run on a cron schedule inside the database. |
| **DBOS** (read: `system_database.go`, `queue.go`; scheduler code `scheduler.go` not read) | Queues are rows of the workflow table (`ENQUEUED` to `PENDING`), with priority, delay, deduplication, partitions, worker, global and rate limits; claimed with `SKIP LOCKED` and a guarded `UPDATE`. | Cron-style scheduled workflows. |

Both queue designs are the same idea: a table, a claim that skips locked rows, a visibility window or lease, at-least-once delivery. Neither is magic.

## What Robotelos needs

1. **Agent turns** (built, slice 3 step 4): work that must survive a crash between a commit and an agent's reply.
2. **Delayed work**: an obligation that expires, a wait that times out, a retry after a backoff, a retention sweep. Today an obligation's expiry is only checked when somebody answers it; nothing records that it expired.
3. **Recurring work**: a Goal that runs on a schedule, periodic maintenance, reconciliation of `UNKNOWN` operations (ADR 0002).
4. Later, the engine's own queue for executions (ADR 0002) and dispatch intents (the existing `robotelos_dispatch_outbox`).

## What exists now: the turn queue

`robotelos_agent_turns` plus `ClaimTurn`, `ExtendLease`, `CompleteTurn` in `store.Store`:

- queued **in the transaction that caused it**, claimable only after the commit;
- claimed with one statement (`FOR UPDATE SKIP LOCKED` candidate, then the `UPDATE`), oldest first, by a worker role that may cross accounts and can reach nothing else;
- a **lease** judged by the database clock; a heartbeat extends it; an expired lease makes the turn claimable again, with the attempt counted;
- the result and the completion commit in **one transaction**, guarded by the owner, and a unique key on `(conversation, cause, kind)` makes a duplicate impossible;
- after too many attempts the turn ends as a failed outcome.

It is tested against crashes (a worker killed while it holds a turn), concurrency (eight claimers, no turn twice) and a database that is cut again and again.

## Options for the rest

| Option | For | Against |
|---|---|---|
| **Our own tables**, the turn queue generalized | No dependency; transactional with the journal and the receipt; same role and row level security model; we already have the claim, lease, heartbeat and tests | We write and maintain it |
| **pgmq** | A ready SQL API; also usable from non-Go code | An extension: it must be installable everywhere we run PostgreSQL (managed services differ), it adds a second queue model beside ours, and enqueueing is not part of our journal transaction unless it lives in the same database and schema |
| **pg_cron** | Pure-SQL periodic jobs with no application code, good for maintenance such as dropping old partitions | An extension with the same availability question; it runs SQL, not Go; hard to test in our setup; the schedule lives outside our code |
| **River** (Go job library) | Mature features: retries, scheduling, unique jobs, periodic jobs | Pre-1.0 (v0.51.x when I looked), MPL-2.0 (a conscious decision next to Apache-2.0), a second job model, its own tables, no tenant separation of our kind |
| **`robfig/cron`** (in process) | Small | No persistence and no coordination between replicas; needs leader election; I would use at most its expression parser (licence not re-checked) |

## Recommendation

**Build on our own tables and the pattern we have.** The properties that matter here (enqueue in the same transaction as the journal, a worker role under row level security, tests against crashes) are the ones an external queue would make harder.

1. **Generalize the queue into jobs with `run_at`.** A `robotelos_jobs` table with `kind`, `account_id`, `payload`, `run_at`, `status`, lease and attempts, claimed with the same statement plus `AND run_at <= now()`. A delay is just a later `run_at` (DBOS does the same with a `DELAYED` state and a once-a-second sweep; a `run_at` filter avoids the sweep).
2. **Make expiry a fact.** When an approval is raised, enqueue a job at `expires_at`; the job appends the `robotelos.obligation` state event with status `expired` if it is still open. Clients then see the expiry, and the answer path does not have to guess.
3. **Schedules as rows.** `robotelos_schedules(id, account_id, cron, next_run_at, ...)`. A scheduler loop claims due rows with `SKIP LOCKED` (no leader needed: whoever claims a row advances `next_run_at` and enqueues the job in the same transaction), using the database clock. A Goal on a schedule is a schedule row that enqueues a "start goal run" job.
4. **Retention and sweeps** are jobs too, ordered by a retention timestamp (DBOS keeps one for this).
5. **Reach for an extension only for operations.** If operations later want `pg_cron` for partition maintenance or vacuum tuning, that is their call and independent of application scheduling.

## Open

- Index and claim details for `run_at` (partial index on `status` and `run_at`) and whether delayed and immediate work share one table.
- Fairness across accounts: today the oldest turn wins; a busy account can starve others. Per-account limits (DBOS has per-queue and per-partition limits) are a later step.
- Whether schedules belong to the `control` or the `engine` role (see `deployment-units.md`).
