# Go libraries for presence, ephemeral delivery, durable messaging and actors

> Status: HISTORICAL (record) | 2026-11-25 | Library survey of 2026-11-14; nothing in it is adopted. Delivery decision: ADR 0010.

Status: analysis, 2026-11-14. Nothing here is adopted. It answers: for what the conversation and voice work needs (presence, ephemeral frames across servers, durable messaging, scheduling, actors), is there a Go library worth using, and what do the systems we studied teach? Sources: local shallow clones of `centrifugal/centrifuge` (MIT, commit of 2026-11-11), `ThreeDotsLabs/watermill` (MIT, 2026-10-28), `ergo-services/ergo` (MIT, 2026-11-04) and `avelino/awesome-go` (categories Messaging, Job Scheduler, Actor Model, Distributed Systems, Queues). NATS was not cloned: what is said about it comes from general knowledge and must be checked before use. Licenses are to be checked with `scripts/dependency-licenses.ps1` before any import.

| Need | Candidate | Verdict |
|---|---|---|
| Presence and a bus, as a design | Centrifuge (`PresenceManager`, `Broker`) | **Design reference.** Same shape as our `store.Presence` and `store.EphemeralBus`; presence entries expire unless touched; default client refresh 25 s; the broker subscribes only to channels with local interest; Redis implementation with sorted sets, Lua and shards. The library itself brings its own client protocol and its Redis presence needs a `Node`: not adoptable as a part. |
| Durable messaging, as a design | Watermill (`Publisher`, `Subscriber`, Ack/Nack, router middleware, outbox forwarder) | **Design reference for cross-conversation messaging.** Backends (SQL, NATS, Kafka) are separate modules. Not adopted: our outbox, lease and fence patterns are tied to our roles, row level security and epochs. |
| Pub/sub, key-value with expiry, durable streams | NATS (`nats.go`, embeddable `nats-server`, JetStream) | **The likely next step beyond PostgreSQL** for the bus and presence at scale: interest per subject, key-value with per-key expiry, durable streams with acknowledgements and de-duplication. To verify: license, operation, how it fits our data-residency rules. |
| Scheduling | gocron, go-quartz, others | Not needed now: engine timers are `wake_at` on the run row (ADR 0002). Maybe for recurring jobs such as retention. |
| Task queues | Asynq (Redis), machinery, hatchet, kiln | Not adopted: the archive review already chose our own engine and Postgres leases. |
| Sharding helpers | `consistent` (consistent hashing) | Useful if channels are sharded in the bus. |
| Actors | Ergo, Goakt, Hollywood, ProtoActor | See below. Not adopted now. |

## Ergo

What it is: an Erlang-style actor framework (MIT, Go 1.21, no external dependencies). Actors with mailboxes (four priority queues), supervision trees with restart strategies, actor pools, network transparency (send to a process on another node with the same call), service discovery (static routes, etcd, its own Saturn registrar), cluster-wide publish and subscribe events (one network message per node, not per subscriber), remote spawn, Raft-style leader election without a replicated log, an "important delivery" mode with acknowledgements, an observer and an MCP endpoint.

What it would give us: isolation and supervision per unit (one actor per run, per call or per connection), a ready cluster messaging layer, and event fan-out across nodes.

Why not now:

- **No durability.** Actors live in memory and a restart recovers a mailbox only on an opt-in basis; message delivery is fire-and-forget unless "important delivery" is asked for, and that is an acknowledgement, not storage. Our engine's truth is PostgreSQL with fence epochs and the operation ledger (ADR 0002); actors would sit on top of that and add a second failure domain without removing the first.
- **A second cluster protocol.** Nodes form a mesh with their own protocol, discovery and certificates, next to PostgreSQL, Kubernetes and (for voice) LiveKit.
- **Our need is smaller.** Goroutines with contexts, `errgroup` and the fenced run loop already give isolation and cancellation (see `conversation-model-plan.md`, section 7), and presence and an ephemeral bus are two small interfaces.
- **It is not durable messaging.** The gap named in the discussion (messages between conversations or services that must not be lost) is not closed by an actor framework.

Where it could still help later: the voice gateway, if it must manage many thousands of concurrent call sessions with supervision, and a node-to-node event layer if we choose not to introduce a broker. Re-evaluate then, with a spike.

## What the studied systems teach

- **DBOS:** no `NOTIFY` per transaction; send after the commit, coalesced every few milliseconds; the poll stays as the safety net. Postgres takes a global lock on the notification queue at commit.
- **Centrifuge:** keep presence expiring and refreshed rarely (25 s), subscribe a node to a channel only when it has local interest, split pub/sub, presence and history into three small interfaces.
- **Supabase Realtime:** presence is a replicated in-memory structure with no database in the path; messages sent through broadcast are not stored.
- **Temporal and Restate:** heartbeats and timeouts belong to work, and clients throttle heartbeats; durable progress stays in the log.

## Decisions this supports

1. Keep `store.Presence` and `store.EphemeralBus`; build the PostgreSQL versions with coalesced sending, a longer lease and rarer renewal, an unlogged presence table and sharded notification channels.
2. Add a NATS or Redis implementation behind the same interfaces when a load test shows PostgreSQL is the limit.
3. Do not adopt an actor framework or Watermill now; revisit Watermill for cross-conversation durable messaging and Ergo only for very large numbers of concurrent voice sessions.
