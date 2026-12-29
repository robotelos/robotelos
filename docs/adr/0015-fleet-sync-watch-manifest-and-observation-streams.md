# ADR 0015: Fleet sync by watch, manifest and observation, and a synced-or-not view

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-17; direction agreed with the project owner in discussion (no autonomous mode; no log streams; a dashboard of what is deployed and synced and what is not yet up to date).
- **Implemented:** partly. The watch, snapshot, status and observation streams and the PostgreSQL notification are built; the measurements at many fleets (open questions 1 to 4) are not done. See "Amendments" at the end.
- **Date:** 2026-11-17
- **Scope:** How desired state reaches a fleet and how a fleet's observed state reaches the control plane, and how desired and observed state are compared into a synced or out-of-date view for a dashboard. The stream shapes and what is authoritative. Not log or terminal access: that is out of scope. Not the content of a release (ADR 0013), not pools (ADR 0014), not the conversation protocol.
- **Depends on:** ADR 0011, 0013, 0014 and `docs/architecture/control-plane-poc.md`.
- **Evidence:** `runtime/controlplane/fleetsync` (coordinator, `GRPCServer`; named `fleetsync` below), `fleet` (agent, `Control`), `api/proto/robotelos/fleet/v1/fleet.proto`, the PoC measurements, the Robotelos Conversation Protocol SDK (`protocol/`, ADR 0010), and the argocd-agent architecture and sync-protocol documents (read, not its code).

> **Update 2026-11-18 (architecture review R8, experiment E5):** decisions 9 and 10 changed in their carrier. The WebSocket and HTTP+SSE fallbacks (`fleetlink` envelope, `fleetsync/http.go`) were replaced by the grpc-gateway mapping of `FleetSync` and `FleetWatch` on HTTP/1.1 (`fleetsync/gateway.go`, `fleetlink/gateway.go`), which gave the same answers in the same contract test, kept the certificate rule under TLS passthrough, and carries `Watch` as a stream of JSON lines. `Observe` has no HTTP/1.1 mapping; over HTTP the agent uses the unary reports, which carry an epoch and a sequence (`ReportStatusRequest.epoch`, `.seq`) so that they have the stream's order, removal and liveness, and which end in the same writer. Transitions of what a fleet reports are kept as `fleet_events`, apart from the audit trail (90 days). `WaitRevision` remains for now. The text below describes the original design.

## In short

**Problem.** The fleet agent polled the coordinator every 200 ms per fleet and re-received every compiled release at each revision. The cost grew with the number of fleets, not with the number of changes.

**Options.**

- Event-sourced desired state with deltas
- Keep polling with whole snapshots
- Level-based desired state with notifications, a manifest and observation streams

**Decision.** Desired state stays level-based and PostgreSQL stays authoritative. A notification stream only tells a fleet sooner, so a lost or duplicated notification can't make it wrong. A manifest lets a fleet fetch only what changed, and observations show whether a fleet is synced.

## Context

A fleet agent dials the coordinator, long-polls `WaitRevision`, fetches a whole `Snapshot` when the revision changes, and reports release status and pool status. This works and is tested (outage, restart, stale and corrupt snapshots, mutual TLS), and it has four limits:

1. **Polling in the coordinator.** `WaitRevision` looks in the database every 200 ms for each waiting fleet. The cost grows with the number of fleets, not with the number of changes. Not measured at scale.
2. **Whole snapshot per revision.** A fleet re-receives every compiled release on any change. Releases are immutable and addressed by digest, so almost all of those bytes are already on the agent.
3. **Status is sampled and partial.** Pool status is read every `ObserveEvery` (10 s) and sent when it changed, and release status is sent when a snapshot is applied. Nothing compares, per agent and environment, what is desired with what a fleet runs, so a user cannot see what is deployed and synced and what is not yet up to date.
4. **No view.** There is a `deployment status` call for one agent and environment, but no fleet-wide dashboard in the manner of Argo CD's application list.

The conversation protocol solves a similar problem with an ordered journal, a cursor, a materialised view, resume from the cursor and a re-snapshot when the cursor is too old. The same kind of protocol fits parts of this problem and does not fit others.

## Decision

1. **Desired state stays level based and PostgreSQL stays authoritative.** The agent reconciles to the whole desired state of its revision. A stream only tells it sooner; a lost, duplicated or reordered notification cannot make it wrong. No stream is an authority and no event log is the source of truth. A fleet that loses access to an account loses its items because they are no longer in the manifest, never because a removal event arrived.

