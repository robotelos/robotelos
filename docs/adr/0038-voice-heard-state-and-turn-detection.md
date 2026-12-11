# ADR 0038: Voice barge-in, heard state (V3b) and turn detection (V3c)

- **Status:** V3b Accepted (owner, 2026-12-06 and 2026-12-07); V3c Proposed. On 2026-12-06 the owner approved findings 1 to 4 (M2 `total_ms` and value checks, M7 `question_event_id`, M8 inverted bind rule, M11 with its store reader method), the model note (M11) and the recording limits of ADR 0040. On 2026-12-07 the owner told the agent to follow its recommendations on the four open items: `method` "estimate" (M5), markers only for interrupted or unplayed messages plus every choice question (M6), a spoken re-ask (M10, question 4) and "estimate by rate" instead of "last sentence" (question 1). The details that follow from the approved findings (M3, M4, M9, M12, M13) were written by the agent and were not reviewed one by one in chat. V3c: nothing agreed; questions 2 and 3 are open. Proposed 2026-12-04, amended 2026-12-06 and 2026-12-07.
- **Implemented:** partly. Built: A1a (event `robotelos.heard`, command `robotelos.mark_heard`, the server checks, the reader methods `Event`, `HeardMarkers` and `HeardMarkersOf` in the memory and PostgreSQL stores, the schema); A2 (the client sends the marker with `MarkHeard`, and its projection leaves markers out of the messages and joins the reader's own latest marker to its message); A5 (`question_event_id`, which the gateway uses to know a question); A4a (the gateway marks a message cut by an interrupt, dropped from the queue, or dropped unspoken); A4b (the gateway marks a choice question played in full, and a message whose speech failed); A4c (issue #381, merged: all of this with `BARGE_IN` off too, and a marker for a message cut by the end of the call). A6 (the bind rule of M8, issue #200, merged as PR 406); A7a (issue #201: the server side of the re-ask, M9: `UnheardChoices`, `AgentTurn.Reask`, the checks in the commit transaction and the counter `robotelos.approvals.reasked`); A7b (issue #432: the gateway drops no spoken answer; after the wait for its question's marker it always forwards it and the server judges, and a re-asked question works through the gateway, shown by a gateway test with a test agent). Not built: A1b (fault scenarios, four-transport conformance), A7c (the goal agent raises no choices, so it never re-asks), A8 (the model note), A9 to A11 (surfaces) and A12, A13 (runner criteria and specs). Known cost: the memory store scans every event of the conversation, and PostgreSQL has no `event_type` index for timeline events, so `HeardMarkers` scans the conversation timeline. V3a (stop, resume after noise, hold and drop stale speech) is built and off by default (`BARGE_IN`). V3c is not built.
- **Date:** 2026-12-04 (amended 2026-12-06)
- **Scope:** What the system knows about how much of an agent message the person heard, and how the voice channel decides that a person has finished talking. Not the voice quality gates beyond Q6, and not the choice of speech services.
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md). Builds on [design-voice-barge-in.md](../architecture/design-voice-barge-in.md) (V3a, decisions B1 to B7; its section 4 is the design of V3b).
- **Closes:** the marker part of open question 7 of [conversation-model.md](../architecture/conversation-model.md) ("Protocol: shape of the interrupted-message marker"), which asks for an ADR or a slice in [protocol-slices.md](../architecture/protocol-slices.md) (slice 12 there). The shape of agent messages outside a turn stays open.
- **Evidence:** the code paths below were read in the worktree on 2026-12-06 and not run. A source design (a plan written against an older checkout) was re-checked line by line; what could not be re-checked is marked "not verified".

## Context

V3a lets the person interrupt the agent on the voice channel. It deliberately leaves two gaps (see sections 3.5, 3.6 and 7 of the design):

1. **The server does not know what was heard.** Committed agent messages are shared with text clients, so they are never shortened. When a person interrupts, the model's next turn still sees the whole message as if it had been said. A choice question that was not heard can still be answered by voice, because the server checks state, version, responder, expiry and trigger, and not that the question was heard (`applyAnswerEffect`, `protocol/server/bindings.go`).
2. **Turn detection is a timer.** V3a decides on pause and noise with a short pause and a word count (decision B3). It has no model of when a person has finished a thought.

