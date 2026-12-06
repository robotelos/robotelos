# ADR 0038: Voice barge-in, heard state (V3b) and turn detection (V3c)

- **Status:** Proposed, 2026-12-04. Nothing in "Decision" is agreed by the owner yet. The open questions are at the end.
- **Implemented:** no. V3a (stop, resume after noise, hold and drop stale speech) is built and off by default (`BARGE_IN`). V3b and V3c are not built.
- **Date:** 2026-12-04
- **Scope:** What the system knows about how much of an agent message the person heard, and how the voice channel decides that a person has finished talking. Not the voice quality gates beyond Q6, and not the choice of speech services.
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md). Builds on [design-voice-barge-in.md](../architecture/design-voice-barge-in.md) (V3a, decisions B1 to B7).
- **Closes:** the open question 7 of [conversation-model.md](../architecture/conversation-model.md) ("Protocol: shape of the interrupted-message marker"), which asks for an ADR or a slice in [protocol-slices.md](../architecture/protocol-slices.md).

## Context

V3a lets the person interrupt the agent on the voice channel. It deliberately leaves two gaps (see sections 3.5, 3.6 and 7 of the design):

1. **The server does not know what was heard.** Committed agent messages are shared with text clients, so they are never shortened. When a person interrupts, the model's next turn still sees the whole message as if it had been said. A choice question that was not heard can still be answered by voice, because the server checks state, version, responder, expiry and trigger, and not that the question was heard.
2. **Turn detection is a timer.** V3a decides on pause and noise with a short pause and a word count (decision B3). It has no model of when a person has finished a thought.

Gate Q6 of [voice-quality-test-plan.md](../architecture/voice-quality-test-plan.md) wants the played position in the journal. It is not passed.

## Decision (proposed)

### V3b: a marker of what was heard

1. **The gateway reports how far a message was played.** After an interrupt, the voice gateway sends a command that names the agent message (by its event ID) and the played position. The committed message is not changed. The marker is a separate, later record of the conversation.
2. **The model's context says the reply was interrupted.** When the next turn is built, a message that has a marker is shown to the model as interrupted at that position. The model decides what to repeat. No fixed sentence is added for the person (the model writes what the person reads).
3. **A choice that was not heard cannot be answered by voice.** A question message that was not played to its end, or whose obligation was not heard, is not bound by a spoken answer. The answer is refused with the reason, and the question is spoken again or shown. This closes the gap of decision B6 and lets `BARGE_IN` be on by default (B7).
4. **The question message carries its obligation ID.** The client then no longer has to guess that a message is a choice question from a later frame (section 3.5 of the design).
5. **"How far" is measured by position, not by word timestamps.** Two ways are possible: split the message into sentences and record the last one played in full, or estimate by speaking rate. Word timing of the speech service is not read today and is unverified. The first version records the last sentence played in full, because it is exact for what was said and needs no timing from the service.

Protocol change: yes. One new command (message ID, position) and an obligation ID on the question message. It needs a slice in [protocol-slices.md](../architecture/protocol-slices.md) and the conformance suite.

### V3c: turn detection

6. **Turn detection with a voice activity model**, replacing the pause timer where a person is talking. It sits behind the existing barge-in decision (B2: pause, then decide), so the stop behaviour of V3a does not change.
7. **New dependency: ONNX Runtime** (native library). It is allowed only after the licence is checked against the allowed list in `scripts/dependency-licenses.ps1` and the model's own licence is recorded. If either fails, V3c stays unbuilt.
8. **V3c is gated by measurement, not by taste.** It is built only if the measured stop time and the false-interrupt rate on the barge-in specs (`voice/scripts/chain-specs-bargein`) are better than the timer, with numbers recorded in the slice.

## Consequences

- Q6 can be passed: the played position is in the journal.
- Text clients see no change in committed messages. They may show "interrupted" from the marker.
- A spoken answer to a question the person did not hear is no longer possible once item 3 is built.
- A new command and a new field are part of the protocol and its compatibility rules.
- V3c adds a native dependency to the voice gateway image.

## Parity

| Capability | CLI | MCP | `ui/` and console |
|---|---|---|---|
| Marker of what was heard | No voice channel | No voice channel | Show "interrupted" on the message |
| Refused spoken answer to an unheard choice | No voice channel | No voice channel | Voice pane shows the refusal reason |
| Turn detection | No voice channel | No voice channel | No change |

## Tests (when built)

- Test first: an interrupt at a known position records the marker; the next turn's context says the message was interrupted at that position.
- A choice question interrupted before its end refuses a spoken answer; the same question played to its end accepts it.
- Replay and duplicate delivery of the marker command change nothing (idempotent by message ID).
- The barge-in chain specs run with `BARGE_IN=on` by default after V3b; the `stop` spec's intermittent failure (2 of 11 earlier) is measured before and after.

## Risks

- **Echo.** An agent hearing itself pauses itself. Echo cancellation in the browser is assumed, not verified. Telephony is not covered.
- **Position accuracy.** Sentence-level positions are coarse for long sentences.
- **Native dependency.** ONNX Runtime adds build and licence work for one gain that is not proven yet (item 8).

## Open questions for the owner

1. Is the first version of "how far" the last sentence played in full (proposed), or an estimate by speaking rate?
2. After V3b, should `BARGE_IN` be on by default, or stay off until V3c?
3. Is V3c wanted at all before there is a measured problem with the timer?
4. May a refused spoken answer to an unheard choice fall back to asking the person again by voice, or must it always show the question in text?
