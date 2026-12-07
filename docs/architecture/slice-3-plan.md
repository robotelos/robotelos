# Slice 3 plan: a durable conversation service in the Runtime

> Status: HISTORICAL (record) | 2026-11-25 | Executed plan: steps 1 to 6 are built, by its own status line. Current state: `protocol-slices.md`; the gateway is a role of the data plane program (ADR 0011).

Status: **plan**, 2026-11-12. **Steps 1 to 6 are built** (the store seam, the in-memory store, the conformance suite, the PostgreSQL store, row level security, the durable agent-turn queue and the cross-process wake-up), the `gateway` role (first `runtime/cmd/gateway`, since ADR 0011 a role of `runtime/dataplane/cmd/dataplane`; deployment files in `deploy/gateway/`); step 7 (docs) is partly done. It extends [protocol-slices.md](protocol-slices.md) (backlog item 3) and uses
the roles from [deployment-units.md](deployment-units.md).

## Goal

Run the conversation protocol server as a **durable, multi-replica service** inside the Runtime, so clients can chat with agents across restarts
and across several server processes, with the agent still **mocked**. Done means: the existing end-to-end suite passes unchanged against a
Postgres-backed server, and the new durability tests below pass.

## Why this slice, and what it does not yet give

The conversation journal, the receipts and the pending agent work must live in the database the Runtime already uses. That is the precondition for
the property ADR 0002 wants: recording an approval answer, its receipt and the Operation ledger transition in **one transaction**.

The Operation ledger and the engine do not exist yet, so slice 3 does **not** deliver that transaction. It delivers the same database, the same
transaction boundary and the same restart behavior, so the engine slice can add the ledger write to the existing commit instead of
redesigning it.

## What steps 1 and 2 delivered

- `protocol/server/store`: the `Store`, `Tx` and `Reader` interfaces and their value types. One transaction per conversation; reads inside it see its own writes; an error discards everything.
- `protocol/server/memstore`: the in-memory implementation, with a lock per conversation (transactions on different conversations run in parallel), an undo log for rollback, receipts that become visible only at commit and a serialized `Create`.
- `protocol/server/storetest`: the conformance suite (13 cases: contiguous sequence under concurrent writers, rollback, no dirty reads, idempotent create under a race, wait and wake, membership, state, timeline tail, pending approvals). A Postgres store must pass it unchanged. Mutation checks confirmed that removing the create lock or the rollback makes it fail.
- The server core (`server.go`, `commands.go`, `approvals.go`, `session.go`) uses only the interface. Agent turns are started after the commit, outside the lock. A pending approval keeps `HistoryUpTo` instead of a copy of the history, so it can be persisted.
- End-to-end tests over all four transports: concurrent writers keep the sequence contiguous and every receipt names the position of its event; concurrent tries of one command commit once; concurrent creates of one command make one conversation.

## What step 3 delivered

