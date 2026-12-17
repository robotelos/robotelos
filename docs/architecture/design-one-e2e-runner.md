# Design: one end-to-end solution for voice and text

> Status: TARGET | 2026-12-01 | Accepted by the owner. Slices 1 to 3 built and run locally (sections 7 to 10). CI has not passed on this state.

## 1. What and why

`robotelos-e2e` with its JSON specs becomes the only end-to-end test of a conversation. The same
spec runs by text and by voice. There is no Go LiveKit harness beside it.

Two harnesses mean two vocabularies and two sets of limits that drift apart. The Go barge-in tests, deleted in
slice 3, did not run in CI either (the `voice gateway` job gave them no LiveKit server, so they skipped).

## 2. Additions to the runner and the caller

| Addition | Spec form | Voice | Text | State |
|---|---|---|---|---|
| Act while the agent answers | `{"say":"stop right now","intent":"chat","over":{"after_ms":3000}}`, or with `type` | Talks over (`talk_over_ms` of the caller); typed text: the caller marks the moment | Sends without waiting for the reply to finish | Built (slice 1) |
| Noise without words | `{"noise_ms":500,"over":{"after_ms":3000}}` | The caller plays noise | Nothing is done | Built (2a) |
| Stops quickly | criterion `agent_quiet_within_ms` | From `quiet_after_onset_ms` | Not applicable | Built (slice 1) |
| Pauses and goes on | criterion `agent_paused_and_resumed` | From the timeline of the call | Not applicable | Built (2a) |
| Reply heard in full | criterion `agent_spoke_at_least_ms` | From the timeline of the call | Not applicable | Built (2a) |
| Not paused | criterion `agent_not_paused` | From the timeline of the call | Not applicable | Built (2b) |
| Does not talk over the person | criterion `agent_not_over_person` | Needs the timeline of the call | Not applicable | Not built |
| Heard marker in the journal | criterion `agent_heard_marker` (task A12, [design-voice-barge-in.md](design-voice-barge-in.md), section 4) | Needs V3b and the marker `played_ms` within a tolerance of the caller-measured agent audio | Not applicable | Not built |
| Call of two people that the assistant joins | block `call` of the spec (section 11) | The caller plays both people, the notice and the leaving of the assistant | Nothing of it is done; the result has `call_not_run` | Built; run by hand over the local IMS core (section 11), not in CI |
| Recording of the call | `--record-audio` and `--record-dir` ([design-e2e-audio-recording.md](design-e2e-audio-recording.md), [ADR 0040](../adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md)) | The caller writes `person.wav`, `agent.wav`, `mix.wav` and `timeline.json`; files come back over the caller API | Refused | Not built |

The barge-in specs also run once with `ROBOTELOS_VOICE_BARGE_IN=off` and must fail. That replaces the Go control
test. The one exception is the open-choice spec (F2, section 5), which must pass.

## 3. What the code looks like today (read 2026-11-30)

- The turn loop is sequential: send, then collect the reply. It does not need to change for `over`: in voice the
  reply's text arrives before its audio ends, so the next step can talk over it. The step before it must then
  not wait for the agent's speech (`listen_ms` 0). In text, `over` is a plain send.
- `race` already runs steps concurrently, timed from the start of the turn, not from agent speech.
- `over` is a modifier of `say`, `type` or `noise_ms`, so it does not count as an action kind in `Utterance.Action()`. A noise
  needs `over` and has no `intent`.
- Spec decoding is strict, so an older runner rejects a spec with the new fields.
- Voice-only criteria fit the existing not-applicable path (`Criterion.NeedsCall`), and each
  needs a case in validation, evaluation and lint.
- The voice channel sends `talk_over_ms` for a spoken step with `over`, and `agent_quiet_within_ms` judges
  `quiet_after_onset_ms` (slice 1). For typed text see section 9.
- In a spec with an `over` step, the other `say` steps do not listen for the spoken answer. The latency samples of
  such a spec (`first_audio_ms` and the stages) therefore come only from the `over` utterance, and there are none when
  no new stretch of agent speech starts after it, as with barge-in off. A noise gives none.
