# Design: voice barge-in (slice V3)

> Status: TARGET | 2026-12-06 | Built: V3a, off by default (`BARGE_IN`), on a branch that is not on `main` at this date;
> `voice/playout.go`, `voice/trigger.go`, `voice/bargein.go`, specs of the scenario runner against a local LiveKit server with fake speech services
> (`voice/scripts/chain-specs-bargein`, [design](design-one-e2e-runner.md)). V3b (designed in section 4, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), Proposed) is partly built: the ADR's status line lists what (markers, re-ask of choices, approvals and guessed values by voice, repeat on request). Not built: the rest of V3b and V3c.

Decisions B1-B7 (section 8) accepted by the owner as proposed. V3a was built in steps: 1 (playout buffer), 2a (wired into
the session behind `ROBOTELOS_VOICE_BARGE_IN`), 2b (speech triggers, section 3.8) and 3 (stale replies 3.5, the open-choice guard 3.6,
typed text; section 3.9). As built, a blocked transport also stalls message intake, and with 33 unplayed messages the
speak loop waits for playback.
Code references in sections 1 to 5 are to `origin/main` as it was before this work, except in the
"As built" parts, which cite this branch.

## 1. What and why (status when written)

The person cannot interrupt the agent. `Transport.Interrupt()` exists and nothing calls it.
The speak loop (`voice/session.go`) synthesizes one committed message after another with the
session context. `Play` only queues, and the LiveKit track queue has no bound, so a whole reply
can already be buffered when the person starts to talk.

Target: the agent goes quiet when the person talks, does not stay quiet because of noise, does
not start over a person who is talking, and does not speak replies the person has talked past.

## 2. Proposed split of V3

| Slice | Content | Protocol change | New dependency |
|---|---|---|---|
| V3a | Stop, resume after noise, hold and drop stale speech, timings, tests | No (client library changes, 3.3, 3.5, 3.6) | No |
| V3b | Marker with what was heard; server knows a question was not heard | Yes | No |
| V3c | Turn detection (VAD, turn model) | No | Yes (ONNX Runtime) |

`voice-e2e-plan.md` has these as one slice. V3a alone does not pass gate Q6 of
`voice-quality-test-plan.md`, because that gate also wants what was played in the journal (V3b).

## 3. V3a

### 3.1 Playout buffer (new, in the `voice` core)

- Holds the PCM per message and writes it to `Transport.Play` in 20 ms pieces.
- Keeps about 100 ms ahead of real time in the transport. Pacing uses elapsed time, not tick
  counts, because a Go ticker drops ticks.
- Can **pause**, **resume** and **discard**.
- Knows how much of each message it has written. This is an estimate of what was heard.
- Pause stops feeding. The lead of about 100 ms plays out, so nothing is lost or repeated.
- Does **not** block synthesis. A blocked callback would stall the TTS connection. A memory cap
  applies instead (audio is 48 KB/s); passing it ends that message with a logged error.
- `Play` and `Interrupt` are serialized under one lock with a generation counter, so a write
  cannot land after the queue was cleared.

Why in the core: the SDK track can only clear its queue. It has no pause and no played position.

As built in step 1 (`voice/playout.go`; wired into the session in step 2a):

- The memory cap (120 s) counts unwritten audio. Written audio can stay allocated until the
  message ends, so the worst case is about twice the cap.
- The playout does not log the cap error; it returns it to the caller of `append`.
- One 20 ms frame already chosen can still be written after a pause or a cap failure.
- The played value counts whole frames, so it includes the padding of the last one.
- When the session ends, queued messages end as "run ended" without a call to `Interrupt`.

### 3.2 When the agent counts as speaking

Audio is playing, or synthesis is running, or a message waits to be spoken. If the person is
talking when a message is ready, it is held, not started.

No audio-triggered interruption for the first 3 s of agent audio in a session, while the
browser's echo cancellation settles (LiveKit Agents uses the same default).

### 3.3 Two stages: pause, then decide

| State | Event | Result |
|---|---|---|
| Speaking | Speech onset: energy above a threshold for 200 ms, or an interim transcript | Pause |
| Paused | A transcript, interim or final, with 2 or more words | Interrupt |
| Paused | Sound ended, no utterance is still being transcribed, 2 s passed without 2 words | Resume |
| Paused | Longer than the upper bound (first guess 10 s) with no 2 words | Resume, ignore onsets until the sound ends, log it |
| Not speaking | Speech | No change from today |

