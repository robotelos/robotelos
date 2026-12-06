---
title: "Centrifuge and Robotelos: two approaches to reliable real-time delivery"
description: "A source-level comparison of connection hubs, PostgreSQL fan-out, recovery, backpressure and durable conversation state, and why Robotelos keeps its own protocol."
date: 2026-12-05
author: "Robotelos contributors"
params:
  kicker: "Protocol"
  mascot: "juggle"
  read_next:
    - { label: "Three devices, one conversation", url: "blog/one-conversation-many-devices/" }
    - { label: "Approvals that cannot go stale", url: "blog/approvals-that-cannot-go-stale/" }
    - { label: "Read the delivery specification", url: "docs/specification/delivery/" }
---

You are walking down the street and call your AI concierge.

"Dinner with Anna tomorrow at seven. Italian, near the station."

The concierge accepts the request: find a table for two, get your approval before booking, and invite Anna. You hang up. The goal is not finished, but it no longer depends on the phone call staying connected.

Later, at home, you open the app on your laptop. The conversation is already there, including a summary of the call and the tasks the concierge is working through. You remember an important detail and type: "Anna is vegetarian." The agent takes that into account, finds suitable restaurants and presents an offer: Piazza Verde, tomorrow at 7:30 pm, with a vegetarian set menu for €38. You approve that exact offer. If the time or the price changes, your approval must not silently carry over to the new offer.

You close the laptop and leave. The concierge records the booking request before sending it to the restaurant. On the train, your phone loses its connection in a tunnel. At almost the same moment, a server fails while waiting for the restaurant's reply.

The restaurant may have booked the table, but the reply never reached the worker. The phone can only show the last state it received. The replacement worker must recover the recorded request and find out what happened rather than blindly submit another booking. Until there is evidence, the result is unknown, not failed. Once the restaurant confirms the reservation, the concierge can notify Anna.

When the train comes out of the tunnel, the phone reconnects. It catches up with the conversation: the table for two at 7:30 is confirmed, Anna has accepted the invitation, and she is on her way. If the laptop or another authorized client opens the same conversation, it should reach the same state. None of those devices had to remain online while the concierge was working.

This is the illustrated dinner scenario on the [Robotelos homepage](/). It is a design scenario, not a recording of a live end-to-end run. It brings several distributed systems problems together:

- **Continuity across devices and modalities.** A voice call, a browser session and a mobile app must follow the same conversation, including messages, task progress and pending decisions. A change made on one device must become visible to the others.
- **Reliable delivery and recovery.** If the phone misses events in the tunnel, it must resume from the last position it applied, or obtain a consistent new snapshot. A slow or disconnected device must not hold up the others.
- **Safe commands and concurrent decisions.** If the laptop loses the receipt for its approval and retries, the same accepted command must not create another booking attempt. If two devices answer the same obligation, the server must decide which answer is valid.
- **Durable execution and verified outcomes.** Work must continue without any connected client, and survive the failure of the worker that was performing it. A booking is confirmed by evidence from the restaurant, not by a model's guess or by a successfully delivered message.

There are two architectural boundaries here. One is moving updates efficiently to many connected clients, including clients that reconnect or read slowly. The other is deciding what those updates mean, which changes are authoritative, and what work is allowed to happen as a result. Delivering a publication is not the same as accepting an approval; reconnecting a socket is not the same as recovering a booking.