- No spec model was found in `sdk/` or `apps/console/`. Not checked: control plane test fixtures,
  MCP and trials code that touch specs.

## 4. Slices

1. `over`, the quiet criterion and the interrupt spec, run in the CI
   chain with `BARGE_IN=on`; seen failing with it off.
2. Needs the agent's speech stretches. "Stop" and typed text moved here from slice 1 on 2026-11-30 (accepted):
   without the stretches they would pass with barge-in off too.
   - (a), built (section 8): `noise_ms`, `agent_paused_and_resumed`, `agent_spoke_at_least_ms`, and specs for "stop"
     and noise.
   - (b), built (section 9): specs for typed text over speech and for an open choice, and the "not paused" check.
   - A reply that arrives during speech gets no spec (F3).
3. Built (section 10): delete `voice/livekit/bargein_e2e_test.go` and the caller test of `voice/livekit/e2e_test.go`, and
   reduce its conversation test to a transport test (G1). `live_test.go` stays (G2); an earlier text of this slice
   deleted it.

## 5. Decisions (accepted 2026-11-30)

| # | Question | Decision |
|---|---|---|
| E1 | Do infrastructure tests (worker dispatch, room closing, agent token, data lane) stay in Go? | Yes. They test the transport, not a conversation |
| E2 | What happens to draft pull request 119? | Not merged with the Go tests. The specs are built on the same branch and replace them there |
| E3 | Built here or in the EvalKit series? | Here; on 2026-11-30 no other worktree had started a barge-in item |
| F1 | One "does not stop" criterion (`agent_speech_uninterrupted`)? | No. Separate checks: paused and resumed (`agent_paused_and_resumed`), reply heard in full (`agent_spoke_at_least_ms`), not paused (`agent_not_paused`, part (b)) |
| F2 | Is the open-choice spec kept although it cannot fail with barge-in off? | Yes, in part (b), as a behaviour check. The proof of the guard stays in unit tests |
| F3 | A spec for the held reply (a reply that arrives during speech)? | No. The case stays in unit tests |

Unit tests with fakes stay. They are not end-to-end tests.

## 6. Overlap with other work

Seen on 2026-11-30, uncommitted in other worktrees:

- `feat/e2e-model-judge` edits `runtime/internal/evalkit/e2e/e2e.go`, `runtime/internal/evalkit/evals/spec.go`
  and `check.go`, the files slice 1 changes. Expect merge conflicts.
- `fix/voice-redirects` edits `voice/caller/http.go`, which this branch already changes.

## 7. Slice 1 results (2026-11-30, local run)

Built: `over`, `agent_quiet_within_ms`, `voice/scripts/chain-specs-bargein/interrupt.json`, and in the chain two more
gateway and caller pairs (`BARGE_IN=on` and `off`) in the verbatim profile. A `then` with `over` is a `say` and needs
an `intent`. The barge-in passes run without `--budgets` and without `--require-spoken-reply`; no chain pass uses the
latter. CI calls `chain-e2e.sh all` and so includes the passes, but they have not run in CI yet.

Run on Windows with Docker Desktop, fake speech services, uncommitted tree. Three `chain-e2e.sh run` against one stack
and one passing `chain-e2e.ps1`:

| Pass | Result in 4 of 4 | `quiet_after_onset_ms` |
|---|---|---|
| Text | Passed; the quiet criterion is not applicable | - |
| Voice, `BARGE_IN=on` | Passed | 392, 393, 414, 419 |
| Voice, `BARGE_IN=off` | Failed on `agent_quiet_within_ms` only; `agent_said` passed | 6853, 6851, 6851, 6852 |

The bound is 500 ms, so the margin with barge-in on is about 80 ms. A slower machine can fail it; this was not tried.
In a `chain-e2e.ps1` run with a deliberately wrong `agent_said` value all three barge-in passes failed and the script
exited 1.

Measurements, on the same stack:

