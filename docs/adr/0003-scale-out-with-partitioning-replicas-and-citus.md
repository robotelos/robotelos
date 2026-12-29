# ADR 0003: Scale out with table partitioning, read replicas and Citus

- **Status:** Proposed. The strategy (partitioning, read replicas, Citus) was set by the project owner on 2026-11-13; the details below are to be validated by the spikes at the end before this is accepted.
- **Implemented:** partly (2026-11-25). Built: the journal is partitioned (migration `20261113120700_retention_classes_and_event_partitions.sql`). Not built: read replicas and Citus; the spikes were not run.
- **Date:** 2026-11-13
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): goal data is colocated by account and owner, the conversation journal by conversation (decision 8; DR-003 and SOL-008).
- **Scope:** Data layout and access rules for the conversation journal, the turn queue and the engine (ADR 0002). Not the engine's logic.
- **Evidence:** `db/migrations/*` as of 2026-11-13, `runtime/dataplane/conversations/postgres/store.go`, `docs/architecture/rls-multitenancy.md`, `queues-and-schedulers.md`, `learnings-restate-temporal.md`. Citus behaviour below is from general knowledge and is **not verified against a running Citus cluster**; items marked *verify* are spike questions.

## In short

**Problem.** Robotelos is meant to carry the telephony core of a very large telecom customer and other high-volume channels. The largest tenant is the hot one, so the scaling strategy cannot rely on spreading load by account.

**Options.**

- Shard by account
- A different engine or log (Temporal, Restate, Kafka, distributed SQL)
- Application-level sharding of plain PostgreSQL
- Partitioning, read replicas and Citus, distributed by conversation

**Decision.** Scale out in stages: table partitioning and read replicas first, then Citus. The distribution key is not the account: the conversation journal is spread by conversation, and goals with their runs and ledger are spread by their owner (changed on 2026-12-29). What must commit together sits on the same shard.

## Context

Robotelos is to serve the telephony core of Deutsche Telekom and every other customer channel (web, app, WhatsApp, Apple Business Chat). The PRD names no numbers. "Thousands of users" as concurrent users fits a single well-tuned PostgreSQL primary; the real driver is a customer base in the millions, bursty channel traffic, retention duties and the requirement that one very large tenant must not bound the system. The strategy must therefore not depend on `account_id` spreading load, because the largest tenant is the hot one.

The current schema is already shaped for sharding by conversation: `conversation_id` leads the primary key of events, members, receipts and approvals, every foreign key points at `robotelos_conversations`, and the turn queue is unique on `(conversation_id, trigger_event_id, kind)`. Isolation is by `account_id` with row level security (`current_setting('robotelos.account_id')`).

## Decision

