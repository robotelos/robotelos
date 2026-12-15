# Real-time delivery and durable work: what to take from Centrifuge, Centrifugo and Watermill

> Status: TARGET | 2026-11-25 | Decision: ADR 0010 (keep the in-house delivery layer). Built: F1 to F3 and the measurement F4, by its own table and section 10.8 (2026-11-14 and 2026-11-17; not rerun). Path pinned by code.

Status when written: **design for agreement**, 2026-11-14. Nothing here is built. It continues
[learnings-go-libraries.md](learnings-go-libraries.md) and [ADR 0010](../adr/0010-delivery-layer-for-the-protocol.md)
(keep the in-house delivery layer) with a source-level reading of the upstream code, and proposes which patterns and which
code to adopt so that Robotelos gets the scaling properties of these systems **without** taking on their message models.

The rule for every proposal below: the RoboCoP wire protocol, the `store.Store` seam, the journal and the command model stay
as they are. What changes is how a server process moves committed events and ephemeral frames to its own connections, and
how background work is wrapped.

## 1. Sources

Local shallow clones, read 2026-11-14. None of this code is imported or vendored.

| Repository | Commit | License | Read |
|---|---|---|---|
| `centrifugal/centrifuge` (Go library) | `8888c6e`, 2026-11-11 | MIT | `broker.go`, `node.go` (subscription lifecycle), `hub.go` (fan-out), `writer.go`, `internal/queue`, `internal/recovery`, `internal/dissolve`, `channel_medium.go` |
| `centrifugal/centrifugo` (server) | `4b6d86e`, 2026-11-08 | Apache-2.0 | `internal/pgoutbox` (worker, lock worker, listener, partitioner), `internal/pgstreambroker` (publish function, outbox, schema), `internal/consuming/postgresql.go` |
| `ThreeDotsLabs/watermill` | `1911646`, 2026-10-28 | MIT | `message/router.go`, `message/router/middleware/*` (retry, poison, recoverer, timeout, deduplicator), `components/forwarder`, `components/delay` |
| `ThreeDotsLabs/watermill-sql` | `fe6475a`, 2026-10-28 | MIT | `pkg/sql/schema_adapter_postgresql.go` (ordering by transaction id), queue schema, delayed publisher |

## 2. What Robotelos already has, and where it stands against the upstream designs

Earlier work already took several Centrifuge and DBOS ideas (see `protocol-slice-multimodal.md`, P2):

| Area | Robotelos today | Upstream equivalent | Gap |
|---|---|---|---|
| Ephemeral frames across processes | `postgres.Bus`: 64 sharded `NOTIFY` channels, listen only to shards with local interest, sends coalesced every 10 ms | Centrifuge `Broker.Subscribe` on first local subscriber; Centrifugo `pgoutbox` listener | Small: `deliverLocal` reads membership once per frame and hands the frame to a bounded per-listener queue (32 frames, dropped when full). This was changed in the working tree while this document was written; it already follows the Centrifuge writer idea. |
| Presence | `robotelos_presence`, unlogged, lease 60 s, one batched renewal per process every 24 s | Centrifuge `PresenceManager` with expiring entries, refresh 25 s | None worth changing. |
| Committed events to a connection | One goroutine **per subscription** (`session.pump`) reads `Range` from the store, then blocks in `store.Wait` | Centrifuge: the **node** subscribes once per channel; the hub fans one publication out to every local subscriber, encoded once | **Large**, see section 3. |
| Cross-process wake-up for commits | One global `NOTIFY robotelos` channel; every process receives every commit of every conversation; each waiter also polls `head` every 2 s | Centrifugo: one listener per process, workers per shard, poll as fallback | Every process is woken for every conversation; every subscription polls on its own. |
| Slow consumers | The pump pulls from the journal, so a slow connection only falls behind; the client bounds its own queue | Centrifuge: per-connection byte-bounded write queue, disconnect on overflow | Robotelos is better here (nothing is lost) and must keep that property. |
| Background work | Turn queue with lease, heartbeat, attempt limit and dead-letter count (`server.worker`, `runTurn`) | Watermill router: handler plus a middleware chain (recoverer, timeout, retry, poison queue, metrics) | **No panic recovery and no time limit around `Agent.Reply` and `Agent.Resume`**: a panicking agent stops the whole server process. |
| Idempotent writes | Receipts with canonical digest, unique turn keys, operation ledger | Centrifuge idempotency key with a TTL; Watermill deduplicator in memory | Robotelos is stronger; nothing to adopt. |

### 2.1 Delivery kernel extraction plan