All numbers are first guesses, to be measured. LiveKit Agents uses 0.5 s minimum speech and no
minimum word count by default, so 200 ms may prove too eager.

Needed for this, because Speaches sends only final transcripts, after 500 ms of quiet plus
transcription time, and says nothing for empty or too short audio:

- the STT stream reports "utterance in progress" and "utterance ended, no text";
- the resume timer starts only when no utterance is in progress.

The word count applies to finals too. A single word such as "stop" then does not interrupt,
unless the person goes on talking. It is still sent as a turn and gets a reply, as today; see
decision B3. No word lists.

Typed text from the person interrupts speech at once, as the quality test plan requires. The
gateway sees it only as an own (`Mine`) message, like its own spoken turns, and `Send` returns no
event ID. So the client library must expose the message's modality, which the server already
records. Only own messages that are not voice interrupt.

### 3.4 Interrupt

1. Cancel the current synthesis. Each message gets its own context.
2. Discard the playout buffer and the waiting `speak` queue (not while a choice is open, 3.6).
3. Call `Transport.Interrupt()`.
4. Record the position and timings.

The person's words go to `Conversation.Send` as today. **The Robotelos reply turn is not
cancelled.** It may have effects, and cancel of work belongs to the conversation model.

### 3.5 Stale replies

Every agent message has exactly one relation, reply or cause, which the client exposes as
`ReplyTo`. At an interrupt the gateway takes the set of the person's own (`Mine`) event IDs seen
so far. A later agent message whose `ReplyTo` is in that set is captioned and not spoken, **unless it
is a choice question**. A choice question replies to its trigger, so it would often be in the set,
and its obligation arrives only in a later frame of the same commit.

The protocol has no "commit complete" signal. V3a uses "caught up" (`Subscription.UpToDate`) as a
stand-in. Before a stale message is dropped, the client library keeps taking frames until it is
caught up, with a short time limit. A message is a choice question when an obligation of kind
choice has a cause relation to the same event as the message's `ReplyTo`. If the time limit
passes, which steady traffic can cause, the message is **not** dropped but spoken. If V3b changes
the protocol, putting the question message ID on the obligation (`question_event_id`, section 4.1) removes this guesswork.

- The person's message is delivered before any reply to it.
- Replies can arrive out of order, because turns of one conversation are not serialized. The set
  handles that; "the latest own message" would not.
- Resume replies after an answered obligation point at the answer event, which is not a message
  the gateway sees. They are always spoken. That is intended.

### 3.6 Choices and approvals

**Choices.** A spoken answer is bound on the server (`protocol/server/bindings.go`) with checks
on state, version, responder, expiry and trigger. Nothing checks that the question was heard.
The question arrives as an ordinary message; the obligation comes in a later frame, which the
client's `Next` skips today.

V3a rule: while a choice is open, nothing is paused, interrupted or dropped. This needs the
client library to report open choices. It is not a full protection: the obligation can arrive
just after its question, and a person who was already talking can still answer a question not yet
spoken, as today. Closing this needs the server to know the question was not heard (V3b).