Gate Q6 of [voice-quality-test-plan.md](../architecture/voice-quality-test-plan.md) wants the played position in the journal. It is not passed.

### Findings that shape the decision

Four gaps in the first proposal of this ADR. The owner approved the four fixes on 2026-12-06.

1. **The server cannot check "played_ms is not above the audio length".** It holds text, no audio length. The command therefore also carries `total_ms` (the synthesized total), and the server checks it against a cap derived from the text length.
2. **A choice question is not linked to its obligation.** `raiseChoice` (`protocol/server/choices.go`) relates the obligation to the trigger event only, and the question message is committed by `commitTurn`, whose result at that call is an error and no event ID. "This question was not heard" needs a `question_event_id` on the obligation.
3. **Under V3a a choice question is never interrupted (B6).** "Unheard" therefore arises when the person was already talking, when the call ended or when playback failed. A spoken answer can then be bound before a "not heard" marker arrives. So the rule is inverted: heard evidence is required (M8).
4. **The model's history holds messages only.** `Messages` of the store reader returns `robotelos.message` events (`protocol/server/store/store.go:172`, `memstore.go:394`, `runtime/internal/conversations/postgres/store.go:1047`). A context note needs a new reader method.

## Decision (proposed)

### V3b: a marker of what was heard

M1. **A separate event, the message stays unchanged.** A timeline event `robotelos.heard`, related to the agent message by the relation `robotelos.annotation`. That relation type is reserved today (`protocol/wire.go` defines only `RelReply` and `RelCause`; INV-21 in [protocol-v1-proposal.md](../architecture/protocol-v1-proposal.md) reserves annotations). This ADR makes it first-party. Content: `{interrupted, played_ms, total_ms, heard_text, method}`. INV-21 holds: the message keeps its identity and position.

M2. **A command, with the numbers the server can check.** `robotelos.mark_heard`, target `{event_id}`, content `{played_ms, total_ms, heard_text, method, interrupted}`. It runs through `inConversation` like the other commands. The server checks:
- the sender is a joined member of the conversation;
- the target exists in this conversation and is an agent message (`robotelos.message` with `Agent` set);
- `played_ms <= total_ms`;
- `total_ms` is under a cap derived from the text length (the cap is chosen in the slice, generous, and tested);
- `heard_text` is a prefix of the message text that ends at a word boundary.

The connection kind `voice` is declared by the client at `initialize` (`ClientInfo.Kind`, `protocol/wire.go:399`) and is **not** an authority (INV-22: capabilities are hints). Membership plus the value checks are the checks. The kind only routes.

M3. **The listener is the sender.** The marker's sender is the person who listened (the gateway connects as the person). The bind rule (M8) therefore asks for a marker whose sender equals the sender of the trigger message, the same test `applyAnswerEffect` applies to the responder (`slices.Contains(oc.Responders, trigger.Sender)`, `bindings.go`). One person's marker never lets another person's spoken answer bind. Multi-user conversations exist (slice 2).

M4. **Which marker counts.** The dedup key is (message event ID, sender). Playback can resume after noise (V3a), so one message can get several markers from the same listener. The latest marker per key counts for the model note (M11) and for "interrupted". The bind rule only asks for any marker of that sender with `played_ms > 0` for the question. A repeat with the same `command_id` is idempotent, as for every command. A new marker for the same message and sender with another `command_id` is a new event. The test line "idempotent by message ID" of the first draft changes accordingly: idempotency is by `command_id`, and the latest marker per key wins. The first draft said at most one marker per message and sender; that is replaced.

M5. **`method` is an estimate by the gateway's own playout counter** (owner decided 2026-12-07: follow the recommendation). LiveKit gives no played position (design 3.1), so the gateway counts what its playout buffer wrote. The value is `"estimate"`. The value `"aligned"` is reserved for word timing and is not built.