2. **Watch replaces polling (slice 1).** A server-streaming `Watch(after_revision)` sends the fleet's revision when it changes, plus a periodic bookmark. The coordinator is woken by `LISTEN/NOTIFY` on the revision bump: one listening connection per coordinator process, not one query loop per fleet. A timer re-reads the revision at a low rate (default 30 s) so that a missed notification costs latency, never correctness. `WaitRevision` stays until `Watch` passes the same tests, then is removed. Revision semantics do not change.

3. **Manifest plus content-addressed releases (slice 2).** The snapshot becomes a manifest: for each key its generation, digest and size, and the pool intents. A release is fetched with `GetRelease(digest)` only when the agent does not hold it, verified against its digest, and cached without expiry because it is immutable. The coordinator serves a digest only if it is in the requesting fleet's current manifest; a digest alone grants nothing. A delta is the difference of two manifests, computed by the agent; there is no delta RPC and no second path to keep consistent. Add a delta only if measurement shows the manifest itself is too large.

4. **Upstream observation stream (slice 3).** The agent opens `Observe`, a stream it initiates. It sends a `Hello` with an epoch, then the full state of the world, then upserts and deletes of observed objects with a sequence number. The control plane keeps the latest state per object in a table keyed by fleet, kind and name (not the history), accepts an event only if its `(epoch, sequence)` is newer, and on a new epoch replaces the fleet's set, so an object that disappeared while disconnected disappears. Objects are small and generic (`kind`, `name`, `phase`, conditions, a small attribute map); the Kubernetes mapping stays in the agent's adapter. Kinds: `release` (the generation and digest a fleet has activated for a key), `pool` (desired and ready replicas, conditions) and a `workload` summary per pool (rollout phase, ready and desired replicas). Individual pods, events and logs are not observed. The fleet has a `last_seen` time; state from a fleet that is not connected is shown as of that time and, after a limit, as Unknown, never as current. Pool status and release status move onto this stream over time; the existing report calls stay until it covers them.

5. **Sync state is computed, not stored as a verdict (slice 4).** For each combination of account, agent, environment and fleet, the control plane compares the desired generation and digest with the observed ones, and keeps two separate answers as Argo CD does:
   - **Sync:** `Synced` (observed equals desired), `OutOfSync` (the fleet has an older or different release, or none), `Unknown` (the fleet has not been seen within the limit, or has not reported). A fleet whose accepted revision is behind its desired revision is out of sync by that lag, which is shown.
   - **Health:** the existing vocabulary, from observation: Progressing, Applied, Ready, Degraded. A synced release can be unhealthy and an out-of-date one healthy; the two are never merged.
   - **Read model.** The Platform API serves the comparison as lists and counts (by environment, fleet, sync and health), and a watch of changes for a UI, behind the same authorisation as the deployment status. The CLI gets the same view (`robotelos status`, `robotelos fleet status`). A dashboard is a consumer of this API. The console's Management tab (a proof of concept) computes the same comparison in the client (`platform.Compare` and `Client.Overview`) from `GetDeploymentStatus`, and polls; moving it to the server and to the watch is this slice.
   - **Who sees what.** An account's members see their own agents' sync and health per environment and a health summary of the pools serving them (ready of desired replicas). Pools are shared (ADR 0014): the per-pool view with its conditions, and the per-fleet view with revision lag and `last_seen`, are for platform administrators. A pool dedicated to one account may be shown to that account's owners. Every comparison is derived from data the viewer is already allowed to read; nothing observed about another account's agents is shown.

6. **Security carries over.** Each stream is authenticated like a call: the bearer credential, and when required the bound client certificate. A streaming call re-checks the credential at an interval, so revoking a fleet closes its streams within that interval (target 30 s, to be measured). No stream carries secrets, only references (ADR 0005), and nothing observed contains conversation content.

7. **Out of scope.** No autonomous mode (a fleet never authors desired state; everything an agent sends upstream is observation). No log streaming, terminal or on-demand queries to a cluster, and no proxy of the Kubernetes API. These would need their own decision, because pools are shared and logs would carry several accounts' data.

8. **Order and tests.** The slices run in the order 1 to 4, each test first, against real PostgreSQL, with the existing e2e, load and kind suites extended: a notification dropped on purpose, a reconnect with an old revision, an agent restart in the middle of a stream, two coordinator replicas, a revoked credential, a digest from another account, an epoch change, a flood of observation events, a release deployed and a fleet that has not applied it yet (OutOfSync, then Synced), a fleet that disappears (Unknown), and a member who must not see another account's agents or the shared pools' detail.

## Transports (decision of 2026-11-18)

