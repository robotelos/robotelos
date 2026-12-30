# ADR 0010: Delivery layer for the Robotelos Conversation Protocol

> **Terminology note (2026-12-07):** This historical ADR was drafted when the
> protocol was called MCoP. The official name is now RoboCoP (Robotelos
> Conversation Protocol). Former-name references below are retained where they
> describe the original decision text or historical implementation context;
> current code, SDKs and public documentation use RoboCoP.

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Written 2026-11-14 as a draft; the decision it proposed (keep the in-house delivery layer, option A; reject option C; revisit option B on a measured need) is what was built.
- **Implemented:** yes, for decisions 1, 2 and 5. Decisions 3 and 4 are rules for a later change and need no code. See "Amendments" at the end.
- **Date:** 2026-11-14
- **Scope:** How committed events and ephemeral frames reach connected clients in MCoP v1; the
  transports and fan-out between server replicas. Not the journal, the command model or the
  execution model (ADR 0002).
- **Evidence:** `docs/architecture/protocol-v1-proposal.md` (sections 7, 12, 13), `docs/architecture/protocol-slices.md`,
  `protocol/server/session.go`, `protocol/transport/*`, `runtime/dataplane/conversations/postgres/bus.go`
  and `store.go`, and the Centrifugo documentation (configuration, transports overview, channels,
  proxy, subscription tokens, FAQ). The Centrifugo pages were read through a summarizing fetch; some
  option details are marked unverified below.

## In short

**Problem.** The conversation protocol pushes durable facts that must be replayable after a reconnect, and ephemeral frames (typing, token deltas) that are never replayed. The question was whether to keep the in-house delivery layer or adopt a messaging service.

**Options.**

- A. Keep the in-house delivery layer (WebSocket, SSE, gRPC, a PostgreSQL bus)
- B. Centrifugo as the connection and fan-out layer under the protocol
- C. Centrifugo as the protocol itself

**Decision.** Keep the protocol and the PostgreSQL journal, and keep option A for now, because the PostgreSQL bus already covers fan-out across nodes. Centrifugo (option B) is revisited when a measured need appears, such as more connections than one node can serve.

## Context

MCoP needs to push two kinds of data to connected participants:

- **Committed facts** (messages, obligations, outcomes). They are durable, ordered per conversation,
  and must be replayable after a reconnect. The journal in Postgres is the source of truth (proposal
  section 7, INV-05, INV-07).
- **Ephemeral frames** (typing, token deltas, presence). They have no cursor, are never replayed, and
  never establish a fact (INV-12).

Three things are already built or specified:

1. **Client transports.** In-memory, HTTP + SSE (`POST /v1/rpc`, `GET /v1/stream`), WebSocket and
   gRPC bidirectional streams, all passing the same end-to-end suite. Pushes are batched frames with
   per-frame cursors, and a slow consumer resumes from its checkpoint (`protocol/server/session.go`).
2. **Multi-node fan-out in Postgres.** `runtime/dataplane/conversations/postgres/bus.go` implements an
   interest-based `LISTEN/NOTIFY` bus for ephemeral frames: 64 shards, a process listens to a shard
   only while it watches a conversation on it, and sends are coalesced every 10 ms. `store.go` sends
   `NOTIFY` after a commit to wake waiters in other processes. Presence (listeners) is also in Postgres
   (`presence.go`).
3. **Centrifugo** is an open-source real-time server with WebSocket, SSE, HTTP streaming, WebTransport
   and unidirectional gRPC transports, namespaces with per-namespace options, history and recovery
   (offset and epoch), proxy hooks to the backend for connect, subscribe, publish, rpc and refresh, and
   subscription tokens. Its official multi-tenancy guidance is one installation per tenant. Its
   per-connection limits are configurable (queue size 1 MB, 128 subscriptions per client by default).

The question is whether to keep building the delivery layer in-house on top of the Postgres bus, or to
put Centrifugo under MCoP for connections and fan-out.

## Options

### A. Keep the in-house delivery layer (status quo)

Our own WebSocket, SSE and gRPC bindings, the Postgres bus for ephemeral and wake-up traffic, and our
own reconnect and resume logic in `client/follow.go` and `client/reliable.go`.

- Keeps the MCoP message layer (`op`, `id`, `ok`, typed errors, `initialize` with capabilities) as the
  wire protocol.
- No new service to operate, no new configuration surface.
- We own connection handling, heartbeats, auth expiry, backpressure and any future transport
  (WebTransport, unidirectional clients). Each of these is real work.

### B. Centrifugo as the connection and fan-out layer under MCoP