M6. **Which messages get a marker** (owner decided 2026-12-07: follow the recommendation). A marker is written for an interrupted message, for a message dropped unspoken (`played_ms` 0), and for every choice question, also when it was played in full. A fully played ordinary message gets none. Amended by A4c (issue #381, owner decision of 2026-12-11): markers are written with and without barge-in, and a message cut by the end of the call gets one too. The played time ends when the last person leaves, not when the session ends after its grace: a message playing then keeps that played time even if the person comes back, one that starts while nobody is back counts nothing as played, and one that starts after the return counts as usual; a capped message is never counted as heard in full, and its marker is sent after the session stopped within one 2 s limit. The earlier rule "the session ends: no marker" is replaced. Since A7b (issue #432) the gateway drops no spoken answer: one whose question's marker is not confirmed when the wait ends is forwarded, the server refuses it as `not_heard` (M8), and the agent can ask again (M9, A7a).

M7. **The question names its obligation.** `ObligationContent` gains `question_event_id`, set by `raiseChoice` to the committed question message. An approval obligation has none. The gateway uses it instead of guessing from a later frame (design 3.5).

M8. **Inverted bind rule.** A spoken answer (source `voice`) binds only if a heard marker from the same sender with `played_ms > 0` exists for the obligation's `question_event_id`. Missing evidence means "not heard", which fits "ambiguous is UNKNOWN". A tap (`answer_obligation`) and a typed answer bind without a marker. A new invariant is added to the proposal: a voice answer binds only to a question that this listener heard. As built (A6, issue #200): the server reads every marker of the question (`HeardMarkersOf`, not only the latest per sender), so a later marker with `played_ms` 0 does not hide an earlier one above 0. An interrupted marker counts if `played_ms > 0`: part of the question was heard. The marker must be committed before the spoken message (M12); one written later does not count. A choice without `question_event_id` (raised before A5) refuses every spoken answer; typed, it binds. When the rule refuses, the server writes nothing and binds nothing, the choice stays open at its version, and the message is answered by the agent as any message whose answer was not applied. The refusal is silent: no error, no event, no acknowledgement. The refusal itself still writes nothing, but since A7a (issue #201) the agent learns the fact: the further call for the same message lists the choice in `UnheardChoices` (and no open choice), so an agent can ask it again (M9). No shipped agent asks again yet: the mock agent and the goal agent do not use `UnheardChoices`. After the commit the server logs it and counts it (`robotelos.approvals.bind.refused`, reason `not_heard` or `no_question`). The source `voice` comes from the kind the connection declared, which the server stamps on the message; it is a hint and not a security boundary (INV-22). A client that declares another kind is not held to the rule; the rule protects against a wrong binding by an honest voice client, not against a dishonest one. An old gateway that writes no markers gets every spoken answer refused, which is why M13 puts A4 first.

M9. **Re-ask is a new version of the same obligation.** The agent re-raises the same obligation with a bumped `version`. [protocol-v1-proposal.md](../architecture/protocol-v1-proposal.md), section 14, defines `superseded` as "a new version of the request", and `applyAnswerEffect` checks `oc.Version` (`bindings.go`). `superseded` gets no new meaning. An answer to the old version is `STALE`. As built (A7a, issue #201): in every reply to a spoken message, and in the second call after a refused spoken answer, the agent reads `UnheardChoices(ctx)`: the open, unexpired choices it raised that the speaker may answer, whose question was written before the message and either was not heard by the speaker before it (`not_heard`) or names no question (`no_question`), each with its version and `ReasksLeft`. A typed message and a Resume turn list none. The agent asks again with `AgentTurn.Reask{ObligationID, Version}` and writes the words in `Parts`; the server writes none. In the transaction that completes the turn the server checks again, from the journal: the message is spoken, the turn is a reply, the choice is open, unexpired, raised by this agent, the speaker is a responder, the version is the current one, it was asked again fewer than two times (`maxReasks`, so version 3 is the last), the speaker did not hear the current question before the message (a marker committed later does not count), the current question is older than the message (a second queued utterance cannot cause a second re-ask), the words are not empty, and the turn carries nothing else (no approval, choice, answer, outcome or silence). A valid re-ask writes the question as a message in reply to the trigger, version + 1 of the same obligation (same options, raiser and responders, the new prompt and `question_event_id`, `expires_at` reset to now + TTL) and the surface at revision = version with the anchor kept. A refused re-ask writes nothing and is no error: one further call answers the message with neither open nor unheard choices; a re-ask or a bound answer there fails the turn. A turn has at most three agent calls. On a Resume turn the re-ask is ignored and the turn's words are its reply, because a second Resume would repeat the approved action. After the commit, once even when the store runs the transaction again, the server logs the result and counts it (`robotelos.approvals.reasked`, label `robotelos.outcome`: `reasked` or `rejected_<reason>`). The `robotelos.approvals.open` gauge does not change: a re-ask is not a new open choice. Known gaps: No shipped agent asks again yet: the mock agent and the goal agent do not use `UnheardChoices`. Silence after an unplayed question makes no turn and is never asked again; a choice cannot be withdrawn; expiry stays lazy (15 minutes).

M10. **The re-ask is spoken** (owner decided 2026-12-07: follow the recommendation; question 4). The refused spoken answer leads to the question being asked again by voice, not only shown in text. The model writes the words; no fixed sentence.

M11. **The model's context says the reply was interrupted** (approved). A short note built by code, for example "interrupted after: ...", is added to the interrupted message in the model's history. The message is never shortened. It needs a **new** store reader method for markers. Widening `Messages` is not an option: `applyAnswerEffect` takes the last of `Messages()` as the trigger (`bindings.go`, near lines 73 to 78).

M12. **Ordering.** The gateway sends the marker **before** it forwards the person's utterance, on the same connection. The person's turn waits for the markers it depends on, within one limit of 2 s for all of them; the wait only orders a late marker before the utterance. Afterwards the utterance is always forwarded (A7b, issue #432), also when its question's marker failed or is still unconfirmed; the gateway logs that by the question's id. The server is the only judge: a spoken answer without a heard marker committed before it is refused as `not_heard` (M8), and the agent may ask again (M9). This keeps M8 free of a race. Costs and gaps: a marker slower than the 2 s wait makes the server refuse an answer to a question that was actually heard, and the agent then asks again; the superseded question keeps playing if it still plays; an answer to a question this session never spoke gets no wait; the turn of a session that ends during the wait is not sent. No shipped agent asks again yet (A7c), so the live voice chain (`--agent mock`) does not re-ask; a gateway test with a test agent covers it.

M13. **Rollout.** The bind rule must not ship before the gateway writes markers; otherwise every spoken answer is refused. Order: A1 protocol command and server, A2 client, A3 playout reports played, total and heard text, A4 gateway writes markers, A5 `question_event_id`, then A6 bind rule, A7 re-ask, A8 model note, A9 to A11 surfaces (CLI, MCP, UI), A12 and A13 specs. The task list with acceptance criteria is in [design-voice-barge-in.md](../architecture/design-voice-barge-in.md), section 4.

Touch points (read on 2026-12-06): `protocol/server/store/store.go` (the reader interface), `protocol/server/memstore/memstore.go`, `runtime/internal/conversations/postgres/store.go`, `protocol/server/storetest/storetest.go`, `protocol/server/faulttest/scenarios.go` (calls `Messages`), `runtime/internal/dataplane/releaseagent/agent.go` (`modelMessages`). Whether the PostgreSQL schema needs a migration for a new event type was not verified (`db/AGENTS.md` not read; the tests under `db/tests` use the type as plain text).

Not in scope: cancelling the reply turn (B4 stands), word-aligned timing, approvals by voice, changing the `BARGE_IN` default.

Protocol change: yes. One new event type, one new command, one obligation field and one invariant. It needs the proposal changed first and the slice 12 row in [protocol-slices.md](../architecture/protocol-slices.md), and the conformance suite.

### V3c: turn detection

C1. **Turn detection with a voice activity model**, replacing the pause timer where a person is talking. It sits behind the existing barge-in decision (B2: pause, then decide), so the stop behaviour of V3a does not change.

C2. **New dependency: ONNX Runtime** (native library). It is allowed only after the licence is checked against the allowed list in `scripts/dependency-licenses.ps1` and the model's own licence is recorded. If either fails, V3c stays unbuilt.

C3. **V3c is gated by measurement, not by taste.** It is built only if the measured stop time and the false-interrupt rate on the barge-in specs (`voice/scripts/chain-specs-bargein`) are better than the timer, with numbers recorded in the slice.

## Consequences

- Q6 can be passed: the played position is in the journal (gate in [voice-quality-test-plan.md](../architecture/voice-quality-test-plan.md)).
- Text clients see no change in committed messages. They may show "interrupted" from the marker.
- A spoken answer to a question the person did not hear is no longer possible once M8 is built. The price: a lost marker causes a re-ask, not a wrong binding.
- A new event type, a new command and a new field are part of the protocol and its compatibility rules.
- A group conversation with two voice listeners gives two markers per message; M3 keeps them apart.
- V3c adds a native dependency to the voice gateway image.

## Parity

| Capability | CLI | MCP | `ui/` and console |
|---|---|---|---|
| Marker of what was heard | No voice channel; `robotelos-chat` shows "(interrupted)" and the heard text (A9) | Return it on the message if a conversation tool exists (not verified: none was found in `runtime/app/mcpserver`; A10 confirms first) | Show "interrupted" on the message (A11; the `ui/` component was not located) |
| Refused spoken answer to an unheard choice | No voice channel | No voice channel | Voice pane shows that the question is asked again |
| Turn detection | No voice channel | No voice channel | No change |

## Tests (when built, written first and seen failing)

- An interrupt at a known position sends one marker; the next turn's context contains the note with `heard_text`.
- `mark_heard` is refused for a person's message, another conversation, `played_ms > total_ms`, `total_ms` over the cap, a `heard_text` that is no word-boundary prefix, and a non-member. The message event is byte-identical before and after.
- The same `command_id` returns the same receipt; a second marker with another `command_id` is a new event and the latest counts.
- A voice answer without a marker from the same sender does not bind; with a marker of `played_ms > 0` it binds; with a marker of another person it does not; a tap and a typed answer bind without a marker.
- A re-raised obligation has a higher version; an answer to the old version is `STALE`.
- The marker is sent before the utterance; if the send fails or is not confirmed within the wait, the utterance is still forwarded and the server refuses it as `not_heard`; the agent asks again, and the answer to the new question binds (A7b).
- The memory and PostgreSQL stores return the same markers (`storetest`).
- The barge-in chain specs gain the criterion `agent_heard_marker` and an unheard-choice spec; `BARGE_IN=off` fails on its own barge-in criterion only. Since A4c (issue #381) the gateway writes markers with `BARGE_IN=off` too, so `agent_heard_marker` must pass there as well; it is not a criterion that tells the two settings apart. The `stop` spec's intermittent failure (2 of 11 earlier) is measured before and after.

## Risks

- **Echo.** An agent hearing itself pauses itself. Echo cancellation in the browser is assumed, not verified. Telephony is not covered.
- **The estimate is optimistic.** The played value counts whole frames, so it includes padding, and the listener's jitter buffer is not seen. Mitigation: a safety margin on `heard_text`, and `method` says it is an estimate.
- **Strict decoders.** A client with strict decoding may reject the new event type or the new obligation field. INV-14 says unknown types are skipped; behaviour outside Go is not verified.
- **Marker and answer race.** Mitigated by M8 and M12; the gateway becomes a required writer for voice choices.
- **Store seam.** A new reader method touches both stores and the coverage floors.
- **Native dependency.** ONNX Runtime adds build and licence work for one gain that is not proven yet (C3).

## Open questions for the owner

1. First version of "how far": the estimate by speaking rate (recommended and used in M1 to M5; owner decided 2026-12-07: follow the recommendation), or the last sentence played in full (the earlier proposal)?
2. After V3b, should `BARGE_IN` be on by default, or stay off until V3c? (Open.)
3. Is V3c wanted at all before there is a measured problem with the timer? (Open.)
4. May a refused spoken answer to an unheard choice fall back to asking the person again by voice (M10), or must it always show the question in text? (Owner decided 2026-12-07: by voice, as recommended.)
