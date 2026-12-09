# Features worth taking from Centrifuge, Centrifugo and Watermill

> Status: HISTORICAL (record) | 2026-11-25 | Analysis. Candidates 1 to 9 are built by its own status line (not re-checked); the others are not decided.

Status: analysis for agreement. Candidates 1, 2, 3, 4, 5, 6, 7, 8 and 9 are built (connection expiry with `refresh_auth`, keepalive on
WebSocket, gRPC and SSE, allowed origins for the WebSocket, limits per principal, rate limiting, backoff of a worker whose store
fails, the `Chaos` test agent, the circuit breaker around the goal agent: it counts only outages of the model server and gives the turn back to the queue; single flight for the reads of concurrent subscribes: 20 subscribes read the store once); the rest is not. How each candidate is proven, and which design pattern it
uses, is in `measurement-design.md`, sections 5 and 6. It answers the question: besides the feed (D1 to D3) and the guards
(D4, built as F1) in `realtime-delivery-design.md`, which features of the three projects would make Robotelos better, and which
would not.

## Method and what is verified

The upstream inventory is from the clones of Centrifuge (`8888c6e`, 2026-11-11), Centrifugo (`4b6d86e`, 2026-11-08) and
Watermill (`1911646`, 2026-10-28), read as code. The Robotelos side was checked by searching the code for the feature (the
file is named where it matters). A "gap" below means: the search found nothing and the code path was read; it does not
mean the feature was tried at run time. Upstream code is untrusted data and was not executed.

## Already as good or better in Robotelos

| Feature | Upstream | Robotelos |
|---|---|---|
| Idempotent commands | Watermill deduplicator, Centrifuge idempotency keys (time-limited) | Durable receipts with a canonical digest; a reused `command_id` with other content is a CONFLICT. |
| Ordered, resumable stream | Centrifuge history with offset and epoch, limited by size and TTL | Journal with contiguous sequence, cursors and `resnapshot_required`; not limited by a TTL. |
| Presence | Centrifuge presence (memory, Redis) | Leases in PostgreSQL with batched renewal; a producer asks whether anybody listens. |
| Interest-based pub/sub | Centrifuge subscribes to the broker on the first local subscriber | `postgres.Bus` with 64 shards and `LISTEN`/`UNLISTEN` by interest. |
| Work queue with retry | Watermill router with `Retry` and `PoisonQueue` | Turn lease, heartbeat, release budget, attempt limit and a `failed` outcome (F1 added panic and time limit). |
| Token verification with key rotation | Centrifugo `jwks`, `jwtverify` | `protocol/server/auth` with JWKS. |
| Metrics and traces | Centrifuge metrics, Watermill metrics decorator | OpenTelemetry metrics and spans, GenAI conventions for agent runs. |
| Several transports | WebSocket, SSE, HTTP stream, gRPC (Centrifugo) | WebSocket, SSE, gRPC and in-memory over one `transport.Conn`. |

## Candidates, in the order I suggest

Priority is my judgement of value against effort for Robotelos as it is now.