- `db/migrations/20261113120100_conversations.sql`: conversations (with `head_seq`, `fillfactor = 70`), the journal (`json` events, unique `(conversation_id, seq)` and `(conversation_id, event_id)`, partial indexes for state slots and the timeline), the membership projection, command receipts and pending approvals.
- `runtime/dataplane/conversations/postgres`: the `store.Store` on PostgreSQL. A command locks the conversation row (`FOR NO KEY UPDATE`), writes the next contiguous sequence numbers, saves its receipt and commits; reads use a `REPEATABLE READ` read-only transaction for a consistent snapshot; `Create` is serialized per command by an advisory lock; a transaction that changed nothing is rolled back instead of committed; lock waits are bounded (`lock_timeout`); `Wait` wakes in-process at once and polls for commits by other processes.
- Tests (`-tags=integration`, Testcontainers, a private schema per test): the whole `storetest` conformance suite passes on PostgreSQL 17.6, and a mutation check (removing the row lock) makes it fail. Server-level tests on PostgreSQL: the round trip with idempotent retry and conflict; a journal and a **pending approval that survive a server restart** (a second server answers the first one's approval and the agent resumes); two servers on one database (a command retried through the other one returns the original receipt; frames committed through one reach a client on the other); a stuck lock holder makes a waiter fail with `55P03` instead of blocking.
- Hardening taken from the DBOS review: see [learnings-dbos-postgres.md](learnings-dbos-postgres.md).

Still open after step 3: the agent reply that follows a message is not durable (a crash between the commit and the reply loses it, step 4); a waiter on another process sees a commit only after its poll interval (step 5); there is no gateway process yet (step 6).

## What steps 4 and 5, row level security and the migration runner delivered

- **Durable agent turns.** A reply turn is queued in the transaction that commits the message; a resume turn in the transaction that records the approval answer. Workers (`server.Config.Workers`, default 8 per process) claim with a lease (default 30 s), a heartbeat extends it, the result and the completion commit in one transaction guarded by the owner, a unique key `(conversation, cause, kind)` prevents duplicates, and a turn claimed more than `MaxTurnAttempts` (default 3) times ends as a failed outcome. A worker that dies leaves its lease to expire; another process claims the turn. Details and options: [queues-and-schedulers.md](queues-and-schedulers.md).
- **Row level security.** `account_id` on every conversation table, a home-account index, the roles `robotelos_app` (bound by the policies, append-only journal) and `robotelos_worker` (claims across accounts, reaches only the queue), migrations 20261113120200 and 20261113120300. The store sets `robotelos.account_id` per transaction. Details: [rls-multitenancy.md](rls-multitenancy.md).
- **Versioned migrations.** `runtime/internal/migrate` with a version table, checksums, one transaction per migration, an advisory lock and an online marker; see `db/README.md`.
- **Cross-process wake-up.** With `WithNotify`, a dedicated connection runs `LISTEN`, commits send `NOTIFY` after the commit in coalesced batches (not inside the transaction: see the correction below), and a listener that reconnects wakes every waiter. The poll stays as the safety net. Measured: a waiter in another process was woken about 5 ms after the commit with the poll interval set to an hour.
- **Tests on a real PostgreSQL** (`-tags=integration`, Testcontainers): the conformance suite including 8 turn-queue cases, a worker crash (the reply is committed exactly once by another process), 6 concurrent writers (contiguous sequence, one reply per message, every turn done), NOTIFY wake-up, listener reconnect, and a **chaos test** that cuts the database connection about ten times while four clients write 160 commands. Its invariants: every acknowledged command is in the journal exactly once, the sequence has no gap, every message has exactly one reply, no turn is left undone. **The chaos test found a real bug**: an error while reading a turn's history was turned into an "agent failed" outcome; now the turn is left to be claimed again.
- **Infrastructure failures are retryable errors.** A failed commit that is not the command's fault (a lost connection) is no longer a `REJECTED` receipt but a retryable protocol error, so `client.Reliable` retries it with the same `command_id`.
- **pgTAP** tests for the schema, the roles, the policies and the queue: see `db/README.md`.

## Current state before steps 1 and 2 (verified in code at the time)

- `protocol/server` keeps everything in memory behind one mutex: conversations, the journal (`conversation.events`), members, receipts and
  pending approvals. Agent replies run in goroutines and are lost if the process stops.
- `runtime/internal/persistence/postgres` has the first-slice store (`robotelos_executions`, `robotelos_execution_events`, `robotelos_dispatch_outbox`)
  through `database/sql`, and a `migrate` command that applies `db/migrations`.
- `runtime/dataplane/cmd/dataplane` polls the dispatch outbox with leases. That pattern is the model for durable agent turns.
- The architecture test forbids `protocol` from importing `runtime`, so the seam must be defined in `protocol/server` and implemented in `runtime`.

## Design

### 1. A store seam in the server SDK

`protocol/server` defines a small `Store` interface (consumer-defined, in the package that uses it) and moves today's in-memory state to
`protocol/server/memstore`. The server core stops touching maps directly. The interface is shaped by what one command needs in one critical
section, not by tables:

- run a **conversation-scoped transaction**: exclusive access to one conversation, read its members, state and head, append events, save the
  receipt, enqueue agent work, and commit atomically;
- look up a **receipt** by `(sender, conversation, command_id)`;
- **read events after a sequence** for snapshot, resume and `read_after`;
- **wait** until a conversation has events after a sequence (the wake-up);
- **claim** and **complete** agent turns (the durable outbox below).

The in-memory store stays as the reference implementation and for tests. A shared **store conformance suite** runs against every implementation.

### 2. Postgres schema (migration `20261113120100_conversations.sql`)

| Table | Purpose | Key |
|---|---|---|
| `robotelos_conversations` | one row per conversation: home account, kind, `head_seq` | `conversation_id` |
| `robotelos_conversation_events` | the append-only journal: `seq`, `event_id`, type, sender, `state_key`, relations, content, created time, origin sender and `command_id` | `(conversation_id, seq)`, unique `event_id` |
| `robotelos_conversation_members` | authorization projection: participant, kind, role, membership, owner, agent id | `(conversation_id, participant_id)` |
| `robotelos_command_receipts` | idempotency: payload digest and receipt JSON | `(sender, conversation_id, command_id)` |
| `robotelos_agent_turns` | durable agent work (see 3): kind (`reply`, `resume`), trigger event, status, lease, attempts | `turn_id`, unique `(conversation_id, trigger_event_id, kind)` |
| `robotelos_pending_approvals` | what a `resume` needs: obligation id, agent, approval request | `obligation_id` |

The latest state per `(type, state_key)` is derived from the journal with an index on `(conversation_id, type, state_key, seq desc)`; a separate
state table is added only if the query proves slow.

**Sequence guarantee.** A command locks the conversation row (`SELECT ... FOR UPDATE`), reads `head_seq`, writes events with the next contiguous
values and updates `head_seq`, then commits. Because the lock is held until commit, commit order equals sequence order, so a reader never sees
a gap. This preserves the protocol's contiguous per-view sequence (INV in the proposal) across replicas.

### 3. Durable agent turns

Today a goroutine starts the agent after a message commits; a crash between commit and reply loses the turn. Following the rule *persist
dispatch intent before external execution*:

- the transaction that commits a message **also inserts** a `reply` row in `robotelos_agent_turns`;
- the transaction that records an approval answer inserts a `resume` row;
- agent workers **claim** rows with a lease (the dispatch-outbox pattern: `FOR UPDATE SKIP LOCKED`, `lease_until`, attempt count), call the
  `Agent` port, and commit the result;
- committing the result is idempotent through the unique `(conversation_id, trigger_event_id, kind)`: if two workers race or a lease expires, only
  one reply is committed;
- an agent that keeps failing ends in a `failed` outcome event after a bounded number of attempts.

The agent itself is still `mockagent`, configured by the role. Replacing it with the engine is a later slice.

### 4. Delivery across replicas

Subscriptions already **pull** from the journal after a cursor, so they work against the database unchanged. What changes is the wake-up:

- each gateway process keeps one connection `LISTEN`ing on a channel; a commit sends `NOTIFY` with the conversation id; the process wakes the
  subscriptions of that conversation;
- a **poll fallback** (about one second) covers a lost notification or a reconnect; correctness never depends on `NOTIFY`;
- `LISTEN` needs a dedicated connection, which means `pgx` directly for that part (the module already depends on `pgx`).

### 5. The `gateway` role

A new role (`runtime/cmd/gateway` at first, now the `gateway` role of `runtime/dataplane/cmd/dataplane` (ADR 0011)), following [deployment-units.md](deployment-units.md):

- config: HTTP address (SSE and WebSocket), gRPC address, database URL, agent kind (`mock`);
- wires `server.New` with the Postgres store and agent workers, and `serve.Start` for the three transports;
- **authentication** is an interface in the wiring, not a user table. Slice 3 ships the static bearer-token authenticator (explicitly dev-only,
  off unless configured) and the seam for verifying identity issued by the `control` role. The Runtime must not become an independent identity
  source (PRD 5.2).
- health and readiness endpoints like the other roles.

### 6. Package layout

```text
protocol/server/            Store interface, server core (no SQL)
protocol/server/memstore/   in-memory Store
protocol/server/storetest/  store conformance suite (shared)
runtime/dataplane/conversations/postgres/   Store implementation, migration SQL embedded or in db/migrations
runtime/cmd/gateway/        the role: config, wiring, health
db/migrations/20261113120100_conversations.sql
```

`protocol` keeps importing nothing from `runtime`; the architecture test stays green.

> **Correction (2026-11-12):** an earlier version of step 4 above and of the wake-up design assumed that `NOTIFY` could be sent inside the committing
> transaction. DBOS removed its per-row `NOTIFY` triggers because a notifying commit takes a global lock on the notification queue. Use a post-commit,
> coalesced sender with the poll as the safety net. See [learnings-dbos-postgres.md](learnings-dbos-postgres.md).

## Libraries (checked 2026-11-12 against pkg.go.dev and GitHub; versions can change)

| Need | Option | Verdict |
|---|---|---|
| The journal itself | none fits | Write it: a few hundred lines of SQL. It needs a contiguous per-conversation sequence, idempotency keys and authorization-aware reads, which general pub/sub libraries do not provide. `watermill-sql` (v4 module, MIT) gives topics and consumer offsets with its own table schema, and depends on both `pgx` and `lib/pq`; it does not give our cursor semantics. |
| Durable agent turns | hand-rolled outbox (as `robotelos_dispatch_outbox`) or **River** | River is a transactional job queue on Postgres (retries, unique jobs, scheduling). It is pre-1.0 (v0.51.x) and MPL-2.0 licensed, which needs a conscious decision next to our Apache-2.0 goal. Slice 3 reuses the existing outbox pattern; River stays an option for the engine slice. |
| `LISTEN/NOTIFY` | `pgx` `Conn.WaitForNotification` (v5, stable, MIT) | Use it directly with a small reconnect loop and the poll fallback. `jackc/pgxlisten` wraps exactly this but is published as a v0 pseudo-version and not marked stable; `lib/pq`'s `Listener` is stable but adds a second driver. |

## Steps and exit criteria

1. **Extract the seam. (built)** Introduce `Store`, move state to `memstore`, make the server use it. Exit: the existing suite passes unchanged on the
   in-memory store; the store conformance suite exists and passes on it.
2. **Per-conversation concurrency. (built)** Replace the global mutex by conversation-scoped transactions in the in-memory store. Exit: a concurrency test
   with many writers to one conversation shows contiguous sequences and one receipt per command.
3. **Postgres store and migration. (built)** Exit: the conformance suite passes on Postgres (Testcontainers, `integration` tag, or
   `ROBOTELOS_TEST_DATABASE_URL`), including `FOR UPDATE` serialization.
4. **Durable agent turns. (built)** Exit: restart test below.
5. **Cross-replica wake-up. (built)** `LISTEN/NOTIFY` plus poll fallback. Exit: two-replica test below.
6. **Gateway role and config. (built)** Exit: the end-to-end suite runs against a gateway process over all transports with Postgres.
7. **Docs and deploy files.** Update `protocol-slices.md`, `deploy/`, and the README; a `docker-compose` entry for local use.

## Tests that must exist

- Store conformance: append and read, contiguous sequence under concurrent writers, receipt idempotency and conflict, state derivation, claim and
  lease expiry, unique-turn idempotency. Run on every `Store`.
- Existing end-to-end suite and approval tests, unchanged, over the Postgres-backed server (integration tag).
- **Crash recovery:** commit a message, stop the server before the agent replies, start a new server instance on the same database; exactly one
  reply appears. Same for a pending approval answer (`resume`).
- **Two replicas:** a client on replica A and a client on replica B see the same frames in the same order; a command retried against the other
  replica returns the original receipt; resume with a cursor works across replicas.
- **Lease race:** two workers on one turn commit one reply.
- Architecture test stays green.

## Risks and open questions

- **Hot conversations.** The row lock serializes writes per conversation. That is intended for v1; a very busy group conversation could become a
  bottleneck. Measure before optimizing.
- **`LISTEN/NOTIFY` limits.** Payload size and delivery are best-effort; the poll fallback is part of the design, not an optimization.
- **Tenancy and isolation.** Conversations carry a home account. Whether row-level security is used must follow the earlier review findings about
  the runtime database role (`bypassrls`) and about custom settings reading as an empty string; decide before the first multi-tenant deployment.
- **History size.** The agent receives the message history; a bound and summarization are later concerns, not slice 3.
- **Retention and redaction** are not covered (open in the proposal).
- **Ledger transaction.** As said above, the single transaction with the Operation ledger arrives with the engine slice, not here.
- **Role name** `gateway` and the one-binary layout are proposals (see deployment-units.md).

## Out of scope

Real identity verification, the engine-backed agent, `robotelos.execution` state, cancellation, several users per conversation (slice 2),
retention, rate limiting, and TLS termination.
