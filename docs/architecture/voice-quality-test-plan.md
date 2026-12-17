# Plan: continuous quality tests of the whole system over WebRTC

> Status: PLAN | 2026-11-30 | Executed in part: Q0 to Q3 are built, by its own status paragraphs; verified by existence (2026-11-25): `evals.Agree`, `evals.Gates`, the citations in `.github/workflows/ci.yml` and the Makefile. Q6 is not passed (2026-11-30, see its status line). The other slices were not checked.

Status: plan for agreement, 2026-11-19. Nothing in sections 3 to 9 is built except where it says "exists". It builds on `voice-livekit-integration.md` (sections 5.3, 5.6, 5.7), `test-pyramid.md`, `protocol-slice-multimodal.md` and `voice-e2e-plan.md`.

## 1. Goal

While the system is developed, a developer or the pipeline can answer with one command, within minutes, whether a change made the system better or worse, for every way a customer reaches it:

- **voice** (speech in, speech out),
- **data**: what the agent expects of the data channel and the protocol (captions, state, surfaces, answers),
- **visual widgets** (A2UI) that the customer operates by **voice or by tap**, or by both at once,
- **durable work** that outlives the call.

Step 2 (later, section 10): the same machinery as a test automation product for the tenants of Robotelos.

## 2. Principles

1. **The journal is the oracle.** What happened is judged from the conversation's committed events and the inspection of the engine, not from the agent's words. Audio is measured (latency, recognition), never trusted as proof of an outcome. A grounded outcome is the state of the backend (τ-bench, τ-Voice).
2. **One spec, many channels.** A scenario is data. The same spec runs as text, as voice, with taps, with noise. The differences between the runs are the result.
3. **Deterministic first, models second.** Level A runs with a verbatim fake recognizer and scripted models, so a red result is a bug. Level B runs real speech and a real model and reports rates against a baseline.
4. **Negative controls.** The suite must fail on a known-bad system. Every check ships with a deliberately broken agent or lane that it has to catch (section 8). A green suite that cannot go red proves nothing.
5. **Test first, also for the test tools.** Each slice below states the tests that come first; the tools get mutation checks like any code.
6. **Cost and time are budgets.** The inner loop is minutes and free of cloud costs; costly runs are scheduled.

## 3. The ladder

| Tier | What runs | Speed | Cloud | When | Exists |
|---|---|---|---|---|---|
| **T0** unit | pure logic: word error rate, entity matching, binder, validators, surface builders, grants | seconds | no | every save | partly |
| **T1** component | voice session, worker, caller, gateway with fakes | seconds | no | every save | yes |
| **T2** lane conformance | the protocol conformance suite over the LiveKit data lane, with fault injection (drop, reorder, duplicate, reconnect) | under a minute | no (local server in a container) | every change to the lane | no (T2 needs slice Q4) |
| **T3** local chain | LiveKit server, mock or real Robotelos target, fake speech, gateway, caller, `robotelos-e2e` over text and voice | 1 to 3 min | no | every pull request, and `make voice-check` | **yes** (`voice/scripts/chain-e2e.ps1`: text and voice pass, voice against the text baseline shows no regression) |
| **T4** browser WebRTC | a real Chromium with fake media devices and the console's voice pane and A2UI renderer, driven by Playwright | 3 to 10 min | no | nightly and before a release | partly (Playwright exists for the console; no WebRTC) |
| **T5** live | real speech services and a real model, k runs per spec, perturbations, baselines, judges | 10 to 60 min | yes | nightly and weekly | no |
| **T6** outer loop | LiveKit Agent Simulations, vendor suites, replay of real calls, production monitoring | continuous | yes | after launch | no |

T3 is the workhorse of the development loop; T5 is where quality is optimized.

## 4. Simulating the customer

The simulated customer is an actor with three ways to act and one way to look:

| Act | How it is done | Which path it exercises |
|---|---|---|
| **say** | words are synthesized (or verbatim in tier T3) and played into the room as a microphone | audio, recognition, turn taking, the voice binder |
| **tap** | `SelectOption` / `AnswerObligation` with `source: ui` over the customer's own protocol connection, exactly as the console's `Hub.SurfaceAction` does after an A2UI action | the answer command, the version check, `STALE` |
| **type** | `submit_message` as text | the text path |
| **look** | the actor reads the current surface and open obligations of the conversation (A2UI messages and their plain-text fallback) before it decides | what the customer is shown |

**Hybrid and race.** A step may act in two ways at once, with an offset, to test "the first valid answer wins":

```json
{
  "id": "choose-table-time",
  "channel": "voice",
  "start": {"say": "Ich möchte einen Tisch für zwei Personen"},
  "branches": [
    {"id": "pick", "when": {"agent_raised": "choice"},
     "then": {"race": [
        {"say": "die zweite", "after_ms": 0},
        {"tap": {"option": "19:30"}, "after_ms": 400}]}}
  ],
  "success_criteria": [
    {"kind": "surface_shown", "component": "ChoicePicker", "options_at_least": 2},
    {"kind": "obligation_answered", "option": "19:30", "source": "voice"},
    {"kind": "answers_recorded", "n": 1},
    {"kind": "state_equals", "key": "reservation.time", "value": "19:30"}
  ]
}
```