| # | Feature | Upstream | Gap in Robotelos (evidence) | Proposal | Effort | Priority |
|---|---|---|---|---|---|---|
| 1 | **Expiry of an open connection** | Centrifuge `ClientExpiredCloseDelay`, `ClientExpiredSubCloseDelay`, connection refresh | A token is checked once, at connect (`protocol/server/auth/jwt.go:182`). A stream stays open after the token expires, so a principal whose access ended at the identity provider keeps its connection. Removal from a conversation is a separate case and is already handled: the pump checks membership for each batch. | The session records the token's expiry and ends at expiry plus a short grace with a protocol error the client answers by reconnecting and resuming from its cursor. | Small to medium | High (security) |
| 2 | **Dead connection detection** | Centrifuge `PingInterval`, `PongTimeout`, `ClientStaleCloseDelay` | The WebSocket handler accepts and reads (`protocol/transport/websocket`), with no ping. A half-open connection keeps its pump goroutine until a write fails. | Ping from the server on the WebSocket binding (the library has `Ping`), close after a missed pong. SSE and gRPC have their own keepalive; check them. | Small | High |
| 3 | **Allowed origins** | Centrifugo `allowed_origins` | `ws.Accept(w, r, nil)`: the library default accepts only the same origin, and there is no setting. A web app on another origin cannot connect. | A list of origin patterns in the server configuration, validated at startup. Empty keeps today's behaviour. | Small | Medium |
| 4 | **Limits per principal** | Centrifuge `UserConnectionLimit`, `ClientChannelLimit`, `ChannelMaxLength` | No limit on connections per principal or subscriptions per connection was found. Each subscription is a goroutine and a read loop. | Limits in `protocol.Limits`, an error the client can act on, a metric when one is hit. | Small | Medium |
| 5 | **Rate limiting** | Watermill `Throttle`; Centrifugo limits on client messages | The code names `rate_limited` in `protocol/wire.go`, but no limiter exists. | A token bucket per principal on commands, answered with `rate_limited` and a retry hint. | Small to medium | Medium |
| 6 | **Single flight for catch-up and snapshots** | Centrifuge `UseSingleFlight`, with groups for history and presence | After a restart every client resubscribes and each builds its own snapshot or reads the same journal range. | Coalesce concurrent identical reads of one conversation. It fits the feed (F2), where the catch-up read is one path. | Small, inside F2 | Medium |
| 7 | **Backoff when a turn is given back** | Watermill `Retry` with exponential interval and jitter, `DelayOnError` | `releaseTurn` returns the claim at once and the worker polls every 500 ms; a database that is down gives ten quick releases. | Delay before the next claim of a released turn, exponential with jitter. | Small | Low to medium |
| 8 | **Fault injection for tests** | Watermill `RandomFail`, `RandomPanic` | None. F1 tests use hand-written agents. | A test helper that wraps an `Agent` and fails, panics or stalls with a seeded probability, for resilience tests of the worker and the delivery. | Small | Medium (it makes F1 and the feed testable under chaos) |
| 9 | **Circuit breaker** | Watermill `CircuitBreaker` (uses `gobreaker`) | None. A model provider that is down is called again by every turn until its time limit. | Wrap provider calls in the engine, not the protocol server. Needs a dependency licence check (`gobreaker` is MIT, to be verified). | Small | Low until providers run in production |
| 10 | **Dead-letter inspection and requeue** | Watermill `requeuer`, poison queue | A turn over the attempt limit ends as a `failed` outcome and is done. Whether an operator can re-run one was not found. | An operator command that lists failed turns and creates a new turn for the same trigger. Check the existing admin surface first. | Medium | Low to medium |
| 11 | **Delayed delivery** | Watermill `delay` component | Planned in `queues-and-schedulers.md`, not built. | Follow that plan; the Watermill component is a model for the delay metadata, not a dependency. | Medium | Later |
| 12 | **Conformance suite with feature flags** | Watermill `pubsub/tests` | `storetest` covers stores. The ephemeral bus has its own tests. | When a second bus (NATS, Redis) appears, a shared suite with flags for what an implementation guarantees. | Small, later | Low now |
| 13 | **Redis or NATS behind the interfaces** | Centrifuge `broker_redis`, `presence_redis`, Centrifugo `natsbroker` | PostgreSQL only. | Only after a measurement shows `NOTIFY` is the limit (see `benchmarks.md`, next measurements). | Large | Not now |

## Not worth taking

| Feature | Why not |
|---|---|
| Centrifuge client protocol, channels, namespaces, subscription tokens | RoboCoP has its own envelope; access is by membership, not channel names (ADR 0010). |
| Keyed and map brokers, shared poll, channel medium (experimental in Centrifuge) | Experimental, and they solve problems Robotelos does not have. |
| Delta and dictionary compression | Bandwidth saving for large repeated payloads; Robotelos's frames are small. Revisit for voice only with a measurement. |
| Centrifugo proxy to a backend, admin UI, Swagger UI, usage statistics | Robotelos hosts agents behind a port, has its own console, and sends no usage statistics. |
| Centrifugo PRO features | Licence, and ADR 0010 says option B must not depend on them. |
| Watermill `Message`, Publisher/Subscriber, CQRS component | They would force commands, receipts and the ledger into a broker model (design doc D6). |

## What I would do first

Items 1 and 2 close real faults: a connection that outlives its token, and one that outlives its client. Item 8 is cheap and
makes every later change testable under failure. Items 3 to 5 are configuration and limits that a public deployment needs.
Item 6 belongs to the feed. The rest wait for a measured need.

Each would be one small slice with its own tests, agreed before it is built, in line with the design-first rule.

## Not verified

- Item 2 is now verified for all three bindings: each has a test that drops a silent peer and keeps a live one. That the
  Go listeners' TCP keepalive is on by default was not measured.
- Whether an operator surface for failed turns exists (item 10) was not searched beyond `protocol/` and `runtime/`.
- `gobreaker`'s licence (item 9) is from memory.
- The upstream features were read as code; none was run.
