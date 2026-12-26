# Protocol slice P: progress and option obligations, built together

> Status: TARGET | 2026-11-25 | Decisions of the owner of 2026-11-14 (section 1). Built: P1 to P4, by its own status paragraphs of 2026-11-14 (not rerun). Path pinned by a migration.

Status when written: design for agreement, 2026-11-14. Nothing is built. It joins slice 1 (progress) and slice 4 (obligations with options) of `conversation-model-plan.md` into one protocol slice, so that ephemeral delivery, presence, surfaces and answers by tap or by voice are tested together. It is the protocol groundwork for `voice-e2e-plan.md` (slice V5).

## 1. Decisions taken so far (project owner, 2026-11-14)

| Topic | Decision |
|---|---|
| Surfaces | Only surfaces that code derives from the choices, rendered as A2UI 1.0 (the format of slice 1 of the protocol). No freely generated UI for now. |
| Wording | One text for everything the agent says: the same text is spoken and shown. A separate spoken variant is not built now. |
| Answer race | The first valid answer wins. A spoken or typed answer needs no confirmation when it can be assigned unambiguously to one obligation and one option. |
| DTMF | Later. |
| Order | Progress and option obligations together, so that the protocol is exercised as a whole. |
| Text generation | Generated once, identical for all clients (progress design, 2026-11-14). |

## 2. What exists

Built in the protocol (`protocol-slices.md`): the `robotelos.obligation` state event (kind `approval`), `robotelos.answer_obligation` with expected version and digest, a derived `robotelos.surface` (A2UI messages plus a plain-text fallback), the agent port with `Reply` and `Resume`, groups, receipts. Not built: input and choice obligations, ephemeral frames, presence, capability-based choice of surface format.

## 3. Part A: ephemeral frames, presence, progress

### 3.1 Why
While work runs, a client that is listening (a voice call, a live chat) should hear what is happening. A client that is not listening gets nothing: no model call, no stored message, no retention burden.

### 3.2 How

1. **Ephemeral frame** on the wire: `{"type":"ephemeral","conversation_id","kind":"progress","key":"<run>/<milestone>","data":{"text":...}}`. It has no cursor, is not part of the view or the snapshot, is never replayed after a resume (INV-12), and is negotiated as capability `ephemeral_frames` in `initialize`. Kinds now: `progress`; `typing`, `partial_transcript` and `token_delta` are named but not built.
2. **Delivery across servers.** The server delivers to the local subscribers of the conversation that are members. When several servers run, the producer publishes the frame on a Postgres `NOTIFY` channel and every server forwards it to its own subscribers. The text is never written by a server.
3. **Presence.** A table `robotelos_presence` (account, conversation, connection, client kind, output kinds, lease until). The server writes a row when a subscription starts, renews it by heartbeat, and removes it at unsubscribe or disconnect. A row that is not renewed expires. Row level security by account, a pgTAP test, and a read-only role for the engine. The in-memory store gets the same interface for tests.
4. **Producer: the engine.** At a milestone (plan admitted; step *i* of *n* done, except the last, which the final result reports) the engine creates a ledger entry `p/...` for a provider `progress.emit`. The provider (a) checks presence and returns at once when nobody listens, (b) otherwise starts a short, disposable goroutine with a time limit that has the narrator write the text once (new assertion `PROGRESS`, claim check as before) and publishes the frame, and (c) returns without waiting. Any error is swallowed: a progress message is best effort and never stops the run. After a crash the entry is not repeated: **at most once**.
5. **Policy** in the engine configuration: from how many steps on (default 2), at most how many per run (default 3), off. Per channel and use case later.
6. **Clients.** The client SDK exposes ephemeral frames as a separate stream; the console shows the latest as a transient line; the voice gateway will speak it.

### 3.3 What it replaces
The earlier idea of progress as stored messages in the timeline (`conversation-model.md`, section 4, "Progress policy") and the idea that every server writes the text.

## 4. Part B: obligations with options, answered by tap or by voice

### 4.1 Why
A question with a few answers is the best test of a multimodal conversation: the same obligation is shown as buttons, read aloud, and answered by either.

### 4.2 How

