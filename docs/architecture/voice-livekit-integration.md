# LiveKit integration: review, gap to the earlier version, and how the conversation protocol meets LiveKit

> Status: PROPOSED | 2026-11-30 | Review and proposal of 2026-11-19 "for agreement"; no agreement is recorded. The slices L1 to L5 were not checked against `voice/`. The barge-in statements (section 2, finding 8, section 4.2, slice L4) were updated on 2026-11-30; nothing else was rechecked. Path pinned by voice code.

Status: review and proposal for agreement, 2026-11-19. Nothing here is built. It extends `voice-e2e-plan.md` (which stays the record of the PoC) and does not change its decisions until the owner agrees. Read code and documentation only; no run against LiveKit Cloud. `go test` of `voice`, `voice/gateway` and `voice/inference` passes; the cgo packages were not run.

Sources: `voice/` at `97bc41b`; the earlier version at `origin/main` (521b9df9b, 2026-11-16; the local checkout is older); LiveKit documentation (participant attributes, data packets, text streams, agent dispatch, text and transcriptions, agent state) fetched 2026-11-19; `server-sdk-go/v2` v2.19.0 and `livekit/protocol` v1.54.0 in the module cache.

## 1. Goal

Connect Robotelos to a LiveKit Cloud project and hook Robotelos agents into rooms the way the earlier version already does, without an Agents framework in Go, and decide how the Robotelos conversation protocol (RoboCoP) relates to LiveKit's data and state mechanisms.

## 2. What exists