Fleet agents use **gRPC** today and nothing else. The conversation protocol has three transports (WebSocket, gRPC, HTTP+SSE); this ADR gives fleet sync the same set, with gRPC as the first choice.

9. **gRPC is primary; WebSocket and HTTP+SSE are fallbacks for networks where gRPC does not work** (a proxy or middlebox that blocks or breaks HTTP/2, or a path that only passes HTTP/1.1). The agent decides by itself, in the order gRPC, WebSocket, HTTP+SSE (`ROBOTELOS_FLEET_TRANSPORT=auto`, the default when a fallback URL is set), or is told one (`grpc`, `ws`, `sse`). It moves to the next transport when the current one is unavailable, never when it is refused: an authentication or authorisation failure is a real answer and is not retried elsewhere. It tries the preferred transport again after a while, so a fleet does not stay on a fallback for ever.
10. **One set of operations, three carriers.** The fallbacks carry exactly the operations of `FleetSync` (and, later, of `Watch` and `Observe`), with the generated protobuf messages encoded as JSON, in one small envelope: `{"id", "op", "body"}` answered by `{"id", "ok", "body"}` or `{"id", "ok": false, "error": {"code", "message"}}`, where `code` is the gRPC status code name. The coordinator runs the same handler code for every transport, so authentication, tenancy and behaviour are identical, and one contract test runs against all three. WebSocket (`/v1/fleet/ws`): one envelope per text frame, several requests in flight. HTTP+SSE: `POST /v1/fleet/rpc` carries one envelope (a long poll for `WaitRevision`), and `GET /v1/fleet/events` is a server-sent stream of revision changes.
11. **Authentication does not change.** Every request carries the fleet's bearer credential. When certificates are required, the fallback endpoints require a verified client certificate on the connection that names the same fleet (the rule of mutual TLS), and fail closed without one. A proxy that terminates TLS therefore cannot carry certificate-bound fleets; those fleets stay on gRPC with TLS passthrough or on an endpoint that terminates TLS in the coordinator. A trusted forwarded-certificate header is not supported.
12. **What is reused from the conversation gateway, and what is not.** Reused: the shape (WebSocket text frames, an SSE stream with a POST per request, keep-alive and a maximum stream age so that proxies do not hold a stream for ever), the library (`coder/websocket`), the discovery idea and the Postgres bus pattern for revision wake-ups (decision 2). Not reused: the handlers and clients of `protocol/transport`, because they are bound to the conversation server, principal and envelope (`*server.Server`, `server.Principal`, `protocol.Envelope`) and importing them would put the conversation server into the fleet agent. The fleet fallbacks are small and separate (`fleetlink` for the client, `fleetsync` for the server). Extracting one generic binding layer for both protocols is possible later; it would change the conversation gateway and is not part of this decision.
13. **Not routed through the conversation gateway.** The fleet endpoints are served by the control plane's `fleets` role, on its own listener. The conversation gateway is data plane, and fleet sync must not depend on it (ADR 0011 and 0013).

Open: how many concurrent fleet connections one coordinator should carry (the same unmeasured question as ADR 0010), whether `Observe` is carried over WebSocket and HTTP+SSE in the first version (the first version carries `FleetSync` only), and whether the SSE stream replaces the long poll once `Watch` exists.

### Implementation note (2026-11-18): the fallbacks exist

Decisions 9 to 12 are implemented for the four `FleetSync` operations; `Watch` and `Observe` do not exist yet, so they are not carried.

- **Server.** `Coordinator.HTTPHandler` (`fleetsync/http.go`) serves `/v1/fleet/ws`, `/v1/fleet/rpc` and `/v1/fleet/events` and runs the gRPC handlers for every operation. The `fleets` role serves it on `ROBOTELOS_FLEET_HTTP_ADDR` (off by default; TLS is required beyond loopback; HTTP/1.1 only), with the same server certificate and client CA as gRPC. Every request authenticates again, so revoking a credential takes effect at the next request, also on an open WebSocket.
- **Client.** The package `fleetlink` has the envelope, `WebSocketClient`, `SSEClient` (a POST per operation and an event stream for `WaitRevision` that the server keeps alive with comment lines) and `Auto`, which implements the generated client interface and fails over. The fleet agent binary uses it: `ROBOTELOS_FLEET_TRANSPORT` (`auto`, `grpc`, `ws` or `sse`; `auto` when `ROBOTELOS_FLEET_URL` is set) and `ROBOTELOS_FLEET_URL`. It logs a warning when it changes transport.
- **Failover rule.** Only `Unavailable` and `DeadlineExceeded` (a transport that does not work, found by a one-millisecond probe call before first use) move the agent on. A refusal (`Unauthenticated`, `PermissionDenied`) is returned as it is. The agent retries the preferred transport after five minutes.
- **Tests.** One contract test runs against gRPC, WebSocket and HTTP+SSE with the real coordinator and PostgreSQL: snapshot, idle and woken waits, reports, an unknown credential, another fleet's certificate, no certificate, a certificate of another CA. Real agents, with gRPC pointed at an address that accepts and never answers, keep deploying releases into a data database over WebSocket, and over HTTP+SSE when WebSocket is off; an agent moves to WebSocket when gRPC breaks while it runs. In the two-cluster kind journey the prod fleet's agent binary runs over WebSocket. Making the certificate check a no-op on the fallbacks fails the contract test.
- **Not done.** `Observe` and `Watch` over the fallbacks, a measured connection count, and the extraction of one generic binding layer shared with the conversation gateway.