1. **New obligation kind `choice`**: prompt, `options` (id, label, optional short description), single selection. `input` obligations stay out for now.
2. **Raising.** The agent turn gets a field `Choice` (like `Approval`). The server writes the obligation (open, version 1, responders = the person the agent works for, optional expiry) and the surface in the same transaction.
3. **Surface derived by code.** A2UI `ChoicePicker` from the basic catalog, built from the options only, with a plain-text fallback that numbers the options. A button carries the obligation id and the option id, nothing else. A client without A2UI support shows the fallback. Capability-based choice of surface format (slice 4 of the protocol backlog) is built here in its smallest form: surface if the client announced `a2ui/1.0`, fallback otherwise.
4. **Answer by tap.** `robotelos.answer_obligation` with `{kind: "select", option_id}`, `source: "ui"`. The checks stay: responder, open at the expected version, not expired, option exists. Exactly one answer is canonical; a second one is `STALE`.
5. **Answer by voice or text.** The speech arrives as an ordinary user message. Before any classification, the agent's interaction layer looks at the open obligations of the conversation addressed to this person (the "obligation binding" of `interaction-reliability.md`, section 3.2):
   - an exact or alias match of one option (label, number, "the second one") binds;
   - otherwise a model call restricted to the options, validated by code, may bind; the answer must name exactly one option;
   - anything else is not bound: with more than one possible obligation or option the agent asks again and names the choices.
   A bound answer is returned by the agent as an effect (`Answers`), not as a command from the user. The server executes it only if the message's sender is a responder, the obligation is open at the expected version and the option exists, and records it with `source: "voice"` or `"text"` and the id of the message it came from. Clients stay simple: the voice gateway only sends the message.
6. **After the answer** the surface is revised (selection marked, buttons disabled), the other modality is told by the agent's next message, and `Resume` continues the agent, as for approvals.

### 4.3 Race
Tap and voice may arrive together. The version check decides: the first valid answer is canonical, the other gets `STALE` or is simply not bound. No confirmation is asked when the answer was unambiguous.

## 5. Tests

**Protocol e2e, over all transports and PostgreSQL:**
- an ephemeral frame reaches a subscribed member, is absent from the snapshot and from a resume, and never reaches a non-member;
- two clients on two server instances get the same frame once and the narrator is asked once;
- presence expires when a client disappears; no listener means no narrator call;
- a choice obligation produces a derived surface with a fallback; a client without A2UI sees the fallback;
- tap wins and a later voice answer is `STALE`, and the other way round; a non-responder is rejected; an expired obligation is rejected; an unknown option is rejected;
- a voice phrase binds when unambiguous ("the second one", an exact label, a number) and does not bind when ambiguous ("yes" with three options, or two open obligations); no answer is invented.

**Scenarios (specs):** progress with a listener and without one; a run interrupted by a crash sends progress at most once; choice answered by tap; choice answered by a spoken phrase; the race; a progress message never arrives after the result. The spec format gets two small additions: an utterance can be a tap (`tap: <option>`), and a spec can declare whether a listener is present.

**Fakes:** the narrator and the interpreter stay scripted; the real models come with the Genkit adapter and are then judged by the same specs.

## 6. Steps, each verifiable

| Step | Content |
|---|---|
| P1 | Ephemeral frame, capability, client stream, e2e tests on all transports |
| P2 | Presence table, store interface, in-memory and PostgreSQL implementation, row level security, `NOTIFY` across servers |
| P3 | Engine milestones, `progress.emit` provider, narrator assertion `PROGRESS` and prompt v2, policy, scenarios |
| P4 | Choice obligation, derived `ChoicePicker` surface and fallback, answer by tap, e2e tests |
| P5 | Obligation binding in the interaction layer, `Answers` effect, validation and audit fields, scenarios including the race |
| P6 | Console: transient progress line and rendering of the choice surface; voice gateway integration follows in `voice-e2e-plan.md` |

## 7. What changes in the current design

- **Protocol:** a new push type, a capability, a new obligation kind with options, two fields on the agent turn (`Choice`, `Answers`), a `select` answer and source and via-message fields on answers, the choice-surface builder, a presence interface in the store seam (with a conformance test every store must pass).
- **Database:** one migration (`robotelos_presence`, row level security, role grants) and its pgTAP tests; no other table changes.
- **Engine:** `progress.emit` entries and the milestone logic; configuration; nothing else changes in progress or fencing.
- **Narrator and prompts:** the assertion `PROGRESS`, two fact kinds, prompt version 2.
- **Interaction layer:** obligation binding before classification; effects from `Decide` start here.
- **Docs:** `conversation-model.md` section 4 (progress), `conversation-model-plan.md` (slices 1 and 4 merged into this one), `voice-e2e-plan.md` (V5 depends on P).