[Centrifuge](https://github.com/centrifugal/centrifuge), the Go library behind the [Centrifugo](https://centrifugal.dev/) real-time server, is an excellent reference for the first problem. Robotelos tackles both, with an ordered conversation journal at its core and durable execution machinery behind it. The [article on work that outlives its process](/blog/outlive-the-process/) explores the execution side. Here we focus on the interaction and delivery side: how each device follows the same facts, how those facts survive interruptions, and how the implementation scales as the number of connections grows.

Could we replace our delivery implementation with Centrifuge? We considered exactly that question in November. This article revisits the decision against the code, explains what we have already learned from Centrifuge, and identifies where we should still improve. It is an engineering comparison, not a head-to-head throughput benchmark or a claim that one product is universally better.

## Start with the boundary, not the WebSocket

Centrifugo is a deployable messaging server; Centrifuge is its embeddable Go kernel. The server adds configuration, authentication and authorization integration, APIs and broker integrations. The kernel manages clients, subscriptions, local fan-out, transports, recovery and the abstractions for distributed messaging. Applications publish their own payloads, normally retaining ownership of their business data.

Robotelos implements the Robotelos Conversation Protocol (RoboCoP). A connection follows one or more conversations. A conversation is an authoritative, ordered journal of facts with members, state slots, messages, obligations and outcomes. Clients submit commands rather than authoring those facts directly. The server decides what to record. The same journal can be followed by different devices and transports, independently of whether agent work is running.

| Concern | Centrifuge / Centrifugo | Robotelos |
| --- | --- | --- |
| Primary abstraction | Channel and publication | Conversation, command, receipt and event |
| Authority | Application backend; optional broker-managed state | Conversation journal and server-side decisions |
| Local delivery | Node hub and connection writers | Shared conversation feed and subscription send loops |
| Replay | Optional bounded publication history, with recovery status | Read the authoritative journal by cursor, within its retention policy |
| State synchronization | Stream, cache and map subscriptions; app-owned state integration | Typed state slots, timeline, snapshots and deterministic view reduction |
| Writes | Publish and RPC APIs; application-defined semantics | Validated commands with persisted accepted receipts and payload digests |
| Background work | Outside the real-time server | Durable turn queue and separate execution machinery |
| Transports | WebSocket, SSE, HTTP streaming, WebTransport and gRPC variants | WebSocket, HTTP + SSE, bidirectional gRPC and internal lane binding |
| Scaling | Mature connection-oriented infrastructure with several broker choices | PostgreSQL-first implementation; scaling evidence still being collected |

The distinction is ownership, not capability exclusivity. An application can implement exactly the same domain rules over Centrifugo. It must still implement them somewhere. Centrifugo's PostgreSQL and map subscriptions also bring the two approaches closer than a simple pub/sub comparison suggests.

## One reader, many followers

The important Centrifuge types are [Node](https://github.com/centrifugal/centrifuge/blob/8888c6e/node.go), [Hub](https://github.com/centrifugal/centrifuge/blob/8888c6e/hub.go), [Client](https://github.com/centrifugal/centrifuge/blob/8888c6e/client.go), [Writer](https://github.com/centrifugal/centrifuge/blob/8888c6e/writer.go) and [Broker](https://github.com/centrifugal/centrifuge/blob/8888c6e/broker.go). A node keeps the connections and subscriptions local to its process. When the broker supplies a publication, the hub distributes it to the relevant local clients. Connections do not have to reside on the same node to follow the same channel.

The hub shards connection and subscription registries to limit contention. It can reuse encoded publications for compatible recipients, and the writer isolates the producer from the network speed of each client. The first local subscriber creates broker interest; removing the last does not need to cause immediate unsubscribe/resubscribe churn.

Robotelos originally had a simpler implementation. Every subscription read the journal and waited for its next event independently. With a hundred followers of one conversation, a single committed event could cause hundreds of database reads. That was a correct starting point, but it was not a sensible scaling strategy.

The implementation now follows the same local fan-out principle. In [feed.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/feed.go), a process creates one feed for a conversation on its first subscription. The feed reads the journal in batches of up to 100 events and offers each batch to the local followers. It keeps its position and membership projection in memory. Reference counting and a one-second default linger avoid unnecessary feed teardown during quick reconnects.

The [subscription](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/subscription.go) is not another copy of the authoritative state. It holds a delivery cursor, a bounded queue and a sending goroutine. It can read from the journal directly when catching up, then switch to the shared feed.

For a conversation with *S* followers spread over *P* interested gateway processes, normal journal reads now grow with the number of interested processes rather than the number of followers. There is still an unavoidable cost for sending to each recipient. Catch-up, slow-consumer fallback and snapshot reads also add work. This is the same useful separation of broker work and local fan-out that we learned from Centrifuge.

## Recovery: a history cache or the journal itself?

Centrifugo's [stream recovery](https://centrifugal.dev/docs/server/history_and_recovery) uses a position made up of an offset and an epoch. The offset identifies the last publication seen; the epoch distinguishes stream generations. With recovery enabled, the server can return the missed publications when the client resubscribes. If the history is incomplete or the generation changed, recovery fails explicitly and the application can load its state again. Positioning checks can also detect a missed publication while a connection is still open.

History is bounded by size and time. Centrifugo describes stream history as a cache, not the authoritative business event log. This is a valuable property: a reconnect storm can be served without asking the application database to rebuild the state for every client.

The difficult part is joining replay and live delivery. A publication may arrive while history is being fetched. Centrifuge buffers the incoming publications during subscription recovery, then combines them with the history and checks the resulting sequence. See the recovery path in [client.go](https://github.com/centrifugal/centrifuge/blob/8888c6e/client.go) and [internal/recovery](https://github.com/centrifugal/centrifuge/tree/8888c6e/internal/recovery).

Robotelos also has cursors: a projection ID, an epoch and a sequence. Its replay source, however, is the authoritative conversation journal. A live subscription has two modes:

- In **pull mode**, it reads events after its own last sent sequence, in order, from the journal.
- In **live mode**, the shared feed offers batches to the subscription, which checks continuity against its queue tail.

Joining the live feed happens under the same feed mutex used to distribute events. The essential condition, simplified from the implementation, is:

```go
if feedStopped || sent < feedPosition || !isMember {
    return false // keep catching up
}
// Register under the feed lock before releasing it.
```

If the subscription has caught up to the feed, it can join. If it has read ahead of the feed, the subscription ignores events it already holds when the feed catches up. A gap or a queue overflow moves it back into pull mode. The server therefore does not need a second history cache or a merge of two independently sourced copies of the event stream.

The Go [view reducer](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/view.go) ignores an already-applied position, applies the next one and refuses a gap. The [Follow loop](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/client/follow.go) reconnects and resumes from a view or starts again on a resnapshot demand. A successful socket write is not proof that the remote application applied an event. The checkpoint must belong to the client state that was actually applied.

There is an important limitation in the current implementation: the wire format has an epoch, but [cursorAt](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/server.go) currently emits a constant epoch. Normal gateway restarts preserve the journal, which is fine. A restore that replaces a journal with a different history under the same identity needs an explicit generation change or an equivalent invalidation mechanism. That is an area where Centrifuge's stream generation design is a useful reference.

## Slow clients: disconnect or catch up?

Centrifuge has a connection writer with a bounded outgoing queue. When the consumer cannot keep up, disconnecting it protects the server. With recoverable subscriptions the client can reconnect and obtain the missed messages, or reload the current state when its recovery window is gone. Batching writes and avoiding redundant encoding reduce both network and allocation overhead.

Robotelos instead bounds the live queue per subscription, by approximate event bytes and event count. On overflow the subscription drops its queued references, leaves the shared feed and reads again from the journal after the last successfully sent sequence. It can rejoin when it catches up. It does not have to disconnect merely because a feed queue overflowed. The journal keeps the facts available independently of this queue.

This is attractive for an agent conversation, but it is not automatically a better backpressure strategy. A chronically slow client may repeatedly fall back to PostgreSQL, turning a memory problem into database load. And one connection can follow several conversations. Per-subscription bounds alone are not a hard aggregate memory bound on the connection. Other queues and in-flight writes count too.

Today, [session.send](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/session.go) encodes the message and calls the transport directly. Each durable subscription has a sender; ephemeral delivery has its own small queue and sender. The [transport contract](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/transport/conn.go) allows concurrent Send calls. SSE has a separate bounded transport queue and a write deadline. This is not yet a unified Centrifuge-style connection writer.

We should measure aggregate queued bytes, time spent in pull fallback, time to recover and the cost of a mix of fast and permanently slow followers. If catch-up exceeds a configured budget, the right response may be a controlled disconnect with resume. The journal makes that safe for retained facts. A good implementation can combine both approaches.

## PostgreSQL: notify about a fact, or publish it in the transaction?

The [Robotelos PostgreSQL store](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/store.go) serializes writes within a conversation using a row lock. While holding that lock it assigns the next contiguous positions, inserts events, updates membership, stages receipts, and can enqueue durable agent work. The head advances in the same transaction. Read-only views use repeatable-read isolation, so state and its cursor refer to the same database snapshot.

After a commit, the store wakes local waiters and coalesces notifications for other processes. The notification carries a conversation ID and the newest head, not the event itself. It is a hint that there is more to read.

The [shared PostgreSQL listener](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/listener.go) holds one dedicated notification connection per participating process for commit and ephemeral traffic. Commit notifications use 64 shards by default; the process registers interest in the relevant shards. The same idea is used in the ephemeral bus. The granularity is a shard, not an individual conversation, so a busy shard can still wake processes that have no interest in a particular conversation.

A lost notification cannot erase the committed event. It can delay delivery: with the listener considered healthy, the current poll fallback is 30 seconds; without it, the fallback is two seconds by default. The sender can crash after commit but before the next notification flush. On listener reconnect, waiters are woken to read the store again.

Centrifugo has a particularly interesting alternative. Its [PostgreSQL stream broker](https://centrifugal.dev/blog/2026/05/24/pg-stream-broker-benefits) can append a publication using the SQL function `cf_stream_publish` inside the application's own transaction. The database commit then includes both the business change and the publication record. The broker reads committed rows and uses notifications to wake up its readers. Its PostgreSQL controller also supports [multi-node deployments without Redis or NATS](https://centrifugal.dev/blog/2026/05/25/pg-controller-multi-node).

This brings Centrifugo much closer to our PostgreSQL-first approach. It is not necessary to operate Redis for every deployment.

The trade-off is that Robotelos already has the replayable record, while Centrifugo's stream broker maintains a publication stream for the messaging layer. Adding that stream can buy cheaper reconnects and mature fan-out, but it introduces another position space and retention policy unless the application explicitly maps the two.

### Ordering is not the same as a global sequence

A PostgreSQL sequence assigns numbers before a transaction commits. If transaction A obtains ID 5 and stalls, transaction B can commit ID 6 first. A global poller that advances beyond 6 might then never observe 5. A plain BIGSERIAL is not a commit-ordered global feed.

Centrifugo's [PostgreSQL stream broker source](https://github.com/centrifugal/centrifugo/tree/4b6d86e/internal/pgstreambroker) addresses this with a serialization point per shard for the relevant writes. Robotelos needs order per conversation, not a total order over unrelated conversations. Its conversation row lock makes assigning the next sequence and committing that conversation's changes one serialized operation.

If we later add a global feed for analytics, search or webhooks, we must design its cursor separately. A commit-ordered outbox, transaction-ID visibility watermark or logical decoding may be appropriate. The conversation sequence alone does not solve the global problem.

## Snapshots, keyed state and reconnect storms

Centrifugo is no longer just stream subscriptions. Its [map subscriptions](https://centrifugal.dev/docs/server/map_subscriptions) synchronize keyed collections, with an initial state transfer and subsequent changes. Stream subscriptions also support an application-owned state pattern via [getState](https://centrifugal.dev/blog/2026/07/27/app-owned-state-stream-subscriptions). The latter is especially relevant to us: a backend can provide a consistent snapshot with its stream position, and the messaging layer can recover missed changes.

Robotelos owns a typed conversation view instead of a generic map. A snapshot carries current state slots, a bounded tail of the timeline and a cursor. The same journal provides subsequent events. It uses [snapRead and snapFlight](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/snapread.go) to share an in-flight snapshot read among concurrent subscribers to the same conversation.

This avoids duplicate reads for some reconnect storms. It does not eliminate per-recipient encoding, transport buffers or the cost of many different conversations reconnecting. In particular, a valid resume still goes through the snapshot-read path in the current server, even when it ultimately does not need a full snapshot in the response. A lighter, authorized resume lookup is a candidate for measurement and optimization.

Centrifugo's bounded recovery cache can be a better fit for workloads where very many clients reconnect to the same high-rate streams. Robotelos benefits from using the same ordered facts and typed projection for both replay and application state. Neither approach removes the need to define retention and the behavior of a client whose state is no longer recoverable.

## Durable facts, live signals and commands

Not every update deserves a journal entry. Robotelos has an explicit distinction between committed facts and ephemeral frames. The latter have no durable cursor, are not replayed and may be dropped. The implemented [ephemeral frame type](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/ephemeral.go) is progress text; a general recoverable token-stream protocol is not implied by that implementation.

The [PostgreSQL bus](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/bus.go) coalesces sends every ten milliseconds and carries these frames in notifications, subject to PostgreSQL payload limits. Presence is maintained separately through renewable leases. A producer can ask whether anyone is listening before spending resources generating transient progress text.

For a future high-frequency text or voice interaction, we need to distinguish three workloads:

| Workload | Required behavior |
| --- | --- |
| An accepted message, approval or outcome | Persist and replay the fact; preserve its identity |
| A partial answer or task progress that must survive a handoff | Define a recoverable stream or current-state checkpoint |
| A transient indicator or replaceable progress hint | Best effort, coalesce or drop under pressure |

Audio media itself belongs on an appropriate real-time media transport rather than in a PostgreSQL journal. A committed transcript or decision has different requirements from the audio packets that carried it.

Commands are another separate concern. In [commands.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/commands.go), an accepted command stores its receipt and content digest with the events it produced. The same command ID and payload can return the existing receipt after a lost response. Reusing the ID with different content produces a conflict. Rejections are not all persisted receipts; they may be evaluated again. Agent turns are queued transactionally and claimed independently of client connections.

This is not exactly-once delivery of network packets or exactly-once effects at external providers. It is a way to make accepted conversation changes idempotent and inspectable. Centrifugo can transport a command and its answer, but it does not prescribe these domain rules. See [Three devices, one conversation](/blog/one-conversation-many-devices/) and [Approvals that cannot go stale](/blog/approvals-that-cannot-go-stale/).

## What the measurements actually show

The repository contains before-and-after measurements for the shared feed and notification changes, recorded on November 17, 2026. They use a single server process and PostgreSQL 17.6 in Docker on an i5-13600K Windows machine. The delivery benchmark waits for the event to reach the followers before sending the next one. These are measurements of Robotelos against its earlier implementation, not Centrifugo against Robotelos.

| Followers of one conversation | SQL statements/event before | After shared feed and notification changes | Database transactions/event before | After |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 37 | 26.7 | 5.2 | 3.5 |
| 10 | 219 | 26.7 | 41.7 | 3.5 |
| 100 | 2,016 | 27.1 | 401 | 3.6 |

At 100 followers this is roughly 74 times fewer SQL statements. The reported time to the last delivery went from 141–171 ms to 10.8–13.4 ms in these small runs. The count improvement is the robust result: database read cost no longer scales linearly with the number of live followers on the same process.

There were also negative results. The in-memory benchmark's p99 increased with 100 followers after introducing the shared feed, with noisy measurements. The real-client load runs on the in-memory implementation did not establish a clear latency improvement. Serializing fan-out under the feed mutex is a plausible contributor, not a proven diagnosis.

The short idle test was only six seconds; it could not observe a 30-second fallback poll. The design implies about 33 idle head-read transactions per second for 1,000 distinct followed conversations on one process when the listener is healthy. This is an estimate, not a measured result. Many conversations with one follower each are a different scaling problem from one conversation with many followers.

See [benchmarks.md, F2 and F3](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/docs/architecture/benchmarks.md#delivery-after-the-feed-f2-2026-11-17) for the full methods and caveats. Centrifugo has a much longer history of connection-scale engineering and benchmarks. Its idle connection and pub/sub measurements must not be directly compared with a Robotelos benchmark that includes journal transactions, receipts and agent-related writes.

## Where Centrifuge is still ahead

The design is not finished. A mature messaging kernel is a useful reference precisely because connection management, memory accounting and recovery contain many subtle failure cases. These are the next engineering questions, not claims of features already shipped:

| Area | Robotelos today | What we should verify or adopt |
| --- | --- | --- |
| Connection writer | Per-subscription queues and transport-specific writes | A connection-wide byte budget, write deadlines, fair scheduling of responses and events, batching |
| Local registries | Shared feed and listener registries use mutexes; each feed distributes under its own lock | Profile contention and hot channels before introducing striped locks or sharded hubs |
| Encoding | Ephemeral bodies are encoded once; durable pushes are built per subscriber | Reuse immutable encodings for compatible recipients, preserving sender-only command echoes and capability-specific rendering |
| Recovery | Journal replay, cursor checks, pull fallback | Persistent stream-generation invalidation, efficient short resume, client-applied checkpoints and jittered reconnects |
| PostgreSQL notifications | Shared listener, interest shards, coalesced post-commit hints and polling | Test registration during reconnect, bounded publisher queues, notification loss, listener stalls and commit-to-delivery delay |
| Slow consumers | Fall back to the journal | Limit recovery concurrency and read amplification; disconnect or throttle beyond an explicit budget |
| Authorization | Membership projection, command checks and tenant-aware persistence | Test revocation during queued delivery, transport rebinds and store outages; define the permitted revocation delay |
| Horizontal scaling | Shared PostgreSQL across replicas; interest-based fan-out | Measure multi-node hot and cold channels; verify SSE/RPC routing and distinguish per-process limits from deployment-wide quotas |
| Live streaming | Best-effort progress frames | Decide whether partial output needs replaceable state, a bounded recoverable stream, or no replay |
| Operations and evidence | Load generator, metrics, conformance and fault-injection tests | Long soak runs, reconnect storms, memory per connection, fairness and reproducible Linux benchmarks |

One architectural lesson is particularly important: do not introduce a broker simply because a broker is faster in isolation. If the bottleneck is JSON encoding, a database transaction, a hot conversation lock or a slow client, changing the pub/sub backend will not fix it.

The repository already includes [feed edge-case tests](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/feed_edge_test.go), [PostgreSQL notification tests](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/notify_integration_test.go) and [database fault tests](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/pgfaults_integration_test.go). They provide a foundation for testing these changes. Their existence is not proof that all production failure modes have been covered.

## Would we replace the delivery layer?

There are three reasonable choices.

**Keep the journal-native delivery layer.** This is the accepted decision in [ADR 0010](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/docs/adr/0010-delivery-layer-for-the-protocol.md). It retains RoboCoP on the wire and uses the existing store and transport interfaces. The upside is fewer operational components and one authority for replay. The downside is owning the connection, queue, recovery and SDK engineering ourselves.

**Embed Centrifuge or deploy Centrifugo as a delivery adapter.** Centrifuge can be embedded in Go; Centrifugo provides a ready-to-operate service and client ecosystem. Both could distribute journal-change notifications or ephemeral publications. A notification carrying a head can tell a client to read the authoritative journal; alternatively, the adapter could deliver committed events with their original RoboCoP cursors. In either case, RoboCoP commands, receipts, authorization and durable work stay with Robotelos. The Centrifugo wire protocol is not a drop-in implementation of the RoboCoP transport interface. A real adapter needs an explicit protocol mapping, reliable resubscription and authorization rules. Some PostgreSQL broker implementations are internal to the Centrifugo server, not reusable public Go packages.

**Replace the protocol with generic channels and RPC.** This could simplify the messaging surface, but it would merely move our conversation rules to another service or set of proxies. It does not remove the need for the journal, idempotent commands, consistent snapshots, obligation validation and durable work. For an agent platform those are the features we intend to own. We rejected this option.

The sensible trigger for revisiting the first decision is evidence: a measured connection density limit, a delivery latency or resource budget we cannot meet, a required transport, or an operational requirement for a separate connection gateway. The comparison should run the same workloads against both implementations, with equivalent business guarantees.

In particular, measure idle sockets separately from active conversations; one hot conversation separately from many independent conversations; reconnect storms separately from steady delivery; and ephemeral throughput separately from committed facts. Track p50/p95/p99 end-to-end delay, loss and duplicate counters, memory per connection and subscription, CPU, database statements, queue occupancy and recovery latency. A test is useful only if it also checks the order, completeness and authorization of the delivered facts.

## Takeaways

- Centrifuge is an excellent reference and potential dependency for a scalable connection and delivery kernel. Centrifugo adds a mature service, a client ecosystem and several storage and broker choices.
- Robotelos already uses important ideas from that design: one feed per conversation per process, interest-based notifications, bounded subscription queues, delayed teardown and cursor-based recovery.
- Its distinguishing feature is the ownership of a durable conversation journal, commands, receipts and interaction state. Those are independent of a particular connection and should remain so.
- The largest open question is not whether the journal model is sound, but whether our connection machinery meets the required scale, latency and resource bounds under realistic failures.
- We should adopt useful patterns and libraries where they demonstrably reduce complexity, rather than maintain a general-purpose messaging server for its own sake.

## Sources and scope

This comparison is based on the Robotelos [source snapshot of December 5, 2026](https://github.com/robotelos/robotelos/tree/ee8f22021ef022348aed942a7bc40a23d4e8db90), the November architecture review's pinned upstream readings ([Centrifuge](https://github.com/centrifugal/centrifuge/tree/8888c6e), [Centrifugo](https://github.com/centrifugal/centrifugo/tree/4b6d86e)), and Centrifugo's public documentation. See our [real-time delivery design](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/docs/architecture/realtime-delivery-design.md) for the original comparison, rationale and implementation steps.

The code was reviewed for this article. The historical benchmark results are reproduced with their limitations; no new comparative benchmark or integration test was run for this post. Feature availability and Centrifugo OSS/PRO distinctions can change; consult the [upstream documentation](https://centrifugal.dev/docs/getting-started/introduction) for current deployment details.

Thanks to the Centrifugal team for making both the implementation and the engineering rationale public.