1. **Distribution key: `conversation_id`, not `account_id`.** All tables that commit atomically with the log are distributed by it and colocated: conversations, events, members, receipts, approvals, agent turns, and the engine's executions, Operation ledger and wakeups (an execution is placed with the conversation that started it and carries its `conversation_id`). `account_id` stays on every row as the isolation column (RLS) and as the first column of tenant-scoped indexes. Small global tables (accounts, agent versions, capability definitions) are reference tables.
2. **Every hot-path transaction touches one shard.** Every statement in the commit path (command, receipt lookup, event append, `ClaimTurn`, `CompleteTurn`, engine decision commit) filters by `conversation_id` so Citus routes it to one worker. ADR 0002's atomic commit then holds unchanged, because all its rows are colocated. A test fails any hot-path statement that would be a multi-shard query.
3. **No distributed transactions across conversations.** Work that spans keys (a Goal and its Tasks running in different conversations, a delegation, a result routed to a parent) is an idempotent message: written as a wakeup/outbox row in the source shard's transaction and applied in the target shard's own transaction under a stable message key. A **Goal** gets its own key (`goal_id`) and its own colocation group, so Goal-and-Task state changes atomically within the Goal; its link to executions is by message.
4. **Time partitioning for retention, with an immutable partition key. (Under revision: see ADR 0004 decision 11. Two findings from reading the code on 2026-11-13: command receipts cannot be partitioned by the conversation's month, because a `create_conversation` receipt is looked up before the conversation exists and a partitioned unique key cannot enforce uniqueness across months, so receipts get a short TTL instead; and a partition by creation month is only droppable if conversation segments have a capped lifetime and the retention class is part of the key. The text below is the earlier proposal. `partition_month` is not yet migrated.)** Events, ledger rows and receipts are range-partitioned by a column `partition_month` set once when the conversation is created and copied onto every row of that conversation. PostgreSQL requires the partition key in every unique constraint, so primary keys become `(conversation_id, seq, partition_month)` and equivalents; because the value never changes for a conversation, uniqueness and lookups keep their meaning. Retention drops whole partitions of closed conversations; a long-lived conversation stays in its original partition and is archived or trimmed row-wise. Queue tables (turns, wakeups) are not time partitioned: finished rows are deleted or moved by a sweep.
5. **Read replicas serve readers, never decisions.** Subscribers and history reads may use a replica. These stay on the primary: command receipts, claims and leases, fencing and `fact_seq` reads, the engine's decision commit, and anything that decides. Replica reads follow three rules: a cursor ahead of the replica's head means *wait and retry*, never an error and never a regression; `up_to_date` is relative to the serving node and so means only "caught up on this replica"; a client that wrote and then reads waits on the returned `seq` and falls back to the primary after a bound (this is what `AwaitEcho` already needs). Every Citus worker has its own standby.
6. **Wake-ups: keep the poll, replace the transport when measured.** `LISTEN/NOTIFY` is per node and takes a global lock at commit, so it does not scale across workers as a notification bus. It stays as a per-shard hint. A hint bus (NATS JetStream or similar) is added when the poll rate or latency demands it; the hint stays lossy and the database poll remains the guarantee. This revises the earlier statement that `NOTIFY` is sufficient.
7. **Queues claim per shard.** Workers are assigned shards (or loop over them) and run the existing `FOR UPDATE SKIP LOCKED` claim against one shard at a time. Fairness across accounts is a per-account limit applied at claim time (`queues-and-schedulers.md`, open points; Restate's hierarchical limiter is a reference, D9). The cross-account worker role must exist on every node.
8. **Payload discipline for telephony.** Only durable turns, decisions and Operations reach the log. Audio frames, partial transcripts and token deltas stay in the media or session layer and never in Postgres. Payloads above a size threshold go to object storage with a digest and pointer in the row. The engine commit must not sit inside a real-time audio loop.
9. **Channels map onto the same commands.** The channel's own message id becomes the `command_id` so redelivery from WhatsApp, Apple Business Chat or a retry from the app is idempotent; order within a conversation is `seq`. Whether one customer across several channels is one conversation or linked conversations is open (see below) because it decides the distribution key's granularity.

## Required schema changes (not yet made)

- `robotelos_agent_turns.turn_id text PRIMARY KEY` must include the distribution column (for example `(conversation_id, turn_id)`); Citus rejects unique constraints that omit it.
- Add `partition_month` and re-key events, ledger and receipts as in decision 4. `robotelos_command_receipts` is keyed `(sender, conversation_id, command_id)`: keep, add the partition column.
- `robotelos_conversation_homes` and the engine tables: confirm each is keyed by or colocated with `conversation_id`.
- Foreign keys only between colocated tables and on the distribution column; the existing ones already are.
- The migration runner must call `create_distributed_table` / `create_reference_table` after DDL, and the pgTAP and integration suites must run against a Citus cluster in CI, not only plain Postgres. Local development stays on plain Postgres with the same DDL (the Citus step is a no-op there).

## Sequencing

Make the schema and the access rules Citus-ready **now** (decisions 1, 2, 3, 4 and the schema changes). It is cheap and expensive to retrofit. Run on a single Postgres primary first, add replicas next, and move to Citus when a measured limit or the Telekom rollout requires it. This is a recommendation, not a decision of the owner.

## Consequences

- Throughput scales by adding workers and rebalancing shards online. A hot tenant spreads across shards because the key is the conversation.
- Cross-conversation work becomes asynchronous by construction; a Goal's progress is eventually consistent across its Tasks' conversations. This must be visible in the Goal model (G1, G2 in `learnings-restate-temporal.md`).
- Operational cost rises: coordinator and workers with HA standbys, coordinated restore points for backup across shards, a hint bus later, and RLS plus connection pooling behaviour to prove.
- Reading from replicas costs freshness; the rules in decision 5 keep it a latency matter, never a correctness one.

## Alternatives considered

- **Shard by `account_id`.** Natural for isolation, but one Telekom tenant would sit on one shard. Rejected.
- **A different engine or log** (Temporal, Restate, Kafka, a distributed SQL database). See the discussion of 2026-11-13 and ADR 0002: each gives up the atomic commit or the tenant data model. Revisit if a spike below fails.
- **Application-level sharding of plain Postgres.** Same layout as Citus, with the router, rebalancing and DDL propagation written by us. Not chosen while Citus meets the spikes.

## Open questions and spikes

1. **Targets, to be added to the PRD:** concurrent conversations; commands and events per second at peak and per tenant; p99 commit latency; payload sizes; retention per channel; RPO and RTO; regions. Without them the shard count and node sizes cannot be chosen.
2. **RLS on Citus (*verify*):** policies on distributed tables, and whether `SET LOCAL robotelos.account_id` reaches the worker in a routed transaction (the `citus.propagate_set_commands` setting is the candidate), also through a pooler in transaction mode.
3. **Single-shard commit path (*verify*):** the advisory lock in `Create` (`pg_advisory_xact_lock`), the claim statement, and the store's multi-statement transaction all execute on one worker with no coordinator round trip beyond routing; measure the added latency.
4. **Replica-read rules (decision 5):** test a cursor ahead of a lagging replica, a subscriber failing over between replicas with different lag, and `AwaitEcho` on a replica.
5. **Partition key (decision 4):** confirm the primary keys, foreign keys and the `ON CONFLICT` receipts work with `partition_month` on a distributed, partitioned table, and measure partition drop for retention.
6. **Shard count and rebalancing:** choose a generous initial shard count (it is awkward to change) and test an online rebalance under write load with the chaos suite.
7. **Customer identity across channels:** one conversation per customer, or per channel with links? This sets the distribution key's granularity and the Goal model's reach.
8. **Amazon RDS as the starting platform (project owner, 2026-11-13).** To my knowledge RDS for PostgreSQL does not offer the Citus extension; a web search of AWS's extension lists did not show it either, but that is absence of evidence, not a check. Verify with `SHOW rds.extensions;` on the target engine version. What RDS does give: native declarative partitioning (and `pg_partman`, *verify* per version), read replicas, Multi-AZ, PITR. So decisions 4 and 5 and the Citus-ready schema (1 to 3) are usable on RDS from day one; the sharding step (Citus) is not. Paths when sharding is needed: (a) self-managed Citus on EC2 or Kubernetes, which we then operate; (b) **Aurora PostgreSQL Limitless Database**, AWS's sharding layer, with different rules: its documentation lists that shared tables cannot be partitioned, not all extensions and SQL commands work through the sharding layer, only one shard group per cluster, specific engine versions and I/O-Optimized storage, and that applications usually need data-model changes (see its requirements page); this conflicts with decision 4 and with our advisory-lock and `LISTEN` use until tested; (c) application-level sharding of several RDS instances with a router by `conversation_id`, using the same layout. Because the colocation discipline is identical in all three, build the schema Citus-ready and treat the sharding engine as a late, swappable choice. Also check Aurora regional availability and the data-residency position for the Telekom workload.
9. **Licensing and platform (Citus itself):** Citus is an open-source extension under the AGPL-3.0 (*verify* with legal for Apache-2.0 distribution and Telekom procurement) and the managed offerings differ by cloud; confirm availability in the sovereign or private cloud the telephony core will run on.
10. **Hint bus:** the poll rate at which `NOTIFY` per shard stops being enough.