## 8. Open points

1. Single choice only for now; `input` obligations and multiple selection later.
2. The agent binds voice and text answers (the NLU lives there) and the server validates; the alternative, clients matching phrases themselves, is rejected because it would duplicate the NLU in every client.
3. Progress: at most once, best effort, text generated once; a missing message after a crash is accepted.
4. Cross-server delivery by Postgres `NOTIFY` (payload limit about 8 KB, enough for a progress line); a table-polling fallback if that proves too tight.
5. The engine does not yet wait for an obligation: a choice raised by the agent turn is answered through `Resume`. Waiting inside a run (a durable wait on an obligation) is an engine slice of its own.

## 9. Status

**P1 built (2026-11-14): ephemeral frames.**

- Wire (`protocol/ephemeral.go`): push kind `ephemeral`, frame `{conversation_id, kind, key, data}`, kind `progress` with `{text}`, a limit of 4096 bytes of data, validation, and the client capability `delivery.ephemeral` (`EphemeralCapabilities()`); the server lists the feature `ephemeral_frames` and agrees it only with a client that asked. The JSON schema is regenerated.
- Server (`protocol/server/ephemeral.go`): a registry of live subscriptions, `Server.HasListeners(conv)` and `Server.PublishEphemeral(ctx, frame)`. A frame goes only to subscribers of this process that asked for ephemeral frames and are still members of the conversation, is never stored and is not part of any snapshot.
- Client: `Subscription.Ephemeral()` returns a bounded channel (the oldest frame is dropped when the consumer is slow); it closes when the subscription ends. `robotelos.Connect` asks for ephemeral frames.
- Tests (`protocol/e2e/ephemeral_test.go`, all four transports): the capability is negotiated; a frame reaches only listeners that asked and adds nothing to the conversation; two listeners get the same frame; a frame is never replayed to a later connection or a resume; it stops after unsubscribe; an outsider never receives it; invalid frames are refused. A mutation check (delivering to clients that did not ask) fails the test as intended.

Not built yet: presence across servers and delivery across servers (P2), the engine producer and the narrator assertion (P3), choice obligations (P4 and P5), console rendering (P6). Until P2, `PublishEphemeral` reaches only the clients connected to the same process.

**P2 built (2026-11-14): presence and delivery across servers.**

- Interfaces (`protocol/server/store/presence.go`): `Presence` (`Touch`, `TouchBatch`, `Leave`, `Listeners`), `EphemeralBus` (`Publish`, `Subscribe`) and `InterestBus` (adds `Watch`). Server `Config` takes `Presence`, `Bus` and `PresenceLease` (default 60 s). `server.EphemeralPublisher` is what a process without a protocol server (the engine) uses: `Listening` and `Publish`.
- Server: a client that asked for ephemeral frames becomes a listener while it is subscribed. The server first tells an interest bus it wants the conversation, then records the listener, and removes both when the subscription ends. All live listeners are renewed with **one batched call per interval** (two fifths of the lease, 24 s by default), not one call each. A frame published in one process is delivered to the local clients directly and to other processes through the bus, never twice to the same client.
- PostgreSQL (`runtime/dataplane/conversations/postgres`): `Presence` on `robotelos_presence` (migration `20261114120000`, **unlogged**, row level security by account, the engine may only read; reads always filter by account and must come from the primary). `Bus` with the two scale measures taken from DBOS and Centrifuge: sending is **coalesced** (frames are queued and sent every 10 ms in one statement, in order) and listening is **by interest** (64 notification channels by hash of the conversation; a process listens to a channel only while it watches a conversation on it, applied with LISTEN and UNLISTEN on one dedicated connection).
- Tests: one conformance suite per interface runs unchanged against memstore and PostgreSQL (presence, batch renewal across accounts, the bus, interest, a burst of 300 frames in order); a pgTAP test for the table (unlogged, policies, privileges); end to end with two protocol servers plus the engine role as producer on PostgreSQL. A mutation check (a server delivering its own bus frames twice) fails as intended. A test found and fixed one real error: the engine role could read another account's presence rows because the query did not filter by account.
- Gateway: `RequiredSchemaVersion` is `20261114120000`.