- Audio start delay after the reply commits: 56 to 62 ms. It is `first_audio_ms - recognition_ms - turn_wait_ms -
  agent_ms` of every utterance with those metrics in the `--out` reports of the voice pass (`BARGE_IN` off), the on
  pass and the run below. It includes the transport to the caller. The gateway's `tts_first_audio_ms` was 0 to 4 ms.
- Gaps in the agent's audio of 700 ms or more (the hangover of the caller's detector): none seen. A one-turn spec with
  the same long request ran with `robotelos-e2e --listen 30s` three times against each pair. The reply has 85 words, which
  the fake synthesizes as 10200 ms (120 ms per word), and `agent_audio_ms` was 10199 or 10200 in the reports read. A
  gap of 700 ms or more would have ended the stretch early.

Both measurements are of the fake synthesizer, which delivers its audio at once. They say nothing about a real one.

## 8. Slice 2 part (a) results (2026-11-30, local run)

Built:

- Step `noise_ms` (1 to 10000, needs `over`, no `intent`). By voice the caller plays broadband noise; by text nothing is done.
- Criteria `agent_paused_and_resumed` (at every sound over the agent it paused at most `n` ms after the sound began and
  spoke again) and `agent_spoke_at_least_ms` (from the stretch heard at the first such sound, the agent spoke at least
  `n` ms in all). Both are judged on the timeline of the call and are not applicable by text.
- Caller route `GET /v1/calls/{id}/timeline?settle_ms=N`. The runner asks with 6000 ms after the conversation; the
  caller answers with `settled: false` when the call did not come to rest within 30 s, and neither criterion then passes.
- Fake speech services: audio of at least 360 ms per synthesis, and `/_script` takes `{"noise": true}` for a phrase
  without words.
- Specs `stop.json` and `noise.json` in `voice/scripts/chain-specs-bargein`, with `n` = 700 and 9800.
- The chain with `BARGE_IN=off` now requires every barge-in spec to fail on its own criterion only: `interrupt` on
  `agent_quiet_within_ms`, `stop` and `noise` on `agent_paused_and_resumed`. The shell script reads the printed
  report, the PowerShell script the `--out` JSON.

Run on Windows with Docker Desktop, fake speech services, uncommitted tree, with unrelated containers running on the
same machine. The text pass passed. Three on and off rounds of `chain-e2e.sh` gave the same verdicts: on, all three
specs passed; off, all three failed as required. The values below are in ms from those rounds and from three more
probe rounds (copies of the specs with thresholds that cannot be met, so that the failure detail prints the value).

| Spec | Pause after the sound began, on | off | Agent audio summed, on | off |
|---|---|---|---|---|
| `interrupt` | 393 to 415 | 6850 to 6856 | 4940 to 4961 | 10800 |
| `stop` | 394 to 415 | 6612 to 6621 | 10560 | 10559 to 10560 |
| `noise` | 395 to 414 | 6251 to 6264 | 10199 to 10200 | 10199 to 10200 |

The summed audio is what `agent_spoke_at_least_ms` counts and comes from the probe rounds only.

Margins with barge-in on:

- `agent_paused_and_resumed`: at most 415 ms against 700 ms, 285 ms to spare.
- `agent_spoke_at_least_ms`: at least 10199 ms (`noise`) against 9800 ms, 399 ms to spare. `stop` has 759 ms to
  spare, but its sum includes the 360 ms answer to "stop", so that much of the long reply could be lost unnoticed.
- `agent_quiet_within_ms` (`interrupt`, slice 1): 415 ms against 500 ms, 85 ms to spare.

With barge-in off `agent_spoke_at_least_ms` passes: it checks that the reply was heard, not that anything paused. All
numbers are of the fake synthesizer and say nothing about a real one. A slower machine was not tried.

Also run:

- One `chain-e2e.ps1` under PowerShell 7 (`pwsh`) passed, with the same verdicts. Under Windows PowerShell 5.1 it stops
  at start-up, on its `docker logs ... 2>&1` wait loop.
- One `chain-e2e.sh run` with a deliberately wrong `agent_said` value in `noise.json` exited 1: the text and on passes
  failed, and the off check rejected the extra failed finding. The value was reverted.