[Issue #151](https://github.com/robotelos/robotelos/issues/151) requires a native
modular delivery kernel in R6a. The RoboCoP server remains the composition root.
ADR 0010 remains the decision for delivery. PostgreSQL owns the journal, and
existing Go SDK entry points, wire messages and cursor formats remain the
public contracts for the extraction.

| Responsibility | Current code | Proposed owner |
| --- | --- | --- |
| Session, authentication, authorization, command admission and recipient policy | `protocol/server/session.go`, `commands.go`, `participants.go`, `approvals.go`, `snapread.go` | `protocol/server`. Pass explicit authorization outcomes and recipient-safe data to delivery. |
| Outbound writing, backpressure and ordering barriers | `session.send`, `subscription.sendBatch`, the SSE queue and binding-level write serialization | Internal delivery writer. Bindings continue to own framing, socket deadlines and the separate SSE RPC response path. |
| Subscription generation, shared feed and recovery | `protocol/server/subscription.go`, `feed.go`, and the replay and resume paths | Internal delivery lifecycle, fan-out and recovery. Consume journal reads and wake-ups through narrow read-only contracts. Preserve per-conversation sequence and client-applied checkpoints. |
| Recipient projection and encoding | `session.deliver`, `snapshotFrom`, `subscription.sendBatch` | The server owns policy and private metadata. The delivery encoder receives already projected events. Prepared-byte reuse depends on equivalence tests and profiling. |
| PostgreSQL interest, presence and ephemeral notifications | `runtime/dataplane/conversations/postgres/listener.go`, `bus.go`, `presence.go`, and notification paths in `store.go` | Keep one shared listener at the runtime composition boundary. Extract independent adapter responsibilities only where the store and gateway can still share this connection. |
| Durable execution, receipts and journal mutation | Server command handlers, store transactions and runtime workers | Existing server, journal and worker owners. Connection teardown only ends delivery. |

Start the internal implementation under `protocol/internal/delivery`, which
keeps it outside the public SDK while allowing protocol bindings and server
composition to reuse it. Keep writer, feed, subscription and recovery code
together until the first production call paths establish independent package
contracts. The kernel may import protocol wire types and existing read-side
store types. It must not import the server root, concrete transports, the
runtime or external provider adapters. Its consumer-defined journal interface
uses `View` and `Wait`. Pass `store.Interest`, `store.Presence` and
`store.EphemeralBus` as separate optional inputs. A type with only read methods
cannot submit a command, change a receipt or claim a turn. Add an exact package
allowance for the `protocol` wire root and `protocol/server/store` when the
first production extraction creates the kernel. A broad allow rule for the
existing `protocol` component would also permit concrete bindings and server
orchestration. Keep the existing top-level checks and add compile-time
assertions in the composition root.

A writer rechecks generation and effective recipient authorization immediately
before admitting protected data. Treat accepted work, queued and in-flight
bytes, completed binding writes, and the client-applied cursor as distinct.
Charge bytes until the binding confirms write completion or drops the data.
An SSE enqueue is not a flush. Keep SSE RPC responses on their independent
path and admit the response before later subscription pushes. Clients still
handle pushes arriving before the HTTP response across those two paths.
A per-send context is not enough to abort a gRPC `SendMsg` already in progress.
Each binding needs a tested way to stop and join blocked writes or terminate
the connection within its drain policy.


Extract in this order:

1. Finish the P0 ownership and resource fixes and rerun their regression tests.
   Pending reviews and outstanding authorization or routing findings stay on
   the epic.
2. Adapt one real transport to the R6 writer with bounded accounting and a
   tested cancellation and ordering contract. Cover response-before-snapshot,
   removal and drain. Keep SSE RPC replies out of a blocked streaming queue.
   Apply the same contract to other bindings before retiring their old paths.
3. Move the subscription lifecycle and shared feed together so there is one
   generation owner and one shared reader per conversation. Move recovery
   onto the read-only journal contract. Test overflow, resubscribe, dropped
   notification, cursor replay and server shutdown through the production path.
4. Isolate notification dispatch and optional adapters where R7 evidence
   supports it. Keep the durable polling fallback and reconcile on reconnect.
   Review R8 epoch and R10 partial-stream semantics separately from package
   moves. A partial stream's cursor must have a different identity from the
   authoritative conversation sequence.

The current steady-state check `TestDeliveryReadsStayWithinCeiling` enforces
a ceiling of 1.5 journal views per event at 10 and 50 followers. Use `BenchmarkDeliveryReads` and
`BenchmarkPostgresDelivery` before and after each extraction for journal views,
SQL statements and transactions. Use `robotelos-load` for repeated hot and
cold runs, measure commit-to-delivery separately from socket fan-out, and
capture queue occupancy and correctness counters with the existing telemetry.
Run race, blocked-writer and shutdown cases on SSE, WebSocket, gRPC and the
data lane, plus cross-transport conformance and real PostgreSQL integration and
fault suites. Compare throughput, p50/p95/p99, CPU, heap and allocations,
queued plus in-flight bytes, blocked-write time and cancellation latency,
alongside replay and authorization correctness. Workload-specific latency and
resource ceilings require comparable runs before they can serve as release
gates.

#### Initial local baseline

Three runs per follower count, 30 events per run, on main `c6a9a70`. The
runner used Linux amd64, four Go execution slots, Go 1.27.4 and a disposable
PostgreSQL 17.6 instance on loopback. The existing read-amplification gate
passed.

| Followers | Memstore journal views/event | Memstore p99 range | PostgreSQL statements/event | PostgreSQL transactions/event |
| --- | --- | --- | --- | --- |
| 1 | 1.0 | 0.053–0.108 ms | 25.50–25.73 | 3.267–3.333 |
| 10 | 1.0 | 0.165–0.650 ms | 25.67–26.20 | 3.300–3.433 |
| 100 | 1.0 | 1.151–1.420 ms | 25.70–26.57 | 3.300–3.467 |

```sh
go test ./protocol/server -run '^TestDeliveryReadsStayWithinCeiling$' -bench '^BenchmarkDeliveryReads$' -benchtime=30x -count=3
go test -tags=integration ./runtime/dataplane/conversations/postgres -run '^$' -bench '^BenchmarkPostgresDelivery$' -benchtime=30x -count=3
```

The PostgreSQL run used `ROBOTELOS_TEST_DATABASE_URL` and recorded zero
poll wake-ups per event. These microbenchmarks cover a hot conversation in the
local test rig. They leave the full hot/cold workload, latency percentiles
beyond the reported memstore p99, resource profiles, and multi-node fault
matrix open.

## 3. The main cost today, worked through

For one conversation with `S` subscribed connections on one process and `P` processes:

- **Per committed event:** each of the `S` pumps opens a read transaction and runs `Range` (plus the membership read inside it). That is `S` reads per event per process, `S × P` in total. Centrifuge does one read (or receives one message) per channel per node.
- **Idle:** each pump polls `head` every 2 s. 10 000 idle subscriptions are 5 000 queries per second against the primary, doing nothing.
- **Wake-ups:** every commit sends `c:<id>` on one channel that every process listens to, so every process wakes for conversations it has no subscriber for.
- **Ephemeral frames:** `deliverLocal` reads the store once per frame to check membership (already reduced from once per listener in the working tree).

None of this is wrong; it is the simplest correct design, and it was right for the first slices. It stops scaling with group
conversations, several devices per user, and voice gateways that keep long-lived subscriptions.

These numbers are derived from the code, not measured, except for the first bullet (see F0 below). The idle poll and the global
wake-up exist only in the PostgreSQL store and are not yet measured.

**F0 result (2026-11-14, memstore, one process, `BenchmarkDeliveryReads`, i5-13600K).** Store reads per committed event,
each event delivered to every connection before the next is sent:

| Subscribed connections | Reads per event | Reads per event per connection | Time per event |
|---|---|---|---|
| 1 | 2 | 2 | 124 µs |
| 10 | 20 | 2 | 270 µs |
| 100 | 200 | 2 | 670 µs |

Reads grow linearly with the number of subscribers, as derived: two per connection and event (one for the frames, one to look
at the head again). Events that arrive faster than a connection reads are batched and cost fewer reads. A first, rougher
measurement without waiting per event showed 0.8 to 1.7 reads per connection for that reason. The benchmarks, how to run
them, the limits and the full baseline are in `benchmarks.md`; the code is in `protocol/server/delivery_bench_test.go`. Not
covered yet: PostgreSQL reads, idle polls, several processes and latency under load.

## 4. Proposals

### D1. One feed per conversation per process, with in-memory fan-out (from Centrifuge `Node` and `Hub`)

**What.** A new type in `protocol/server`, `feed`, exists while at least one local connection is subscribed to the
conversation. It is the only reader of that conversation in this process: it waits for new events, reads them once with
`Range`, and hands each batch to every local subscription. A subscription keeps its own `next` cursor.

**How it keeps today's guarantees.**

- *No loss, no reordering.* Robotelos's sequence is contiguous per conversation, so a subscription can check every batch:
  if the first event is `next + 1` it appends; if it is higher, the subscription reads the gap from the journal itself and then
  rejoins. This replaces Centrifuge's `PubSubSync` buffering (collect, merge by offset, queue, flush), which exists only because
  Centrifuge's pub/sub can lose or reorder messages. Robotelos does not need the merge; it needs only the gap check.
- *Slow consumers.* Each subscription has a bounded outbound queue (bytes, like Centrifuge's `writer`). On overflow the
  subscription does **not** disconnect, as Centrifuge does: it leaves the feed, drops its queue and returns to today's pull
  mode from its own cursor until it is at the head, then rejoins. The journal makes this safe, and the client never notices.
- *Catch-up on subscribe.* A new or resumed subscription reads from the journal until it reaches the feed's position, then joins.
  The feed may keep a small ring of its latest events so that a subscription that is only a few events behind joins without a read.
- *Per-reader content.* The only per-reader difference today is `unsigned.command_id` for the sender (`eventFor`). The feed
  encodes each frame at most twice (sender and everyone else), the same idea as Centrifuge's `preparedKey` cache.

**Lifecycle (from `node.addSubscription` and `unsubscribeFromBrokerWhenEmpty`).** Subscriptions are added and removed under a
striped lock keyed by conversation. The first subscription creates the feed and registers interest (D2). When the last one
leaves, teardown is delayed by about a second and done only if nobody subscribed meanwhile, so a reconnecting client does not
cause `UNLISTEN`/`LISTEN` churn.

**What changes.** `session.pump` becomes a thin subscription that receives from the feed and falls back to pulling. `store.Store`
is unchanged: the feed uses `View`, `Range` and `Wait`. The wire protocol is unchanged.

### D2. Interest-based commit wake-ups on one listening connection (from Centrifugo `pgoutbox` and Robotelos's own bus)

**What.** Commit notifications move from the single channel `robotelos` to the same sharded, interest-based scheme the
ephemeral bus already uses: `robotelos_c_<shard>`, listened to only while a feed for a conversation on that shard exists. The
payload carries the new head (`<conversation>:<head>`), so a woken feed can skip the head read when it is already there.

One dedicated listening connection per process carries all channels (commit shards, ephemeral shards, the turn channel), with
the reconnect and "wake everything after reconnect" behaviour both loops already have. Today there are two such connections.

The poll fallback moves from every subscription to every feed, with a longer interval (about 5 s), because a lost
notification costs only latency.

**What changes.** `postgres.Store` (`queue`, `notifyLoop`, `listenLoop`) and `postgres.Bus` share one listener type. The memstore
needs nothing: it wakes in process. A new optional store interface, `store.Interest` (`Watch(conversation) (release, error)`),
lets the feed register interest. A store that does not implement it keeps today's behaviour.

### D3. Membership from the event stream (from Centrifuge server-side unsubscribe)

**What.** The feed applies `robotelos.participant` events as they pass and keeps the current membership of the conversation in
memory. A subscription whose participant leaves or is removed is ended by the feed with `resnapshot_required`, exactly as the
pump does now, but without a read per batch. `deliverLocal` uses the same membership for ephemeral frames instead of one
`View` per frame. A removal ends a subscription only when it is beyond the position at which the participant was last
read as a member: the feed can be behind the journal, and then what it says about a member who has just joined is old.

**What changes.** The membership check moves from a read per batch to the feed. The authorization check at `subscribe` stays a
read, as today.

### D4. A small middleware chain around background work (from Watermill's router)

**What.** Not Watermill's `Message`, topics or Publisher/Subscriber. Only the shape: a handler type for one claimed unit of work
and a list of middleware functions around it, applied in `runTurn` first and later to engine provider calls.

| Middleware | From | What it does in Robotelos |
|---|---|---|
| Recoverer | `middleware.Recoverer` | Turns a panic in `Agent.Reply`/`Resume` into an error with stack, so the turn is retried or dead-lettered and the process keeps running. |
| Timeout | `middleware.Timeout` | A per-turn limit from the agent spec, separate from the lease. |
| Retry classification | `middleware.Retry` (`ShouldRetry`, exhausted hook) | Says which errors give the turn back to the queue (infrastructure) and which count as an attempt (agent). The existing release budget and attempt limit stay. |
| Poison handling | `middleware.PoisonQueue` | Already present as the attempt limit and the `failed` outcome; it is named and tested as one rule, not a second topic. |
| Telemetry | Watermill metrics decorator | The spans and metrics `runTurn` already records move into one middleware. |

Watermill's `ResetContextOnRetry` issue is a lesson to keep: a retry must not inherit a context that is already cancelled or
past its deadline.

**What changes.** `runTurn` is split into the claim loop and a handler. Behaviour is the same except that a panic or a timeout
no longer stops the process.

**Built (F1, 2026-11-14).** Smaller than the table above. There is a single consumer, so the change adds no generic middleware
type. It adds two guards in `protocol/server/agentcall.go`:

- `callAgent` wraps every call into agent code: `Reply`, `Resume`, the second `Reply` after an unapplied binding, and
  `Acknowledge`. A panic becomes an error, so the turn ends as a `failed` outcome. Each call gets its own deadline: an agent
  error after the deadline counts as a timeout, which also ends as `failed`. The limit comes from `AgentSpec.TurnTimeout`, else
  `Config.TurnTimeout`, else 5 minutes. A negative value means no limit.
- `runTurnGuarded` recovers a panic in the server's own code while a turn runs. The turn is left to its lease and retried, and
  the existing attempt limit ends it if the panic repeats.
- A new counter, `robotelos.turn.faults`, with reason `panic`, `timeout` or `server_panic`.

The retry classification is unchanged. An agent error was already a `failed` outcome and an infrastructure error a release.
Telemetry stays in `runTurn`. The guard cannot stop an agent that ignores its context; the `Agent` contract requires that it
honors it.

### D5. Options for later, not proposed now

- **A global change feed** for consumers outside the protocol server (projections, webhooks, search, analytics). Two proven
  designs exist. Watermill-sql orders rows by `(pg_current_xact_id(), offset)` and reads only rows with
  `transaction_id < pg_snapshot_xmin(pg_current_snapshot())`, which needs no lock but lets one long transaction hold every
  consumer back. Centrifugo's stream broker takes a row lock per shard (`shard_lock ... FOR UPDATE`) so that `BIGSERIAL` order
  equals commit order, which costs a serialization point per shard on every write. Robotelos's per-conversation sequence already
  gives per-conversation order; a global feed is needed only when such a consumer exists. Then the transaction-id design fits
  Robotelos better, because commands already hold the conversation lock and a second, per-shard lock would add contention.
- **One worker per shard across processes**, from Centrifugo's `LockWorker`: a session-scoped advisory lock on the primary,
  dropped on the first error. Useful for singleton sweepers (expiring obligations, presence cleanup) if they appear.
- **NATS or Redis behind `EphemeralBus` and `store.Interest`**, as planned in `learnings-go-libraries.md`, when a load test shows
  PostgreSQL `NOTIFY` is the limit.

### D6. Deliberately not adopted

| Upstream piece | Why not |
|---|---|
| Centrifuge client protocol, channels, history streams with TTL, recovery limit of 300 | RoboCoP has its own envelope, cursors and a durable journal (ADR 0010, option C rejected). |
| Centrifuge `PubSubSync` and periodic position checks | They repair loss and reordering in at-most-once pub/sub. Robotelos's contiguous sequence and journal make a gap check sufficient. |
| Channel medium, map broker, delta compression, shared poll | Experimental or solving problems Robotelos does not have yet. |
| Watermill `Message`, Publisher/Subscriber, topics, CQRS component | They would force Robotelos's commands, receipts and ledger into a broker model. |
| Watermill deduplicator, Centrifuge idempotency keys | Robotelos's receipts and unique keys are durable and stronger. |
| Centrifugo's PostgreSQL broker as a component | It is an internal package of the server, tied to `centrifuge.Broker`; its ideas are taken in D2 and D5. |

## 5. Code: copy or re-implement

Most upstream code is bound to its own types (`centrifuge.Publication`, `protocol.Push`, `message.Message`), so copying it would
bring those models along. The proposal therefore re-implements the patterns in Robotelos's style and copies only where a piece is
self-contained:

| Piece | Decision | Note |
|---|---|---|
| Centrifuge `internal/queue` (byte-counted ring queue with `Wait`, `Close`, shrink) | Candidate to **copy and adapt** for the per-subscription outbound queue (D1) | MIT. Keep the upstream notice in the file header. |
| Centrifuge `internal/dissolve` (retrying job queue) | Re-implement | About 60 lines; a `time.AfterFunc` with a reference count is simpler for delayed teardown. |
| Centrifuge hub, writer, node subscription locks | Re-implement | Too large and protocol-specific; the structure (striped locks, encode once, bounded writer) is what matters. |
| Centrifugo `pgoutbox.NotificationListener`, `Worker` | Re-implement, using Robotelos's existing `Bus.serve` loop as the base | Apache-2.0. Robotelos's loop already handles `LISTEN`/`UNLISTEN` commands, which Centrifugo's does not. |
| Watermill middleware (recoverer, timeout, retry) | Re-implement | Small, and Robotelos needs its own types and the existing release and attempt rules. |
| watermill-sql transaction-id query | Reference for D5 only | Not needed now. |

<!-- REUSE-IgnoreStart -->
**License handling for a copied file.** The file keeps the upstream copyright line and license next to Robotelos's:
`SPDX-FileCopyrightText: 2023 Centrifugal Labs LTD`, `SPDX-FileCopyrightText: 2026 Robotelos contributors`,
`SPDX-License-Identifier: MIT`. `LICENSES/MIT.txt` already exists. To verify before copying: whether
`scripts/license-headers.ps1` accepts a file whose identifier is MIT rather than Apache-2.0.
<!-- REUSE-IgnoreEnd -->

## 6. Tests and measurements

- **F0, before any change:** a benchmark with 1, 100 and 1 000 subscriptions to one conversation and to many conversations,
  on the memstore and on PostgreSQL, counting store reads per event, idle queries per second and delivery latency. The
  numbers in section 3 become measured or are corrected.
- The existing end-to-end and conformance suites run unchanged over all four transports; they are the proof that the wire
  behaviour did not change.
- New tests: a subscription that falls behind leaves the feed and rejoins without loss or duplicates; a gap in a batch is
  filled from the journal; a removed participant stops receiving without a read per batch; a lost notification is covered by
  the feed's poll; feed teardown is delayed and cancelled by a quick resubscribe; a panicking agent is dead-lettered or retried
  and the server keeps serving; a turn that exceeds its time limit is treated as a failed attempt.
- Mutation checks as in P2: a feed that delivers a batch twice, or skips the gap check, must fail a test.

## 7. Steps

| Step | Content | Depends on |
|---|---|---|
| F0 | Benchmarks and counters for reads per event and idle polls | — |
| F1 | D4: middleware chain around `runTurn` (recoverer, timeout, retry classification, telemetry) | — |
| F2 | D1 and D3: feed, fan-out, gap check, pull fallback, membership from events. **Built 2026-11-17**, on the store interface as it is, so it also runs on PostgreSQL | F0 |
| F3 | D2: one listener per process, sharded commit channels, `store.Interest`, feed-level poll. **Built 2026-11-17** (section 10.8); idle poll cost 500 → about 33 per second at 1 000 conversations (30 s poll while listening) |
| F4 | Measure again with F0's benchmark. **Done 2026-11-17**, see `benchmarks.md` "after the notification changes"; `protocol-slices.md` says nothing about delivery and needed no change | F3 |

F1 is independent and small; it fixes a real fault (a panic stops the process) and can go first.

## 8. Open decisions

1. Order: F1 first as a standalone fix, then F0 to F4? Or measure (F0) before anything?
2. Slow consumer: keep today's behaviour (fall back to pulling, never disconnect), as proposed, or disconnect like Centrifuge
   to protect the process? The proposal keeps Robotelos's behaviour.
3. Copy Centrifuge's queue (MIT, with notice) or write a smaller bounded queue? The proposal leans to copying, if the header
   script accepts it.
4. Turn time limit: decided in F1. The limit is per agent call, the default is 5 minutes, and `AgentSpec.TurnTimeout` overrides
   it.

## 9. Not verified

- The costs in section 3 are read from the code, not measured.
- Centrifugo's PostgreSQL brokers were read as code; their maturity and production use were not checked.
- `scripts/license-headers.ps1` was not run against a file with an MIT identifier.

## 10. F2 as built: the feed, in detail

Status: design for the implementation of F2 (D1 and D3 on the store interface as it is). Written before the code, and
updated at the end with what was measured. Section numbers above are the proposal; this section is the contract of the
code in `protocol/server/feed.go`.

### 10.1 Parts

- **`feed`** (one per conversation per process, in `Server.feeds`). A goroutine reads the journal once per batch
  (`View` + `Range(pos, 100)`), applies the `robotelos.participant` events of the batch to its membership map, and offers the
  batch to every live subscription. `pos` is the sequence it has read up to.
- **`subscription`** (one per `session.startSub`, replacing `session.pump`). One goroutine per subscription sends to the
  connection, as the pump did. It is in one of two modes: **live** (frames come from the feed through a bounded queue) or
  **pull** (it reads the journal itself, exactly as the pump did, until it has caught up with the feed and joins).
- The wire protocol, `session.subscribe`, `unsubscribe` and the response-before-pushes order do not change.

### 10.2 Invariants

1. **Contiguity.** A subscription sends sequence numbers `start+1, start+2, ...` with no gap and no repeat. The queue only
   takes `qtail+1`; an event at or below `qtail` is dropped as already held; any higher number is a gap and moves the
   subscription to pull mode. The feed never decides what a subscription has; the subscription does.
2. **Join without a window.** A subscription joins the live set under the feed's lock, and only when it holds nothing
   queued and `sent >= feed.pos`. The feed distributes under the same lock. So every event is either in the journal part the
   subscription has read, or in a batch that is offered to it after it joined. There is no moment in which an event is neither.
3. **The feed never blocks on a subscriber.** Offering is a bounded append under the subscription's own lock. A queue over
   its bound (`FeedQueueBytes`, default four times the message limit, and 4096 events) is dropped and the subscription goes
   to pull mode from the last sequence it actually sent. It is never disconnected, and the client sees only the usual
   frames in the usual order.
4. **A removal ends the subscription, and only a removal does.** Every subscription knows the highest position at which the
   journal showed its participant as a member (`membership == "join"`, the same test as `requireMember`): the read of the
   subscribe, then each `View` of a pull. A participant event of the batch with any other membership beyond that position,
   and, for a live subscription, beyond the last event it was offered, ends it: it gets no frame of the batch, is sent
   `resnapshot_required` and ends, as the pump did, also when the participant rejoins in the same batch. That the feed's
   projection does not name the participant as a member ends nothing: the feed can be behind the journal (issue #552). A
   removal that the feed read before the subscription registered is found by the `View` of the pull, and `tryJoin` takes no
   participant who is not a member in the projection. Subscribing still checks membership with a read, as before.
5. **`up_to_date`.** A push carries `up_to_date` exactly as before: the last push of a batch that reached the head of the
   journal (the batch had fewer than 100 events). A live subscription sends the marker with the last push of the queue
   it drains when the feed's last batch reached the head.

### 10.3 Life of a feed

The first subscription of a conversation creates the feed (one `View` for the head and the members, `pos = head`). Each
`startSub` takes a reference; leaving gives it back. At zero the feed is stopped after a linger of one second unless a
subscription took a reference meanwhile, so a client that reconnects does not make the feed and its interest come and go.
`Server.Close` stops all feeds and waits for them. A transient store error in the feed is retried with the worker backoff
(candidate 7); `ErrNotFound` or a stopped server ends it, and its subscriptions fall back to pull mode, which ends them the
way a failed `View` ended a pump.

### 10.4 Ephemeral frames

`deliverLocal` takes the membership of the conversation's feed instead of a `View` per frame. When no feed exists (nobody
subscribes here) there is nobody to deliver to. The feed's membership is as of `pos`, which can trail the head by a read; a
participant removed a moment ago may still receive one live frame. That is the only change in behaviour and it is bounded by
the time the feed needs to read one batch.

### 10.5 What is measured, and the gate

`views/event/sub` of `TestDeliveryReadsStayWithinCeiling` falls from 2 to about `1/subscribers`; its ceilings are lowered in the
same change. `robotelos-load` `fanout` at 10, 100 and 1000 followers is compared before and after with `benchstat`. The count is
the evidence; the latency is reported with its limits (benchmarks.md).

### 10.6 Not in F2

Sharded commit wake-ups (D2, F3), a ring of recent events for joining without a read, and encoding each frame once for all
subscribers. The last two are optimisations of the delivery cost itself and are measured separately if the numbers ask for them.

### 10.7 What was built and what was found

Built as in 10.1 to 10.4, in `feed.go`, `subscription.go`, and the use of the feed's membership in `deliverLocal`. Two differences from the
proposal in section 4: the feed has no ring of recent events (a joining subscription reads the journal, which it has to do for the
snapshot anyway), and a store failure in the feed or in a pulling subscription is retried with the worker backoff instead of ending
the subscription as the old loop did. The two layers are redundant on purpose: a feed that gives up sends its subscriptions to pulling,
which retries by itself, so a test that removes only one of the two retries still passes, and one that removes both fails.

Results are in `benchmarks.md`, "Delivery after the feed". In short: the reads of the store per event no longer grow with the
followers (200 to 1 at 100 followers; on PostgreSQL 2 062 statements to about 30), and on the memstore there is no gain in latency
and the p99 of one benchmark is worse. The mutation checks of the feed found that the behaviour is held by tests of the join, the gap,
the overflow, the removal, the linger and the marker; three changes were equivalent and are kept as they are: joining before the marker is sent (the feed's next batch carries the marker anyway), keeping the marker state after a drain (a stale value only costs an extra empty marker), and dropping the feed's own retry (its subscriptions pull and retry).

What F2 does not do: the 500 idle transactions per second for 1 000 idle connections (that is D2, F3), and encoding each frame once
for all followers (the allocations per follower fall by 16 % at 100 followers, not by 99 %).

### 10.8 F3 built (2026-11-17)

D2 is built in `runtime/dataplane/conversations/postgres` (`listener.go`, `store.go`, `bus.go`), `store.Interest`, and the feed.

- **One listening connection.** `postgres.Listener` holds the one connection of a process and a counted set of channels; it listens to a
  channel only while somebody holds it, reconnects with backoff and tells its users to re-read (`OnConnect`). The store and the bus use it
  (`WithListener`, `WithBusListener`); the gateway makes one and passes it to both. `WithNotify(url)` still works and makes a private one.
  A test counts the listening connections of a store and a bus: one (it was two).
- **Sharded commit channels.** A commit is announced on `robotelos_c_<shard>` (64 shards by hash of the conversation id) with the payload
  `<conversation>:<head>`; turns stay on `robotelos`. `Store.Wait` holds the channel of its conversation while it waits, and the feed holds it for
  its whole life (`store.Interest.Watch`), so the listening does not change between two waits. Commits of one conversation within a flush are one
  notification with the newest head.
- **No read after a wake-up.** A notification whose head is beyond the waiter's position ends `Wait` without a read; a test counts the
  statements of the woken process: 0 (a mutation that ignores the head makes it 4).
- **Poll.** While the listening connection is up, a waiter polls every 30 s (2 s while it is not; an explicit `WithPollInterval` wins). That is safe
  because a notification is lost only when the sender dies between a commit and its flush (10 ms), and a reconnect wakes every waiter; a flush that
  fails is queued again instead of dropped. The feed waits once per conversation, so the poll is once per conversation, not per subscription.

Result: a process that waits for one conversation is woken by none of the 40 commits of conversations on other channels (red before: 40 wake-ups;
`TestProcessIsNotWokenByCommitsOfOtherShards`). With 64 shards a process that follows many conversations is still woken for most shards, so the gain
is for processes that follow few conversations compared with what the database carries.

**Idle cost.** 40 idle waiters ran 636 statements in 4 s with a 1 s poll (the mutation) and 0 with the 30 s poll; 1 000 idle conversations cost about 33
transactions per second at 30 s (computed; it was 500 at 2 s), which is under the old figure but not the under 5 the measurement design hoped for. A longer
window lowers it further at the price of latency after a lost notification; one statement for all heads would remove it, and needs a read across accounts.

The cost that remains is on the sender side: a crash within the 10 ms before a flush loses that notification, and the waiter learns of the commit at the
next poll, up to 30 s later.

### 10.9 PostgreSQL listener reconciliation (issue #151, R1)

The listener tracks counted local interest separately from the subscriptions applied on each
PostgreSQL connection. The serving goroutine alternates reconciliation with bounded batches of
notifications buffered by pgx. Interest is ready after successful LISTEN on the active
connection, independently of calls that change other channels. Each LISTEN or UNLISTEN statement and
each dial attempt has a 2 s deadline. A failed attempt discards the connection's applied state. The next
connection starts with an empty set. Duplicate holders share a subscription and releasing the
last holder removes it. Reconnect callbacks run after the first successfully applied snapshot.
Channels added during that SQL round may still be pending. The drain limit bounds work per
round. Bounding pgx's internal notification buffer under a sustained notification flood remains
part of R5.

Durable readers register local interest even while the listener is offline. On an established
connection they give a new channel up to 2 s to become active before falling back to journal
polling. They choose the polling interval before reading the head, so a read started before its
channel is ready uses the 2 s fallback. A successful reconnect wakes existing readers to check
the journal again. A reader already waiting on a healthy 30 s timer keeps that deadline until
it wakes or reconnect signals a re-read. The commit transaction boundary is unchanged.

Ephemeral Watch waits for interest to be applied or for cancellation or listener shutdown.
Initial presence is published only after Watch succeeds. Presence registered before an outage
can remain visible during reconnect. It indicates interest, and ephemeral frames sent during
that window may be lost.

| R1 finding on `c6a9a70` | Severity and impact | Reproduction and correction |
| --- | --- | --- |
| `listener.go`, initial LISTEN used a snapshot of desired interest | High. An addition or release during SQL could leave the connection indefinitely out of sync. | `TestListenerReconcilesChurnDuringConnectAndReconnect` controls SQL completion and verifies the desired set on two connections. |
| `listener.go`, duplicate Add and failed LISTEN could return success before interest was active | High. The server could advertise ephemeral interest prematurely. | `TestListenerFailedListenAndCloseDoNotReportReadiness` verifies pending additions through SQL failure and closed-listener errors. `TestPresenceIsNotAdvertisedWhenBusWatchFails` checks the presence boundary. |
| `listener.go`, mutations pending during failed UNLISTEN | Medium. Stale state and abandoned references can affect following generations. | `TestListenerReopensAfterFailedUnlistenAndDropsCanceledInterest` verifies failed UNLISTEN, canceled and idempotently released interest, and restoration of remaining interest. |

The initial fix was narrowed after review and testing: global readiness could make active
channels wait behind unrelated interest churn. `TestListenerServicesActiveChannelsDuringUnrelatedChurn`
reproduces that scheduling failure. The PostgreSQL idle-waiter test also reported 144 statements
over four seconds with the initial global-readiness implementation.
`TestListenerReplacesAConnectionStalledDuringListen` covers the operation deadline.
`TestListenerReconcilesWhenEachCommandMeetsItsDeadline` ensures a successful group of
statements can take longer than any individual statement's deadline.

The upstream PostgreSQL outbox listener re-establishes LISTEN after a receive failure. The
Centrifuge node coordinates first and last channel subscriptions, and its writer services a
bounded queue. Robotelos keeps its single shared PostgreSQL connection and uses its journal
for recovery. There is no new broker or wire change.

Issue #151 calls for independently reviewable changes. This slice covers listener reconciliation.
The remaining P0 slices focus on authorization, subscription lifecycle, SSE routing and resource
bounds. Complete the workload and fault baselines before setting production latency objectives or
making the later performance changes. Keep ADR 0010 as the delivery-layer decision.
### 10.10 Aggregate live-feed queue budget per connection (issue #151, R5)

`FeedQueueBytes` continues to cap one subscription's live queue. The new
`ConnectionQueueBytes` cap is shared by every live subscription on the same
connection and defaults to four times the protocol message limit. Admission
charges an estimate of event content length plus 256 bytes for metadata and
framing before it enters a queue. This is a budget estimate, not allocated
heap or wire size. The charge stays held after a drain takes the batch
out of the queue and is released only when the transport send returns. Removal
and pull fallback release queued bytes; an already in-flight send remains
charged until it completes or fails.

When a connection has no budget for another feed event, that subscription
leaves the shared feed and reads from the journal, preserving durable replay.
The `robotelos.connection.delivery_queue.bytes` up-down counter reports charged
feed bytes across the process; `robotelos.feed.fallbacks` reports
`connection_budget` or `process_budget` transitions, according to which
aggregate limit refused admission.

The per-subscription feed budget still admits one event when the queue is empty,
even if that event exceeds `FeedQueueBytes`, so every subscriber can make
progress. The aggregate connection and process budgets are enforced for that
event as well. `ProcessQueueBytes` defaults to the per-connection cap multiplied
by the default per-principal connection limit; Go embedders can set a different
process cap or disable it with a negative value. The gateway exposes this as
`ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES` (or `gateway.processQueueBytes` in Helm,
with `off` disabling the cap). A value of `0` selects the default. The shared
process and per-connection counters are locked together and both limits are
checked before either counter changes.

This bounds estimated live-feed queue bytes and synchronous sends across a
server process. It does not include pull-mode batches, bytes retained after a
transport's `Send` enqueues data into its own buffers, aggregate tenant budgets
across gateways, or blocked-write time. Queue fallback preserves replay but
increases journal reads; catch-up throttling and transport-owned buffer
accounting remain open on #151.

The focused `BenchmarkDeliveryReads` comparison used Go 1.27.4 on an AMD EPYC
9V45 runner (`GOMAXPROCS=4`), with three samples each on the PR #228 parent and
the process-budget change. Command: `go test ./protocol/server -run '^$' -bench '^BenchmarkDeliveryReads$' -benchmem -count=3`. Medians are shown; the
short shared-runner samples vary enough that they do not establish a latency
improvement or a stable p99 change.

| Followers | Median ns/event (before → after) | Median benchmark p99 ns (before → after) | Median allocs/event (before → after) | Journal views/event |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 152,912 → 157,559 | 552,309 → 626,639 | 193 → 193 | 1.0 → 1.0 |
| 10 | 235,136 → 242,142 | 1,006,016 → 1,026,410 | 494 → 494 | 1.0 → 1.0 |
| 100 | 924,239 → 1,022,034 | 4,653,402 → 4,441,859 | 3,492 → 3,490 | 1.0 → 1.0 |

These memstore measurements exercise delivery-read fan-out; they do not measure
PostgreSQL, blocked transports, process-budget saturation, or multi-gateway
loads. The bound is a correctness/resource limit, not a performance claim.

### SSE owner routing (issue #151, R4)

The UI proxy sends both requests to the gateway Service. A Service can select
different gateway pods for the stream and RPC, while subscriptions and
negotiated state live in the process that opened the stream. Routed gateways
include their StatefulSet pod name in the opaque connection ID. A gateway
receiving an RPC authenticates the request and resolves the owner to its
stable address on the headless peer Service. The owner authenticates the
forwarded request and checks the full connection ID against its live registry.
The single-hop peer endpoint declines requests naming any other owner.

The route accepts only ordinals in the configured gateway workload, using the
peer DNS domain and port from deployment configuration. The forwarding
transport bypasses environment proxies and has no redirect handling. It
copies only the authorization, identity, connection, content type and trace
headers used by the binding. At most 128 relay requests are active per
gateway. Request bodies use the existing message limit. The relay uses a
2-second connect timeout, a 30-second peer request timeout and 10-second
client body read and response write deadlines where supported. At the
default message limit, 128 full request bodies account for 128 MiB of
payload before allocation overhead. The limit is per process and shared
among principals. Aggregate byte and tenant budgeting belongs to R5.

When the owner disappears, its transport state ends. The client can reconnect
through any replica and resume from its applied cursor. An in-progress command
that already reached the protocol engine can still commit, including after
the relay times out while waiting for a receipt. A retry of the
same command ID and payload recovers the original receipt from the journal.

### PostgreSQL ephemeral producer limits (issue #151, R5)

A PostgreSQL ephemeral bus admits up to 1,024 frames and 4 MiB of payload
and channel bytes per producer process. The charge includes the active SQL
batch. The sender writes at most 128 notifications per statement in
admission order. When the budget fills, the arriving frame is dropped.
Overflow increments a counter without producing a warning per frame.
A failed SQL batch is dropped because ephemeral delivery is best effort.
Shutdown closes admission and gives remaining queued frames one shared
two-second drain deadline.

Use `robotelos.ephemeral.bus.frames` and `robotelos.ephemeral.bus.bytes` to
observe retained work, including the active batch. The counter
`robotelos.ephemeral.bus.dropped` reports overflow, payload limits, SQL
failure, and attempted or outstanding delivery during shutdown. The byte
limit covers admitted payload and channel strings. Field sizes are checked
before JSON serialization, and each bounded SQL batch has additional
array encoding and driver allocation overhead. The shared process budget
does not divide capacity among producers.


### 10.11 Live delivery after a feed observes removal (issue #151, R2)

### 10.11 Live delivery after a feed observes removal (issue #151, R2)

The feed's removal transition clears queued frames. It also fences chunks of a
batch that the subscription already dequeued. The subscription admits each
chunk at a removal check under its lock. If the feed has recorded removal, the
subscription ends with `resnapshot_required` and admits no later chunks. A
previously admitted chunk may enter or leave the transport after the removal.
The server releases the lock before writing to the transport.

This boundary starts when the feed applies the removal. Journal commits a feed
has yet to observe, existing transport buffers, and ephemeral traffic are
separate revocation concerns.

### Ephemeral frame admission during membership changes (issue #151, R2)

Each server with local candidates uses one fresh journal view per ephemeral
frame to authorize all local recipients. PostgreSQL loads the membership
projection in one query per view, independent of recipient count. The view is the admission point for
this frame. A removal already committed at that view excludes the participant,
even if the local feed has missed the notification. If the view fails, the
server drops local best-effort delivery. A server with no candidates skips the
read. Remote recipients use the same check on their own server.

A remote notification callback hands the frame to one worker through a
32-frame queue. The handoff drops new frames when full, rejects field payloads
above 8 KiB, and never waits on the journal. Both local and remote membership
reads have a one-second budget. `robotelos.ephemeral.drops` distinguishes a
full handoff, an oversized remote frame, and unavailable membership. Shutdown
cancels the worker and detaches the queue from the callback, including on a
shared listener that outlives the server.

A removal committed after the view can race an earlier-admitted frame. The
existing bounded queues and transport may still hold that frame. Fencing
previously admitted data and handling membership generations across rejoin
remain separate work. Producer queue limits and measured durable wake-up
latency under remote floods are still open.

Five 100-frame runs of `BenchmarkEphemeralFanout` on Linux amd64 with Go 1.27.4
recorded zero journal views per frame on main `c6a9a70` and one after this
change at 1, 10 and 100 subscribers. This replaces stale membership with a
constant read cost per frame. The memstore test does not measure PostgreSQL
latency or durable wake-up latency under a flood.

### 10.10 WebSocket disconnect observation during a blocked handler (issue #151, R3)

The WebSocket binding opts into `transport.SessionInputPump`: one reader keeps
observing the socket while the session dispatches requests serially. The
session input queue preserves received order and is bounded by both 64
messages and `MaxMessageBytes` of queued payload, in addition to the one
request currently handled. A peer close cancels the session context, which
stops session-scoped journal reads. gRPC, SSE and lane retain the inline read
path because their current receive/close behavior does not satisfy this pump
contract.

If the WebSocket input queue exceeds either limit, the session closes the
socket immediately and may discard requests still waiting in the bounded
queue. Those requests have not been dispatched by the protocol handler. A
request already being handled may have committed before the disconnect; for
durable commands, clients must use their command ID and receipt recovery to
resolve a lost response. Two near-maximum-size frames pipelined behind a
blocked handler can exceed the queued-byte limit, so clients can see a close
in that case. The queue's drop/overflow metrics and process/tenant-level
aggregation remain part of the broader R5 work.

### 10.11 SSE subscription request admission (issue #151, R3)

SSE RPC replies stay on the POST that issued them. For the connection-scoped
`subscribe` and `unsubscribe` operations, the server checks the POST request
context at the state-change admission point. A `subscribe` admits only after
its snapshot read and immediately before replying and replacing the current
subscription generation; `unsubscribe` admits immediately before cancellation.
If the POST was canceled before that point, the server discards the operation
without changing subscription state. Cancellation after admission only drops
the reply; the admitted state change completes. Durable commands retain their
separate rule: once received by the protocol session, a lost response does not
cancel the command.

### 10.12 SSE RPC read and response bounds (issue #151, R5)

Each SSE connection admits at most 64 RPCs across request-body reads and
pending protocol replies. A handler reserves one of those slots before reading
the body, so overload returns HTTP 429 without consuming caller-controlled
body bytes. The reservation transfers to the pending-reply entry after parsing;
malformed, pre-enqueue canceled, oversized, duplicate-ID, or otherwise rejected
requests release it. Request bodies remain capped by `MaxMessageBytes`,
including after trace-header propagation. A canceled POST that was already
enqueued retains its request-ID tombstone and slot until the late response
arrives. For an active POST, its slot stays occupied through the HTTP response
write, which uses the configured per-write timeout when the ResponseWriter
supports deadlines. The same deadline applies to HTTP error responses.

This bounds SSE RPC work per connection, including up to 64 bounded body reads,
pending replies, or response writes at once. It does not impose a process-wide
or tenant-wide budget across separate connections, and the response write
deadline is only effective for HTTP servers whose ResponseWriter exposes
deadline control. Those aggregate budgets and runtime-specific behavior remain
part of the wider R5 acceptance work.

### 10.13 WebSocket command lifecycle across input overflow (issue #151, R3)

The WebSocket input pump dispatches requests serially. A command already
dispatched to the protocol handler runs with the server lifetime context and
can finish its journal transaction after the socket closes; the client recovers
its receipt after reconnect using the same command ID. Requests still in the
bounded input queue when the pump detects overflow are not dispatched, so they
have no receipt. Clients retry those commands with the same IDs to determine
whether execution began. The deterministic transport test gates the first
command's transaction, fills the queue with a second create command and other
requests, observes the overflow close, then verifies that the admitted command
committed and its receipt is recoverable while the queued command has no
receipt.

### Leave and rejoin in a single feed batch (issue #151, R2)

A feed records the removal sequence while applying a batch, even if a later
event in that batch rejoins the participant. It ends a live subscription that
has not yet reached that removal. A subscription whose position already covers
the removal can continue if membership is joined at the batch head. Other
participants receive the batch in journal order. Removal is terminal for that
subscription even if it races the transition from pull mode to live delivery.

This rule covers live feed subscribers. Pull-mode authorization, the time from
commit to feed observation, and ephemeral delivery require their own checks.


### Subscription generation lifetime (issue #151, R3)

A successful replacement invalidates the previous generation before the server
admits the subscribe reply. The replacement pump starts after reply admission.
SSE replies and pushes take different paths and can reach the client in a
different order. Unsubscribe invalidates the generation before replying.
An ended pump retires only its own registry entry, so late cleanup cannot
remove a replacement.

Subscription pushes check generation cancellation before server admission.
SSE also drops canceled pushes still in its stream queue and waits for the
terminal resnapshot write before normal pump cleanup. gRPC checks the
generation again after taking its write lock. WebSocket and other bindings
without scoped admission keep admitted writes on the connection context so
retiring one subscription cannot close the connection.

A write that passed its final binding check can still finish. Presence
renewal ownership and feed reacquisition after failure remain separate work.

### Snapshot admission and membership changes (issue #151, R2)

A subscribe or resume is authorized at the membership view taken by its journal
read. The read starts after the request reaches the server. A request that arrives
during another subscribe's read waits with that cohort. Once the cohort closes,
one fresh journal read serves the waiting requests. A burst of already waiting
requests therefore needs one follow-up read in addition to the initial read.
Each conversation has at most one snapshot read in flight. A caller can cancel
its wait independently while the read serves the remaining requests.

A removal committed before the admitted read makes the conversation unknown to
the removed participant. A failed read returns a protocol error. A removal that
commits after the admitted read is concurrent with that response. Existing feed
and replay checks govern subsequent delivery. The authorization boundary for
established subscriptions, especially queued or in-flight frames and ephemeral
traffic, remains a separate part of R2.

### Journal waiter lifetime (issue #151, R3)

Waiters share a wake-up per conversation while waiting for the journal head.
Each waiter registers before reading the head, then releases its reference on
every exit from that wait, including a poll, a read error or cancellation.
A signal closes the old wake-up and lets the next read register a replacement.
Late cleanup releases only the original wake-up, so it cannot remove an active
replacement for the same conversation. Idle conversations without waiters
hold no wake-up entry. Polling remains channel-aware: a reader chooses its
fallback interval before the head read, so a newly registered listener can use
the short poll until its LISTEN is applied.

### 10.14 Receipt recovery after membership revocation (issue #151, R2)

Command idempotency remains scoped to the sender and conversation, but a
previously accepted receipt does not bypass current membership authorization.
Command retries check membership in the same serialized conversation
transaction before returning a stored receipt or a digest conflict. `get_receipt`
checks membership and reads the receipt from one read-only journal snapshot, so
receipt recovery does not take the PostgreSQL writer lock or outlive the
requesting connection.

receipt recovery does not take the PostgreSQL writer lock. PostgreSQL scopes
create receipts, which have no conversation membership yet, to the caller's
account in the uniqueness key. Conversation receipts retain a sender/conversation
unique index. The advisory lock key stays stable across old and new binaries
during rolling deployment, so the same subject and create command ID can be
briefly serialized across accounts. Old binaries still query the three-column
key, but their `robotelos_app` transactions set the account and remain scoped by
FORCE RLS until they drain; the PostgreSQL integration test verifies that read
path. Do not run old application binaries with a BYPASSRLS role. The in-memory
store is not a tenant-isolation test. The migration builds replacement unique
indexes concurrently, then takes
an access-exclusive lock for the metadata swap with a two-second timeout. A
busy database can retry the migration rather than hold up writes indefinitely.
Under that lock the swap verifies both indexes are valid, ready, unique, and
have the exact key columns and predicate before removing the old primary key.
If a failed concurrent build left an invalid index or a same-named index has
the wrong definition, the swap fails with the original key intact. Repair by
drop only that mismatched index with `DROP INDEX CONCURRENTLY`, then
recreating it with the matching migration's `CREATE UNIQUE INDEX CONCURRENTLY`
statement. Rerun migrations after repair; the swap remains pending until it
succeeds. The normal migration command has a two-minute total timeout, and
`up --dry-run` cannot run these online migrations because PostgreSQL forbids
`CREATE INDEX CONCURRENTLY` inside its rollback transaction. For a receipts
table whose two index builds may exceed that budget, schedule the index builds
as a controlled upgrade step before running `robotelos-migrate up`: execute the
two `CREATE UNIQUE INDEX CONCURRENTLY` statements from migrations
`20261206100000` and `20261206100001`, using their exact names and definitions,
then verify both indexes are valid. Do not start the application migration
until both builds finish. If a build is canceled, inspect `pg_index.indisvalid`;
drop only an invalid index with `DROP INDEX CONCURRENTLY`, rebuild it with the
matching migration statement, and retry `up`. The migration runner's metadata
swap performs the definitive definition and validity checks before removing
the old key.
Receipt reads use the session context; when the session is drained, the lookup
is canceled and no synthetic protocol error is sent to the disconnected client.

An invited participant can submit only their own `update_participant` join or
leave to accept or decline an invitation. The invitation does not expose a
previously stored receipt. The exact accepted self-leave remains recoverable
only while that leave event is the current membership projection, preserving
retry behavior when its response is lost. A subsequent re-invitation replaces
the projection and does not restore access to the prior receipt. A deterministic server test
reproduces receipt retrieval and retry after removal, and verifies self-leave
recovery before re-invitation and denial afterward. This slice does not define
the remaining live-frame revocation propagation boundary.



### 10.15 First production delivery-kernel boundary (issue #151, R6a)

Connection queue admission and release now live in the internal package
`protocol/internal/delivery/budget`, in the `ConnectionQueue` type. The protocol
server owns the connection lifetime, creates the budget on first use, and
reports accepted and released estimates to telemetry. The internal package
owns only the concurrent byte limit and usage counter; it has no dependency on
protocol policy, storage, transport or telemetry. A strict Depguard rule limits
the extracted delivery-kernel packages to standard-library imports until a
reviewed component needs an explicit additional dependency.

The production dependency is one-way: `protocol/server` composes the internal
budget. Callers must release each charge exactly once after the queued or
in-flight send ends. The aggregate counter refuses underflow but cannot detect
a duplicate release while other reservations remain outstanding. The parent
connection queue remains shared by all subscriptions on that session. This is
a first extracted resource-accounting component, not a claim that the full
delivery kernel has been extracted. Feed/fan-out, subscription
lifecycle, catch-up/recovery, writer scheduling, delivery-class ordering and
prepared encoding remain in `protocol/server` and are separate R6a work.

recovery before re-invitation and denial afterward. The same removal and exact
self-leave checks run through the PostgreSQL integration path with its RLS
application role. This slice does not define the remaining live-frame
revocation propagation boundary.


### 10.16 Cancel a blocked subscription write on local revocation (issue #151, R2)

When a local feed applies a committed leave or removal, it marks that
subscription terminal and cancels its subscription-scoped send context. Each
stream frame push uses this context, so a transport write that is still
blocked can stop, and later frame batches from the same detached catch-up batch
are not admitted for feed-live subscriptions. Bindings must check the context
after any writer mutex or queue wait and immediately before handing data to a
non-cancellable transport operation; this final successful context check is
the logical handoff point. The gRPC binding rechecks after acquiring its send
mutex and before calling `SendMsg`. A write whose non-cancellable operation
already began may still finish after revocation; the application cannot
retract data already handed to the transport. The active session context
remains available for the `resnapshot_required` notice, after which the
subscription ends. Connection shutdown also cancels the scoped context through
its session parent. This does not claim immediate revocation across nodes whose
feed has not yet observed the journal change.

A deterministic regression blocks the first transport send, applies a leave
through the feed, then releases the writer. It asserts that a context-aware
transport cancels that frame and sends only the resnapshot notice. A second
case models a non-cancellable in-flight write: that handed-off frame may
complete after removal, but no later frame from the batch is admitted and the
resnapshot follows.
The gRPC binding test cancels a send while it waits on the per-stream writer
mutex and proves the frame never reaches `SendMsg`.
If such a transport remains blocked, only that subscription's send goroutine
can remain blocked; the feed lock is not held. The three server cases and the
gRPC mutex case each passed 100 repetitions under the race detector.
The feed tracks both live subscriptions and subscriptions catching up from a
snapshot, so its observed leave cancels an unsent catch-up batch as well. It
registers a non-stopped subscription even when its cached membership view says
left: a rapid rejoin may already be committed but not yet observed by the
feed. The authoritative pull view decides whether catch-up data is allowed,
and the registration lets a later feed-observed leave fence that batch. A
deterministic test gates the store view after membership and the batch have
been read, commits a leave, applies it to the feed, then releases the view; the
first transport push is the resnapshot notice. Another test starts from a
stale leave projection, commits a rejoin, holds a catch-up view, then verifies a
second leave cancels it. Pull-only subscriptions after feed acquisition
failure or feed shutdown have no current feed observer and still rely on the
next store view to detect removal. Multi-node revocation delay, that fallback
timing, transport/session identity checks and the remaining R2 fault matrix
are still open.


### 10.17 Feed recovery and startup cancellation (issue #151, R3)

A subscription releases a stopped feed and acquires the shared replacement
before returning to journal catch-up. Subscribers continue from their own
sent positions. A pull already waiting for new journal entries wakes when
its feed ends, even for an idle conversation. Startup reads membership
without holding the feed or registry lock and retries transient failures using the
existing backoff. Each subscriber can cancel its wait for startup and release
its reference independently. The feed continues for any remaining subscribers
and follows the existing linger policy after the last release.

### 10.18 PostgreSQL commit hint limits (issue #151, R5)

A sender retains up to 1,024 exact heads waiting for SQL, coalescing
successive heads of the same conversation. It detaches up to 128 hints
per statement, including the turn signal and any reconciliation hints.
PostgreSQL receives two array parameters regardless of the number of hints.
Retry merges pending and in-flight hints without exceeding the pending
limit or overwriting newer heads. Failed SQL sends retry with a capped delay
from 250 ms to 2 s; a successful send resets the delay. Journal polling remains
the fallback for lost or delayed notifications.

A commit that cannot reserve an exact hint marks its shard for
reconciliation. The sender retains at most one pending marker per
configured shard. The listener wakes the active waiters of that shard
without supplying a head, so they read the authoritative journal. The
metric `robotelos.commit.hint.coalesced` counts exact hints converted to
shard reconciliation. By default there are 64 shards, with a supported
configuration range of 1 through 1,024.

Reconciliation can wake idle conversations that share the shard. The
current receiver scans the local waiter map when it handles a shard
marker. This work occurs only under notification overflow or when an ID
is too large for an exact notification. During a mixed-version rollout,
older peers ignore shard markers and discover those commits through the
existing polling fallback. Polling still covers a lost notification or
a sender that stops after committing.