Limits: the bus is best effort and at most once, by design; presence is not replicated to standbys; the load of one renewal per 24 s per ephemeral listener has not been measured; a NATS or Redis implementation behind the same interfaces is the next step if PostgreSQL becomes the limit (`learnings-go-libraries.md`). Next: P3, the engine as producer.

**P3 built (2026-11-14): the engine as producer of live progress.**

- Engine (`runtime/dataplane/engine/progress.go`, `ProgressPolicy`): after the plan is accepted and after each step except the last, the engine records a progress Operation `p/<goal>/<milestone>` in the ledger and hands it to the provider of `engine.ProgressCapability`. The last step is the result and is reported by the reporter, so a run of one step reports no progress. A progress Operation can never fail a run.
- Provider (`runtime/dataplane/goalagent/progress.go`, `ProgressEmitter`): asks the shared presence whether anybody listens. If nobody does, nothing happens (no model call, no frame); the Operation then holds `no_listeners`. Otherwise a short goroutine has the narrator write the line once, checked against the milestone's facts (assertion `PROGRESS`, fact kinds `progress.plan_ready` and `progress.step_done`, prompt v2), and publishes it as one frame for every client of every server process. `Lookup` always reports the Operation as done, so a restarted engine never sends a line again: at most once.
- Scenarios (`runtime/internal/suites/scenarios/progress_test.go`, real PostgreSQL): a listener sees the plan line, then the first step line, and the conversation holds only the acknowledgement and the result; nobody listening costs no model call; a narrator failure never stops the work; a one-step run reports nothing; a crash right after a line was sent never repeats it.

**P4 built (2026-11-14): the choice obligation.**

- Protocol: obligation kind `choice` with `options`, `AgentTurn.Choice`, answer kind `select` with `option_id`, `source` and `via_event` on answers. `ChoiceRequest.Validate` allows 2 to 8 options with unique ids and labels.
- Server (`protocol/server/choices.go`): the agent's question is an ordinary message; the obligation and the A2UI surface (a card with a row of buttons) follow in the same commit. The surface is derived from the options only; a button carries the obligation id and the option id. The fallback text numbers the options. After the answer the surface is revised (selection shown, no buttons). Checks on a tap: responder, open at the expected version, not expired, option exists; a second answer is `STALE`.
- Client: `Client.SelectOption`, `robotelos.Conversation.Choices` and `Choose`; the projection carries kind, options and the selected option.
- Tests (`protocol/e2e/choice_test.go`, all four transports): derived surface and fallback, tap is canonical and a later tap is stale, unknown option and a wrong answer kind are rejected, a stranger cannot answer.

**P5 built (2026-11-14): voice and text answers bound by the agent.**

- The server gives an agent the open choices that the sender of the message may answer (`server.OpenChoices(ctx)`). The agent may return `AgentTurn.Answers` (an `AnswerEffect` with obligation, version and option). The server applies it only if the trigger message's sender is a responder, the obligation is open at that version, it has not expired and the option exists; otherwise nothing is written, so a tap that came first stays canonical. The answer is recorded with `source: "text"` and `via_event` (the message).
- Proposed change (2026-12-06, not built): a spoken answer binds only if this listener heard the question, shown by a `robotelos.heard` marker; the obligation then carries `question_event_id`. A tap and a typed answer are not affected. See [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md).
- The binder (`runtime/dataplane/goalagent/bind.go`) binds what is exactly one option's label, id or number ("2") in exactly one open choice, and leaves any other wording ("the second one", "die dritte") to a small question to a model, which names one of the open options or none (robotelos/robotelos#930). "yes", "no coffee", "tea or coffee" or a position that two open choices share do not bind and flow on to the normal handling.
- Tests: binder unit tests (clear answers bind, ambiguous or unclear ones never do), end to end on all four transports (a spoken answer is bound and recorded with its source and message, a later tap is stale, a tap that won is not overwritten by a later spoken answer).

**P6 built (2026-11-14): console.** The console asks for ephemeral frames and shows the latest progress line as a transient, dashed line under the chat (it disappears with the next message or after 20 seconds and is not part of the conversation). Choice surfaces render with the existing A2UI renderer; a tap goes through `SurfaceAction` to `Hub.Select`. Type-checked and built, not clicked through.

**Not built, and why (open after P1 to P6):**