Clients connect to Centrifugo. The backend publishes a notification `conv:<id>` with the new sequence
number after each commit (no history, since the journal lives in Postgres). Clients fetch the events
through MCoP `read_after` over HTTP. Ephemeral frames use a separate namespace with history off.
Commands go through an `rpc` proxy, with client publish disabled so the server stays the authority.
Membership checks run in the subscribe proxy. The participant inbox is a user-limited channel
`inbox#<participant_id>`.

- Gains: mature connection handling, heartbeats, reconnect, WebTransport and unidirectional transports,
  and a monitoring surface, without building them.
- Costs: a second service to deploy, configure and secure; the MCoP envelope and `initialize`
  capability negotiation no longer ride on the wire (they would move into RPC payloads); clients need
  Centrifugo SDKs or a compatible protocol; proxy error codes must map to MCoP errors (codes 400 to
  1999); no unsubscribe or disconnect proxy event, so the backend does not learn when a client leaves
  (presence has to cover that); subscription tokens skip the subscribe proxy, so they must not be used
  for authorization.
- Two delivery truths: a notification can arrive before or without the events. This is acceptable only
  because clients always reconcile through `read_after`.

### C. Centrifugo as the protocol

MCoP's commands, receipts and obligations are expressed as Centrifugo operations and channel
publications, without an MCoP envelope.

Rejected. Centrifugo has no command receipts, no idempotency keys and no notion of obligations or
outcomes. Those would be rebuilt in proxies, and the server would no longer be the sole authority for
ordering and authorship (INV-17).

## Decision

1. **Keep the MCoP protocol and journal as they are** (option C is rejected).
2. **Keep option A for now.** The Postgres bus already covers multi-node fan-out for both ephemeral frames
   and commit wake-ups, and the transports are built and tested.
3. **Revisit option B when a measured need appears**, for example: more concurrent connections than the
   in-house transports handle comfortably, a browser requirement for WebTransport or unidirectional
   clients, or an operational need for a connection gateway. Each of these needs a measurement or a
   requirement in the protocol slice backlog first.
4. **Do not encode tenants in channel names.** If Centrifugo is used later, isolation is per installation
   (its own recommendation). This applies to option B only.
5. **Leave the existing bindings in place** and do not add a Centrifugo adapter until option B is
   accepted.

## Consequences

- No new dependency or service now.
- Licences, checked on 2026-11-14 via the GitHub API: Centrifugo (server) is Apache-2.0, and Centrifuge
  (Go library) is MIT. Both are on the allowed list in `AGENTS.md`. Option B must not depend on Centrifugo
  PRO features (for example `caps`, `labels`, `state` and `cache_empty` proxies, `server_tags_filter`), which the
  docs mark as PRO-only and which would bring a commercial licence into the stack.
- Connection limits, heartbeat intervals and WebTransport remain our work until option B is accepted.
- The Postgres bus stays on the critical path for multi-node fan-out, so its load and the 7,900-byte
  `NOTIFY` payload limit remain relevant. Commit notifications carry only the sequence number, which
  keeps payloads small.

## Open questions

- Expected number of concurrent connections per node and per deployment. Without this, option B cannot be
  justified or ruled out.
- Whether a browser client needs WebTransport or a unidirectional stream before the MCoP client SDKs
  exist.
- Whether Centrifugo's per-connection limits (1 MB queue, 128 subscriptions) would be hit by a participant in
  many conversations.
- The exact semantics of subscription-token channel binding and of the `channel_regex` option. The docs
  were summarized, not read verbatim.

## Verification notes

- Centrifugo facts come from pages read through a summarizing fetch. The configuration page was truncated,
  and the channels page was cut at `delta_publish`. Options after those points are unverified.
- The Robotelos bus description is taken from the code comments and the integration tests. I have not run the
  integration tests in this draft.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** The transports are in `protocol/transport/` (`websocket`, `httpsse`, `grpcbind`, `lane`); the feed, fan-out and subscriptions are in `protocol/server/feed.go`, `subscription.go` and `ephemeral.go`; the PostgreSQL bus and the listener are in `runtime/dataplane/conversations/postgres/bus.go` and `listener.go`. `docs/architecture/realtime-delivery-design.md` records steps F2 to F4 as built on 2026-11-17 with a measurement (`docs/architecture/benchmarks.md`).
- **No Centrifugo dependency exists** (decision 5): `go.mod` has no such module.
- **Still open, unchanged:** every item under "Open questions" (expected connections per node, a browser need for WebTransport, Centrifugo's limits). None blocks the accepted decision; each is a precondition of revisiting option B (decision 3).
- **Correction.** "Both are on the allowed list in `AGENTS.md`" under Consequences: the allowed licence list is in `scripts/dependency-licenses.ps1`; `AGENTS.md` points to it.