**Approvals** write no message, voice ignores obligations, and approving needs the digest
command. V3a does not change that. Engine approvals of the goal agent are approved by voice since ADR 0038 M14 (issue #522): a
spoken yes approves only a question heard in full (below).

Correction (2026-12-14, robotelos/robotelos#522): the statement above held for the digest command, not for the goal agent. The goal
agent recorded a spoken "yes" for an engine approval without proof that the question was heard. The interim block that followed (a yes
only from a typed message) is replaced by PR 2 below. A spoken "no" is recorded as always.

Foundation for approvals by voice (2026-12-15, robotelos/robotelos#522, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)
M14; PR 1 of 3, built).

- The goal agent marks its approval question: `asks_approval: true` in the message content, also on the fixed fallback sentence. A
  person cannot set it. It names no approval.
- The gateway (`voice/spoke.go`, `voice/marks.go`) gives an approval question played in full a heard marker with
  `spoke_before_end`: `yes` when a loud frame, a transcript or a busy recognizer fell between the start of its playout and its end plus
  `spokeMargin` (500 ms, an unmeasured assumption), `no` only when received audio covered that whole window (gaps of at most `spokeAudioGap`, 100 ms) and was silent, `unknown` when the audio did not cover it (none, a gap, stopped early, arrived late) or the recognizer reports no busy
  state or its stream failed. Echo the device does not cancel, and speech inside the margin, read as `yes`. A browser may stop sending audio while the person is silent (Opus DTX); such a window reads `unknown`, so `no` is rare in browser calls and PR 2 must treat `unknown` as not heard, never as heard. The 100 ms gap limit is, like the margin, an unmeasured assumption. One audio handler receives every remote track, so in a call with several people one participant's audio can fill another's gap; per-track coverage needs a change to the transport interface. It works with `ROBOTELOS_VOICE_BARGE_IN`
  off and never interrupts. With barge-in the question is not paused or interrupted during its own playout; before and after,
  barge-in is as usual. The marker goes out after the margin, with a send limit of 2 s less the margin, so the person's turn, which
  waits for it within 2 s as for a choice question, still sees it in time; a yes committed before it is not heard, by sequence order.
  The field is sent only to a server that advertised `heard_spoke_before_end`; otherwise the old shape.

The goal agent's decision (PR 2 of 3, built; ADR 0038 M14). A spoken yes approves only when the latest question of its approval, asked
before the yes, was heard in full: the person's first marker of it says it was played, not cut, the heard text is the whole question,
and `spoke_before_end` is `no` (`server.HeardInFull`). With several approvals open, which one is decided first, as for a typed yes.
Otherwise nothing is approved and the narrator writes the whole question again, posted once per yes with `asks_approval`; after two
times the person is told plainly that nothing was approved, that they can ask to hear the question again, or agree in writing on a
screen (narrator prompt, no fixed sentence). Repeating the question on request is built (below); PR 3 (guessed values) is described
below. Because browsers often send `unknown` (Opus DTX), a spoken yes in a browser call is often asked again.

Repeat on request (built, issue #522, ADR 0038 M14). While an approval question or a question of guessed values is open, a person who
asks to hear it again (interpreter act `REPEAT_QUESTION`, prompt version 20) gets the whole question again, written by the narrator
from what is stored (fact `approval.repeated` for an approval, the open `plan.needs_input` for guesses) and marked as the question is
(`asks_approval`, or the `asks_confirmation` keys), so the gateway reports what was heard of it. It is posted as the agent's own
message, related to no message, under an id derived from the wait and the person's request, so a retried turn posts it once. It counts
neither as a re-ask of an approval (at most two) nor as a reply that asked a guess (`goalagent/heardguess.go`), and it works after
either was given up on. A spoken yes finds its question only by these ids, never by the `asks_approval` flag. Only the starter is
answered; with more than one such question open, the person's words choose one (the work chooser), or the person is asked which and
none is picked; a repeat of guesses also asks the plain questions of its run. A yes in the same turn approves nothing, typed or spoken;
a no rejects as always; an answer in the same turn takes no guess its words do not show. A repeat of guesses that does not
state an open guess (also after the narrator is told which it lacks) is still posted, marked only with what it states, and a
spoken answer after it takes none of the guesses it does not state (found by its id, derived from the run and the request, not
from the questions open, so it is still found after one of them was answered). Choice questions are not covered.

Guessed values (PR 3a of PR 3, built; issue #522). An agent message that asks the person to confirm a guessed value (a planner ask with
reason `CONFIRM` and an `assumed` value) carries `asks_confirmation`: one key per guess, a digest of the input wait, the field and the
canonicalised guess (`engine.ConfirmationKey`), never the value. A person cannot set it. Each guess a report asks (first round, later rounds, the question asked again; a guess refused as invalid
has none) gets a short ref in its entry of the `plan.needs_input` fact; the map from ref to key goes beside the facts, never to the
model. The narrator reports in `confirms`, per guessed value its text states, the ref and the exact passage of the text (prompt rule 22).
A key is set only when the message asserts `NEEDS_INPUT` for the fact that names the ref, and the passage is non-blank and found word
for word in the text. A missing or unknown ref, a blank passage or one not in the text sets no key for that value and never fails the
message; a fixed sentence is never flagged. The goal agent's reply that asks a question again (after a partial answer, or the open
question) is flagged the same way; the retry without the question is not. Limit: the code proves that the passage is in the message, not
that it means the value. Only a plain reply carries the keys: the question of a choice, a re-ask and an acknowledgement drop them. The question
asked before a plan exists carries no keys (see the gate below). Played in full, the gateway gives such a message the marker of an approval
question (`spoke_before_end`, the turn waits for it); unlike an approval question it stays interruptible, and cut it gets the plain cut
marker. An outcome and the failure sentence never carry the keys (`OutcomeContent` has no such field). And `server.HeardInFull` judges it.

The gate on a spoken answer (PR 3b, built; ADR 0038 M14). An answer that was not typed (`typed()` of the goal agent) takes a guessed
value, or a part of it, without the person's words showing it (`engine.Obligation.UnshownGuesses`) only when the latest agent message
before the answer whose `asks_confirmation` lists the guess key was heard in full (`server.HeardInFull`). What "shows" means: a date or
local date-time is composed as the engine composes it; a day equal to the guess's day (also one taken from the guess for a time alone)
is never shown by words, and a day kept as a half earlier was judged when it was kept; the guess's time is shown only when
`taskplanner.TimeShown` finds it in the words. A local time is judged by its time; any other value is compared, as the contract takes it,
with the guess and shown only by its whole words in the message. The heard check comes first: heard, the value is taken and nothing is
counted. Otherwise the field is left out of the answer, the other fields are taken as before, and the question stays open; its entry in
the question asked again carries `not_heard` and the narrator says it was not taken and asks the whole question again (prompt rule 23).
The reply must assert `NEEDS_INPUT`, or the turn fails and is tried again. It should also state and quote every withheld guess that has
a ref: the narrator is written again with the refs it lacks. A reply that still does not state one is not given as an ordinary reply; it
is posted as the agent's own message under an id derived from the answer (a turn processed again finds it and writes nothing), marked
only with the keys it states, and the turn is silent. A later spoken answer takes it as the latest, unheard question of every open guess
it does not list (so a late marker of an earlier question does not count), and it counts toward the two replies below. A withheld
correction of a kept field holds back the whole answer of that question, as a refused correction does (a `refused` entry with
`not_heard`). After two of the agent's replies to spoken messages listed the key (the engine's own report and replies to typed messages
do not count), the next unheard spoken answer is given up on: fact `guess.spoken_gave_up`, required assert `GUESS_SPOKEN_GAVE_UP`, the
person is asked to type it; the question stays open, and a later spoken yes after a question heard in full is taken. A withheld or given
up guess always makes the turn reply. Counted in `robotelos.agent.spoken_guesses` (heard, unheard, gave_up). Typed answers, a "no",
other values and other fields are unchanged. A guess whose key cannot be made is never taken from a spoken answer, and the turn replies.
Not covered: the question asked before a plan exists (a planless `plan.needs_input` report, answered with `SubmitAnswer`) is not judged
by this rule. Its wait would keep a guess (reason `CONFIRM` with `assumed`) if the decision's asks held one, and its report carries no
keys. No path that gives that question a guess was found (code read 2026-12-16): a first planning whose slot asks come with steps adopts
the plan (`engine/planning.go`), a revision that asks is refused (`refuseReplan`, `engine/replan.go`), the invalid-value and missing-day
asks are `INVALID` and `MISSING` only, and a clarification the model writes allows only `MISSING` and `INVALID` and carries no guess. Not
checked: whether a plan answer without steps can reach the slot asks.

### 3.7 Configuration and timings

- `ROBOTELOS_VOICE_BARGE_IN=on|off`, validated at start. Default: see decision B7.
- New per-turn values in `/timings`: onset to pause, onset to interrupt, played milliseconds,
  count of resumed pauses.

### 3.8 As built in step 2b (`voice/trigger.go`)

- Audible speech (written audio still playing, or a partly written message) is paused at an onset,
  200 ms of loud frames (RMS 500) in a row, or by an interim. A shorter noise does not pause it.
- While nothing is audible, any loud frame holds the playout, so that a message that has not started
  does not start. This is checked at every loud frame, so a sound that outlasts the playing message
  holds the next one. A next message already buffered follows without a gap and counts as audible.
- A pause that began with nothing playing or waiting ends when the sound has ended and the
  recognizer is not busy. The 2 s wait applies only to a pause that kept speech back and reached
  an onset or got an interim.
- A sound ends 300 ms after its last loud frame. After the recognizer was busy, 100 ms more pass.
- The 10 s bound counts only while the pause keeps speech back.
- During the first 3 s of played agent audio, audible speech is not paused and nothing is
  interrupted. A message that has not started is still held.
- `onset_to_pause_ms` runs from the first loud frame to the pause, about 180 to 200 ms for a pause of
  audible speech by sound. These values are recorded for the first answer of a turn only, like the
  other stages.
- The trigger sees a transcript before its caption is sent and before it joins the turn. The
  interrupt runs on the transcript goroutine and can wait for a `Play` in progress.

### 3.9 As built in step 3 (`voice/bargein.go`)

- Only with barge-in. A conversation may implement `voice.ChoiceReporter` (`CatchUp`,
  `OpenChoices`); `*robotelos.Conversation` does. Without it, stale replies and typed text work as
  below and no choice is known.
- At every message: `CatchUp`, waiting 500 ms only for an agent message that would be dropped,
  else not at all; then the open choices; then typed text and the stale decision. If an interrupt
  makes the message stale during a `CatchUp` without a wait, it is caught up again with one.
- A `CatchUp` error other than `ErrNotCaughtUp` ends the session.
- A choice is open until the latest `ExpiresAt` (without expiry: until a later message says
  otherwise). While it is open nothing is paused, held or interrupted. Choices are read at
  messages only, so an answered choice with no following message stays open until it expires.
- While any choice is open (judged with the same expiry as the guard above, at the same instant),
  a stale reply is spoken, whichever message it replies to (3.6: nothing is dropped). It is also
  spoken when catching up timed out. Otherwise it is captioned only. That includes a stale choice
  question whose choice has expired, since it can no longer be answered.
- Typed text (an own message whose modality is not `voice`) interrupts while the agent is
  speaking, without the echo warmup. A client that sends the spoken turns must therefore connect
  with kind `voice`, as the gateway does.
- The last 256 own messages are remembered. A reply to an older one is spoken.

Known gaps:

- A question that is not stale may be paused if its obligation is still in flight when the message
  is read (no wait).
- `CatchUp` can take longer than its wait while it reconnects or takes a new snapshot; no further
  message is read meanwhile.
- `WaitApproval` does not look at the frames `CatchUp` has taken and `Next` has not yet handled.
  The voice session does not call it.
- Typed text is not read while message intake is stalled (see Status).

## 4. V3b: marker and heard state (design, not built)

The decision is [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), M1 to M13 (Proposed; four findings and the model
note approved by the owner on 2026-12-06, four items still wait for confirmation). This section is the design behind it. Code paths
were read on 2026-12-06 and not run.

Committed messages are shared with text clients, so they are never shortened. A separate event says how much was heard.

### 4.1 Protocol

- Event `robotelos.heard`, related to the agent message by `robotelos.annotation`. Content `{interrupted, played_ms, total_ms,
  heard_text, method}`. `method` is `"estimate"` (the gateway's own playout counter); `"aligned"` is reserved.
- Command `robotelos.mark_heard`, target `{event_id}`. The server checks: the sender is a joined member; the target is an agent
  message of this conversation; `played_ms <= total_ms`; `total_ms` under a cap derived from the text length; `heard_text` is a
  word-boundary prefix of the message text. The client kind `voice` is a hint (INV-22) and is not checked.
- The marker's sender is the listener. Dedup key: (message event ID, sender). The latest marker per key counts for "interrupted"
  and for the model note. Repeats with the same `command_id` are idempotent.
- `ObligationContent.question_event_id` names the question message of a choice.
- Inverted bind rule (built, A6, issue #200): a spoken answer binds only if a marker from the same sender with `played_ms > 0`
  exists for the question, committed before the answer. Any such marker counts, also an interrupted one; a later marker with 0 does
  not hide it. A choice without `question_event_id` refuses spoken answers. A refusal is silent: no error, no event, no
  acknowledgement; the choice stays open at its version and the message gets its normal reply. The server logs and counts it
  (`robotelos.approvals.bind.refused`). "Spoken" means the connection declared the kind `voice`: a hint, not a security boundary
  (INV-22). A gateway that writes no markers gets every spoken answer refused.
  The gateway writes a marker for every choice question, also when fully played (the bind rule needs it; markers for other messages follow ADR 0038 M6, decided 2026-12-07). A tap and a typed answer bind without one.
- Re-ask (server side built, A7a, issue #201): the agent reads `UnheardChoices` in a reply to a spoken message (also in the second
  call after a refused spoken answer) and asks again with `AgentTurn.Reask` in its own words. The server checks it in the commit
  transaction (spoken trigger, open, unexpired, raised by this agent, speaker is a responder, current version, at most two re-asks,
  question not heard before and older than the message, words present, nothing else in the turn) and writes the question and version + 1
  of the same obligation (same options, new `question_event_id`, new expiry, surface revision = version), or nothing. It counts
  `robotelos.approvals.reasked` by outcome after the commit. No shipped agent asks again yet (the mock agent and the goal agent do not
  use `UnheardChoices`). An answer to the old version is `STALE`. `superseded` keeps its
  meaning of the proposal, section 14.
- Order at the gateway: marker first, then the person's utterance, on one connection. The utterance waits for the marker within the 2 s limit and is then
  always forwarded (A7b, issue #432); without a committed marker the server refuses it as `not_heard` and the agent may ask again.

### 4.2 Gateway

`spoken` in `voice/bargein.go` carries the event ID. `playoutResult` in `voice/playout.go` reports `played` and `total` per message
(A3). `total` is only the audio synthesized so far, and an interrupt stops the synthesis, so the marker does not use it: A4a
(`voice/heard.go`) estimates `total_ms` for the whole text at a fixed 15 characters per second (whitespace collapsed, never above the
server's cap; to be calibrated on real audio). `played_ms` is the measured `played`, at most `total_ms`; it includes the silence that
pads the last frame. `heard_text` is the longest prefix that ends at a word boundary within the share `(played - 300 ms) / total_ms`
of the text: the 300 ms are the safety margin for that padding and for the listener's buffer, which the gateway does not see. A
failed marker send is logged and does not end the session.

A4a sends a marker for a message interrupted while playing, for one dropped from the queue, and for a reply dropped unspoken because
an interrupt passed the message it answers (all with `interrupted` true; the dropped ones with `played_ms` 0 and empty `heard_text`).
Markers go out one at a time with a 2 s limit each. The person's next turn waits up to 2 s for the markers of every message cut
before it, and turns keep their order.

A4b adds the marker for a choice question played in full: `interrupted` false, `heard_text` the whole text, `played_ms` the measured
time (above 0 when any audio played, at most `total_ms`, and below it when the audio was shorter than the estimate). A message counts
as played in full only when its synthesis ended without an error and the playout played it out. A failed synthesis or playback gives
a cut marker with what was played, whether or not the message is a question. The gateway knows a question from the open choices. It
reads them at every message and again before each turn, and one mutex keeps an older reading from replacing a newer one. A question
that becomes known after it was played gets its marker then (the gateway remembers the last 256 messages played in full). Every
message gets one marker at most. A message counts as speaking from the moment it is read until it is settled. Before a turn is sent
it waits for the markers cut before it and for every open question this session is speaking or marking, both within one 2 s limit.
The wait only orders a late marker before the turn. After that limit the turn is always sent (A7b, issue #432), also while such a
question is still speaking or its marker failed or is not confirmed; the gateway logs that by the question's id only. The server judges:
without a heard marker committed before the answer it refuses the answer as `not_heard`, and the agent may ask again as a new version
with a new question, which the gateway speaks and marks like any question (the open questions are tracked by event id and replaced as a
whole at every reading, so the old question's marker neither holds nor satisfies a turn for the new one). A question this session never
spoke holds nothing. A failed marker is not retried. A turn whose session ends during the wait is not sent. Costs and gaps: a marker
slower than the 2 s wait makes the server refuse an answer to a question that was actually heard, and the agent asks again; the
superseded question keeps playing if it still plays; silence after an unplayed question creates no turn; a choice cannot be withdrawn.

A4c (issue #381) does all of this without barge-in too, with no setting: the playout, the markers and the reading of the choices run
for every session, and only the trigger, the interrupt and the interrupt by typed text need `ROBOTELOS_VOICE_BARGE_IN`. Without barge-in nothing can
discard the speech, so a message longer than the playout holds makes the synthesis wait for room instead of failing; with barge-in the
limit of 120 s stays. Reading the choices never waits without barge-in (`CatchUp` with no wait). The played time comes from the
playout's counter, never from what was handed to the call, which queues and paces the audio itself.

A4c also replaces the rule "the session ends: no marker", with and without barge-in (owner decision of 2026-12-11). The played time
ends when the last person leaves the call, not when the session ends after the grace: a message playing then counts as played
only up to that moment and never as heard in full, so it gets a cut marker, also when the person comes back while it plays. A message
that starts while nobody is back counts nothing as played. A queued message that starts after the person is back is played and counted
as usual. A message still
in the playout when the session ends gets its marker after the session's goroutines have stopped, on a fresh context with one 2 s
limit for all of them (the conversation is closed only after `Run` returns); a marker that times out is logged and is not a marker of a
question heard in full. Messages that never reached the playout get none. The gateway's `Close` tells every session to end at once
and waits within one stop timeout. Since A7b the gateway drops no answer for a marker that was not confirmed (above). No shipped agent re-asks yet
(A7c), so the live voice chain (`--agent mock`) does not re-ask; `voice/reask_server_test.go` covers it with a test agent.

### 4.3 Model context


A short note built by code on an interrupted message ("interrupted after: ..."), never a shortened message. It needs a new store
reader method for markers, not a wider `Messages`, because `applyAnswerEffect` takes the last of `Messages()` as the trigger.
Touch points: `protocol/server/store/store.go`, `memstore`, `runtime/internal/conversations/postgres/store.go`, `storetest`,
`protocol/server/faulttest/scenarios.go`, `modelMessages` in `runtime/internal/dataplane/releaseagent/agent.go`. The `goalagent`
narrator context was not read.

### 4.4 Tasks

Each becomes an issue with the component labels of the repository. A3 (its played and total part) and the recorder tasks of
[design-e2e-audio-recording.md](design-e2e-audio-recording.md) need no design OK and can start now. A3 reports played and total audio, which every method needs; only its heard-text estimator waits for the open question 1 of ADR 0038.

| Task | Content | Blocked by |
|---|---|---|
| A1a | Protocol: event, command, server checks, memory and PostgreSQL stores, schema (built) | proposal change |
| A1b | Protocol: fault-injection scenarios and conformance over the four transports | A1a |
| A2 | Client: `client.Project` shows `interrupted`, `playedMs`, `totalMs`, `heardText` of the reader's own marker; `Client.MarkHeard`, `Conversation.MarkHeard` (built) | A1 |
| A3 | Voice: playout reports played and total audio per message; the heard-text estimator waits for question 1 of ADR 0038 | none for played and total |
| A4 | Voice: the gateway writes the marker (interrupted, unspoken, every choice question); A4c: also without barge-in and at the end of the call (issue #381) | A1, A2, A3 |
| A5 | Protocol: `question_event_id`; the gateway uses it | protocol side built (field, client, schema); the gateway switch is #198 |
| A6 | Protocol: bind rule inverted (built on branch `feat/200-voice-bind-rule`, issue #200; reader `HeardMarkersOf`) | A1, A5; must not ship before A4 |
| A7 | Protocol: re-ask as a bumped version; `STALE` for the old one. A7a (server, issue #201) built; A7b (gateway: forward every spoken answer after the wait; re-ask through the gateway, issue #432) built; A7c (the goal agent raises choices) not built | A6 |
| A8 | Data plane: the model note, both stores equal (built, issue #202: reader `HeardMarkersUpTo`, `server.Heard`, the release agent's system note; ADR 0038 M11) | A1 |
| A9 to A11 | Surfaces: `robotelos-chat`, MCP (first confirm a surface exists), console and `ui/` | A2 |
| A12 | Runner: criterion `agent_heard_marker` | A4 |
| A13 | Runner: a spoken answer before the question was played is not taken (specs built, issue #207: `voice/scripts/chain-specs-unheard`, `unheard` and its control `heard`, by voice with `ROBOTELOS_VOICE_BARGE_IN` off against the test-only answering agent of `robotelos-mockserver`; run by `chain-e2e.sh` and `chain-e2e.ps1`, alone with `chain-e2e.sh unheard`; the `ROBOTELOS_VOICE_BARGE_IN` on case is not a spec) | A6, A7 |
| G1 | Gate Q6 ([voice-quality-test-plan.md](voice-quality-test-plan.md)) | A12, A13 |
| A14 | Approvals by voice (issue #522, ADR 0038 M14). PR 1 built: `asks_approval` on the message, `spoke_before_end` on the marker, the feature `heard_spoke_before_end`, the gateway's marker of an approval question (section 3.6). PR 2 built: the goal agent approves on a spoken yes only after a question heard in full, else asks it again (twice at most). PR 3a built: `asks_confirmation` on a question of guessed values, its marker and `HeardInFull`. PR 3b built: a spoken answer takes a guess its words do not show only after the question that asked it was heard in full (section 3.6) | A4, A6 |

Tests first, per task, are listed in the ADR. Not in scope: cancelling the reply turn (B4), word-aligned timing, the
`ROBOTELOS_VOICE_BARGE_IN` default (approvals by voice are task A14). LiveKit Inference word timing is not read today and is unverified.

## 5. Parity

| Capability | CLI | MCP | `ui/` and console |
|---|---|---|---|
| V3a barge-in | No voice channel | No voice channel | Voice pane: no change expected |
| V3b marker (visible) | `robotelos-chat` shows "(interrupted)" and the heard text | Return it on the message (not verified: no conversation tool was found in `runtime/app/mcpserver`) | Show it |

## 6. Tests

Core, with fake transport, TTS, STT and clock:

1. Speech during playback pauses within the threshold.
2. Two words interrupt: synthesis context cancelled, queues empty, `Interrupt` called once.
3. Noise without words resumes at the same position, nothing lost or repeated.
4. A slow final transcript does not cause a resume first.
5. A wordless pause longer than the bound resumes and does not pause again on the same sound.
6. A second onset during one reply interrupts once.
7. Speech while a message waits or is being synthesized holds it.
8. No interruption in the first 3 s of agent audio.
9. Audio arriving after the interrupt, or written concurrently with it, is not played.
10. No leftover audio is put in front of the next reply.
11. Replies to earlier own messages, in any order, are captioned only; the new reply is spoken.
12. With a choice open, nothing is paused or dropped.
13. Typed text interrupts; an own voice message coming back does not.
14. A choice question raised for an earlier message, after an interrupt, is spoken.
15. The same when the question and its obligation arrive in separate pushes.
16. When catching up times out, the message is spoken, not dropped.
17. Session end while paused leaves no goroutine behind.

The list above is the core tests, written first and seen failing.

Chain: barge-in scenarios in English. Pass: quiet within 500 ms of the caller's onset, measured at
the caller; noise scenarios resume in over 90%.

`voice/caller` can now talk over the agent: `talk_over_ms` on `POST /v1/calls/{id}/say` (in Go
`caller.TalkOver`) waits for the agent to speak, then that long, and speaks over it. The result has
`quiet_after_onset_ms`, from the person's first loud sample to the agent going quiet; it is absent
when the agent had finished before the onset or did not go quiet in time. The echo warmup is the
first 3 s of agent audio per session, so a value below 3000, counted from the start of the first
reply, cannot interrupt it by speech. The chain scenarios are not built: the runner
(`robotelos-e2e`) has no `barge_in` utterance.

## 7. Risks

- **Echo.** An agent hearing itself would pause itself. Echo cancellation in the browser is
  assumed, not verified. Telephony is not covered.
- **Pacing** in small pieces can cause gaps under load.
- **Choices** stay partly open until V3b (3.6).

## 8. Decisions (accepted 2026-11-30)

| # | Question | Decision |
|---|---|---|
| B1 | Split V3 into V3a, V3b, V3c? | Yes |
| B2 | Pause then decide, or stop at once? | Pause then decide |
| B3 | What interrupts? | 2 words, interim or final, or typed text; a spoken "stop" alone does not, but is still sent |
| B4 | Cancel the Robotelos turn on interrupt? | No |
| B5 | Speak stale replies? | No, caption only |
| B6 | Open choice in V3a? | No barge-in until answered; full fix in V3b |
| B7 | Default of `ROBOTELOS_VOICE_BARGE_IN` before V3b? | Off, on for tests, because of B6's gap |

## 9. What this takes from other projects

Read, not run. No code is copied.

- LiveKit Agents (commit `7e3c2d2`): pause then resume after a false interruption, waiting for
  an open turn decision; echo warmup; protected speech.
- jargo (commit `3e3301b`): one cancellation per utterance, and its interruption test names as a
  checklist. Not taken: voice activity alone as the default interrupt.

## 10. Measured on a local LiveKit server (v1.8.4), 2026-11-30

Measured with the Go tests `voice/livekit/bargein_e2e_test.go`, since deleted and replaced by specs
([design](design-one-e2e-runner.md), section 10). FAKE speech services, the echo
agent, a simulated person. One Windows machine with Docker. Timings are measured at the person.

| Scenario | Result |
|---|---|
| Interrupt by speech | quiet 399 to 400 ms after the onset (limit 500 ms) |
| Talk-over through the caller's HTTP API | quiet 398 to 399 ms after the onset |
| Barge-in off (control) | the agent talks on for 6.92 s |
| Typed text | quiet 60 ms after the send |
| Noise | resumed in 20 of 20 runs. The noise is a synthetic tone with an empty transcript; this is not a proven rate for real noise |
| Choice open | no pause |
| A reply that arrives while the person makes a sound | held until the sound ended |
| One word, "stop" | pauses and resumes |

The scenarios typed text, caller talk-over and "stop" were never seen failing. Do not present them as proven
regression catchers.

Not covered: real speech services, echo, a browser, a slow final transcript, and the chain runner's `barge_in`
utterance.
