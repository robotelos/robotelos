# Protocol slices: what is built and what comes next

> Status: IMPLEMENTED | 2026-11-25 | The record of which protocol slices are built, and the backlog. Verified by existence: `protocol/e2e`, `protocol/server`, `protocol/transport`. Execution is not part of these slices: see ADR 0002 and `robotelos-agent/README.md`.

The protocol ([protocol-v1-proposal.md](protocol-v1-proposal.md)) grows by requirement, one thin end-to-end slice at a time. Each slice
extends the `protocol/` module and its end-to-end tests (`protocol/e2e`), which run unchanged over every transport. A slice is done when its
tests pass over the in-memory and the HTTP + SSE binding. Execution (ADR 0002) is not part of these slices; the agent is mocked behind the
`server.Agent` port.

## Slice 0a: message round trip (built)

| Area | Built |
|---|---|
| Message layer | request, response, push; `initialize`, `command`, `subscribe`, `read_after`, `get_receipt`, `unsubscribe`, `refresh_auth` |
| Transports | in-memory pipe; HTTP + SSE (`POST /v1/rpc`, `GET /v1/stream`); WebSocket (`transport/websocket`, text frame per message); gRPC (`transport/grpcbind`, one bidirectional stream of raw JSON bytes, no IDL). All pass the same e2e suite. |
| Commands | `robotelos.create_conversation` (direct, user and agent), `robotelos.submit_message` |
| Events | `robotelos.conversation`, `robotelos.participant`, `robotelos.message`, `robotelos.outcome` |
| Delivery | one view per conversation, contiguous sequence, snapshot, frames in cursor order, resume by cursor, `read_after`, `resnapshot` reasons |
| Commands model | `command_id` per `(sender, conversation)`, canonical payload digest, receipts persisted with the events, `ACCEPTED`/`REJECTED`/`CONFLICT`, `unsigned.command_id` echo |
| Agent | `mockagent` echoes the last message; replies carry the agent attribution and a `robotelos.reply` relation; a failure becomes a `failed` outcome with a `robotelos.cause` relation; a disconnect cancels nothing |
| Clients | Go client over any `transport.Conn` with the shared `protocol.View` reducer; `cmd/robotelos-chat`; the local stack is `robotelos dev up` (the dev server `robotelos-protocol-server` was removed, ADR 0011) |

Manual testing: the Wails GUI in `apps/console/` (one client per tab, WebSocket, gRPC or SSE, embedded server) -- see `apps/console/README.md`.

Run it:

```sh
robotelos dev up                                      # PostgreSQL, migrations, gateway with the mock agent
go run ./cmd/robotelos-chat --transport sse  # or ws, grpc
```

### Streaming patterns (built, from the Durable Streams review)

| Pattern | Where |
|---|---|
| `frames` push: batched frames per message, size-bounded, each with its own cursor | `server/session.go` pump; `protocol.FramesPush` |
| `up_to_date` marker on pushes, `subscribe` and `read_after` results | `protocol/wire.go`; client `Subscription.UpToDate` |
| Pull-based consumption with a checkpoint: `NextBatch`, `Checkpoint` | `client/client.go` |
| Bounded queue; overflow gives `ErrSlowConsumer` and resumes from the checkpoint | `client.WithQueueLimit` |
| Follow: reconnect, resume, resnapshot and slow-consumer handling in one loop | `client/follow.go` |
| `WaitUpToDate` (the preload of a first load) and `AwaitEcho` (wait until the own command came back through the stream; bounded, expiring memory of echoes) | `client/client.go` |
| `client.Reliable`: reconnect and retry with the same `command_id` (backoff, jitter, `retry_after_ms`); answers are never retried | `client/reliable.go` |
| Fuzzing (`make fuzz`): server messages, command content, command digest, client decoder | `*/fuzz_test.go` |
| Deliberate stream rotation (SSE), so resume is exercised constantly | `httpsse.Handler.SetStreamMaxAge` |

Tests: `protocol/e2e/stream_test.go` runs the backlog, overflow and forced-disconnect cases over all four transports and the rotation case over SSE.

Known simplifications in 0a (each is a backlog item below): the only store is in memory (the store seam exists); static demo tokens; the digest sorts object keys
but is not full RFC 8785; a snapshot returns `older_token` without a paging operation; the SSE stream does not use `Last-Event-ID` (a client
resumes with `subscribe(cursor)`, which works on every transport); the client does not yet resubscribe automatically; `-race` could not run
locally (no cgo), CI runs it.

## Slice 1: approvals with digest, and A2UI surfaces (built)

| Area | Built |
|---|---|
| Obligation | `robotelos.obligation` state event (kind approval, version, status, responders = owner of the agent, prompt, target with `operation_ref` and `effective_digest`, `expires_at`) |
| Command | `robotelos.answer_obligation`: target `{obligation_id, expected_version}`, content `{answer, request_digest}`; checks responder, open at version, not expired, digest equal. A late or duplicate answer is `STALE`; an expired one `REJECTED` (`expired`); exactly one answer is canonical |
| Digest | `protocol.ApprovalDigest`: sha256 of capability id, contract version and effective arguments (no environment yet) |
| Agent port | `Reply` returns an `AgentTurn` (parts, or an approval request, or an outcome); `Resume` is called after the answer. The mock agent asks for approval when a message starts with `run ` |
| Surface | `robotelos.surface` state event with the current A2UI v1.0 messages (`createSurface`, `updateComponents`), a plain-text fallback and the obligation id. The server builds it from the obligation; buttons carry only the obligation id and the choice, never the digest |
| Bridge | `client.AnswerObligation` takes version and digest from the obligation in the view, not from the surface. In the console, `Hub.SurfaceAction` maps an A2UI action to the command and refuses unknown actions |

