# Design: audio recording in end-to-end voice scenario tests

> Status: TARGET | 2026-12-06 | Accepted by the owner in chat on 2026-12-06 (the decision is [ADR 0040](../adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md)). Built: B1 (recorder) and B2a (caller switches and routes, `voice/caller`, issue 209); not built: B2b (LiveKit person agent sink), B3 to B7. Paths were read in the worktree on 2026-12-06 and not run.

## 1. What and why

A failed voice run today leaves a timeline (`voice/caller/timeline.go`, type `Timeline`) and a transcript. Nobody can listen to it. Goal: a failed run can be listened to, with both sides on one clock and a timeline.

Not in scope: recording in the gateway, real customer calls, audio in PostgreSQL or the report store (ADR 0040, decisions 1 and 4), an HTML viewer and real speech in the first step.

## 2. Design

- A pure-Go recorder in `voice/caller` with no native dependency. `voice/speaches` has a small WAV writer for its own requests (`wav()` in `voice/speaches/speaches.go`); the recorder needs its own writer for aligned, multi-rate files.
- `voice/livekit/person.go` feeds it. The person's samples come from `Speak` (`voice.TTSRate`, 24 kHz). The agent's samples come from `detectorSink.WriteSample` (`voice.STTRate`, 16 kHz, with the arrival time). Both rates are constants in `voice/voice.go`.
- Gaps are filled with silence by arrival time.
- Output per call:

| File | Content |
|---|---|
| `person.wav` | the person's audio, mono, 24 kHz |
| `agent.wav` | the agent's audio, mono, 16 kHz |
| `mix.wav` | stereo, 16 kHz, person left, agent right |
| `timeline.json` | the existing `caller.Timeline` plus pause and resume markers, labelled derived |

- The caller cannot see a pause. A marker is derived: an agent stretch ends during an own sound, and the next stretch starts. The file labels them as derived, not observed.
- Recording happens only when the caller process allows it (`CALLER_RECORDING=on`) and the call's start request (`POST /v1/calls`, `voice/caller/http.go`) asks for it with a field. A per-call cap of 120 s bounds it.
- New caller routes return the files, under the same bearer token as the other routes (`Handler(token)` in `http.go`). The files are not written anywhere the product reads.
- Runner: `--record-audio` (default off) and `--record-dir` in `runtime/internal/e2ecli/e2ecli.go`. The flag is refused with `--channel text` and unless `--environment local` (that flag exists in the file; `--channel` text or voice exists too). `runtime/internal/e2e/httpchannel.go` downloads the files after the timeline call. The report lists the file paths per run.
- CI: the job `voice chain` in `.github/workflows/ci.yml` uploads the directory on failure only, with 7 days retention and a size check of 50 MB per run. `voice/scripts/chain-run.sh`, `chain-e2e.sh` and `chain-e2e.ps1` pass the flag.

## 3. Limits and facts

- The fake speech services say a 440 Hz tone (`voice/inference/inferencetest/server.go`, 120 ms per word at 24 kHz). Listening proves timing, not content.
- 16-bit mono is 32 KB per second at 16 kHz (agent) and 48 KB per second at 24 kHz (person). At the 120 s cap: `agent.wav` 3.8 MB, `person.wav` 5.8 MB, `mix.wav` (stereo 16 kHz) 7.7 MB, so about 17 MB per call plus the JSON. The 50 MB limit per CI run holds about two full-length calls.
- Agent times are arrival times, so network jitter shows as gaps.
- A change of the `Timeline` JSON must keep older readers working. Whether the runner decodes it strictly was not checked (not verified).

## 4. Tasks

Component labels: voice, e2e, cli as named. ADR 0040 is accepted, so B2, B4 and B5 are not blocked by a design OK.

| Task | Content | Blocked by |
|---|---|---|
| B1 | Voice caller: two timestamped PCM streams become three valid WAV files. Past the cap it stops and reports truncation; an empty call writes valid empty files. Test first with synthetic tones | none |
| B2 | Voice caller: recording when the process allows it (`CALLER_RECORDING=on`) and the start request asks. Refused with a clear error without the variable; 401 without the token; a call without the field has no recording | B1 |
| B3 | Voice caller: derived pause and resume markers in the timeline. No marker for a stretch that ends without an own sound | none |
| B4 | Runner: `--record-audio` and `--record-dir`; four files per run under the directory; the report names them. Refused with `--channel text` and with a non-local environment | B2 |
| B5 | CI: the chain passes the flag; upload on failure only, 7 days, 50 MB; a green run uploads nothing | B4 |
| B6 (later) | An HTML page with the waveform and the markers of a recorded run | B5 |
| B7 (later) | Recorded runs with real speech from the local Speaches profile ([voice-e2e-plan.md](voice-e2e-plan.md)) | B5 |

Conflict: the runner part of B4 and the criterion `agent_heard_marker` (task A12 in [design-voice-barge-in.md](design-voice-barge-in.md)) both touch `runtime/internal/e2e/e2e.go`; run them in sequence.

## 5. Decisions

Recorded in [ADR 0040](../adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md): caller only, two switches, the limits, `--environment local` until a DPIA exists, files over the caller API, CI upload on failure. Open: whether the report stores the paths relative or absolute (not decided).

## 6. Parity

| Capability | CLI | MCP | `ui/` and console |
|---|---|---|---|
| Record a voice test run | `robotelos test run --record-audio` (planned, not built) | No surface; the runner is a CLI | None |