### Implementation note (2026-11-18): slices 1 and 3 exist, with measurements

- **Watch instead of polling (slice 1).** A trigger on `fleet_revisions` sends `<fleet id>:<revision>` in the transaction that bumps a revision. The coordinator holds one `LISTEN` connection for the whole process (`StartNotifications`, started by the `fleets` role) and wakes only the waiting fleet it concerns; a waiting fleet reads its revision on a slow safety interval (15 s) and every poll interval while the listener is down, so a lost notification costs latency and never correctness. `WaitRevision` uses it on every transport. `FleetWatch.Watch` is the same wait as a gRPC stream (with bookmarks); an agent uses it in place of the long poll when its transport has one, and falls back to the long poll otherwise.
- **Observation stream (slice 3).** `FleetObserve.Observe`: hello with an epoch, the state of the world, then changes with rising sequence numbers, heartbeats, acknowledgements. The coordinator keeps the latest state of each object (`fleet_observed_objects`), applies a change only if its sequence is newer in the same epoch, replaces the whole set on a new epoch, ends a superseded stream with `FailedPrecondition`, and hands what it learns to the tables that status and pool status were always read from. The agent sends only changes, deletes what is no longer served, and samples its pools every 2 s instead of 10 s while it has a stream, because a sample costs nothing on the stream.
- **Measured** (load test `TestLoadIdleFleetsPollingAgainstNotifications`, real PostgreSQL, idle fleets, 16 pool connections): the database transactions per second with nothing happening fell from 501 to 0.6 for 100 fleets and from 2,001 to 0.6 for 400 (the polling cost was five a second per fleet and linear in the number of fleets); a change reached 95% of the fleets after 28 ms instead of 108 ms (100 fleets) and 86 ms instead of 279 ms (400 fleets), most of it the reconciler's own dispatch. Pool readiness reached the control plane 15 ms after it happened on the stream and 452 ms with unary reports at proportionally scaled sampling intervals (`TestAnObservationStreamLets...`; at the defaults 2 s instead of 10 s).
- **Not carried over WebSocket and HTTP+SSE:** those transports keep the long poll and the unary reports, which also profit from the notification hub on the server. The state of a fleet is seen by the Platform API through the same tables as before; a view of `fleet_observed_objects` and its `last_seen_at` (staleness) is not yet in the API.

### Rule (2026-11-18, from the kine review): never tail an event table by id

`fleet_events.id` is a `bigserial` written by many fleets at once. A sequence value is drawn before the transaction commits, so rows become visible out of id order: a reader that has seen id 11 can still receive id 10 later. Listing newest first with `id < cursor` (what `ListFleetEvents` does) is safe for a history page. A **tail** (`id > cursor`, resume from the last id seen) would skip the late row for good. kine solves this for its global log with gap detection and filler rows (`docs/architecture/learnings-kine.md`); we do not need that machinery, because decision 1 already says what a stream is for. So:

- the "watch of changes for a UI" (decision 5) is a notification followed by a re-read of the computed sync state, never a tail of `fleet_events`;
- events stay a display and history source: a client that wants new ones asks for the newest page again and de-duplicates by id;
- if a consumer ever needs a lossless ordered feed of events, give it a counter row per scope bumped in the writing transaction (as `fleet_revisions` is) and not a global sequence.

## Consequences

- The coordinator's load follows changes, not fleets, and propagation latency falls from up to a poll interval to a notification.
- The agent transfers each release once, however often the manifest changes.
- The control plane gains a store of observed objects with freshness and an epoch protocol to get right, and a request path that needs routing between replicas.
- The view is only as true as the agent's last report; it always shows how old that is, and a missing fleet is Unknown, not "last known".
- Sync and health are separate answers, so a dashboard can tell "not yet deployed" from "deployed but unhealthy".
- Only small structured status flows upstream. The control plane stores no customer data from clusters.
- CloudEvents is not used here. It stays an option at the outward edge (webhooks, a broker) for control plane events.