Not built: cancelled/dismissed answers, edited arguments, `required_assurance`, input and decision obligations (ChoicePicker), expiry as a state change, `surface_action` as a command, capability-based choice of surface format.

## Slice 2: several users in one conversation (built)

- `create_conversation` takes kind `group` with zero or more agents; the creator is the owner and the agents belong to them.
- `robotelos.update_participant` (target = participant id, default the sender): `invite` (owner, with a role: owner, member, guest or observer), `join` (the invitee accepts for themself; an owner adds an agent with `agent_id`, or changes the role of a joined member with `role`), `leave` (anyone for themself; an owner removes others). Only group conversations change their participants.
- The last owner cannot leave or be demoted. An agent belongs to the owner who added it and leaves with them. Observers cannot speak.
- In a group an agent answers only when a message **mentions** it; in a direct conversation it always answers.
- A participant who left or was removed stops receiving: the stream ends with `resnapshot_required`, and a new subscribe says the conversation is unknown.
- An invited member can reach the conversation only to answer the invitation (`update_participant`); reading and speaking need `join`.
- Known gaps: there is no way to find a conversation you were invited to (the invitee needs its id) and no directory to find a person's participant id; both belong to the parties and directory work (slice 9).
- Tests: the conformance scenarios `Group*`, `AgentsAnswerGroupMentionsOnly`, `RemovedParticipantStopsReceiving`, `AgentsLeaveWithTheirOwner` run on all transports and on PostgreSQL (see [sdk-strategy.md](sdk-strategy.md)).

## Backlog (pick by requirement, one slice at a time)

| Slice | Adds | Needs first |
|---|---|---|
| 1b | Input and decision obligations with `response_schema` (A2UI `ChoicePicker`, `TextField`), `answer: cancelled`, edited arguments, `required_assurance` and step-up | slice 1 |
| 2 | **Built.** Several users in one conversation, see "Slice 2" above | slice 0a |
| 3 | Postgres journal and receipts, row level security, durable agent turns and the cross-process wake-up are **built** (see [slice-3-plan.md](slice-3-plan.md)); the `gateway` role and its deployment files are not | slice 0a |
| 4 | Capabilities in `initialize` used for real: markdown, surfaces with plain-text fallback, `assurance_required` and step-up | slice 1 |
| 5 | Keepalive in the bindings; `closed` marker for finished conversations; reactive local store and live selectors for TypeScript clients (materialize once, query reactively) | slice 0a |
| 6 | `robotelos.request_cancellation` and `robotelos.execution` state; wire the real execution engine behind the agent port. *Note (2026-12-29, [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md)): `robotelos.request_cancellation` is dropped; words steer goals.* | ADR 0002 engine |
| 7 | Ephemeral frames: **progress built** (slices P1 to P6: ephemeral frames, presence, engine progress, choice obligation, bound voice and text answers; capability `delivery.ephemeral`, push `ephemeral`, `Server.PublishEphemeral`, `Subscription.Ephemeral`); typing and token deltas not built | slice 0a |
| 8 | Snapshot paging (`older_token`) or a snapshot streamed as bracketed frames (`snapshot_start`, `snapshot_end`, as in the Durable Streams state protocol), which also suits small-message transports; limits enforced on message size | slice 0a |
| 9 | Gateway (webhook ingress, `command_id = <gateway>:<id>`), parties and verification levels | slice 2 |
| 10 | Adapters: AG-UI, A2A, A2UI surface payload, AHP | slice 4 |
| 11 | WebRTC and IMS data channel bindings, chunking | slice 5 |
| 12 | **Heard marker** (proposed, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), not built): event `robotelos.heard` with relation `robotelos.annotation`, command `robotelos.mark_heard`, `question_event_id` on the choice obligation, and the rule that a voice answer binds only to a question this listener heard. Tasks A1 to A13 in [design-voice-barge-in.md](design-voice-barge-in.md), section 4. Approvals by voice (M14, issue #522, A14): PR 1 built (`asks_approval` on agent messages, `spoke_before_end` on the marker, feature `heard_spoke_before_end`); the decision (PR 2 and 3) not built | slices 2 and 7 (built) |

More ideas, with reasons, are in [learnings-durable-streams.md](learnings-durable-streams.md): conversation forks, bracketed snapshots, a `closed` marker, the conformance suite as a standalone tool, retention with a sweeper, and the TypeScript reactive store.

Rules for every slice: change the proposal first when the protocol changes, keep `protocol/e2e` transport-independent, add a test per
invariant touched (INV-xx in the proposal), and keep the core packages (`protocol`, `server`, `client`) to the standard library plus the OpenTelemetry API (ADR 0006); other third-party code belongs in bindings.