- `voice/scripts/e2e.ps1 -v -run TestBargeIn` (the Go tests against a LiveKit server) passed.

At that time part (b) was not built; see section 9.

## 9. Slice 2 part (b) results (2026-12-01, local run)

Built:

- `over` on a `type` step. Caller route `POST /v1/calls/{id}/mark {after_ms}` waits as a talk-over does and answers
  `{at_ms}`, without audio. The runner marks, then sends the text. The timeline lists the moment as a sound with
  `typed`.
- `agent_quiet_within_ms` for typed text over the agent is filled from the timeline: from `at_ms` to the end of the
  agent stretch that holds it. It is not measured when the timeline is not settled or no stretch holds the moment.
  A typed step counts in no measure of the speech (word error rate, attribution).
- Criterion `agent_not_paused` `n`: at every sound over the agent it went on speaking for at least `n` ms after the
  sound began. A pause shorter than the caller's 700 ms hangover cannot be seen.
- `robotelos-mockserver --delay`. The chain starts a second mock server (:8789) with `--delay 1500ms` for the three
  barge-in passes; all other passes keep :8788. The delay keeps the answer to typed text from starting within the
  700 ms hangover after the speech stops, which would join the two into one stretch and hide the stop.
- Specs `typed.json` (`n` = 500) and `choice.json` (`agent_not_paused` 5000, `agent_spoke_at_least_ms` 9400; the
  long reply is 85 words, 10200 ms of fake speech).
- With `BARGE_IN=off` the chain requires: `interrupt` and `typed` fail on `agent_quiet_within_ms` only, `stop` and
  `noise` on `agent_paused_and_resumed` only, `choice` passes. The `choice` spec cannot fail with barge-in off: an
  open choice is not interrupted either way (F2). It checks the behaviour and is no proof of the guard.

Known gap: a mark is a time on the timeline of one call. After a hangup and rejoin an old mark time is not guarded.

Run on Windows with Docker Desktop, fake speech services, uncommitted tree. Three `chain-e2e.sh run` against one
stack exited 0 with the same verdicts. The values in ms are from three further probe rounds (copies of the specs with
thresholds that cannot be met, so that the failure detail prints the value); `stop` and `noise` were probed too.

| Spec | `BARGE_IN=on` | `BARGE_IN=off` | Measured | on | off |
|---|---|---|---|---|---|
| `interrupt` | pass | fail, quiet only | quiet after the person began | 390 to 414 | 6852 to 6859 |
| `typed` | pass | fail, quiet only | quiet after the mark | 55 to 59 | 6975 to 6980 |
| `stop` | pass | fail, paused only | pause after the sound began | 396 to 414 | 6613 to 6614 |
| `noise` | pass | fail, paused only | pause after the sound began | 393 to 396 | 6255 to 6257 |
| `choice` | pass | pass | stretch after the sound began | 6854 to 6863 | 6854 to 6856 |
| `choice` | pass | pass | agent audio summed | 10800 | 10799 to 10800 |

Margins of `choice`: about 1850 ms on `agent_not_paused`, 1400 ms on `agent_spoke_at_least_ms`; the sum includes the
answer to "stop right now", so that much of the long reply could be lost unnoticed. All numbers are of the fake
synthesizer. A slower machine was not tried. The text pass passed all five specs.

Also run: one `chain-e2e.sh run` with a deliberately wrong `agent_said` value in `typed.json` exited 1 (the text and
on passes failed and the off check rejected the extra finding); the value was reverted.

One `chain-e2e.ps1` under PowerShell 7 exited 0, and `voice/scripts/e2e.ps1 -v -run TestBargeIn` passed. A first attempt of the
latter hung in `apt-get update` inside its container, which was removed before the retry.

## 10. Slice 3 as built (2026-12-01)

Decisions:

| # | Question | Decision |
|---|---|---|
| G1 | What stays of the Go conversation test? | One small transport test, `TestTheAgentsAudioAndCaptionsReachThePersonInTheRoom`: the agent's tone arrives over the LiveKit track, and final captions of both lines arrive on `livekit.CaptionTopic` |
| G2 | Is `live_test.go` deleted? | No. It is kept until a spec has run against real speech services |
| G3 | What else do the specs check? | `choice.json`: the choice is still open (`obligation_open`). `noise.json`: no second agent message (`agent_messages_at_most` 1) |
| G4 | CI job "voice chain" died in `go build` ("error obtaining VCS status") | `-buildvcs=false` on each `go build` in `chain-run.sh` |

`noise.json` now has `quiet_ms` 5000 (was 1000). With 1000 the runner stopped collecting text before a second reply
could arrive, and the spec passed although the gateway had sent a turn after the noise. The noise therefore sounds
later in the reply than the values of section 9 were measured with.

What covers each deleted test (specs are in `voice/scripts`):

| Deleted Go test | Covered by |
|---|---|
| `TestBargeInStopsTheAgentWhenThePersonInterrupts` | `interrupt.json`. Old audio never continues after an interrupt: `TestTalkingOverTheAgentStopsIt` (`voice/trigger_session_test.go`), `TestInterruptStopsSpeechAndDropsWhatWaits` (`voice/bargein_test.go`) |
| `TestBargeInOffTheAgentTalksOn` | The `ROBOTELOS_VOICE_BARGE_IN=off` pass of the chain |
| `TestBargeInThroughTheCallersAPITalkOver` | `interrupt.json`, which talks over through the caller's API |
| `TestBargeInTypedTextOfTheSamePersonInterrupts` | `typed.json` |
| `TestBargeInResumesAfterNoise` | `noise.json`. No replay after noise: `TestPlayoutPauseAndResumeLoseNothing` (`voice/playout_test.go`), `TestSessionResumesAfterNoise` (`voice/trigger_session_test.go`) |
| `TestBargeInOneWordPausesResumesAndIsStillAnswered` | `stop.json` |
| `TestBargeInDoesNothingWhileAChoiceIsOpen` | `choice.json` |
| `TestBargeInAReplyThatArrivesWhileThePersonTalksWaits` | Unit tests only: `TestTriggerASoundThatOutlastsTheMessageHoldsTheNext` (`voice/trigger_test.go`), `TestSpeechWhileAMessageIsSynthesizedHoldsIt` (`voice/trigger_session_test.go`) |
| `TestTheCallerSpeaksIntoARoomAndMeasuresTheAnswer` | `chain-specs/echo.json` by voice. The session ends: `voice/gateway/gateway_test.go`, `TestTheSessionEndsWhenThePersonLeavesTheRoom` (`voice/livekit/e2e_test.go`) |

Limits now:

- No check in a real room that a reply is held while the person makes a sound.
- No upper bound on the agent audio heard after a noise (the Go test allowed the reply length plus 500 ms).
- `stop.json` allows a pause 700 ms after the sound began (the Go test: 500 ms).
- First audio: `budgets.json` limits `first_audio_ms` (P95, 16000 ms in `local`, 1500 ms in `stg`). Only
  `chain-e2e.sh` passes it, and only to its voice passes over `chain-specs` and `chain-specs-voice`. The barge-in
  passes and `chain-e2e.ps1` have no first-audio limit.
- The `obligation_open` and `agent_messages_at_most` checks also run by text.

Seen failing (2026-12-01, local, temporary breaks, all reverted):

| Check | Break | Failure |
|---|---|---|
| `echo.json` by voice | The session did not send the recognized turn | `agent_messages_at_least`: 0; `agent_said` |
| `choice.json`, `BARGE_IN=on` | The open-choice guard returned false | `agent_not_paused`: stopped after 394 ms; `agent_spoke_at_least_ms`: 4939 |
| `noise.json`, `agent_messages_at_most` | A resume after a wordless pause sent a turn | 2 agent messages, want at most 1 |
| `choice.json`, `obligation_open` | A temporary copy of the spec with `n` 2 (the expectation, not the behaviour) | 1 choice obligation remains open, want at least 2 |
| Transport test, tone | The transport played silence | 0 loud samples |
| Transport test, captions | Captions published on another topic | User and agent captions empty |

