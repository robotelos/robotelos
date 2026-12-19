# Voice gateway

A person in a call (WebRTC, through LiveKit) talks to a Robotelos agent. The gateway turns their speech into messages of a
Robotelos conversation, speaks the agent's messages, and shows the same words as captions in the call. Any other client of
the same person (a text client over WebSocket or gRPC) sees the same conversation. Design and decisions:
[docs/architecture/voice-e2e-plan.md](../docs/architecture/voice-e2e-plan.md).

Voice is built from the root Go module. `go test ./voice/...` covers the non-native packages.
Build and test the LiveKit media adapter with `-tags voice_native` and the native audio libraries.
The gateway uses the conversation protocol client to reach the data plane.

For [epic #449](https://github.com/robotelos/robotelos/issues/449), the in-process `Gateway.StartNative` entry point accepts a prepared audio transport and an authorized conversation. The caller supplies the participation context and enforces input authority and output audience. The gateway handles speech and closes the transport and conversation connection when the session ends. This entry point has no SIP or RTP adapter wired to it yet.

| Package | What it is | Native libraries |
|---|---|---|
| `voice` | `Session`, the turn builder and the three interfaces: `Transport` (the call), `STT`, `TTS` | none |
| `voice/inference` | LiveKit Inference as `STT` and `TTS` (streaming WebSocket), and `inferencetest`, a fake of the gateway | none |
| `voice/speaches` | Speaches (local, OpenAI compatible endpoints) as `STT` and `TTS`; STT cuts utterances by loudness | none |
| `voice/provider` | chooses the speech provider from `ROBOTELOS_VOICE_PROVIDER` | none |
| `voice/gateway` | the control API: `POST /v1/sessions`, `DELETE /v1/sessions/{id}`, `GET /healthz`, `GET /readyz`. When the gateway stops (SIGINT or SIGTERM), `/readyz` answers 503 and new sessions get 503. The running sessions are told to end and waited for within one stop timeout, then the server shuts down. With no sessions this happens at once. `/healthz` stays 200. Neither check needs the API token | none |
| `voice/agent` | the worker side of LiveKit's agent dispatch: registers under an agent name, takes job offers, runs assigned jobs (`agenttest` is a fake of the server's `/agent` endpoint) | none |
| `voice/caller` | a simulated person on a call for the end to end suite: asks the gateway for a session, joins the room, speaks (speech synthesis), measures the answer; HTTP API and the command `voice-caller` | none (the room is behind `Person`) |
| `voice/livekit` | the `Transport` on LiveKit (`server-sdk-go`): audio in and out as PCM, captions on the data channel | libopus, libsoxr (cgo) |
| `voice/app/gatewaycmd`, `cmd/voice-gateway` | the command logic (tag `voice_native`) and its thin main | the same |

## Tests

The first packages build and test on any machine: `cd voice; go test . ./gateway ./inference/... ./agent/...`.

The worker is also tested against a real `livekit-server` in a container with testcontainers-go (needs a container engine, no native libraries):

```sh
cd voice; go test -tags=integration -count=1 ./agent -run LiveKitServer
```

On Windows, `go test` builds the test program into a new temporary folder on every run, so Windows Firewall asks
for permission again each time (the tests join a room, which opens UDP sockets). This script builds the programs
of `agent` and `datalane` once into `%LOCALAPPDATA%\robotelos\testbin` and runs them from there. Allow each program
once and the prompts stop:

```sh
pwsh voice/scripts/integration.ps1
```

The LiveKit parts need cgo and run in a container. This runs everything, including an end to end test with a real
`livekit-server` (a person joins the room, speaks, hears the agent and reads the captions):

```sh
pwsh voice/scripts/e2e.ps1
```

Conversations are tested end to end by the specs of the scenario runner, by text and by voice
([design](../docs/architecture/design-one-e2e-runner.md)):

```sh
pwsh voice/scripts/chain-e2e.ps1
```

To measure how often the barge-in spec `stop` fails, repeat only that spec with ROBOTELOS_VOICE_BARGE_IN=on against a running stack started
with the default profile (not `CHAIN_PROFILE=local`, which has no barge-in pairs). The runner prints `N of K runs passed`;
the script exits non-zero if any run fails (K is a whole number of at least 1, default 30). A stop run on its own may fail at
a different rate than inside the suite. On Windows run it in Git Bash:

```sh
bash voice/scripts/chain-e2e.sh up; bash voice/scripts/chain-e2e.sh stop-repeat 30; bash voice/scripts/chain-e2e.sh down
```

Tests against the real services skip themselves without credentials:

- `inference.TestLive` and `livekit.TestLiveSpokenConversation` need `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET` and (for the
  second) `LIVEKIT_URL` of a LiveKit Cloud project. `TestLiveSpokenConversation` makes a person say a German sentence, has it
  recognized, answered and spoken, and logs how long each step took.

## Running it with the console

1. Link your LiveKit Cloud project once: `lk cloud auth`.
2. Build the image: `docker build -f voice/Dockerfile -t robotelos-voice-gateway .`
   To stamp it with a version, add `--build-arg VERSION=...`, `COMMIT`, `TREE_STATE` and `DATE` (as `make version` prints them); without them `--version` shows the fallback `dev`.
3. Run the gateway: `pwsh voice/scripts/run-gateway.ps1`. It reads the project's credentials from the LiveKit CLI into the
   process and hands them to Docker by name. They are never printed or written to a file.
4. Start the console with its server reachable from the container, then press **Demo: voice call + text**:

   ```sh
   cd apps/console
   CONSOLE_BIND=0.0.0.0 wails dev        # PowerShell: $env:CONSOLE_BIND='0.0.0.0'; wails dev
   ```

   Left: Alice in the call (WebRTC, microphone and speaker); right: Alice as a text client over gRPC, in the same
   conversation. Allow the microphone. Windows may ask whether the console may accept network connections: that is the
   gateway container reaching the console's embedded server.

Environment of the gateway: `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET` (required); `ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL`,
`ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL`, `ROBOTELOS_URL`, `ROBOTELOS_TRANSPORT`, `ROBOTELOS_VOICE_LISTEN`, `ROBOTELOS_VOICE_STT_MODEL`, `ROBOTELOS_VOICE_TTS_MODEL`, `ROBOTELOS_VOICE_TTS_VOICE`, `ROBOTELOS_VOICE_QUIET_MS`,
`ROBOTELOS_VOICE_BARGE_IN` (`on` or `off`, default `off`), `VOICE_USAGE_DATABASE_URL` (the data database as the insert-only role `robotelos_voice`; calls of an account are recorded as voice minutes, ADR 0041, in segments every `SegmentEvery` (default one minute) and once more at the end; needs `ROBOTELOS_VOICE_GATEWAY_TOKEN`) and `VOICE_ENVIRONMENT` (dev, stg or prod) (see `voice/app/gatewaycmd/run.go`). A start request names `account_id`, `member_id` and `agent_id` for the usage of the call; without an account the call is not recorded. Environment of the console: `CONSOLE_VOICE_GATEWAY`, `CONSOLE_VOICE_HOST`, `CONSOLE_BIND`.