## Alternatives considered

- **Event-sourced desired state with deltas as the main path** (the conversation protocol's shape). Rejected as the authority: it needs reducers and gap handling on every agent, a bounded log still forces a full re-snapshot path, revocation needs delivered tombstones filtered per fleet, and it contradicts ADR 0013's PostgreSQL authority. Kept in a small form: a revision cursor, a stream of notifications and a re-list when the cursor is unknown.
- **Keep polling.** Correct and simple; rejected for its load growth with fleet count and its latency. The timer in decision 2 keeps the same safety.
- **A message broker (Kafka, NATS) between control plane and fleets.** Adds an operational dependency and inbound reachability or broker credentials at every fleet. Not needed by the change rate. Revisit only if fleets must be reached through a broker for other reasons.
- **argocd-agent's bidirectional event stream for everything.** Fits its Kubernetes-resource state; we have an immutable-artifact model where a manifest and a digest are simpler and idempotent. We take its idea of the agent-initiated stream and of a resource proxy, restricted as in decision 5.
- **Log streaming, pod inspection or a proxy of the Kubernetes API through the agent** (argocd-agent's resource proxy and terminal). Not wanted, and unsafe on shared pools: they expose every tenant's data and could give a write path. Rejected for now.
- **WebSocket or HTTP/1.1 instead of gRPC streams.** Possible as a fallback for proxies that block HTTP/2; not needed first.

## Open questions and spikes

1. How many fleets does the polling design carry? Measure the coordinator and database load with 100, 1,000 and 5,000 idle simulated fleets before and after slice 1; the acceptance target is propagation p95 under 100 ms and no per-fleet query while idle.
2. Manifest size at 1,000 and 10,000 releases per fleet, and whether a delta is then needed.
3. The observed-object store: the cap on objects per fleet, and the staleness limit after which state is Unknown (it must exceed the agent's reconnect backoff).
4. Revocation latency for an open stream, and the target for the Platform API's sync-state read at a few thousand agents.
5. Whether pool health for account members is a summary per pool or only per release, so that it reveals nothing about other tenants' load.
6. Whether `OutOfSync` needs a grace period, so that the seconds between a deploy and the fleet's report do not show as a defect.

## Not verified

The polling cost is read from the code (`Coordinator.SetPollInterval`, default 200 ms) and was not measured with many fleets. Nothing here was implemented. The behaviour of `LISTEN/NOTIFY` with many channels and of gRPC streams behind the target load balancers is not verified; slices 1 and 3 begin by checking it. The Argo CD comparison of sync and health is taken from its documented model, not from a measurement of this system. argocd-agent's behaviour is taken from its documentation.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** `api/proto/robotelos/fleet/v1/fleet.proto` defines `FleetSync` (`WaitRevision`, `GetSnapshot`, `ReportStatus`, `ReportPools`), `FleetWatch` (`Watch`, server stream) and `FleetObserve` (`Observe`, bidirectional stream). The coordinator is `runtime/controlplane/fleetsync` (`watch.go`, `observe.go`, `notify.go`, `sequenced.go`, `grpc.go`, `gateway.go`); the agent side is `fleet/agent.go`, `fleet/agent_streams.go`, `fleet/observe.go`. The notification migrations are `db/control/migrations/20261118120001_fleet_revision_notify.sql` and `20261118130001_fleet_observation.sql`.
- **Stale paths in the body.** The file `fleetsync/http.go` named in the update of 2026-11-18 and in the first implementation note no longer exists; the update itself says the WebSocket and HTTP+SSE fallbacks were replaced by the grpc-gateway mapping (`gateway.go`). The link to `docs/architecture/learnings-kine.md` in the rule of 2026-11-18 points to a file that is not on this branch (OPEN: restore the file or drop the link; the rule itself stands without it).
- **Not implemented or not measured.** Open questions 1 to 6 above. The sentence "Nothing here was implemented" under "Not verified" is from 2026-11-17 and is superseded by the implementation notes and by this amendment.
- **Used by later decisions.** What a data-plane process cannot serve (an unknown implementation type, a model provider it has not configured, a release schema it does not know) is refused at admission and reported as `Blocked` through fleet sync (requirement R-DYN, ADR 0023). `fleet/agent.go` already reports `Blocked` for a release whose strategy is not wired.