- The agent that raises choices from a real run: `goalagent` does not raise a choice yet and the engine does not wait for an obligation (open point 5). Choices are raised by the mock agent only; the binder runs in `goalagent` and is tested there, but no scenario drives a choice end to end through the engine.
- A model-assisted binding (the second step of section 4.2, point 5) and asking again when an answer is unclear: only the exact binder exists. An unclear answer is handled like any message.
- `source: "voice"`: done. A message from a connection of kind `voice` carries `modality: "voice"` (set by the server), and the binder records the answer as `voice`.
- A spoken or written confirmation of a bound answer: the surface is revised, but the agent says nothing (a narrator fact for it is not written).
- Choice and answers on PostgreSQL are covered by the generic store suites, not by a choice scenario of their own.
- The capability-based choice of surface format: a surface always carries its fallback; a client that does not announce `a2ui/1.0` is not treated differently.
- `Resume` after a choice: a choice does not resume an agent turn.

**Review fixes (2026-11-14), after the Opus review of P1 to P6.**

- **B1:** the PostgreSQL array literal did not escape backslashes, which corrupted or dropped bus frames containing quotes, newlines or `<`. Fixed; a conformance case with such text runs against memstore and PostgreSQL, and a unit test covers the helper.
- **M1:** a progress line can no longer follow the result. `ProgressEmitter.Close(run, conversation)` is called by the reporter before it posts the result: lines of that run still being written are cancelled, and publishing happens under the same lock, so a line is sent before its run's result or not at all. Unit tests cover both directions; a later run in the same conversation is unaffected. Since robotelos/robotelos#770 the rule is per run: a conversation holds several open goals, and the result of one leaves the live lines of the others, also of a run that started earlier and still works.
- **M2:** `protocol/e2e/bind_test.go` now forges effects (unknown option, wrong version, unknown obligation), lets a tap commit between the agent's read and its answer, and lets the choice expire before the effect arrives. A mutation (removing the version check) fails these tests.
- **M3:** the server decides whether an effect was applied. If it was, the agent may word an acknowledgement (`Acknowledger`; the real agent has the narrator write it from a `CHOICE_ANSWERED` act). If it was not, the turn stays open and the agent answers the message normally without binding, so no message is swallowed. A crash between the answer and its acknowledgement can cost the acknowledgement only.
- **M4:** an agent may answer only the choices it raised (`RaisedBy` is checked). The server still checks structure, not meaning: whether the message means the option remains the agent's responsibility (see the open point below).
- **M5:** `Watch` gives its interest back when its context ends before the LISTEN is in force.
- **M6:** each client has a bounded queue and one writer, so a slow client loses frames and never blocks the others; membership is read once per frame.
- **M7:** `robotelos.Connect` no longer asks for ephemeral frames by default (`Options.Ephemeral`, `FromConn(..., WithEphemeral())`), so the voice gateway is not a listener. `Options.Kind` and `WithKind` name the client; the server keeps only short plain kinds. The gateway process now configures `Presence` and the PostgreSQL `Bus`. The engine side (`ProgressEmitter`) is still composed only in tests, because no production process runs the engine with the goal agent yet.
- **M8:** the voice control API needs a bearer token (`ROBOTELOS_VOICE_GATEWAY_TOKEN`, required unless `ROBOTELOS_VOICE_GATEWAY_INSECURE` is true: `true`, `1`, `t` or `TRUE`, with no loopback check; since issue #482 a value `strconv.ParseBool` refuses, such as `yes`, stops the start with exit 2, also when a token is set), listens on loopback by default, and accepts a `robotelos_url` only from an allow-list (`ROBOTELOS_ALLOWED_URLS`); the console sends `CONSOLE_VOICE_GATEWAY_TOKEN`.
- Also fixed: the `ApprovalsOpen` gauge for choices, a choice for an agent without an owner is refused, the `PresenceLease` comment, `console.exe` is ignored.

Still open from the review (not fixed): presence rows are personal data without a sweeper or an erasure hook; a presence renewal can re-create a row right after `Leave` for up to one lease; the progress key collides across replans of one goal; the binder knows positions 1 to 5 and matches internal option ids; binding is not scoped to the latest question; options are not read aloud unless the agent writes them into its question; the voice Dockerfile does not use the pinned Go toolchain; `source: "voice"` and the other deferrals above; load behaviour of NOTIFY and of presence renewal is unmeasured; the slow-client protection (M6) is not covered by a test of its own. M9 is recorded in `voice-e2e-plan.md` (libsoxr is temporary) and ADR 0008 does not yet place `voice/`.
