---
title: "Centrifuge and Robotelos: two approaches to reliable real-time delivery"
description: "A plain-language look at how Centrifuge and Robotelos keep devices in sync, recover after a disconnect, and handle slow connections."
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

You call your AI concierge on the way to work.

"Dinner with Anna tomorrow at seven. Italian, near the station."

The concierge finds a table and asks you to approve the exact time and price before booking. You hang up. The work continues even though the call has ended.

Later, you add one detail from your laptop: Anna is vegetarian. You approve an offer for 7:30 pm and €38. Then you close the laptop. On the train, your phone loses its connection in a tunnel. At the same time, the server waiting for the restaurant's reply stops.

The restaurant may have booked the table. The worker does not know yet, so it must not send a second booking and risk reserving two tables. When a replacement worker starts, it checks the saved request and looks for evidence from the restaurant. Until then, the result is **unknown**. Your phone also has work to do when it reconnects: find the updates it missed and show them in the right order.

This example has two different problems:

1. **Keep the conversation in sync.** Phones, laptops and servers need the same ordered facts, even if a connection drops.
2. **Keep the work safe.** The booking must survive a server restart, and a missing reply must not be mistaken for failure.

This post is about the first problem. [Centrifuge](https://github.com/centrifugal/centrifuge), the Go library behind the [Centrifugo](https://centrifugal.dev/) real-time server, is a strong reference for moving updates to many connections. Robotelos also has to decide what those updates mean and keep the booking work safe. For that part, see [Your AI agent should outlive its process](/blog/outlive-the-process/).

**Short version:** Centrifuge is a mature toolkit for connections and message delivery. Robotelos keeps the conversation itself in an ordered PostgreSQL journal. A connection can come and go; the journal remains the source of truth. Robotelos has borrowed useful delivery ideas from Centrifuge, while keeping its own conversation rules.

The dinner story is a design example from the [Robotelos homepage](/), not a claim that this whole booking flow has been run end to end. This article compares designs and past Robotelos measurements; it is not a speed test between the two products.

## First, what does each system own?

Centrifugo is a server you can run. Centrifuge is the Go library that handles its connections, subscriptions and message delivery. An application using either one still owns its business rules and records.

Robotelos includes the conversation rules too. A conversation is a saved list of events in order: a message, an approval, or a confirmed result. A device can ask for events after the last one it applied. That saved position is its **cursor**, like a bookmark. A device sends a **command** when it wants something to happen; the server checks it and stores a receipt when it accepts the command. The receipt proves Robotelos accepted the request. The restaurant still has to confirm that it made the booking.

| In plain words | Centrifuge / Centrifugo | Robotelos |
| --- | --- | --- |
| What gets sent? | Publications on channels | Events in conversations |
| Where does truth live? | Usually in the application; delivery history can help clients catch up | In the conversation journal |
| What if a client disconnects? | Recover from retained history, or let the application reload its state | Ask the journal for events after its bookmark, or load a fresh snapshot |
| Who checks an approval or booking? | The application | Robotelos checks the approval; the restaurant confirms the booking |
| What is the delivery layer good at? | Many connections, transports and broker choices | Conversation-aware delivery built around PostgreSQL |

These are different boundaries, not mutually exclusive features. An application can use Centrifugo and still build the same conversation journal and approval rules. It simply has to build and operate those parts itself.

## Problem 1: one event, many devices

Imagine one hundred people watching the same conversation. When a new event arrives, reading it from the database once for each person would mean one hundred reads. That is what the first Robotelos version did. It was easy to understand, but the database work grew with the number of connected people.

{{< diagram name="fanout" caption="The phone sends a command. Its receipt returns to the phone; authorized devices following the conversation receive the saved events." >}}

The figure shows the command and event path. The shared feed below is what reduces repeated journal reads.

Centrifuge solves the delivery part with a local hub: each server process receives an update, then shares it with the connections on that process. Robotelos now uses the same idea. Each process opens one **feed** for a conversation. For normal live delivery, each server reads each conversation batch once and fans it out to local subscribers. Each subscriber still has its own sending queue, so one slow phone does not pause everyone else. A subscriber catching up or loading a snapshot needs additional reads.

In simple terms: **one shared batch from the journal per interested server process, then a send to each authorized subscriber.** Sending to every device still takes work; the improvement is that live journal reads no longer multiply by the number of subscribers on that process.

This change cut database statements in the recorded benchmark. With 100 followers, statements per event fell from 2,016 to about 27. The details and limits are in [What the measurements actually show](#what-the-measurements-actually-show).

## Problem 2: reconnect without missing or repeating events

Say your phone has applied event 41, then goes into a tunnel. While it is offline, the laptop sends a command and the server records events 42 and 43. When the phone reconnects, it asks for events after its bookmark at 41. The server reads 42 and 43 from the journal and sends them in order.

Centrifuge can keep a short history of publications to help clients recover. That history is a cache: it has size and time limits. If the needed messages have expired, the application reloads its state. See the [Centrifugo recovery guide](https://centrifugal.dev/docs/server/history_and_recovery).

Robotelos reads from the same journal that holds the conversation. The delivery feed is only a fast path. If a subscriber falls behind or its small queue fills, it goes back to the journal, catches up in order, and rejoins the feed. Because replay and live delivery use the same event sequence, the server does not have to combine two separate histories.

{{< diagram name="reconnect-flow" caption="If the bookmark is too old for replay, the server asks the client to load a fresh snapshot." >}}

The diagram shows the fallback when the saved bookmark has expired; it is different from the normal tunnel reconnect above. A **snapshot** is a fresh, consistent view of the conversation at one position in its journal. The client ignores events it already has and applies new ones in order. If the Go client detects a missing position, it does not apply later events: it discards its old view and starts again from a snapshot. A successful socket write alone does not count as applied; the client saves its bookmark with the view it actually updated. More detail is in [Three devices, one conversation](/blog/one-conversation-many-devices/).

There is one known limit: the current server sends a constant cursor epoch. Ordinary restarts are fine because the journal remains in place. If a restore replaces the journal with different history under the same conversation identity, the server needs a generation change or another way to invalidate old cursors. Centrifuge's generation handling is a useful reference here.

## Problem 3: a phone that cannot keep up

A slow connection can fill memory if the server keeps queuing every event for it. Centrifuge bounds its outgoing queue and can disconnect a client that falls too far behind. The client then reconnects and recovers from history, or reloads state if that history is gone.

Robotelos bounds each subscription's live queue too. When it fills, that subscription stops taking live updates and reads the missing events from PostgreSQL. It reconnects to the shared feed once it catches up. The journal keeps the events, so the server does not need to disconnect the client just because this queue filled.

That choice has a cost. A client that is always slow may repeatedly read from PostgreSQL. Also, a connection can follow several conversations, so separate queue limits do not yet give the whole connection one strict memory limit. Robotelos still needs to measure this case. A future limit may pause or disconnect a client that cannot catch up within a set budget.

## A notification is a doorbell, not the message

PostgreSQL saves each conversation event and its new sequence number in one transaction. After the transaction commits, Robotelos sends a small notification to other server processes: “conversation X now has events through position 43.” The notification does not contain the event. It is a doorbell that tells the other process to read the journal.

That distinction matters. If a notification is lost, the saved event is still there. Delivery may be delayed until the process polls PostgreSQL or reconnects its listener, but the event is not lost. With a healthy listener, the current poll fallback is 30 seconds; without it, the default is two seconds.

{{< diagram name="gateway-topology" caption="Server replicas share PostgreSQL. Notifications tell a replica to check for saved events; PostgreSQL keeps the events themselves." >}}

Centrifugo's [PostgreSQL stream broker](https://centrifugal.dev/blog/2026/05/24/pg-stream-broker-benefits) takes another route: it can save a publication in the same database transaction as the application's change. That is a useful option and brings the systems closer. Robotelos already saves conversation events as the authoritative record, though, so adding a second publication history would mean deciding how its positions and retention relate to the journal.

## Where each approach fits

Centrifuge has years of work behind connection handling, transports, recovery and broker choices. It is a strong option when an application needs a general-purpose real-time delivery layer. Centrifugo also offers an independent service and client ecosystem.

Robotelos keeps its own protocol because its journal is more than a delivery buffer. It records what the server decided about a conversation. Commands, approval checks, receipts, membership and replay all use that same source of truth. Replacing the transport would not remove those rules; they would still need an owner.

An adapter could use Centrifuge or Centrifugo to carry wake-ups or transient updates while Robotelos keeps the journal, commands and authorization. That would need an explicit mapping between the protocols, plus rules for reconnecting and checking access. Centrifugo is not a drop-in replacement for the Robotelos Conversation Protocol.

## What the measurements actually show

These numbers compare Robotelos with its own earlier implementation. They are not a Centrifugo-versus-Robotelos benchmark. The tests used one server process and PostgreSQL 17.6 on one Windows machine. Each event was delivered to followers before the next event was sent.

| Followers of one conversation | SQL statements per event, before | After shared feed and notifications |
| ---: | ---: | ---: |
| 1 | 37 | 26.7 |
| 10 | 219 | 26.7 |
| 100 | 2,016 | 27.1 |

At 100 followers, that is about 74 times fewer SQL statements. In these small runs, the time to reach the last follower fell from 141–171 ms to 10.8–13.4 ms. The more reliable finding is the statement count: live reads no longer rise with each follower on the same process.

There are caveats. Some in-memory p99 latency results got worse, and the test was too short to measure the 30-second polling fallback. Many people following one conversation is also different from one person following many conversations. See [the full measurements and methods](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/docs/architecture/benchmarks.md#delivery-after-the-feed-f2-2026-11-17).

## What still needs work

The design is not finished. Centrifuge is useful here because its connection and recovery code has faced many edge cases. Robotelos needs evidence before it adds more machinery.

| Question | What Robotelos does today | What to measure or improve |
| --- | --- | --- |
| Can one slow device use too much memory? | Bounds each subscription queue | Add and measure a total budget per connection |
| Can a slow device overload PostgreSQL? | Reads missed events from the journal | Limit recovery work and test clients that stay slow |
| Do reconnecting clients get a quick path? | Reuses some in-flight snapshots; resume still reaches the snapshot path | Measure reconnect storms and a lighter resume check |
| Do many servers share updates efficiently? | PostgreSQL notifications and interested shards | Test hot conversations, busy shards and multiple replicas |
| Can a restored journal invalidate old cursors? | Cursor epoch is currently constant | Add a generation change or equivalent invalidation |
| Are all queues and writes bounded together? | Several bounded queues, but no unified connection writer | Measure total memory and fairness across subscriptions |

Do not add another broker just because it is fast in isolation. First find the slow part: database reads, encoding, a busy conversation, or a client that cannot keep up. Then compare systems using the same workload and the same correctness checks.

## Takeaways

- Centrifuge is a mature toolkit for real-time connections and message delivery.
- Robotelos has adopted the useful pattern of reading each conversation batch once per server, then sharing events with local clients.
- When a client falls behind, Robotelos can read the missing events from its conversation journal. That journal, not a socket or notification, is the source of truth.
- The journal also owns conversation decisions such as accepted commands and approvals. A delivery server can carry those updates, but the application still needs to define and protect them.
- Robotelos has measured a large drop in database reads for one busy conversation. It has not yet shown that its connection handling meets every scale or latency target.

## Sources and scope

This comparison uses the Robotelos source snapshot from December 5, 2026, the November architecture review's pinned readings of [Centrifuge](https://github.com/centrifugal/centrifuge/tree/8888c6e) and [Centrifugo](https://github.com/centrifugal/centrifugo/tree/4b6d86e), and Centrifugo's public documentation. See the [real-time delivery design](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/docs/architecture/realtime-delivery-design.md) for the detailed rationale and implementation record.

The historical measurements are reproduced with their limits; this post does not add a new benchmark or integration test. Upstream features and product tiers can change, so check the [Centrifugo documentation](https://centrifugal.dev/docs/getting-started/introduction) for current deployment details.

Thanks to the Centrifugal team for making both the implementation and the engineering rationale public.

