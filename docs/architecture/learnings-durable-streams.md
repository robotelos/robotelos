# Learnings from Durable Streams

> Status: HISTORICAL (record) | 2026-11-25 | Background reading of 2026-11-12; not a decision. What is built of the protocol: `protocol-slices.md`.

Status: background, 2026-11-12. Durable Streams (ElectricSQL, github.com/durable-streams/durable-streams) is an HTTP protocol for durable,
offset-addressed streams, with a state layer on top. We do **not** depend on it and do not follow its protocol. This document records what we
read, what we took over, what we deliberately did not, and how its client-side state layer works, so that we can build our own.

Sources: the protocol text, the `packages/state`, `packages/client`, `packages/caddy-plugin` (Go server) and `packages/client-go` sources and
READMEs, as of the versions current on 2026-11-12. Parts were read through summaries and are marked in the review notes; the project is Beta and its
specification is a draft.

## Adopted (built)

| Learning | Our form |
|---|---|
| Batches with preserved boundaries | `frames` push: batched frames, each with its own cursor, size-bounded |
| "Up to date" signal with every read | `up_to_date` on pushes and on `subscribe` and `read_after` results; `Subscription.UpToDate` |
| Offset handed out with each batch; next batch only after the callback returns | `NextBatch` and `Checkpoint`: pull-based, the cursor advances only as the consumer takes frames |
| Reconnect from the last offset; rotate long-lived streams on purpose | `client.Follow`; `httpsse.Handler.SetStreamMaxAge` |
| A preload that waits for "up to date" | `Subscription.WaitUpToDate` |
| Own write confirmed by its echo (`awaitTxId`) | `Subscription.AwaitEcho` on `unsigned.command_id`, bounded and expiring |
| Retries are safe because writes are idempotent; retry only transient failures, with backoff and jitter, and honor `Retry-After` | `client.Reliable` with the same `command_id` on every try; `retry_after_ms` |
| Bounded memory for a slow reader | `WithQueueLimit` and `ErrSlowConsumer`, then resume from the checkpoint |
| A server must cap request size (their Go server reads whole bodies without a cap) | Limits on every transport, tested in `TestSizeLimitsAreEnforcedOnEveryTransport` |
| Fuzzing of malformed input | Four Go fuzz targets (see below) |

## Understood and deliberately not copied

- **Producer id, epoch and sequence** (idempotent producers with zombie fencing). Our `command_id` plus a payload digest already makes retries
  safe without binding a command to one writer or counting sequence numbers. Epoch fencing is relevant to the engine (ADR 0002), not to client commands.