| | robotelos-go (`voice/`) | the earlier version (`apps/livekit-agent`, `apps/web`, `apps/ims-as`) |
|---|---|---|
| Who starts an agent | a caller of `POST /v1/sessions` (decision D8) | LiveKit: `RoomAgentDispatch` in the room or token, `AgentDispatchClient.createDispatch`, SIP dispatch rules; a worker registered under `agentName` accepts the job |
| Job input | the request body (conversation id, the person's Robotelos token) | dispatch metadata JSON (account, user, agent, environment, thread, voice settings, owner, response mode) |
| Identity in the room | fixed `robotelos-agent`, plain participant | `job.accept(name, identity, attributes)`; kind is AGENT because LiveKit assigns it; attributes `robotelos_role`, `robotelos_owner_identity`, `robotelos_agent_version_id`, `robotelos_worker_mode` |
| Captions | JSON on data packet topic `robotelos.caption` | LiveKit's own transcription streams, rendered by stock components |
| Agent state in the UI | none | stock (`useAgent`, `lk.agent.state`) |
| Several humans | all audio into one STT and one principal | one listener per participant, speaker attribution (`TurnSpeaker`, `asUserTurn`) |
| Turn taking | fixed quiet time (900 ms); barge-in optional and off by default (2026-11-30, [design-voice-barge-in.md](design-voice-barge-in.md)) | Silero VAD, turn detection, interruption settings per agent |
| Backend call | protocol client as the person | service JWT minted by the worker from a shared secret and the tenant in the metadata |

## 3. Findings

1. **No dispatch.** Inbound SIP or IMS calls, token-embedded dispatch, inviting further agents from the web app, and the LiveKit Cloud tooling cannot reach a Go agent. `server-sdk-go` has `AgentDispatchClient` (the sending side) but no worker. `livekit/protocol` v1.54.0 has the worker messages: `RegisterWorkerRequest`, `AvailabilityRequest` and `AvailabilityResponse` (participant name, identity, metadata, attributes: the arguments of earlier version's `job.accept`), `JobAssignment`, `UpdateJobStatus`, `WorkerPing`. A small `voice/worker` is feasible. Not verified: the WebSocket path and authentication of the worker connection. The earlier note (2026-11-14) planned webhooks first; a webhook cannot accept or decline a job or carry a dispatch metadata contract, so it fits only "react to a room".
2. **The agent is not an agent to LiveKit.** No `lk.agent.state` attribute, no AGENT kind, no attributes. `auth.AccessToken.SetKind` exists, but whether the server honours a self-minted kind is not verified. With the worker protocol LiveKit assigns the kind.
3. **Captions use a private format.** LiveKit's convention is the text stream topic `lk.transcription` with attributes `lk.segment_id` (shared by interim and final), `lk.transcribed_track_id` and `lk.transcription_final`, sender identity = the transcribed participant, and `lk.chat` for text typed by the person. The Go SDK has `StreamText`, `SendText` and `RegisterTextStreamHandler` (verified in the module). Using them makes the stock components work and gives chat in the call for free.
4. **A session does not end when the person leaves (confirmed, see 5.5).** `livekit.Transport` handles `OnTrackSubscribed` and `OnDisconnected` only. If the browser dies, the session and its STT stream (billed by duration) run until `DELETE` or until LiveKit closes the room; whether it does depends on how it counts a plain participant (not verified). Needs a participant-left handler with a grace period.
5. **Several humans are mixed.** Every remote audio track feeds one handler, one STT stream, one Robotelos principal. Right for 1:1, wrong for groups (protocol slice 2).
6. **Trust in dispatch metadata.** earlier version puts `accountId` in the metadata and the worker mints a service JWT from it: whoever can create a dispatch chooses the tenant. Robotelos isolates by account, so metadata must carry a Robotelos-signed, short-lived, single-use grant, never a bearer token. Room metadata and participant attributes are visible to every participant (earlier version fixed such a leak in `a9544e186`).
7. **The gateway acts with the person's own token** (`robotelos_token` in the control request). Protocol section 11.1 describes a gateway as an ingress registered for a namespace that submits commands for a party. Fine for the PoC; not for groups.
8. **Built on the protocol side, not yet used by the call** (consistent with `voice-e2e-plan.md`): ephemeral frames (`Subscription.Ephemeral()` is not read in `voice/`), choice obligations (shown as caption text only), `Interrupt()` is never called, no barge-in marker, no `source: "voice"`. Update 2026-11-30: with `BARGE_IN=on` the session now calls `Interrupt()` ([design-voice-barge-in.md](design-voice-barge-in.md)); there is still no barge-in marker. The other items of this finding were not rechecked.
9. Minor: the user token is valid for 2 h (earlier version: 15 min); the room is created implicitly, with no `emptyTimeout` or `maxParticipants`; the person's token grants `CanPublishData` but the gateway ignores inbound data (keep it that way: it is untrusted).

## 4. How RoboCoP and LiveKit meet

### 4.1 Principle

LiveKit is media plus a **delivery lane for views**. The Robotelos journal (cursor, receipts, resume) stays the source of truth.

- Reliable data packets are ordered but best effort; a disconnected receiver misses them; there is no buffering on the server (LiveKit documentation).
- Text streams have no persistence; later joiners get nothing; a full reconnect ends in-flight streams.
- RoboCoP was designed for exactly this: contiguous sequence numbers, gap detection, `read_after`, `resnapshot_required` (protocol section 12.2), and the transport requirements of section 12.4 (ordered whole messages, peer bound server-side, maximum size, disconnect detection). A LiveKit lane satisfies them with the 15 KiB limit and gap handling.

### 4.2 Mapping

| RoboCoP | LiveKit | Verdict |
|---|---|---|
| Committed `robotelos.message` (text) | `lk.transcription` final stream, sender = speaker | view only; the journal is the truth |
| `partial_transcript` ephemeral (named, not built) | `lk.transcription` interim stream, same `segment_id` | 1:1 |
| Ephemeral `progress` frame (data up to 4096 B) | lossy data packet (recommended at most 1300 B) or reliable (up to 15 KiB); topic `robotelos.ephemeral` | cap progress text so it fits, or use reliable |
| Presence (`robotelos_presence`, listener leases) | room membership | the gateway is a listener only while at least one human is in the room (also fixes finding 4 and avoids narrator calls for nobody) |
| State events (`robotelos.participant`, `robotelos.obligation`) | participant attributes | **projection only**, see 4.3 |
| `robotelos.session` (reserved: media session reference, participants present, start, end) | room name, dispatch id | the durable record of a call belongs here, not in attributes |
| Command and response with `command_id` | reliable data packet with `destinationIdentities`, or RPC (`PerformRpc` in the Go SDK) | fits; a retry after a timeout reuses the `command_id` (idempotent); RPC payload limit not verified |
| Audio | audio tracks | RoboCoP carries no audio (section 11.2) |
| Barge-in marker "interrupted, how much was played" | none; `PCMLocalTrack.ClearQueue` does not report the played position | marker open (V3b). Since 2026-11-30 the gateway estimates the played position from what its playout buffer wrote ([design-voice-barge-in.md](design-voice-barge-in.md), 3.1) and reports it in `/timings`; it is not sent to the server |

### 4.3 Participant attributes are a projection, not a sync protocol

Documented: string key-value per participant, updates per key, synced to later joiners, 64 KiB in total, not meant for updates more than every few seconds, change events on all SDKs. Not documented: ordering and conflict resolution for several writers; reserved key prefixes. So it is last-writer-wins state, not a log.

Allowed content: `lk.agent.state` (listening, thinking, speaking from the run state and the TTS queue), `robotelos_role`, `robotelos_owner_identity`, `robotelos_agent_version_id` (as earlier version), a flag "obligation open".
Never: answers, cursors, account or tenant identifiers, tokens, anything a client must trust.

Trust: attributes set in the token or by the server (`UpdateParticipant`) are server-controlled. Attributes a client sets itself need `canUpdateOwnMetadata`; the gateway's user token does not grant it, and must not. A data packet's sender identity is set by the server and is evidence, never authority (protocol section 12.4); the mapping from LiveKit identity to a Robotelos party comes from the server-minted token, never from a payload.

### 4.4 Text path and attribution

The console keeps its own protocol connection (decision D4). A pure WebRTC or IMS client without one needs the protocol over the lane (4.2, commands) with the gateway as the server-side peer. That is slice L5 and only when a requirement exists. In multi-party rooms the gateway submits commands for the speaking party (section 11.1) and records unknown speakers as session-scoped parties (`speaker_1`, section 11.2), instead of holding N user tokens.

## 5. Decision needed: where the media edge runs

| | A. Go-native (today) plus `voice/worker` | B. TypeScript edge agent from the earlier version, speaking RoboCoP |
|---|---|---|
| Dispatch, agent kind, state, transcription streams | worker protocol and SDK calls by hand (L1, L2) | free from the Agents framework |
| VAD, turn detection, interruption, noise cancellation | ours or absent (V3 has no agreed design) | free, already hardened in production |
| Language and runtime | one Go codebase, one more container | a second language runtime and a protocol client in TypeScript |
| Fits "Go greenfield" | yes | the edge is a replaceable transport, but it is new TypeScript |

### 5.1 Check of option B (desk review, 2026-11-19)

Read `apps/livekit-agent` at `origin/main`, the protocol client in Go, the schema and the licenses. Nothing was run.

**The seam in earlier version is narrow.** `RobotelosVoiceAgent` (951 lines) talks to the backend through one singleton, `AgentRuntimeClient`, with two operations: `openConversation` (in `onEnter`) and `sendUserTurn` (in `onUserTurnCompleted`, then `throw new voice.StopResponse()`). Every reply is spoken with `session.say()`; `llmNode` produces nothing. So the Agents framework is used for exactly what Go lacks (job dispatch, VAD and turn detection, interruption, playout, the transcription streams, agent state) and not for any model call. A RoboCoP edge would replace these two calls and speak committed agent messages with `session.say()`, the same shape as `voice.Session`.

**What changes in meaning.** earlier version gets one streamed answer per turn and speaks it clause by clause before the stream closes (`speakable-clause.ts`, saves 1 to 3 s). RoboCoP delivers committed messages after the narrator's claim check (design decision "speak only verified text"). The reply is no longer the response of the call but an event of the subscription, possibly from another participant. `speakable-clause.ts` and the `data-voice-hint` handling (`deterministic`, `allowInterruptions`) have no counterpart; per-utterance interruption policy would need a field on the message or an ephemeral frame, which is not designed.

**What B does not give for free.**
- No TypeScript RoboCoP client exists. The Go client is about 1,400 lines (`client`, `follow`, `reliable`, `conversation`) plus the view reducer; the JSON schema (`protocol/schema`) can generate types, and the WebSocket binding is one JSON text frame per message. Client conformance for other languages is not built (`sdk-strategy.md`), so a TS client would be checked only by scripted tests against `robotelos dev up`.
- Several humans: an `AgentSession` binds to one participant, and a second one crashes the worker (`lk.agent.session` byte stream handler registered twice; documented in earlier version `participant-listener.ts`). earlier version works around it with a separate STT and VAD per participant. L3 is therefore hand work in TS as well.
- The signed-grant exchange of finding 6 is needed in both options (server side).

**Licenses and operations.**
- `@livekit/agents`, `@livekit/agents-plugin-silero`, `@livekit/rtc-node`, `livekit-server-sdk`: Apache-2.0 (npm registry).
- `@livekit/noise-cancellation-node`: "See https://livekit.io/legal/terms-of-service", proprietary and a LiveKit Cloud feature. It would need a recorded decision (AGENTS.md, "Licensing"); the edge can run without it.
- `scripts/dependency-licenses.ps1` covers Go only; an npm edge needs its own check first.
- earlier version has no `LICENSE` file at its root on `origin/main`; copying code (`voice-profile`, `speakable-clause`, `participant-listener`) needs a licensing statement first.
- Runtime: Node on Debian (glibc, native bindings), one forked process per job. earlier version comments report native aborts (`libc++abi: terminating`, `mutex lock failed`) from unhandled emitter errors; they are survivable with listeners, but it is an operational cost the Go gateway does not have.

**Result.** B is feasible and shrinks L1, L2 and the turn taking part of V3 to configuration plus a protocol client. It does not remove L3, and it adds a second language, an unchecked license area and a protocol client without conformance. The decision depends on how much barge-in and turn detection quality the product needs, which no one has measured.

**Spike that decides it** (one day, scratch directory, credentials from the environment only, nothing committed):
1. A TS `AgentSession` with Inference STT and TTS, `turnDetection: 'vad'`, no LLM, joined as a worker under an `agentName`; a second console session in the same conversation (Go console over WebSocket).
2. A 150-line TS client: `initialize`, `subscribe`, `submit_message` with a `command_id`, apply frames; speak each committed agent message with `session.say()`.
3. Measure against the Go PoC for the same German sentence: end of speech to message in the conversation, message to first audio.
4. Interrupt the agent mid-sentence and read what the framework reports as played (the "interrupted, how much was played" marker of V3).
5. Close the browser and see what the worker does (finding 4) and what the room does.

Lean (not a decision): do L1 and L2 in Go, since they are small and valid under both options, and run the spike before V3 is designed. The ports (`voice.STT`, `voice.TTS`, `voice.Transport`) stay the seam either way; if B wins, the Go gateway remains for headless and server-side calls.

### 5.2 Principles for the edge, greeting and speech output (2026-11-19)

Decisions of the owner on 2026-11-19: the narrator exists once, in the Robotelos runtime; visual extras are A2UI; with several listeners the strictest channel decides the main text. Everything else below is proposal.

### Rule: the edge generates no text

Whether the edge is the Go gateway or a TypeScript agent, it contains no model and no prompt (decision D6, "the same text is spoken and shown", "progress text is generated once"). Reasons: the claim check runs on the narrator's text; a second text producer would bypass it, and the journal could no longer show what the person heard. In the TypeScript option `llm_node` is a relay: it waits for the committed agent message related to the turn (relation `robotelos.reply`) and yields it unchanged. Messages that belong to no turn (greeting, progress, other participants) go through `say()`. Enforced by a dependency rule (Go: `internal/architecture`; TypeScript: a lint or dependency check, since no LLM client may be imported) and by a test: spoken text equals journal text; an interruption writes the played part into the journal as a marker, never a different text.

Allowed in the edge, all deterministic: speakability of text (strip markup, split clauses, numbers and abbreviations as in earlier version `speakable-clause.ts`), voice and language from configuration, correlation of a reply to its turn, non-verbal signals (thinking sound, `lk.agent.state`), and a fixed, configured "technical issue" sentence.

### Greeting and the two earlier version calls

The protocol has no greeting. `server.Agent` has `Reply` (after a user message) and `Resume` (after an answer); in groups an agent answers only when mentioned. Mapping of the earlier version calls:

| earlier version | Robotelos |
|---|---|
| `sendUserTurn` (request and streamed response) | `submit_message`; the answer arrives later as a committed message of the subscription, related by `robotelos.reply` |
| `openConversation` (opener, lease, `alreadyOpened`) | no counterpart; proposed: when a session starts (`robotelos.session`, reserved, not built) the server runs one agent turn with the reason "opened", idempotent per session id; the result is an ordinary committed message, so text clients see the greeting and the call speaks it by the normal path; text is configured per agent (fixed, or written by the narrator) |

A fixed greeting can be sent as pre-synthesized audio (`say(audio=…)`, TTS cache) to save the first TTS latency (LiveKit documentation).

### Output profile

The narrator does not write two texts, but it knows for whom it writes. The server derives an **output profile** per turn from the presence of the conversation (client kind and output kinds of each listener; a gateway reports limits such as maximum text length) and passes it as narrator context. Capabilities are hints, never authority, and there are no silent downgrades (protocol section 9).

- **Several listeners (call and app):** the strictest channel decides the **main text**. If a voice listener is present, the main text is speakable: short, no URLs, no markup that needs reading out.
- **Links, images, buttons, long detail:** separate parts of the message, rendered as **A2UI** (decision of the owner) with the plain-text fallback the protocol already derives. A link is an A2UI element that opens a URL; the main text refers to it without the address ("I put the link in the app"). Support of a link element in the basic catalog is not verified.
- **Check by code:** a validator checks the profile (length, no URL in the main text). On a violation the text is generated once more; if it still fails, a deterministic shortening applies. The speech sanitizer in the edge is only a safety net.
- **Voice only (no visual listener in the presence):** the narrator gets the fact "no visual client". It offers to send the link by mail or SMS, or reads a short address. "I sent it to the app" may be said only when the presence shows a visual client; otherwise it would be an unsupported claim.
- **Latency:** speaking starts after the claim check. Streaming narration needs per-clause checking on the server (the frame kind `token_delta` is named, not built); it is a server slice, not an edge feature.

### Call and app at the same time

Both are clients of the same person in the same conversation, each with its own protocol connection (D4). Messages, A2UI surfaces, images and buttons reach the app through its normal connection; the call carries audio and captions. A tap answers with `answer_obligation`, speech is bound by the agent, the first valid answer wins (protocol slice P). The LiveKit data channel carries captions, state and progress only. It is not the main path for links, buttons or images: it would be a second delivery path for the same content, reliable packets are limited to 15 KiB, and there is neither persistence nor resume. Only clients without their own connection (IMS, pure WebRTC; slice L5) get the protocol over the lane, with numbered text options instead of buttons and images by reference.

### 5.3 Test and evaluation

**LiveKit tooling** (documentation fetched 2026-11-19): *Agent Simulations* is a LiveKit Cloud service run with `lk agent simulate`. An LLM-driven simulated user follows a scenario (`instructions`, `agent_expectations`, `userdata`), a judge returns pass or fail with the transcript; `--samples` and `--pass-rate` repeat scenarios, pass@k and pass^k are reported. Text mode tests logic without audio. Audio mode speaks over a real track and reports latency (p50, p95, p99 per stage), turn taking (early replies, barge-in, false interruptions), word and character error rate and entity recall; `--background-noise`, `--low-quality-microphone` and `--packet-loss` degrade the simulated user's audio. The target is a local worker, a registered agent (`--agent-name`) or a phone number.

For Robotelos:
- The documentation names only the Python and Node SDKs and does not address agents outside the Agents framework. Whether a Go worker works is unknown and needs a try. `server-sdk-go` v2.19.0 has an `AgentSimulationClient` (create, get, list, cancel runs), so CI could drive runs.
- The simulator sets no job metadata, room metadata or attributes, only `userdata`; the signed grant of L2 therefore needs a test path in which the worker opens its own test conversation.
- LiveKit's pytest and Vitest helpers are said (third-party claim) to test text only; they matter only for the TypeScript option.
- Costs: tokens for simulated user, agent and judge; audio runs in real time.

Layers:
1. **Deterministic (level 0, exists):** a real `livekit-server`, fake inference, simulated caller that publishes known PCM (`voice/livekit/e2e_test.go`). To add: closing the browser, packet loss, end of session (finding 4); protocol scenarios with `channel: voice` checked against the journal; for L5 the conformance suite over a lossy transport using `protocol/conformance/faults.go`; profile tests (no URL in the main text when a voice listener is present, the visual claim only with a visual listener).
2. **Live, same scenarios (level 2):** the simulated caller speaks the scenario lines (synthesized), measuring end of speech to first audio per stage, word error rate, interruption latency; the same metrics as LiveKit's audio mode.
3. **Outer loop:** LiveKit Agent Simulations once the worker (L2) stands: persona variety, judge, impairments. It replaces neither layer 1 nor 2.

earlier version has a model to follow: `packages/synthetic-participant` (simulated humans joining as participants, with persona, goal and mock user).

### 5.4 Own Go agent SDK (decision of the owner, 2026-11-19)

The owner wants to hold the agent SDK in Go and optimize it for Robotelos, built on `server-sdk-go` and `livekit/protocol`. This favours option A of section 5; the TypeScript edge stays a possible comparison, not the plan. It does not change the decision of 2026-11-14 in `voice-e2e-plan.md` ("do not copy and do not depend on the community SDK"); it replaces "if needed" with "intended".

**Community SDK `am-sokolov/livekit-agent-sdk-go` (read, cloned to a scratch directory, tests not run):** Apache-2.0; one author, 11 commits, no release, last push 2026-02-09; built on `livekit/protocol` v1.40 and `server-sdk-go` v2.11 (this repository: v1.54.0 and v2.19.0). `pkg/agent` is about 13,000 lines without tests; the worker core is small, the rest is unrelated (media pipeline, quality controller, load prediction, multi-participant coordinator). The README lists no voice features. `go vet` reports copy-lock findings in `participant_permission_manager.go`; registration logs use `[DEBUG]` at info level. It already lags the protocol: agents-js sends `deployment` in `register`, the community SDK sends `namespace`. Use it as a reference for lifecycle edge cases (reconnect, drain, job recovery), not as a base. If single files are ever taken, Apache-2.0 requires the license text, a notice of changes and the NOTICE entry, and AGENTS.md requires a recorded decision.

**Worker wire protocol (read in agents-js `worker.ts` and the community SDK; not run against a server):** WebSocket to `<url>/agent`; header `Authorization: Bearer <JWT>` with the video grant `agent: true`; binary protobuf `WorkerMessage`; the first message is `register` (type, `agent_name`, `deployment` or `namespace`, allowed permissions, version); then status updates with load and ping and pong; a job assignment carries the token to join the room. `livekit/protocol/agent` provides `BuildAgentToken` (kind AGENT, attributes, metadata) and job token parsing, so the plumbing is official.

**Scope against agents-js (non-test lines):** `worker.ts` and `job.ts` about 2,000; `voice/` about 31,000; `llm/` about 12,900; `inference/` about 9,300 (the Go STT and TTS clients are about 290 lines); `ipc/` about 1,800.

| Layer | Own it? | Note |
|---|---|---|
| Worker (register, availability, assignment, load, drain, reconnect) | yes | small; compatibility test against `livekit-server --dev`, smoke test against Cloud |
| Job context (join with job token, end, metadata) | yes | with the signed grant (finding 6) |
| Session core ("AgentSession-lite") | yes | no model, no tools, no chat context, no handoffs; turn detection, interruption, playout tracking with played position, speech handles, `lk.transcription`, `lk.agent.state`; speaks committed messages only (rule in 5.2) |
| VAD and turn detection | later | first provider endpointing plus an energy gate (D5); Silero needs ONNX (native); LiveKit's turn detector model is under the LiveKit Model License, not on the permissive list, so it needs a recorded decision |
| Noise cancellation | no | proprietary, LiveKit Cloud |
| Process pool (`ipc`) | no | Go: goroutines; each session needs `recover` and resource limits |
| Resampling | open | libsoxr (LGPL) is a temporary PoC dependency |

**Risks:** the worker protocol is in `livekit/protocol` but moves (see `deployment` and `namespace`); new features (agent simulations, new agent states) reach Python and TypeScript first, and whether Agent Simulations can drive a Go worker is unknown; no process isolation per job.

**Status of W1 (2026-11-19): the worker is built.** Package `voice/agent` (`worker.go`) with the fake `voice/agent/agenttest`. It reimplements the behaviour of the agents-js worker (Apache-2.0; no source copied, credit in the package comment): `/agent` WebSocket with the `agent` grant, registration first, heartbeat with a pong deadline, load and status reports (a draining worker reports full), job offers with accept or reject (an unanswered offer is rejected; agents-js only logs it), assignment with a timeout (agents-js leaves the pending entry), termination, report of running jobs after a reconnect, held job status while unregistered, retries with a growing delay, drain with a timeout, panics in the request and job functions contained. Differences from agents-js: the default load is the share of `MaxJobs` in use, not the CPU; no HTTP health server (`Healthy()` is there for one); `GoAway` is logged and not handled; `Draining` and `JobCount` of the status message are not sent.

Tests: 23 behaviour tests (27 cases with subtests) against the fake (96% of the statements, `-race`, repeated; four mutations of the worker were each caught) and one test against a real `livekit-server` v1.8.4 in a container (testcontainers-go, build tag `integration`). The container test shows: the server registers the worker, an explicit dispatch with another agent name does not reach it, the job offer carries room and metadata, and the **job token carries the accepted identity, name and attributes and the participant kind `agent`**. That answers the question of finding 2 for the worker route (the kind is assigned by the server, no self-minted kind needed). Still open from W0: `lk.agent.state` and the stock UI, and the same against LiveKit Cloud. Joining with the job token and the closing of the room are shown in 5.5.

Added after the first commit: `Job.Join` (join the room with the job token; the returned context ends when the room is gone, as in agents-js), container tests that join the room with a person and an agent (fixed ICE ports through the mapping), and `voice/livekit` joins with `BuildAgentToken` (kind agent, attribute `robotelos_role`) so that its rooms close. The room-close and join tests are in section 5.5.

Not yet: the metadata contract with the signed grant (rest of W1), per-session `recover` and limits of the agent itself, and the handler of `GoAway`.

**Slices (replace L2 with W0 to W3):**

| Slice | Content | Done when |
|---|---|---|
| **W0** spike (about one day, scratch directory, credentials from the environment) | A Go worker registers at a local `livekit-server --dev` and at a Cloud project, accepts a job, joins with the job token | kind AGENT and `lk.agent.state` show in the stock UI; written down: whether a room with only an agent closes after the person leaves (finding 4), and `namespace` versus `deployment` |
| **W1** | `voice/agent` worker package: register, availability, assignment, load, drain, reconnect; metadata contract with the signed grant | `lk dispatch create` or the earlier version web app puts a Go agent in a room; a forged or replayed grant is refused |
| **W2** | Session core with reply relay, speech handles, interruption marker (played position), `lk.transcription` | the interruption scenarios pass at level 0; the journal holds the played part |
| **W3** | Turn detection and VAD behind the existing ports | measured at level 2 against the Go PoC and, if built, the TypeScript spike |

### 5.5 Local server, and the call is not the work (2026-11-19)

**Is LiveKit Cloud needed?** Not for the architecture. Everything the worker route needs ran against a local `livekit-server` v1.8.4 in a container: registration, explicit dispatch, job metadata, the job token with the agent kind, joining the room as agent and person, room closing. What needs Cloud today:

| | Needs Cloud? | Alternative |
|---|---|---|
| Rooms, audio, data packets, attributes, text streams, worker dispatch, SIP | no (open source server; SIP is a separate open source service) | run it yourself; production needs TURN, TLS, a Redis for several nodes and operations |
| LiveKit Inference (the STT and TTS gateway) | yes, and its protocol is undocumented | the `voice.STT` and `voice.TTS` ports take an adapter that calls a vendor with its own key, or a local model |
| Agent Simulations (`lk agent simulate`) | yes | the own simulated caller (section 5.3) |
| Noise cancellation, Cloud agent hosting, hosted observability | yes | not needed; the worker is self-hosted either way |

So the tests of Robotelos's own behaviour can run against a local server in CI; Cloud is needed for Inference and the simulation service, and as the production target if the owner chooses it. The worker against Cloud (registration, deployment, `worker_token`) is still not run.

**The room is the call, not the work.** Closing the room ends the voice session and nothing else:
- A closed room ends the job (the worker's job context), the gateway session ends, the protocol subscription and the speech stream close. A disconnect cancels nothing (INV-08; `TestDisconnectDoesNotCancelTheAgent` in `protocol/e2e`). Goals, Tasks and AgentExecutions are durable in the engine (ADR 0002) and know nothing about rooms.
- What happens after the call is committed to the conversation as ordinary messages, outcomes and obligations. The app or any text client sees it; with nobody listening, the presence says so and no progress text is generated (slice P).
- When the person calls again or opens the conversation, the opening turn (slice G) can say what happened meanwhile, from the facts of the conversation.
- The end of a call is a fact of the conversation: `robotelos.session` ends (reserved, not built). A person who comes back within the room's departure timeout rejoins the same room and job; after it, a new room and job (a new session of the same conversation).
- Test to add at level 0: close the room while a run is working; the run completes and its result is in the journal; the call's session is ended.

**Measured against the local server (v1.8.4, rooms with `emptyTimeout` and `departureTimeout` of 3 s):**

| Case | Result |
|---|---|
| Agent joined with the job token (kind `agent`), person leaves | the server closes the room about 3 s later; the agent is disconnected; the job ends when the worker lets the room's disconnect end it (`Job.Join`) |
| Agent joined as a plain participant (what `voice/livekit` did) | the room is still open 15 s later with one participant: finding 4 is real |
| Agent joined with a self-minted token from `protocol/agent.BuildAgentToken` | kind `agent` is honoured and the room closes; `voice/livekit` now uses it |

This holds for the open source server. Whether LiveKit Cloud behaves the same is not verified.

### 5.6 What was built test first (2026-11-19, second round)

Every item has its tests written before the code and was checked by at least one mutation of the code.

| Item | Where | What it shows |
|---|---|---|
| Presence in the session | `voice.PeopleReporter`, `Session.Grace`, `Session.JoinTimeout`, gateway `Config.Grace` and `JoinTimeout`, `livekit.Transport.People()` | a session ends when the last person has been away longer than the grace, or when nobody comes; a person who returns in time keeps it; a call that reports no presence is not touched; the conversation stays usable. Against the local server: the session ended 1 s (the grace) after the person left the room |
| Eval SDK: channel | `e2e.Channel`, `UserSide`, `Said`; `RunResult.Voice`; `Report.Channel`, `Metrics.MeanWER` and `Utterances`; `evals.WordErrorRate` | the runner speaks through a channel and judges the same criteria on the journal; it records what was said, what the system heard, the word error rate and the channel's own metrics; a channel that cannot be opened or spoken into is a technical error and no failure of the system; speech that is not recognized fails the run and shows a rate of 1 |
| Eval SDK: HTTP channel and flags | `e2e.HTTPChannel`; `robotelos-e2e --channel voice --caller-url --caller-token-env --voice-robotelos-url --language --listen --first-wait` | the runner stays free of media code; tokens are read from the environment and never printed or written to a report. A voice run can be compared with a text run through the existing `--baseline` |
| Voice caller | `voice/caller` (call, speech detector, HTTP API, gateway client), `voice/livekit.Person`, `voice/cmd/voice-caller` | the simulated person asks the gateway for a session, joins the room, speaks synthesized speech and measures it |
| Signed grant | `voice/agent/grant` (`Issuer`, `Verifier`, `MemoryReplayStore`, `Gate`) | HS256 only, audience, expiry, single use; a job without a valid grant is rejected by the worker; the room's attributes carry no account |

Measured on the whole chain against a local `livekit-server` (container, fake inference for the speech services, mock agent): the caller spoke for 600 ms, the agent's first audio came 970 ms after the end of the speech, the agent spoke for 839 ms, and a text client of the same person saw the words and the answer. This proves the pipeline, not model quality; the numbers are one run.

The whole chain also runs locally without LiveKit Cloud: `pwsh voice/scripts/chain-e2e.ps1` starts a LiveKit server, a mock Robotelos server (`protocol/cmd/robotelos-mockserver`), a fake speech service (`voice/cmd/voice-fakeinference`, the recognizer hears verbatim what the caller announces at `/_script`), the gateway and the caller in containers, and runs `robotelos-e2e` over text, over voice, and over voice against the text report as the baseline. First run: text and voice pass, word error rate 0, no regression. The plan for continuous quality tests built on it is [voice-quality-test-plan.md](voice-quality-test-plan.md).

Not yet:
- Spec level: `channel: voice` in the spec itself, per-utterance language, `hangup`, `rejoin` and `barge_in` utterances, and criteria on the voice metrics (a word error rate bound, a latency budget). Today the channel is chosen for the whole run with a flag and the metrics are reported, not judged.
- A deterministic "verbatim" fake of speech recognition that gives the spec's words back to the runner's chain without scripting it in the same process. The test script texts today.
- The grant is not yet issued by the Robotelos server nor exchanged for a principal; the worker mode in `voice-gateway` does not exist yet, so nothing uses `Gate`.
- Container tests of the worker, the caller and the room are not part of CI (build tag `integration` for the worker; the LiveKit tests need the container script).

### 5.7 Research on testing and evaluating voice agents (2026-11-19)

Sources: vendor material (Cekura, Hamming, Coval, Retell; self-reported, no independent benchmark of their metrics found) and papers (read as abstracts or search excerpts unless stated; read them before relying on a number).

**What the sources agree on**
- Measure in layers: components (speech recognition, synthesis, latency by stage), conversation behaviour (turn taking, barge-in) and a **grounded outcome** checked against the state of the backend, not the agent's own claim (τ-bench, τ-Voice, EVA-Bench). The review "Evaluating Real-Time Voice Agents" (arXiv 2609.30798) proposes a report of Timing, Recovery after disruption and Grounded outcome, with a fourth axis for several speakers.
- Reliability over single results: **pass^k** (all k trials succeed) next to pass@k. EVA-Bench reports a median gap of 0.44 between them; τ-bench found gpt-4o under 25% at k=8 in retail. A stochastic user simulator mixes its own variance into the result, so simulations are checked for simulator errors and regenerated (EVA-Bench).
- Text against voice on the same tasks (τ-Voice, ICML 2026): about 85% pass@1 as text, 31 to 51% as voice, 26 to 38% with noise and accents; 79 to 90% of the failures were the agent's behaviour, not recognition.
- Perturbations, not only clean audio: accent, noise, low-quality microphone, packet loss, speaking speed, disfluency (Full-Duplex-Bench-v3). Report the drop per perturbation (EVA-Bench: up to 0.314).
- Interruptions are their own test class: pauses, backchannels, barge-in, recovery after an interruption (Full-Duplex-Bench, IHBench), state updates under interruption (EchoChain).
- Percentiles instead of means, per stage. Vendor guide values (Hamming, self-reported): time to first word under 400 ms good, over 800 ms critical; turn latency P95 under 800 ms good, over 1,500 ms critical; word error rate under 5% enterprise grade, over 15% poor; barge-in recovery over 90%. The human reference is a turn gap of about 200 ms. The MOS thresholds on Hamming's page contradict each other.
- Start small (a happy path, an interruption, a tool call), then grow; simulation misses live traffic, so replay real calls and monitor production (Cekura). Load: raise concurrency in steps, find the break, check recovery, compare latency and quality at low and peak load (Retell, Future AGI). Regression: a baseline per version, a gate on the metrics (Hamming, Coval).
- Judges: transcript judges agree well with humans when the transcript is accurate (C3: correlations above 0.87); they miss paralinguistics (TRACE); audio judges add non-lexical signal but are opaque, costly and sometimes less stable when audio and text are combined (LALM-as-a-Judge). Calibrate against human labels before a judge gates anything.

**What the eval SDK has and lacks** (`robotelos-e2e`, `runtime/internal/evalkit/e2e`, `evals`)

| Have | Lack, by value |
|---|---|
| runs per spec, pass^k, baseline comparison, evidence levels L0 to L4, state criteria through the inspection, voice channel with said/heard/WER and caller metrics | 1. spec-level voice (`channel`, language per utterance, `hangup`, `rejoin`, `barge_in`, pauses, backchannel, disfluency modifiers) and criteria on entities (names, numbers, dates must arrive right) instead of word error rate alone |
| | 2. a text against voice report that sorts a failure into asr-induced (the entities were misheard) and agent behaviour (they were not) |
| | 3. latency by stage with percentiles from traces (`traceparent` is already sent): end of speech, final transcript, message committed, answer committed, first audio |
| | 4. pass@k and pass^k side by side with confidence intervals; a simulator-error check for model-played personas |
| | 5. a perturbation suite with the drop per perturbation (noise, microphone, packet loss, voice and speed) |
| | 6. judge calibration (human labels, agreement as Cohen's kappa); deterministic checks stay the gate |
| | 7. specs from real conversations (the journal is a good source; remove personal data; LiveKit also has `CreateScenarioFromSession`) |
| | 8. voice load test with cached audio |
| | 9. Robotelos scenario packs: hang up and the result arrives later in the journal; a spoken approval is no authority (a diarized speaker never answers an obligation by itself); several speakers with attribution |

## 6. Slices

| Slice | Content | Done when |
|---|---|---|
| **L1** | Agent attributes and `lk.agent.state`; captions as `lk.transcription` (keep `robotelos.caption` until the console moves); `lk.chat` as input; participant-left handler with grace; explicit room options; 15-minute user token | the stock LiveKit React components show state and captions of a Robotelos agent in a LiveKit Cloud room; a test closes the browser and the session ends |
| **L2** (see W0 to W1 in 5.4) | `voice/worker`: register under an `agentName`, accept jobs with identity, name and attributes; metadata contract with a Robotelos-signed grant (conversation, party, expiry, single use) | `lk dispatch create` or the earlier version web app puts a Go agent into a Cloud room; a forged or replayed grant is refused |
| **L3** | One listener per human, speaker attribution, `robotelos.session`, gateway as a namespace principal (section 11.1) | two humans in one room are two parties in one conversation |
| **L4** | Ephemeral frames spoken, choices by voice, barge-in with the interrupted marker (needs V3b and protocol slice P status; barge-in without the marker is built, V3a, off by default) | the interruption and choice scenarios pass |
| **G** (server, before or with L2) | Greeting: a session start (`robotelos.session`) runs one idempotent agent turn "opened"; per-agent configuration (fixed text or narrator) | the greeting is one committed message seen by a text client and spoken in the call; a second start of the same session adds none |
| **O** (server) | Output profile from presence, narrator context, validator with one regeneration, "no visual client" fact, links and extras as A2UI parts | with a voice listener the main text has no URL and stays within the limit; the app shows the link as A2UI; voice only offers mail or SMS |
| **L5** (core built, see voice-quality-test-plan.md) | RoboCoP over data packets for clients whose only connection is the room (`protocol/transport/lane`, `voice/bridge`, `voice/datalane`) | an IMS or pure WebRTC client completes a conversation, including resume after a drop |

Each slice states, in its own test, what a dropped packet, a replayed grant and a stolen attribute do.

## 7. Not verified

- A self-minted AGENT kind in a token (not needed for the worker route: the job token carries kind `agent`, shown against livekit-server v1.8.4).
- Whether LiveKit Cloud closes a room that holds one plain participant.
- Worker against LiveKit Cloud: path, authentication and registration were run only against a local livekit-server v1.8.4 (5.4, status of W1).
- RPC payload limit.
- Whether LiveKit Cloud can host a Go agent (a self-hosted worker works, as earlier version runs on ECS).
- Whether `llm_node` as a relay gives "thinking" state, barge-in during the wait and truncated transcripts (expectation from the documentation, to be shown in the spike).
- Aligned transcripts (`useTtsAlignedTranscript`, Cartesia and others) as the source of the "how much was played" marker.
- A2UI link element in the basic catalog.
- Whether Agent Simulations can drive a Go worker.
- Forum reports on `@livekit/agents` 1.5.3 (interruption before playout, reportedly fixed in 1.6.1) are search results, not checked.
- All of section 3 against a live project; the findings come from reading code and documentation.