Runs without a break, on Windows with Docker Desktop, fake speech services, uncommitted tree:

- `chain-e2e.sh run` before the Go tests were deleted exited 0. `chain-e2e.ps1` after it exited 0. With
  `BARGE_IN=on`, quiet after the onset or the mark was 405 and 425 ms in the latter; with it off 6855, 6969
  (`typed`), and pauses of 6601 (`stop`) and 2234 ms (`noise`).
- `chain-e2e.sh all` exited 1: with `BARGE_IN=on`, `stop` paused 1626 ms after the sound began (limit 700).
- `stop` is intermittent with `BARGE_IN=on`: it failed in 2 of 11 runs that day (1626 and 732 ms). The cause was not
  investigated.
- With `quiet_ms` 5000 the noise sounds about 8 s into the reply of 10.2 s.

## 11. The `call` block (2026-12-17, robotelos/robotelos#652)

State: built in the spec format, the runner and a caller service for the IMS lab (`voice/cmd/phone-caller`). [`compose.speech.yaml`](../../deploy/ims-lab/README.md#spoken-call) of the IMS lab starts Asterisk, the Application Server and the phones; the lab README has the commands and says what such a run shows and what not. The first 14 live runs below used an older start script that is not in the repository; the last three used the Compose file. CI starts the services but makes no call.

```json
"call": {
  "other":  {"name": "Bob", "tts_voice": "am_michael"},
  "before": [{"by": "other", "say": "Shall we bring in the assistant?"}, {"by": "user", "say": "Yes, that is fine with me."}],
  "notice": "The assistant is joining this call.",
  "after":  [{"by": "other", "say": "Great, see you at dinner."}]
}
```

- Meaning: the persona is the user and is on the phone with `other`. They say `before`, both hear `notice`, and the assistant
  joins. Then `start` and the branches or the simulated user run as in every spec. After the conversation the assistant is sent
  away and `after` is said.
- Rules: `other.name` and `notice` are required; `by` is `user` or `other`; at most 10 lines before and 4 after; no
  `hangup` or `rejoin` step. `before` and the notice count in `max_seconds`.
- Caller: `POST /v1/calls` gets `call` (with `voice` and `text` for `tts_voice` and `say`) and answers when the assistant is in.
  `POST /v1/calls/{id}/dismiss` answers when it is out and `after` has been said. The runner calls it once, after it read
  the timeline, with a limit of 120 s. A failure is a technical error of the run.
- A voice channel without a second person gives a technical error before anything is said.
- Spec: `runtime/internal/evalkit/e2e/testdata/phone/phone-reserve-table-en.json`.

Live runs by hand on 2026-12-17: one Windows machine, the local IMS core and the AS, Whisper small and Kokoro in Speaches on the
CPU, the agent with `qwen3:8b` on Ollama. 17 runs, 14 passed:

| Runs | Passed | Cause of the failures |
| --- | --- | --- |
| 1 | 0 | The recognizer wrote "River Cafe" for "River Café". The spec books "Blue Garden" since then |
| 3 | 2 | Asterisk refused a new media leg that was not ready yet (422). `asterisk.Client.Attach` repeats the request since then |
| 5 | 4 | Test suites ran on the same machine. The speech server needed 67 s for a sentence of 6 s, and the session ended at the limit of the client, 60 s |
| 5 | 5 | |
| 3, with the Compose file | 3 | |

- In the last eight runs the word error rate of the recognizer was 0. The recordings of both phones were recognized again: each
  phone heard every line of the other person and of the assistant, and after the dismissal only the other person.
- In the series of five, the time from the end of the person's speech to the first audio of the answer was 7.3 s at the median and
  20.4 s at most. Other work ran on the machine, so this is no statement about the product.
- A run does not show media through the core, a conference service of an operator, or consent that is recognized from words: the
  audio goes directly between the phones and Asterisk, and the lab program sets the consent.
- Open: a session whose recognition ended leaves a silent assistant in the call. Nobody in the call is told.