`ROBOTELOS_VOICE_GATEWAY_TOKEN` is required unless `ROBOTELOS_VOICE_GATEWAY_INSECURE` is true; the same holds for `CALLER_TOKEN` and `CALLER_INSECURE` of
`voice-caller`. Both switches follow ADR 0047, decision 1 (issue #482): trimmed, then `strconv.ParseBool`; unset, empty
or only spaces is `false`; `1`, `t`, `T`, `TRUE`, `true`, `True` switch it on (before #482 only `true` did); any other
value, such as `yes` or `TRUE1`, stops the start with exit status 2, also when a token is set. Unlike
`ROBOTELOS_FLEET_INSECURE` of the fleet agent, neither switch has a loopback check: it is for a closed local experiment
only. `voice-gateway` and `voice-caller` exit 2 for every error in a variable they check (a missing variable,
`ROBOTELOS_VOICE_BARGE_IN=maybe`, an unknown `ROBOTELOS_VOICE_PROVIDER`, `CALLER_RECORDING=maybe`) and 1 for a failure after it, such as a
`ROBOTELOS_VOICE_LISTEN` address in use (the caller: `LISTEN`) (ADR 0045, decision 5). A junk `ROBOTELOS_VOICE_QUIET_MS` is
still ignored (open in ADR 0047).

**Upgrade note (issue #483, ADR 0047 decision 5).** The gateway's own settings carry the prefix `ROBOTELOS_VOICE_`, with
no alias: `GATEWAY_TOKEN`, `GATEWAY_INSECURE`, `LISTEN`, `QUIET_MS`, `BARGE_IN` (still `on` or `off`), `STT_MODEL`,
`STT_LANGUAGE`, `TTS_MODEL`, `TTS_VOICE`, `SPEACHES_URL`, `SPEACHES_API_KEY`, `LIVEKIT_PUBLIC_URL` and
`LIVEKIT_INFERENCE_URL` become `ROBOTELOS_VOICE_<same name>`, and `VOICE_PROVIDER` becomes `ROBOTELOS_VOICE_PROVIDER`.
Every old name still set (not empty after trimming spaces) now stops the start with exit status 2, also when the new
name is set too, and the message names the old and the new variable, never the value. `LIVEKIT_URL`, `LIVEKIT_API_KEY`,
`LIVEKIT_API_SECRET`, `ROBOTELOS_URL`, `ROBOTELOS_TRANSPORT` and `ROBOTELOS_ALLOWED_URLS` keep their names. The image
sets `ROBOTELOS_VOICE_LISTEN=:8090`. `voice-caller` reads the eight speech provider settings under the new names as well
(it shares `voice/provider`) and refuses their old names the same way, so it never falls back to LiveKit Inference
unnoticed; its own `LISTEN`, `GATEWAY_URL`, `GATEWAY_TOKEN` and `CALLER_*` keep their names, so the scripts set the
gateway's and the caller's variables per command. `voice/scripts/chain-e2e.sh` passes `ROBOTELOS_VOICE_SPEACHES_URL`,
`ROBOTELOS_VOICE_STT_LANGUAGE` and `ROBOTELOS_VOICE_QUIET_MS` to the chain and stops if an old one of these is set. The
`CHAIN_PROFILE=local` path is not run by CI, so its renamed variables are not proven there.

## Local speech with Speaches

Set `ROBOTELOS_VOICE_PROVIDER=speaches` and the gateway needs no LiveKit Inference: speech recognition and synthesis go to a local
[Speaches](https://github.com/speaches-ai/speaches) server. The call itself still needs a LiveKit server; `livekit-server --dev` is enough
(`LIVEKIT_URL=ws://...:7880`, key `devkey`, secret `secret`).

```sh
docker run -d --name speaches -p 8000:8000 -e STT_MODEL_TTL=-1 -e TTS_MODEL_TTL=-1 -e WHISPER__COMPUTE_TYPE=int8 \n  -v hf-hub-cache:/home/ubuntu/.cache/huggingface/hub ghcr.io/speaches-ai/speaches:0.9.0-rc.3-cpu
curl -X POST http://localhost:8000/v1/models/Systran/faster-whisper-small
curl -X POST http://localhost:8000/v1/models/speaches-ai/Kokoro-82M-v1.0-ONNX
ROBOTELOS_VOICE_SPEACHES_URL=http://localhost:8000/v1 go test -run TestLive -v ./speaches   # speaks a sentence and recognizes it
```

From the gateway container use `ROBOTELOS_VOICE_SPEACHES_URL=http://host.docker.internal:8000/v1`. Optional: `ROBOTELOS_VOICE_SPEACHES_API_KEY`, `ROBOTELOS_VOICE_STT_MODEL`, `ROBOTELOS_VOICE_STT_LANGUAGE`,
`ROBOTELOS_VOICE_TTS_MODEL`, `ROBOTELOS_VOICE_TTS_VOICE`. Measured on CPU (small Whisper, Kokoro): a 2 s sentence is synthesized in about 0.5 s; recognition of a short
utterance takes about 1.6 to 2 s after the end of speech. Speaches unloads idle models after 300 s by default (a reload took 13 to 22 s here), so the commands above keep them loaded (`*_MODEL_TTL=-1`) and run Whisper as int8, which took a 2 s clip from 1.8-2.8 s to about 1.1 s with the small model and 0.5 s with `Systran/faster-whisper-base`. The language of the call is the browser's (`navigator.language`), and the gateway passes it to Whisper: it forces that language, so English speech in a German browser comes back as German text.
The speech output arrives as one block per request in this build, so long replies add latency until they are split by sentence.
The local recognizer has no interim transcripts and no model-based turn detection; an utterance ends after 500 ms of quiet.

## Barge-in (`ROBOTELOS_VOICE_BARGE_IN=on`, off by default)

The simulated person can try it: `talk_over_ms` on `POST /v1/calls/{id}/say` of `voice-caller` (in Go `caller.TalkOver`) waits for
the agent to speak, then for that long, and speaks over it; the result has `quiet_after_onset_ms`, from the person's first loud sample
to the agent going quiet (absent when it had finished or did not go quiet). The `say` before it must use `listen_ms` 0, else it only
returns when the agent has finished. A value below 3000 cannot interrupt the first reply (echo warmup, see below).

For a sound without words, `say` takes `noise_ms` (1 to 10000) instead of `text` (exactly one of them): loud, repeatable broadband
noise, not answered (`listen_ms` is ignored), also with `talk_over_ms`. With the fake speech services the recognizer is told, and
returns an empty final transcript. `GET /v1/calls/{id}/timeline?settle_ms=N` (N 0 to 15000) answers once N ms have passed since both
the last agent audio and the person's last sound: `{"settled", "agent": [{"start_ms", "end_ms"}], "sounds": [{"start_ms", "end_ms",
"over", "typed"}], "markers": [{"kind", "at_ms", "derived"}]}`, in ms since the call joined; `settled` is false when that did not happen
within 30 s. `markers` (`pause` and `resume`, always `derived: true`, `[]` when none) are inferred, not observed: an agent stretch that
ends during an own sound and is followed by a later stretch gives a pause at its end and a resume at the next start.

For text typed while the agent speaks, `POST /v1/calls/{id}/mark` takes `{"after_ms": N}` (0 to 60000): it waits like
`talk_over_ms`, publishes no audio, records a sound of no length with `over` and `typed` true and answers `{"at_ms"}`. It does not
send the text; the client does that.

With barge-in the person can stop the agent's speech
([design](../docs/architecture/design-voice-barge-in.md); all thresholds are first guesses):

- Sound (200 ms of loud audio) or an interim transcript pauses the speech. A message that has not started is held by any loud
  sound. Without two words the speech resumes.
- A transcript of two or more words, or text the person types in another client, interrupts: the rest is not spoken. The
  Robotelos reply turn is not cancelled. A single spoken word does not interrupt by itself, but is still sent as a turn.
- A late reply to a message from before an interrupt is captioned only.
- While a choice is open, nothing is paused, interrupted or dropped.
- `/timings` also reports onset to pause, onset to interrupt and resumed pauses. Played milliseconds are reported with and
  without barge-in.

Heard marker (ADR 0038 V3b, A4a, A4b and A4c; issues #198 and #381). With or without barge-in, the gateway tells the server how
much the person heard of an agent message that it cut off: one that was interrupted while playing, one dropped from the queue before
any of it played, a late reply that is not spoken because an interrupt passed the message it answers (these three only happen with
barge-in), one that was playing when the call ended, and one whose speech failed part way (the voice service
or the call returned an error). A choice question played in full gets a marker too, because the server takes a spoken answer
only to a question that was heard (ADR 0038 M8, issue #200): it needs a marker of that question from the person who speaks, with
`played_ms` above 0, sent before the answer. Without one the answer is not bound, silently (no error, no event, no acknowledgement):
the choice stays open and the person's words get the agent's normal reply. A gateway that writes no markers therefore gets every
spoken answer refused. Any other message played in full gets none. The marker holds:

- `total_ms`: the time the whole text would take at a fixed 15 characters per second (whitespace collapsed), never above the
  server's cap. It is an estimate, because the interrupt stops the synthesis.
- `played_ms`: what the playout counted as played, at most `total_ms`. It includes the silence that pads the last audio frame. For a
  question played in full it is above 0 when any audio was played, and can stay below `total_ms` when the audio was shorter than
  the estimate.
- `heard_text`: for a message cut off, the longest prefix of the text that ends at a word boundary and fits the played share, after
  300 ms are taken off for padding and the listener's buffer, and empty when less than that was played. For a question played in
  full, the whole text (whitespace collapsed).
- `interrupted`: true for a message cut off, false for a question played in full. `method` is `"estimate"`.

A question counts as played in full only when the voice service finished without an error and the call played all of its audio. The
gateway knows a question by the open choices. It reads them at every message and again before it sends each turn. When a question
becomes known only after it was played, its marker is sent then. Each message gets one marker at most.

Markers are sent one at a time, each with a 2 s limit. Before the person's next turn is sent, the gateway waits for two things. First,
the markers of every message cut before the turn must be sent or failed. Second, while a choice is open whose question this session is
still playing, or whose marker is still on its way, that question must end and its marker must be sent. Both waits share one limit of
2 s, and turns keep their order. The wait only orders a late marker before the turn: afterwards
the turn always goes out (A7b, issue #432). A failed marker is logged. If a choice is open, this session spoke its question, and the
question is still playing or its marker is not confirmed when the wait ends, the turn goes out too and the gateway logs it by the
question's id only; the server then refuses the answer as `not_heard`. A failed marker is not sent again. A turn whose session ends
during the wait is not sent. A marker slower than the 2 s wait makes the server refuse an answer to a question that was actually
heard; the agent then asks again. A choice whose question this session never spoke does not
hold a turn. A reconnect between the marker and the turn can break their order.

The agent's next turn learns from these markers how far the person heard an earlier reply (ADR 0038 A8, issue #202): the server
lists each reply the person did not hear in full (`server.Heard`), and the release agent adds a one-line system note after that reply
in its model input only. The stored message and what the person sees do not change. The mock agent of `--agent mock` reads no
markers. No end-to-end run of a release agent on a voice call was made.

Without barge-in (A4c, issue #381) the speech goes through the same playout, which counts what was played, but nothing pauses,
interrupts or drops it: typed text and talking over the agent do not stop it. The call gets the audio in paced frames of 20 ms, about
100 ms ahead, instead of whole chunks; the first audio of a message is not delayed by that (measured on a fake call: about 11 µs more
from the message to its first frame). A message longer than the playout holds (120 s waiting) makes the voice service wait instead of
failing, as it does with barge-in. Markers go out after the audio and never hold up the next message's speech; a turn waits for them as
described above.

The end of the call, with and without barge-in: when the last person leaves, what plays from then on counts as not heard, although the
audio still plays out during the grace (`Grace`) in case the person comes back. A message playing at that moment gets a cut marker
with what was played until the person left, also when it plays to its end in the grace or the person comes back while it plays; a
choice question then gets no marker of a question heard in full. A message that starts while nobody is back gets a cut marker with
nothing played. A message that starts after the person came back is played and marked as usual. A message still in the playout when the session ends is cut too
(nothing played of a message that had not started). These markers are sent after the session's work has stopped, within one limit of
2 s for all of them, while the conversation is still open; one that does not get through in that time is logged and not sent again.
Messages that waited to be spoken and never reached the playout get none. A spoken answer the server refuses
is listed to the agent, and the server accepts a re-ask in the agent's words (A7a, issue #201, ADR 0038 M9): the same choice at the
next version with a new question. The gateway speaks the new question and marks it like any choice question, and the next answer binds;
the old question's marker does not count for the new one, and re-asks stop at the cap of 2 (A7b, `reask_server_test.go`, with a test
agent). No shipped agent asks again yet (A7c): the mock agent and the goal agent do not use it, so the live voice chain
(`--agent mock`) does not re-ask. The superseded question keeps playing if it still plays, silence after an unplayed question creates
no turn, and a choice cannot be withdrawn.

Known limits (design 3.8 and 3.9):

- In the first 3 s of agent audio in a session, sound and speech neither pause audible speech nor interrupt. Typed text does.
- Echo handling is the browser's only and not verified; an agent that hears itself would pause itself.
- A choice can be missed: a question may be paused if its choice has not arrived when it is read. Choices are read at messages
  and before each turn, so an answered choice with neither a following message nor a turn stays open until it expires (one without
  expiry, until a later message or turn). An answer waits for the marker of a question (within the 2 s limit, then it is sent) only if the
  question's choice has arrived by the time the turn is sent.
- While message intake is stalled (a blocked transport, or 33 unplayed messages), typed text is not read. While the client
  library reconnects or takes a new snapshot, no further message is read.
- A reply to a message older than the last 256 of the person's own is spoken.
- A pause that keeps speech back for 10 s without two words ends, and that sound is then ignored.
- The conversation must be opened with client kind `voice` (the gateway does), else spoken turns count as typed text.

## Scenarios with two people (robotelos/robotelos#712)

A spec with a `call` block is a call of two people: the user and the other person. A line with `"by": "other"` is said by the other
person; the runner sends `by` in `/say` and nothing else about the line (its label `unaddressed` stays in the runner). The specs of
`scripts/chain-specs-addressed` run by voice only (over text they are unrunnable) in the step `addressed_must_fail` of
`scripts/chain-e2e.sh` (`chain-e2e.sh addressed` against a running stack). Today the gateway takes every line on the call, so the step
expects the takes-all world of `addressedTable` in `runtime/internal/evalkit/e2e/addressed_test.go`: each negative fails on exactly its
criteria, `alone` passes. `chain-e2e.ps1` does not run these specs.

On WebRTC the voice caller (`caller.RoomCall`) starts the gateway session as for one person and lets the other person join the same
LiveKit room as a second participant, `other-<session>`, with a token of the caller's own LiveKit key. What differs from the phone
lab (`phonelab`, SIP):

- The assistant is in the room from the start: lines `before` and `after` cannot be said (a call block with them is a 400), and the
  notice is not spoken.
- Sending the assistant away (`dismiss`) lets the other person leave and stops the session; the hang-up after it does not stop it again.
- The other person speaks during the call (the phone lab cannot). Its line counts as delivered only when the user's end received loud
  audio of it from a participant that is not the agent; else the `say` is a 502 and the run a technical error.
- The user's end takes only the audio of the participant of kind agent for the agent's speech; the other person's audio is not in the
  timeline and not in a recording.
- With the fake recognizer the caller forgets, on a call of two, the queued words that were not heard before it queues the next line
  and at hang-up, so a line the gateway never transcribed cannot become the user's next utterance.

Not covered: that speech not addressed to the agent does not interrupt it (barge-in by the other person). No spec says the other person
talks over the agent.

## Recording test calls (caller side built; runner and CI not built)

The simulated caller can record a test call so a failed run can be listened to
([design](../docs/architecture/design-e2e-audio-recording.md), [ADR 0040](../docs/adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md)).
Built (issue 209, part B2a): the switches and the two routes below, in `voice/caller`. Not built: `robotelos test run --record-audio`
and `--record-dir`, the CI upload, and audio from the LiveKit person (B2b).

- Two switches, both needed. `CALLER_RECORDING=on` in the environment of `voice-caller` allows recording (`on`, `off` or empty; any
  other value stops the start-up). The start request `POST /v1/calls` must also carry `"record": true`. With the request switch but
  not the process switch the answer is 403 and no session is started at the gateway. Without `record` there is no recording and the
  recording routes answer 404.
- Recording happens only at the simulated caller. The gateway, PostgreSQL and the report store never see audio.
- Routes, with the same bearer token as the others, after the call has ended (DELETE): `GET /v1/calls/{id}/recording` gives
  `{"tracks":[{"name":...}],"truncated":bool,"duration_ms":int,"agent":bool,"error":string}`; `GET /v1/calls/{id}/recording/{name}`
  gives `person.wav` (24 kHz mono), `agent.wav` (16 kHz mono), `mix.wav` (16 kHz stereo, person left) or `timeline.json`. Any other name,
  an unknown or running call and an expired recording are 404.
- Where the files are: one temporary directory per `voice-caller` process (no setting, no shared volume), mode 0700, made on the first
  recording and removed when the process closes. The path is never taken from a request.
- Retention: 7 days is the number ADR 0040 gives for CI artifacts; for the caller's own local files it is this package's own choice.
  Expired files are removed on the next access, with no background task.
- Limit: 120 s per call and side. The call goes on after the cap and `truncated` is true. A person speech is recorded only after it was
  played successfully.
- A recording that cannot be written does not fail the hang-up: the list shows `error` and has no tracks.
- The LiveKit person has no agent audio sink yet (B2b), so with it `agent` is false and only `person.wav` and `timeline.json` exist.
- The runner and CI (`--record-audio`, `--record-dir`, 50 MB per CI run) are not built. The gateway and the product never store audio.

## Limits of this first version

- A turn ends after a fixed quiet time (900 ms). There is no turn detection by meaning and no echo handling beyond what the
  browser does.
- Barge-in is off by default; see below. Without it the agent keeps speaking when the person talks over it.
- The agent speaks only after its message is complete; the narrator's check runs first (design decision).
- The protocol of LiveKit Inference is not documented by LiveKit; it is pinned by the fake gateway's tests and may change.
- The microphone inside the Wails WebView has not been verified on a real machine yet.