- **Cache headers, ETags and CDN-friendly cursors.** Conversations are private; they are not served from shared caches.
- **A generic byte or JSON stream with no authorization model.** Ours is a conversation protocol with senders, roles, receipts and obligations.
- **Non-atomic producer state in the file store** (their open issue #143). We avoid the class of problem by committing events, receipt and agent
  work in one Postgres transaction (INV-05).

## Backlog (worth doing, not built)

| Idea | Why | Notes |
|---|---|---|
| **Forks** of a conversation at an event | "Regenerate", "what if", exploring a branch, handing a conversation to another agent | A fork reads its parent up to the fork point without copying, then its own events; the parent is soft-deleted (still readable) while forks exist; receipts and idempotency state are not inherited. Needs a `forked_from {conversation_id, seq}` in `robotelos.conversation` and a read path that stitches parent and fork. Our events are atomic, so no sub-offset is needed. |
| Snapshot streamed as bracketed frames (`snapshot_start`, `snapshot_end`) | One mechanism for big snapshots and for small-message transports | Alternative to paging; matches their state protocol's `snapshot-start`/`snapshot-end`/`reset` |
| `closed` marker | A finished conversation or execution tells readers not to reconnect | Their only definitive end-of-stream |
| Conformance suite as a standalone tool | They run one suite against any server URL and any client, by category, with fuzzing | Our end-to-end suite is transport-independent but tied to in-process fixtures; making it runnable against a URL needs a fixed set of test agents and principals |
| Lazy expiry with a background sweep | Retention for conversations and obligations | Their TTL is sliding and checked on read, append and close, plus a sweeper |
| Keep the spec and the code in sync | Their server differs from their text in several places (ETag form, header case, MUST versus SHOULD) | Our suite is the executable specification; every protocol change updates the proposal first |

## How their state layer works, and how we would build our own

We want the same idea without the dependency. It has four parts.

**1. A reducer over the ordered stream.** The state protocol is a stream of JSON change messages, each with a `type`, a `key`, an operation
(`insert`, `update`, `delete`) and an optional `txid`, plus control messages (`snapshot-start`, `snapshot-end`, `reset`). The materializer is a map from
type to a map from key to value; `insert`, `update` and upsert set the value, `delete` removes it, and an update to a missing key creates the row.
This works only because the stream gives a **total order**. Our counterpart is `protocol.View`: state events replace the value under
`(type, state_key)`, timeline events append. Because ours always replace the whole value, there is no `old_value` and no missing-key case.

**2. A loader and a live tail.** A load reads from the start (or a saved offset) in batches until the server says "up to date" (`preload`), then stays
connected. Each batch is applied as one unit and then marked committed, so the UI re-renders once per batch and never sees half a batch. Ours: `Subscribe`,
`WaitUpToDate`, `NextBatch`, `Follow`.

**3. Queries over local collections.** StreamDB puts the materialized rows into TanStack DB collections and runs live queries (filter, order, join) locally,
updating incrementally. The server knows nothing about collections or queries. We do not need a query engine: a small store with **selectors** is enough
(for example "messages of this conversation", "open obligations", "surface for this obligation"), each re-evaluated only when the data it reads changed.

**4. Optimistic writes.** The client generates a `txid`, applies the change locally at once (`onMutate`), appends the event with the `txid` to the stream,
and waits until an event with that `txid` comes back (`awaitTxId`, default 5 s); if it does not, the local change is rolled back. The server's echo is what
confirms. The id is marked as seen only **after** the batch containing it has been applied, so the UI never confirms something that is not yet in the state.
Ours: `command_id` with `unsigned.command_id` as the echo, and `AwaitEcho`.

Our own store, for a TypeScript client, would be:

```text
Transport (ws / sse / grpc-web)  ->  Follow loop: subscribe(cursor), reconnect, resnapshot
                                       |
                                  Batch applier: View reducer (state by type+state_key, timeline), checkpoint = last cursor
                                       |
                    confirmed state  +  pending overlay (commands sent but not echoed yet)
                                       |
                                  Selectors with change notification  ->  React hooks
```

- **Pending overlay.** Keep confirmed state separate from pending commands. The UI shows confirmed plus pending. When the echo for a `command_id` is applied, drop it
  from the overlay; on a `REJECTED`, `CONFLICT` or `STALE` receipt, or on timeout, drop it and surface the error. Rolling back is then just removing an overlay
  entry, never undoing a mutation of the real state.
- **Checkpoint persistence.** Store the last cursor (and, optionally, the view) in `localStorage` or IndexedDB, and resume from it. This is what StreamDB lacks: its offset
  lives only in memory.
- **Expiry of the pending table.** Give every pending command a deadline and prune it; their `seenTxids` set is never pruned.
- **Failure policy.** An unknown event type or a malformed event is skipped and logged, never fatal. In StreamDB one bad value aborts the whole database.
- **Reset in one step.** On `resnapshot_required` replace the whole view atomically (`ApplySnapshot`). Their `reset` empties first and refills later.

The Go SDK already has the loader, the checkpoint, the echo and the retry. The TypeScript store is the remaining piece; it is a client slice in the backlog
of [protocol-slices.md](protocol-slices.md).

## Fuzzing

Go's built-in fuzzing, four targets. Normal `go test` runs only the seed inputs; `make fuzz` runs each target for a short time.

| Target | Property |
|---|---|
| `protocol.FuzzCommandDigestIgnoresFormatting` | The command digest does not change when the same JSON is re-formatted, and ignores the `command_id` |
| `server.FuzzSessionMessages` | Arbitrary bytes as a message neither crash nor hang the server, and the connection still answers a valid request |
| `e2e.FuzzSubmitMessageContent` | Arbitrary content either commits exactly one event or changes nothing; a retry returns the original receipt |
| `client.FuzzClientDecodesServerMessages` | Arbitrary bytes from the server do not break the client, and valid responses around them are still handled |

First run, 25 seconds each (about 1.7 million, 3.5 million, 2.9 million and 0.3 million executions): no failures. That shows no counterexample was found in that time, not
that none exists.