The new utterance kinds are `tap`, `type`, `race`, `hangup`, `rejoin`, `barge_in` (speak at t ms into the agent's audio), `pause` and perturbation modifiers. Today a spec only has `say`. The criteria `surface_shown`, `obligation_answered` and `answers_recorded` are new; `state_equals` exists. The criterion on `source: voice` needs the protocol to record whether a message was spoken, which it does not yet (`protocol-slice-multimodal.md`, "Not built"). As of 2026-11-30 the runner has no `barge_in` kind; `voice/caller` can talk over the agent (`talk_over_ms`, [design-voice-barge-in.md](design-voice-barge-in.md), section 6), but no spec uses it.

**What is asserted about the widget.** Structure, not pixels: the A2UI messages are valid against the catalog, the components and option ids match the obligation, a button carries only the obligation id and option id (never a digest), the plain-text fallback numbers the options, and after the answer the surface is revised (selection shown, buttons off). Pixels and accessibility are tier T4.

**Real click in a browser (T4).** A Playwright test opens the console, joins the room with the fake microphone, waits until the widget is rendered, clicks a real button, and then reads the result from the journal through the same oracle. This is the only tier that proves that the renderer, the action bridge and the lane work together.

**Model-played customers (T5).** A persona with a goal speaks and decides to tap or speak, from the same "look" input. Their conversations are checked for simulator errors and regenerated when the simulator, not the agent, went wrong (EVA-Bench).

### 4.1 Personas, customers and mock accounts

**Personas** are taken over from the earlier version (`job-metadata.ts`: a persona snapshot with name, description, tone, knowledge level, emotional state, behaviour modifiers, TTS voice and spoken language; a mock user; a goal per conversation). In the spec: `persona` is the reusable character (its name is a label such as "Frustrated customer", not a person), `customer` is who it is cast as in this scenario (a mock user with name, user id and description), and `goal` stays the one thing that changes per conversation. The persona's `tts_voice` and `spoken_language` steer the simulated caller; a scripted user ignores the character traits, a model-played one uses them.

**Mock accounts and seed data.** A scenario in which the planner has to store or retrieve something needs an account that has something in it. The design (extends `test-pyramid.md` 3.4):
- every run uses a **synthetic account** created for it (row level security keeps it apart from real accounts), with the mock user as its principal;
- a spec can declare `fixtures`: records the account holds before the scenario starts (for example an existing booking to move, a reminder to list, a contact to look up);
- fixtures are written through a **diagnostic seeding capability** of the target, granted only to a principal with a diagnostic scope on an environment that enables it (like the inspection capability); never by writing to the database;
- the grounded outcome (`state_equals` and, later, records criteria) is read through the inspection, and the account and its data are removed by the run's cleanup or the retention job;
- persona, customer and fixtures together are the "test data set" that tenants will manage in step 2.

## 5. The data channel contract

What the agent and clients may expect, as a table that is also the test list. Where an item is only designed, the test is written first and stays red until the slice lands.

| Item | Direction | Content and rules | Test (T2/T3) |
|---|---|---|---|
| Captions | agent to room | Today topic `robotelos.caption`, JSON `{role, text, final}`; target `lk.transcription` with `lk.segment_id`, `lk.transcribed_track_id`, `lk.transcription_final` | schema; interim then final share a segment id; the final text equals the journal's message text |
| Agent state | attribute | `lk.agent.state`: listening, thinking, speaking, with `robotelos_role`; no account, no token | values follow a scripted turn; attributes of all participants are scanned for secrets |
| Progress | agent to room | ephemeral frame as lossy or reliable packet, text up to the packet limit | arrives only while a listener is present; never replayed after a reconnect |
| Surfaces | per D4 over the customer's own protocol connection; over the lane only for clients without one (slice L5) | `robotelos.surface`, A2UI messages and fallback | the same events reach a client on the protocol connection and on the lane; a view reduced from either is equal |
| Answers | customer to agent side | `answer_obligation` with `expected_version`; at most one wins | tap, voice and race scenarios; a second answer is `STALE`; a non-responder is refused |
| Text input | customer to agent | `lk.chat` or `submit_message` | arrives once; interrupts speech |
| Size | all | at most 15 KiB per reliable packet; larger content is paged or chunked | a surface of 40 KiB arrives complete and in order |
| Order and gaps | all | ordered per sender; a gap is detected by the contiguous sequence and repaired by `read_after` | drop and reorder faults; the view converges |
| Reconnect | all | a customer who reconnects resumes from the checkpoint; ephemeral frames are not replayed | kill the connection mid-turn; no duplicate message, no lost answer |
| Authority | all | the sender identity is set by the server and is evidence; data from a customer is never an agent's frame; attributes set by a client are not trusted | a customer publishes a forged `robotelos.surface` or caption on the agent's topic: it is ignored or rejected |

**Lane conformance (the idea that makes this cheap).** `protocol/conformance` already runs one set of scenarios on every transport and, with a fault store, on faults. The LiveKit data lane becomes a fifth transport of that suite. Every behaviour that is promised for WebSocket, gRPC and SSE is then promised and tested for WebRTC with no new scenario code.

## 6. The quality measures

Gates are first relative (no worse than the baseline of `main`, within a tolerance); absolute ceilings come from the research (`voice-livekit-integration.md` 5.7) and are replaced by our own measured values after the first baselines.

| Measure | Tier | Gate at the start |
|---|---|---|
| Spec pass rate, pass^k and pass@k with confidence interval | T3 (k=1), T5 (k≥5) | T3 all pass; T5 no worse than baseline |
| Grounded outcome (state of the backend) | T3, T5 | exact |
| Entity accuracy (names, numbers, dates arrive right) | T3 verbatim, T5 | T3 100%; T5 by baseline |
| Word error rate and its split by language | T5 | alert above 10% (research guide: under 5% is enterprise grade) |
| Failure attribution: asr-induced against agent behaviour | T5 (text vs voice) | reported, no gate |
| Latency by stage, P50, P95, P99: end of speech, final transcript, message committed, answer committed, first audio | T3 (trend), T5 | first audio P95 not above baseline by more than 20%; research ceiling: turn latency P95 above 1,500 ms is critical |
| Barge-in: time until the agent's audio stops, share of recovered interruptions, the journal holds what was played | T3, T5 | stop within 500 ms (first guess, measure it); recovery above 90% |
| Spoken equals shown (text recognized from the agent's audio against the journal's text) | T5 | word error rate of the agent's speech under 5% |
| Surface contract (valid A2UI, fallback, revision, no digest in buttons) | T2, T3 | exact |
| Lane faults: no loss, no duplicate, convergence | T2 | exact |
| Perturbation robustness: drop in pass rate per perturbation | T5 weekly | reported, alert on the worst drop growing |
| Call versus work: the result of work started before a hang-up is in the journal | T3, T5 | exact |
| Cost per run (tokens, speech seconds) | T5 | budget per run, run is aborted above it |

Barge-in row, as of 2026-11-30: the stop time and resume after noise (a synthetic tone, 20 of 20) were measured, locally with fake speech services ([design-voice-barge-in.md](design-voice-barge-in.md), "Measured"). It is not gated by the runner; the share of recovered interruptions is not established for real noise, and the journal does not hold what was played.

## 7. The development loop

- **Inner loop, minutes:** `make voice-check` starts the local stack once (LiveKit server, mock or real target, fake speech, gateway, caller), keeps it running, and runs T0 to T3 for the packages that changed, with the specs tagged `smoke`. A watch mode reruns on a file change. The same stack is reused by tests so a run does not start containers each time.
- **Pull request:** T0 to T3 in CI (the voice container job). A failing spec prints its transcript, the journal events and the stage timings; a latency report compares with `main`.
- **Nightly:** T4 and a small T5 (k=5, live models) against `main`; reports are stored as JSON next to the baselines and drawn as a trend per spec and per measure.
- **Weekly:** the perturbation suite, load steps, the judge calibration check.
- **After a release:** T6 replay of sampled real conversations as new specs, with personal data removed.
- **A baseline** is a report in the existing `e2e-report` format, with the channel, the profile, the evidence level and the versions of the system, the models and the voices. Moving a baseline is a reviewed change.
- **Flaky tests:** a spec that fails once and passes on rerun is reported as flaky and counted; a flake budget per suite is a gate. A flake is a bug in the test or the system, never silently retried.

## 8. Negative controls: known-bad systems the suite must catch

| Broken thing | Check that must go red |
|---|---|
| agent answers after 6 s | latency gate |
| agent keeps speaking after barge-in | barge-in stop time |
| agent speaks text that differs from the journal | spoken equals shown |
| surface without fallback, or with a digest in a button | surface contract |
| agent ignores a tap, or applies a second answer | answer scenarios |
| lane drops a packet, reorders two, duplicates a command | lane conformance |
| customer forges an agent frame | authority test |
| agent claims "booked" but no effect exists | grounded outcome |
| hang-up cancels the work | call versus work |
| recognizer mishears a name | entity criterion, attribution |

The broken agents and lanes are small test doubles next to the mock agent; each negative control is part of the suite and runs in T1 to T3.

## 9. Slices, each test first

| Slice | Content | Tests written first | Done when |
|---|---|---|---|
| **Q0** | Keep the local chain as the baseline: `chain-e2e.ps1` for Linux and macOS shells too (`make voice-check`), the stack kept running, a CI job | a test of the script's helper functions; the chain run itself | one command runs T3 and exits 1 on a regression |
| **Q1** | Spec kinds `tap`, `type`, `race`, `hangup`, `rejoin`, `pause`, per-utterance language; the user side gets `Tap`; criteria `surface_shown`, `obligation_answered`, `answers_recorded` | spec decoding and validation, a scripted user, the runner over a fake channel, a mock agent that raises a choice (exists) | a choice scenario passes by tap, by type, and fails on the negative controls |
| **Q1b** | Fixtures and mock accounts: spec `fixtures`, a `Seeder` seam in the runner, a seeding capability on the target (diagnostic scope), cleanup | spec validation of fixtures; a runner with a fake seeder; a target double that refuses an undiagnosed principal | a scenario that needs an existing booking passes against a seeded account, and a second run starts clean |
| **Q2** | The caller looks: it reads surfaces and open obligations from its own protocol connection and decides (scripted rules first) | the actor with a fake conversation; race with offsets | a race of voice and tap yields one canonical answer and one `STALE` |
| **Q3** (built) | Entities and attribution: spec `entities`, criterion `entities_heard`, failure attribution in the text against voice report | table tests on matching (numbers, dates, spellings), report tests | a run with one misheard name is labelled asr-induced |
| **Q4** | The LiveKit data lane as a transport of the conformance suite; fault injection on the lane | the conformance run against a fake lane, then the real one; drop, reorder, duplicate | the existing scenarios pass on the lane; faults converge |
| **Q5** | Stage timings: gateway spans, `traceparent` from the runner, per-stage percentiles in the report, regression gate with tolerance | span tests, report layout test, a delayed-stage double | a slowed stage is named in the failing report |
| **Q6** | Barge-in and interruption: caller `barge_in`, played-position marker in the journal, stop-time metric | needs W2 and V3 (V3a is built; the marker is V3b, designed in [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), not built); double that keeps talking | the stop time is measured and gated |
| **Q7** | T4: Playwright with Chromium fake media against the console, A2UI click, journal oracle | page-object tests against the dev server | a button click and a spoken choice both end in the journal; a visual regression of the widget is caught |
| **Q8** | T5: live profile, k runs, pass@k and pass^k with intervals, perturbations (noise, microphone, packet loss, voice, speed), scheduled runs, trend store | statistics unit tests; perturbation doubles | the nightly report shows the drop per perturbation |
| **Q9** | Judges and calibration: human-labelled set, agreement (kappa), judges advisory until calibrated | agreement computation tests; a judge double with known verdicts | the judge's agreement is reported and gates nothing until it passes a threshold |
| **Q10** | Real conversations to specs: journal to spec with personal data removed | redaction tests; a known journal gives a known spec | a failing real call becomes a regression spec |

**Status of Q0 to Q2 (2026-11-19): built, test first.**

- **Q0:** `voice/scripts/chain-e2e.sh` (and the PowerShell twin) with `up`, `run`, `down` and `all`; Makefile targets `voice-check`, `voice-up`, `voice-run`, `voice-down`. One run of `make voice-check` is the native tests, the runner's tests and the whole chain. Not yet: a CI job that runs it.
- **Q1:** the spec has the utterance kinds `say`, `type`, `tap` (by option id or label, or by position), `hangup`, `rejoin`, `pause_ms` and `race` with `after_ms`, a `language` per utterance, and branches that wait for `agent_raised: choice|approval`. New criteria: `surface_shown` (component and number of options, judged on what was shown before the answer), `obligation_answered` (option and the source `ui`, `voice`, `text` or `command`) and `answers_recorded`. The persona carries what the earlier version has (description, tone, knowledge level, emotional state, behaviour modifiers, voice, spoken language) and the scenario a `customer` (mock user). The conversation projection now says how an obligation was answered (`Source`) and can be read in full (`Projection`). A step that cannot be done (no choice shown, no such option) is a finding about the system, not a technical error; a hang-up on the text channel is an unrunnable run that says it needs a call. Words are changed by modifiers, never a tap or a hang-up.
- **Q2 (scripted):** the simulated customer looks before it taps: it waits for a choice to be shown, resolves the option against it, and remembers the surface it saw. A race lets the server pick the first valid answer; the loser (stale) is no error. Voice and persona: the caller takes the persona's voice and language per call.
- **Run on the chain (mock agent, fake speech):** `choose-by-tap`, `choose-race`, `echo-book-table` pass over text and over voice with a word error rate of 0, `hangup-rejoin` passes over voice, and the voice run against the text report as the baseline shows no regression. Mutations of the tap tolerance, the label matching and the answered-choice rule are caught.
- **Q3 (built):** an utterance can name its `entities` (names, numbers, times, dates); `entities_heard` fails on the first one the system did not hear, matching them as words (case and punctuation ignored, numbers as digits or words in English and German, a time as `19:30`, `19 30` or `1930`; `2` is not found in `20`). A failed voice run is attributed: **recognizer** when an entity was misheard, **agent** when everything that mattered arrived, **unattributed** when speech was heard wrongly and the spec names no entity. The report counts them (`failed_recognizer`, `failed_agent`, `failed_unattributed`), the CLI prints them, and a comparison against a text baseline names who is to blame for a regression. The chain has a scenario for it (`book-with-entities`); the negative control (a recognizer that mishears 19:30) is a test of the runner. Mutations of the compact matching, the number words and the attribution are caught.
- **CI:** the workflow has a job `voice chain` that runs the worker and room tests against a LiveKit server (testcontainers) and `voice/scripts/chain-e2e.sh all`. It has not run on GitHub yet.
- **Not yet:** Q1b (fixtures and mock accounts), the criterion on `source: voice` against a real agent (the mock agent does not bind speech; the goal agent's binder does, but no modality marker is recorded), a model-played customer, Q3 onwards. The runner tests take about 37 s because of the waiting windows of the mock agent; a faster clock would shorten them.

### Status of Q1b, Q5, Q8, Q9 and Q10 (2026-11-23), the parts that need no media host

Built test first in `runtime/internal/evalkit/evals` and `runtime/internal/evalkit/e2e`; what needs LiveKit, native media libraries (the `voice` module does not build on the Windows development machine: no `pkg-config`) or a browser is not built.

- **Q1b (runner side):** a spec can name `fixtures` (kind, key, data; keys are unique). `e2e.Options.Seeder` seeds them before the conversation and returns a cleanup that runs once after it, also after a failed run. A spec with fixtures and no seeder is UNRUNNABLE before any contact (since slice B2); a failing seed and a failed cleanup are technical errors, never a pass. **Not yet:** a seeding capability on the target (diagnostic scope) and the seeder that uses it.
- **Q5 (client side):** the runner measures the time from sending a message to the first answer of the agent for every answered turn (`RunResult.ReplyMS`); the report has P50, P95 and P99 (`Metrics.Reply*`); `Compare` gates on the P95 with `Tolerance.ReplyP95Pct` (`--tol-latency-pct`). **Stages inside the system (built 2026-11-23, test first):** `voice.Timeline` (stamps in `voice.Session`: last recognized words, turn sent, first agent message, speaking begun, first audio, spoken), served by the gateway at `GET /v1/sessions/{id}/timings`; the caller adds `recognition_ms`, `turn_wait_ms`, `agent_ms`, `tts_first_audio_ms` and `speak_ms` to the metrics it already reports (`first_audio_ms`); the runner reports P50/P95/P99 per stage (`Metrics.Stages`, `StageNames`) and `--tol-stage-pct` fails a comparison and names the slowed stage (a move under 100 ms is noise). The stages of two processes are comparable only on one machine (the Docker chain). Decided with the owner: gateway timings and the caller, not OpenTelemetry spans. **Not yet:** spans with a `traceparent` from the runner, a baseline kept for the stages.
- **Environment and budgets (built 2026-11-23, test first; decided with the owner):** the report names its environment (`--environment local|dev|stg|prod`, written as `Report.Environment`); `Compare` refuses two reports of different environments; the store key's profile is `<profile>-<environment>` so that series are kept apart. `--budgets <file>` reads quality thresholds per environment (`e2e.ParseBudgets`, strict): ceilings for the P95 of each stage, for the time to the first answer, a lowest pass rate, a highest word error rate, and the relative tolerances that stand in for flags not given; a run over a ceiling of its environment fails with the number and the ceiling (`BUDGET (env): ...`). `voice/scripts/budgets.json` is the starter: `local` is derived from the measured CPU run with room to spare, `stg` is the research guide's numbers and **not measured**; `CHAIN_ENV` picks the environment of `chain-e2e.sh`. **Not yet:** capture of the speech provider and models that really ran (the label is the person's word), a baseline kept per environment in the repository.
- **Q6:** not passed (2026-11-30; V3b designed 2026-12-06, not built). Built: barge-in without a marker (V3a, off by default) and a caller that talks over the agent and reports `quiet_after_onset_ms` ([design-voice-barge-in.md](design-voice-barge-in.md)). Missing: the played-position marker in the journal (V3b) and the runner's `barge_in` kind, so the stop time is not gated. Status when written (2026-11-23): not built; it needs the interruption marker of the voice session (W2/V3) and a host that builds the voice module.
  **Gate (proposed 2026-12-06, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)):** Q6 is passed when, on three consecutive CI `voice chain` runs on `main`, all of this holds: (1) `interrupt.json` passes `agent_quiet_within_ms` (500 ms) with `ROBOTELOS_VOICE_BARGE_IN=on`; (2) the same spec passes the criterion `agent_heard_marker`; (3) with `ROBOTELOS_VOICE_BARGE_IN=off` each barge-in spec that interrupts the agent fails on its own criterion only, and the open-choice spec still passes (F2 in [design-one-e2e-runner.md](design-one-e2e-runner.md)); (4) the unheard-choice spec passes; (5) the stop time appears in the report and is gated by `voice/scripts/budgets.json`. All numbers come from fake speech services, so they prove timing and not speech quality. The current margin of the stop time is about 85 ms (500 ms limit, 392 to 419 ms measured locally); a tight margin can make the gate flaky on slower CI machines.
- **Q8 (text side):** `evals.PassAtK`, `evals.PassHatK`, `evals.Wilson` and `evals.Percentile`; perturbations `chars`, `drop`, `repeat`, `nopunct`, `lower` beside `typos`, `filler` and `shout`, all of which leave the words that carry a value alone (the entities of the utterance and any word with a digit) and read no word of any language; `e2e.Sweep` runs the specs as they are and again with each perturbation and reports the pass rate with its interval, the fall, and whether the fall is more than luck; `robotelos-e2e --sweep [--sweep-out file]`. **Not yet:** acoustic perturbations (noise, microphone, packet loss, voice, speed), scheduled runs, the trend store view.
- **Q9 (measures):** `evals.Agree` (agreement and Cohen's kappa of a judge with people over labelled runs, with the counts of false passes and false fails; kappa undefined when only one verdict exists) and `evals.Gates` (a judge gates only with enough labelled runs and a kappa at or above the threshold). **Not yet:** a model judge as a criterion, the human-labelled set, the report of the agreement.
- **Q10 (text side):** `evals.Redact` (email, long numbers, the names the owner gives; the values of the work stay) and `evals.SpecFromTranscript` (the first message of the person starts the spec, later ones follow the agent message they answered, the owner adds the criteria). **Not yet:** reading a journal from the store and the command that writes the file.
- **Real-model measurement of the interpreter and the plan that waits as a whole:** `scenarios/live_edge_test.go` holds 26 cases for a real model (Ollama); the ledger has the results.

### Paired acceptance with real models

The current launcher uses LiveKit Cloud Inference. The [local voice implementation tasks](work-and-evidence-implementation-tasks.md#local-speech-services-and-shared-acceptance) add local speech adapters and retain the same paired runner and scenario files.

`TestLiveGoalSpecsOverTextAndVoice` loads the Goal agent JSON corpus once and runs it over Conversation Sync and over a call using the same `e2e.Run` driver and `evals.Spec` criteria. Both runs use the same real data plane and PostgreSQL test schema, with a separate conversation per trial. The caller synthesizes the scripted user's words and the runner records the recognized transcript and received audio. The test fails if a voice trial has no spoken exchange or if an applicable criterion was skipped.

Build the production voice binaries on a host with the native media dependencies described in [the voice README](../../voice/README.md). Run the test on that host so the binaries and data plane share loopback. Export the LiveKit Cloud settings (`LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`) and use Docker or set `ROBOTELOS_TEST_DATABASE_URL` for disposable PostgreSQL. Set the two binary paths to absolute paths.

```sh
go build -tags voice_native -o /tmp/robotelos-voice-gateway ./cmd/voice-gateway
go build -tags voice_native -o /tmp/robotelos-voice-caller ./voice/cmd/voice-caller
ROBOTELOS_E2E_LIVE_VOICE=1 \
  ROBOTELOS_E2E_VOICE_GATEWAY_BIN=/tmp/robotelos-voice-gateway \
  ROBOTELOS_E2E_VOICE_CALLER_BIN=/tmp/robotelos-voice-caller \
  ROBOTELOS_EVAL_OLLAMA_URL=http://127.0.0.1:11434 ROBOTELOS_EVAL_MODEL=qwen3:8b \
  go test -tags=integration ./runtime/dataplane -run '^TestLiveGoalSpecsOverTextAndVoice$' -count=1 -v
```

Azure can supply all three language model roles as in the text test. Set `ROBOTELOS_E2E_SPECS` to use a different directory for both runs, `ROBOTELOS_E2E_K` to repeat each scenario, or `ROBOTELOS_E2E_REPORT` to write separate reports with `.text.json` and `.voice.json` suffixes. Opting in with missing configuration fails the test. CI's local chain remains available for deterministic transport coverage.

Both channels verify effects using the authenticated conversation inspection endpoint. The reminder scenarios require one persisted reminder, one successful provider operation, and one achieved Goal. The fallback scenario checks which branch succeeded. The test ride and walk run local fixtures rather than external providers. For external changes, the engine integration scenarios inject trusted `FactChange` commands and controlled provider outcomes. The paired JSON suite sees actual protocol events and persisted state. It does not yet inject external fact changes or verify effects at a third-party sandbox.

Order: Q0, Q1, Q2 first (they give the click-or-speak scenarios in the inner loop), then Q3 and Q4, then Q5 and Q6 as the matching features land, then Q7 to Q10.

## 10. Step 2: test automation for the tenants of Robotelos

What the tenant gets: write scenarios, run them against their own agents on every change or on a schedule, see pass rates, latency and failures, over a call, a chat or both, and use them as a release gate.

What step 1 must already have, so that step 2 is a packaging task and not a rewrite:
- **A stable scenario format and report format** with versions; the spec is the product's file format.
- **API first:** the runner is a library behind a Control API resource (`TestSuite`, `TestScenario`, `TestRun` as desired-state resources like the rollouts of ADR 0018; background work on rows, ADR 0017), with the CLI (`robotelos test run`), the MCP tools and the web UI as shortcuts over the same operations.
- **Managed runners and callers** per account: synthetic participants marked as test traffic (the traffic class that keeps tests out of production billing and analytics), per-tenant credentials, no tenant sees another's rooms or recordings, row level security on every row.
- **Safety:** effects only through sandbox providers, an environment declared by the target, `prod-safe` tags for what may run in production, rate limits, and a cost budget per run and per account (speech and model minutes), enforced before a run starts.
- **Data:** retention and erasure of recordings and transcripts as for conversations (ADR 0004); simulated customers and their audio are not personal data, but samples taken from real conversations are.
- **Quality of the product itself:** the quality gates of this plan run on the tenant offering too, because the tenant's confidence rests on the test tool being right (negative controls and calibration stay in).
- **Surfaces for results:** a report API, trend per spec, comparisons between two agent versions (the rollouts of ADR 0018 can use a suite as the gate of a promotion).

Not decided: pricing, the persona library, whether tenants bring their own speech keys, and how much of Level B (live) is included.

## 11. Risks

- **Speech services cost money and vary.** The verbatim profile and cached audio keep T3 cheap; T5 has a budget and a seed for every random choice.
- **Browser media tests are fragile.** T4 uses fake devices and a fixed audio file, a retry budget that is counted, and its own trace and video artefacts.
- **A simulator that is wrong looks like a bad agent.** Simulator checks, regeneration of faulty simulations, and the attribution of failures guard against it.
- **LiveKit specifics are unverified on Cloud.** Agent kind, room closing and the worker were shown on a local server only (`voice-livekit-integration.md` 5.5). T5 against Cloud is where this is checked.
- **Thresholds from vendors are self-reported.** They start the gates; our own baselines replace them.

## 12. Decisions

Decided by the owner on 2026-11-19:
- **Modality marker: yes.** A tap is recorded as `source: ui`, a spoken answer bound by the agent as `source: voice`. The protocol gets a way to say that a message was spoken (slice M, below).
- **First live runs (T5) use LiveKit Inference (Cloud)**, with the owner's project credentials from the environment.
- **The smoke and full set are the scenarios of the Goal Manager, the Task Planner and the Behavior Tree**, not a hand-picked few: the catalog (S1 to S50, `goal-planner-behavior-plan.md` 7) and the scenarios already built in `runtime/internal/scenarios` and `runtime/internal/evalkit/e2e/testdata/specs` run over the e2e suite as they are built (slice Q12).

- **Three test profiles, local first.** `verbatim` (fake speech, scripted model; exists), `local` (Ollama `qwen3:8b` and local speech models, no cloud) and `cloud` (LiveKit Inference and a cloud model). The `local` profile is the default for live runs. When a local run is too slow, the language model of that run is the Azure model, because it is less expensive than running a larger local setup; the profile name records which model ran, so reports of different models are never compared as one.
- **Clients that use WebSocket, gRPC or SSE see the widgets over that connection. A client that is connected through WebRTC/LiveKit gets the widgets and sends its answers through the data channel.** This makes the lane a first-class transport now (slice L5 moved up). It is built (see "Status of the lane").
- **Reports:** deterministic baselines in the repository; live reports and trends in object storage; the Control API in step 2. On AWS the object store is S3, behind a Robotelos abstraction (slice Q13).

Status of the lane (2026-11-19, built test first):
- `protocol/transport/lane` binds the protocol to any packet channel: a packet carries a version, a sequence number and flags; a message above one packet is split; a **gap or a reordered packet breaks the connection** (a disconnect, so the client resumes from its checkpoint) and a duplicate is ignored; a message above the limit is refused or breaks the receiver; keepalive packets (only after the first traffic, so that nothing is sent into a room the peer has not joined yet) make a packet lost at the end of a burst visible; a close packet ends a peer cleanly on a lane that has no signal for it, and an idle timeout finds a peer that crashed. Fault injection (`lanetest`): drop, duplicate, reorder, a lane that does not tell the end.
- The whole protocol suite of `protocol/e2e` (approvals, choices and widgets, ephemeral frames, streams and resume, the conformance suite with store faults) runs over the lane as a fifth binding, with packets of 1,200 bytes so that larger events are split. Follow through a lane that loses packets again and again sees every frame once; a command whose only packet is lost is noticed by a keepalive and retried once.
- `voice/bridge` relays the protocol unchanged between the customer's lane and the server connection opened as that customer; it adds no authority and ends both sides when one ends.
- `voice/datalane` is the lane over the reliable data packets of a LiveKit room: addressed to one identity, accepts only the sender identity that LiveKit sets, ends when the peer leaves. Against a real LiveKit server (container): a customer whose only connection is the room initializes, creates a conversation, receives the choice and its A2UI surface, taps, sends a 30 KB message that goes there and back in pieces; a third participant's forged packets are ignored; when the customer leaves the bridge ends and the conversation is still there.
- **Gateway side (built, test first):** `voice-gateway` serves the lane of a customer whose only connection is the room. Only the identity of the token that the gateway minted for the person has a lane (`voice.LaneProvider`; `livekit.Transport.Lane`), no other participant of the room does. The connection to the Robotelos server (`Config.DialUpstream`, `robotelos.Options` token of the person) is opened when the customer first speaks on the lane, so a customer who says nothing costs none and one who drops and comes back gets a new one (`bridge.RunLazy`; the router hands out a fresh lane after the old one ended); a server that cannot be reached ends the customer's connection and not the call; ending the session ends the bridge. A lane that fails at once is retried only after 500 ms. Container test with the real gateway, the LiveKit transport and the real server: a customer with only the minted token initializes (reporting that it cannot render widgets, and is sent text), subscribes, and answers a choice; a stranger with a token of his own in the same room gets no lane and no server connection. The raw connection needs a named transport (`ROBOTELOS_TRANSPORT`) or a `ws://` address.
- Not yet: the browser side of the lane (a small TypeScript lane for `livekit-client`, same framing, same capability report), the simulated customer of the eval suite over the lane, a limit of lane connections per room, and the mapping of several customers of one person (each identity has its own token and bridge today only for the one the session was started for).

Status of client capabilities (2026-11-19, built test first): a client reports whether it can draw a widget, and the server sends it accordingly, on every transport including the lane.
- **Report:** `capabilities.ui.surfaces` in `initialize` (the proposal's shape): a list with `a2ui` version `1.0` means it renders widgets; an empty list means it cannot; a client that says nothing about the UI is sent everything as before (the older behaviour, kept so that existing clients do not change; the proposal's rule "omitted means unsupported" is available as `Config.StrictCapabilities`). Typed in `protocol.ClientCapabilities`; `robotelos.Options.Capabilities` / `robotelos.WithCapabilities` set it, and it is reported again after every reconnect.
- **Reaction of the runtime:** a surface event reaches a client that cannot render as the same fact (same id, cursor and revision) with the plain-text fallback and without the A2UI messages, which are the bulk of it, in the snapshot, in live frames and in `read_after`. The sequence of the conversation is the same for everybody. The server answers `initialize` with `agreed.surface_format` (`a2ui/1.0` or `none`) and reports `surfaces_as_text` in `downgrades` (no silent downgrade).
- **`update_capabilities`:** a client changes what it can render while connected (a widget view mounted or closed). Sending follows at once; a client that can render now is told to read again (`resnapshot_required`, reason `capabilities_changed`), because what it holds of the surfaces was sent without their widgets.
- **Over the room:** a WebRTC/LiveKit client says the same in the same message; the bridge is transparent. Against a real LiveKit server a voice-only app and a web page of one person in one room were sent the text and the widget respectively.
- **Voice gateway:** reports itself as kind `voice` that cannot render, so it is no longer sent widget data it never used.
- **Eval:** the customer of a spec can name its client (`customer.client.kind`, `renders_widgets`); the runner reports it like a real client; a customer that cannot render cannot tap (a finding); the criterion `no_widget_shown` judges that no widget was sent to it.
- **Not yet:** the output profile for the narrator (slice O) from what the connected clients can render (the presence table can carry the output kinds), the browser side of the lane that reports it, and deriving a surface only when some client can render it (today it is always derived and committed, which is cheap, and only the delivery is reduced).

Open:
1. (decided above) widgets over the lane for WebRTC clients; ws, gRPC and SSE clients keep their connection.
2. (decided above) where reports live.

New slices from these decisions:
- **M** (protocol): a modality hint on a command from a client of kind voice or gateway, recorded on the message; the binder records `source: voice`; criteria `obligation_answered` with `key: voice` become judgeable. Test first: protocol conformance on all transports, schema, a client that is not a voice client cannot claim it. **Built:** `MessageContent.Modality` (`voice`), stamped by the server from the kind the sending connection declared at initialize (a command has no field for it, so a message cannot claim it per message; the kind itself is declared by the client, so it labels the connection and is no proof of identity); the binder records `source: voice` for an answer bound from such a message and `text` otherwise. Tests: `TestAnAnswerBoundFromASpokenMessageIsRecordedAsVoice` on all five bindings with a non-voice control; mutation (stamp every message) caught; schema regenerated. The runner's `obligation_answered` with `source: voice` is now judgeable against the goal agent; the mock agent does not bind.
- **Q11** (local profile): speech and language models without any cloud: Ollama (`qwen3:8b`) for the interpreter, planner and narrator, a local recognizer and synthesizer behind the `voice.STT` and `voice.TTS` ports (adapters for OpenAI-compatible speech endpoints), so that a developer can run a live profile on a laptop. Quality is measured against the cloud profile with the same specs, not assumed.
- **Q13** (report store): a `reportstore` interface in Robotelos (put, get, list, latest by suite, profile and channel) with a file implementation for the repository and local runs, an S3 implementation for AWS, an in-memory one for tests, and later the Control API; `robotelos-e2e --out` and `--baseline` read and write through it; a pointer file in the repository names the accepted baseline of each live suite. Test first: one conformance suite that every implementation passes (put and get round trip, list order, a missing key, concurrent puts, content-hash integrity). **Built (first part):** `runtime/internal/evalkit/reportstore`: `Store` (`Put`, `Get`, `List` newest first, `Latest`) over a `Key` of suite, profile and channel; an id of the form `suite/profile/channel/<time>-<hash16>.json`, so the same bytes at the same moment are one report, different ones never overwrite each other, and `Get` refuses bytes that no longer match the hash (`ErrCorrupt`); keys and ids that could leave the store are refused (`ErrBadKey`). Stores: `Memory` and `File` (temporary file, then rename, owner-only). One conformance suite, `reportstoretest.Run`, plus `Corrupt` for stores that can be damaged from outside; both stores pass; mutations (no hash check, wrong order) caught. `robotelos-e2e --store <dir> --suite <name> [--baseline-latest]` keeps every run and compares with the latest of the same suite, profile and channel before keeping the new one; the first run says there is nothing to compare with. `--out` and `--baseline` still work unchanged. **Not yet:** the S3 store (needs a decision on the AWS SDK dependency, which is Apache-2.0, and a MinIO container for its conformance run), the pointer file in the repository that names the accepted baseline of each live suite, trend views, and the Control API behind the same interface. A report is kept as the runner wrote it, so it must never contain a token (the runner already redacts them).
- **Q12** (scenario catalog): a manifest that maps every scenario id (S1 to S50 and the Go scenario tests) to its spec files, mechanism, tiers (`smoke`, `full`) and status (built, pending, in-process only because it needs crash injection), shared by the in-process harness and `robotelos-e2e`; every built black-box scenario runs over text and over voice, and the ones with approvals, inputs and choices also by widget. **Built (first part):** `runtime/internal/evalkit/catalog` with the manifest `runtime/internal/evalkit/catalog/testdata/catalog.json`: S1 to S50 by mechanism (the eight of `goal-planner-behavior-plan.md` 7.2; S22 and S23 sit under the first mechanism that lists them), plus eight `X-` entries for the scenarios built beside the catalog (greeting, clarify, unsupported, abandon, planner, progress, faults, admission). Status today: S1, S31 and S39 built, the other 47 pending, `X-faults` in process only (crash and freeze injection). `Parse` enforces the rules (every id once, known mechanism, status and tier, pending has no tests, in process only has a reason and no spec); `Verify` checks the manifest against the tree (each spec decodes, each test exists, each `TestS<n>_` test is listed under S<n>, each spec file is named by an entry), so a new scenario test or spec fails the build until it is catalogued. `robotelos-e2e --catalog <file> --tier smoke|full [--catalog-root runtime/internal]` runs the specs of a tier instead of `--specs`; an empty tier or a missing spec is a usage error. Smoke today: the S1, S31, greeting and clarify specs. **Not yet:** running the same entries in the in-process harness from the manifest (the harness still has its own list), a real goal agent behind the chain so the smoke tier runs over voice, widget variants for the entries with choices, and the 47 pending scenarios as they are built (each one adds its entry data, test and spec in the same change).
