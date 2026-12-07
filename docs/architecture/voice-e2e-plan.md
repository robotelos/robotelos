# Plan: voice end to end with LiveKit, a separate voice gateway and the Wails console

> Status: PLAN | 2026-11-30 | Executed in part: V1, V2 and V4 of the proof of concept are built, by its section "Status of the PoC" (2026-11-14, not rechecked); the module `voice/` exists. Of V3, only V3a is built, off by default ([design-voice-barge-in.md](design-voice-barge-in.md)). Other later slices were not checked. Continued by `voice-livekit-integration.md`. Path pinned by voice code.

Status when written: plan for agreement, 2026-11-14. Nothing is built. It extends `conversation-model.md` and `conversation-model-plan.md` (slices 1 to 7) and the voice parts of `protocol-v1-proposal.md` (sections 11.2 and 12). Decisions are listed in section 10; no code is written before they are agreed.

## 1. Goal

A person talks to a Robotelos agent through a real WebRTC call, hears the answer, sees the same answer as text, and later picks options by voice or by tapping, from the Wails console on their own machine. The same run is measurable (latency, recognition errors, interruption) and repeatable with a simulated caller, so the scripted fakes can be replaced step by step with real models.

```
 Wails console (React, livekit-client)          LiveKit (Cloud or server)            voice gateway (Go, own container)
   mic ──── WebRTC audio ───────────────────────────────►  room  ◄──── audio in ────  server-sdk-go participant
   speaker ◄─ WebRTC audio ◄────────────────────────────   room  ───── audio out ───►        │  STT / TTS over the
   protocol client (text, surfaces, approvals) ──────────────┐                              │  LiveKit Inference gateway
                                                              ▼                              ▼
                                                     Robotelos server (protocol, data plane)  ◄── protocol client (`robotelos.message` per finalized turn)
                                                              │
                                                     goalagent: interpreter, narrator (Genkit, ADR 0009), engine
```

## 2. What was found (and where it comes from)

**The existing voice agent (`apps/livekit-agent` in the earlier version, Node).** It uses the LiveKit Agents framework (`@livekit/agents` 1.3.0): `inference.STT` and `inference.TTS` (LiveKit Inference), Silero VAD, noise cancellation, a worker that accepts jobs, per-language voice profiles (`voice-profile.ts`), splitting of a streamed reply into speakable clauses (`speakable-clause.ts`: decimals, ordinals and abbreviations are not sentence ends), a "technical issue" fallback sentence, a simulated human participant for tests (`simulated-participant.ts`) and an HTTP client to the old runtime. Those are the behaviours to carry over, not the code.

**The playground (`apps/web` in the earlier version, `chat/voice/_components/livekit-voice-panel.tsx`).** It uses `@livekit/components-react` (`useSession`, `useAgent`, `useSessionMessages`) with shared components (`AgentSessionProvider`, `AgentControlBar`, `AgentChatTranscript`) and `livekit-client` `TokenSource`. The React side is reusable in the console.

**LiveKit in Go.** `server-sdk-go` v2 is the server SDK: tokens, room, SIP and egress services, and a participant side that can join a room. According to its README (to be verified) it has helpers to decode a remote track to PCM16 and to publish PCM16 as a track. There is **no Agents framework for Go**: no worker and job protocol, no VAD, no turn detection, no STT and TTS plugins. Opus encoding and decoding may need a native library (cgo), which matters on Windows (spike).

**LiveKit Inference.** Documented only through the Python and Node Agents SDKs. The Node SDK is Apache-2.0 and shows the wire protocol: a WebSocket to `agent-gateway.livekit.cloud/v1/stt` and `/tts`, authenticated by a JWT signed with the project's API key and secret that carries an *inference* grant, JSON messages (`session.create`, `input_transcript`, `session.flush`, `session.close`, `output_audio`, `interim_transcript`, `final_transcript`, `preflight_transcript`, `error`), and billing by duration (STT) and characters (TTS). The gateway needs a LiveKit Cloud project. **Calling it directly from Go is not a documented, supported use**: the protocol can change.

**The console.** `apps/console` is a separate Go module with a Wails v2 shell and a React 19 + Vite frontend. It already holds protocol clients in a `Hub`, one tab per client, and renders A2UI surfaces (`A2uiSurface.tsx`). Whether its WebView allows microphone and WebRTC is not verified.

## 3. Architecture

### 3.1 Voice gateway (new deployable unit)

A Go service that is a **protocol client** of the Robotelos server (`kind: gateway`/`voice`, protocol section 11.1) and a **participant** in a LiveKit room. It owns audio and nothing else: no domain model, no engine access.

| Part | Job |
|---|---|
| Session control | An HTTP control API starts and stops a voice session for a (room, conversation): `POST /v1/sessions`, `DELETE /v1/sessions/{id}`, health. LiveKit's own job dispatch is part of the Agents framework and is not available in Go, so the gateway is told to join. |
| Room | Joins with `server-sdk-go`, publishes one agent audio track, subscribes to the user's audio track. |
| Audio in | Remote track to PCM, resampled to the STT format, streamed to the STT WebSocket. |
| Turns | Provider turn events (and a simple energy gate) decide when speech starts and ends. A finalized transcript becomes one `robotelos.message` command for the speaker party. Partials are not sent to the server; they go to the room's data channel for live captions of the user's own speech. |
| Audio out | Subscribes to the conversation. Each committed agent message is sent to TTS; PCM goes to the outgoing track. |
| Barge-in | User speech while audio plays: stop the track, flush TTS, record how much was played (needs a protocol marker, section 5). |
| Ports | `voice.STT`, `voice.TTS` (interfaces); adapters for LiveKit Inference and for a fake. The protocol client is the existing SDK. |

Where it lives is decision D1 (separate module, like `apps/console`, so pion, LiveKit and a possible cgo Opus dependency stay out of the platform module). It runs in a **container**: libopus is available there, and on the developer's Windows machine it avoids cgo toolchain trouble.

### 3.2 Text, surfaces and approvals

For this end to end test the console keeps **its own protocol client** (WebSocket) to the Robotelos server, exactly as today, and uses LiveKit only for audio. Then:

- the text copy of everything the agent says is simply the console's normal view of the conversation (captions, and the deaf-user case, need no new mechanism);
- surfaces, approvals and later option pickers work as already built;
- speech turns appear in the conversation as messages from the user, via the gateway.

Bridging the protocol over a LiveKit data channel (for an IMS or a pure WebRTC client without its own connection to the server) is a later slice.

### 3.3 Models

- **Voice models:** STT and TTS through LiveKit Inference, as requested.
- **Language model:** unchanged: the interpreter and the narrator run in the Robotelos server on the Genkit path (ADR 0009), not on LiveKit's LLM endpoint (decision D6).
- **Speak only verified text:** TTS starts after the narrator's message passed the claim check. That costs the time of a full generation. Streaming narration with the check is a later optimization.

### 3.4 Wails console

A Voice tab: a Go binding mints a short-lived LiveKit token (server SDK) and asks the gateway to join; the React side uses `livekit-client` and `@livekit/components-react` (room, mic control, audio output) and shows the existing conversation view next to it. Credentials come from the environment of the console process and are never stored in the repository.

## 4. Test and evaluation design

Same principle as before: one set of scenarios, fakes first, real services later, and every step measured.

| Level | What runs | Used for |
|---|---|---|
| **0, in CI, no network** | A real `livekit-server` in dev mode (container), a **fake inference server** that speaks the STT and TTS protocol subset (scripted transcripts, generated PCM), the real gateway, the real Robotelos server with the scripted narrator and a simulated caller (a participant that publishes known PCM). | Pipeline correctness: audio in, finalized turn, message, reply, audio out, captions equal spoken text, barge-in stops audio, a crash or a closed room cleans up. Deterministic. |
| **1, replay** | Recorded transcripts and text (not audio) for the interpreter and narrator. | Prompt regressions, as in `conversation-model-plan.md`. |
| **2, live, manual or scheduled** | LiveKit Cloud plus LiveKit Inference, real models, the simulated caller speaks the lines of the existing scenario specs (synthesized with the TTS), the gateway answers as in production. | Word error rate per language, end-of-speech to first-audio latency by stage (STT final, classification, narration, TTS first byte), interruption latency, pass^k of the spec criteria. Needs credentials from the owner. |

The scenario spec format gains an optional `channel: "voice"` and per-utterance language; the transcript criteria stay the same. Stage timings are recorded per turn (OpenTelemetry spans) and compared with a latency budget.

## 5. Protocol and server changes

Only what the slices need, each agreed before it is built:

1. **Session state** (`robotelos.session`: room, participants, start and end) so the conversation knows about the call.
2. **A marker for an interrupted agent message** with how much was played, so the narrator and the log know what the user heard. (V3; now V3b, not built)
3. **Ephemeral frames** (typing, partial speech, progress) with presence, as designed in the progress discussion: text generated once, delivered to all clients. (V5)
4. **Capabilities** for output kinds and accessibility (`audio`, `text`, `surface`, `captions`). (V5)
5. **Obligations with options** answered by voice or by tap: the first valid answer wins. (V5)

## 6. Slices

| Slice | Content | Done when |
|---|---|---|
| **V0 spike** (one day, no repository code) | In a scratch module: (a) sign an inference JWT in Go and open STT and TTS against the gateway with the owner's key; (b) join a room with `server-sdk-go` and move PCM both ways, with and without cgo Opus, on Windows and in a Linux container; (c) microphone and WebRTC inside the Wails WebView. | The three risks have a yes or a workaround, written down |
| **V1** gateway skeleton and level-0 test | Module, config, control API, room join, ports, fake inference server, simulated caller, E2E "say hello, hear hello". | The level-0 scenario passes in CI |
| **V2** real inference | Go client for the STT and TTS protocol behind the ports, language and voice profile, first live run and a latency report. | A live run produces the level-2 report |
| **V3** turns and barge-in | Endpointing from provider events and an energy gate, interruption, the interrupted marker. | Interruption scenarios pass at level 0, measured at level 2 |
| **V4** console voice tab | Token binding, session start, LiveKit React components, captions in the conversation view. | The owner talks to the agent from the console |
| **V5** multimodal | Presence and ephemeral progress (conversation-model slice 1b), option pickers answered by voice or tap (slice 4), captions-only mode, then IMS and SIP through LiveKit SIP. | Scenarios for deaf-user mode and for answer races pass |

V3 is split ([design-voice-barge-in.md](design-voice-barge-in.md), section 2): V3a (stop, resume after noise, drop stale speech) is built, off by default; V3b (the interrupted marker; designed in [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), Proposed) and V3c (turn detection) are not built. V3's "Done when" is not met: V3a was tested against a local LiveKit server with fake speech services and an echo agent, and nothing was measured at level 2.

V1 to V3 need only committed messages, which exist (V3b also needs a protocol change). V5 depends on slices 1 and 4 of the conversation plan.

## 7. Deployment unit

`voice-gateway` image: Go binary plus libopus; configuration by environment (`LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`, inference URL, `ROBOTELOS_URL` and a token for the party it speaks for); health and OpenTelemetry like the other units; third-party license texts and a NOTICE file as for the existing images; the dependency license script must pass (Apache-2.0 for the LiveKit SDK, MIT for Pion; the native Opus library is BSD).

## 8. What changes in the current design

- A new deployable unit and, probably, a new Go module next to `apps/console`.
- The protocol gets session state, an interrupted marker and (later) ephemeral frames, presence, capabilities and answer races.
- `conversation-model-plan.md`: slices 1b, 4 and 7 now reference the voice slices; slice 7 (voice) is replaced by V0 to V5.
- The console gains a Voice tab and a LiveKit dependency in its frontend.
- Nothing changes in the engine, the narrator or the interpreter for V1 to V3.

## 9. Risks

- **Direct use of the Inference protocol** is undocumented and could change or be restricted; the ports and a protocol test against the fake server contain the damage, and V0 checks it first.
- **No Agents framework in Go:** turn detection, VAD, noise cancellation and job dispatch are ours or absent; Silero VAD needs an ONNX runtime, so V3 starts with provider turn events and an energy gate. (V3a, 2026-11-30, uses an energy threshold and transcripts; VAD and a turn model are V3c, not built.)
- **Opus and cgo** may force a container for the gateway on Windows.
- **WebView limits** for microphone access may force the console to open the voice UI in the system browser.
- **Latency:** full generation, claim check and TTS before the first spoken word may feel slow; the stage timings tell how slow before any optimization is chosen.
- **Cost:** live runs spend Inference credits; a budget per run is a setting.

## 10. Decisions needed

1. **D1 Placement:** the gateway as a separate Go module (like the console) or a package in the platform module.
2. **D2 Where it runs for development:** in a container (recommended) or natively on Windows if V0 shows cgo is no problem.
3. **D3 LiveKit project:** a LiveKit Cloud project is required for Inference. The owner provides key and secret through the environment; nothing is committed. Accept the risk of the undocumented protocol?
4. **D4 Text path for the end to end test:** the console's own protocol connection (recommended now) and bridging over the data channel later.
5. **D5 Turn detection:** provider events and an energy gate first (recommended), Silero later.
6. **D6 Language model:** the existing server-side Genkit path, not LiveKit's LLM.
7. **D7 Models and languages for the first run:** for example Deepgram for STT and Cartesia or ElevenLabs for TTS, German and English.
8. **D8 Session start:** an explicit control call from the console (recommended) instead of LiveKit dispatch.
9. **D9 Order:** V0 spike first, then V1 to V4, then the multimodal slice V5 together with conversation slices 1b and 4.

## Decisions of 2026-11-14

- Surfaces: only options derived by code, as A2UI 1.0 (decision D2 of the earlier question).
- Wording: the same text is spoken and shown.
- Answer race: the first valid answer wins; no confirmation when an answer can be assigned unambiguously to one obligation and one option.
- DTMF: later.
- Order: progress and option obligations together, as protocol slice P (`protocol-slice-multimodal.md`), which replaces slice V5 as the place where they are built; V5 then only integrates the voice gateway.
- D1 (placement): the voice gateway is its own Go module, like `apps/console`, joined by `go.work`. It depends on the platform module for the protocol client only.
- D2 (development): the gateway runs in a container; it is not built natively on Windows.
- D3 (LiveKit): a LiveKit Cloud project is used for Inference. Credentials come only from the environment (`LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`) and are never committed or written to a file in the repository; the `.env` files of the earlier version are not read. The risk of calling the undocumented Inference protocol directly from Go is accepted, contained by the `voice.STT` and `voice.TTS` ports and a protocol test against a fake server.

> **2026-11-19:** a review of this integration against the earlier version, with the mapping of the conversation protocol onto LiveKit attributes, data packets and text streams and slices L1 to L5, is in [voice-livekit-integration.md](voice-livekit-integration.md). It questions decision D8 (explicit start only) and the worker decision below; neither is changed until the owner agrees.

## V0 spike result (2026-11-14)

The spike ran in a scratch module outside the repository. Credentials were not available in the environment, so the live part of A is prepared but not run.

| Risk | Result |
|---|---|
| **A. Inference from Go** | The Go `livekit/protocol` auth package has a first-class `InferenceGrant` (`AccessToken.SetInferenceGrant`), so the JWT is minted with the official library, not by hand. A Go client of the STT and TTS WebSocket protocol (taken from the Apache-2.0 Node Agents SDK: `session.create`, `input_audio` in 50 ms base64 frames, `session.finalize`, `input_transcript`, `session.flush`, `output_audio`, `final_transcript`) passes its tests against a fake gateway that checks the JWT and its grant. **Verified live against the real gateway (project linked with `lk cloud auth`, credentials passed by environment name, never printed):** TTS (`cartesia/sonic-2`) returned 3.0 s of German audio in about 0.5 s; STT (`deepgram/nova-3`, language `de`) returned interim transcripts within 30 to 70 ms of the audio and the final transcript "Hallo. Ist ein Test mit zwei Personen im Raum." Notes: the recognizer needs trailing silence (800 ms) to close the last phrase, and after `session.finalize` the gateway did not send `session.finalized` or `session.closed`, so the client ends after a quiet period. This is the first proof that the undocumented protocol works from Go. |
| **B. Room audio and Opus** | With a local `livekit-server` 1.8.4 in dev mode and `server-sdk-go` 2.19.0, a 440 Hz tone published as PCM16 (24 kHz) was received as PCM16 (16 kHz) by a second participant; the tone survived Opus and the network (power ratio 440 Hz to 1500 Hz about 3.5 million); first audio arrived about 200 ms after the first write on a local network. This needs **cgo with libopus and libsoxr**: with `CGO_ENABLED=0` the media package does not compile (`livekit/media-sdk/opus`: build constraints exclude all Go files), and the Windows machine has no C compiler. That confirms D2: **the gateway is built and run in a container** (Debian with `libopus-dev`, `libopusfile-dev`, `libsoxr-dev`, `pkg-config`, `gcc`). |
| **C. Microphone in the Wails WebView** | Not run (no GUI test here). Source check: Wails v2.17.1 calls `SetGlobalPermission(Allow)` for WebView2 (`internal/frontend/desktop/windows/frontend.go`), so `getUserMedia` should be granted without a prompt; the Windows microphone privacy setting still applies. To be confirmed by one manual test in the console. |

Findings that change the plan:

1. LiveKit can run **locally** (container, open source) for the transport; the Inference gateway is a LiveKit Cloud service and is not part of that server. See the note below on local models.
2. The gateway needs a **real-time build image** with the three native libraries; the Dockerfile and its NOTICE are part of V1.
3. `server-sdk-go` has examples (`echo`, `openai_realtime_voice`) that show the room, track and subscription handling in Go; V1 follows them.
4. The audio path needs resampling (24 kHz TTS to the track, 48 kHz Opus to the 16 kHz STT); the SDK does it with soxr.

### Local models instead of Inference

The speech ports (`voice.STT`, `voice.TTS`) are the seam: Inference is one adapter. A local or self-hosted adapter (a speech recognizer and a synthesizer running next to the gateway, or a vendor API called directly with its own key) can replace it without changing the gateway. What is open: which local models give acceptable German quality and latency without a GPU, and whether they stream. That is an evaluation for slice V2, run with the same scenario specs.

### Worker protocol and the community Go SDK (2026-11-14)

LiveKit starts an agent in a room through its **worker protocol** (a worker registers, LiveKit offers it a job, for example when a caller arrives through a SIP dispatch rule). `server-sdk-go` does not implement it; `livekit/protocol` contains its messages. The community `am-sokolov/livekit-agent-sdk-go` does (Apache-2.0, about 13,600 lines of non-test Go, no tagged release, last commit October 2025, built on older LiveKit modules, a single maintainer). It covers only job dispatch, not audio, STT, TTS or turn handling.

Decision recorded here: **do not copy it into the repository and do not depend on it for now.** V1 starts sessions with the explicit control call (D8). If dispatch (inbound SIP) is needed, first try LiveKit webhooks (`room_started`, `participant_joined`, verified with the server SDK); if the worker protocol is still needed, write a small `voice/worker` package against the official protocol messages, using the community code only as a reference for the lifecycle.

## Status of the PoC (2026-11-14)

Built in the module `voice/` (see `voice/README.md`) and in the console:

- **V1, gateway and level-0 test:** `voice.Session` (speech to messages of the conversation as the person, agent messages to speech and captions), `voice.TurnBuilder` (a turn ends after a fixed quiet time), `voice.Transport`, `STT` and `TTS` as interfaces, `inference` (the LiveKit Inference client plus a fake gateway that checks the JWT), `gateway` (the control API; the LiveKit secret stays in the gateway and the person gets a token for one room), the LiveKit transport (`server-sdk-go`, PCM in and out, captions on the data channel topic `robotelos.caption`) and the command with its container image. Tests: the core, the inference client and the control API run natively; the LiveKit parts run in a container against a real `livekit-server` (`voice/scripts/e2e.ps1`): a person joins the room, speaks, hears the agent and reads the captions, and a second client of the same person sees the same conversation.
- **V2, live run (level 2):** against the project `agent-demo` (LiveKit Cloud and Inference) a person said "Hallo, ich möchte einen Tisch für zwei Personen buchen." and it was recognized word for word. The message appeared in the conversation about 1.1 s after the end of speech (0.9 s of it is the quiet time), and the first audio of the answer arrived about 0.36 s after the answer (the mock agent answers at once). These are one run each, not a benchmark.
- **V4, console:** the split screen gets a voice pane next to the client panes (`Demo: voice call + text` opens Alice in a call and Alice as a text client over gRPC in one conversation; `Voice call` starts a call in the conversation of the active client). The console asks the gateway for a room and a token through two new Hub methods; `livekit-client` is used in the pane. The server of the console can listen on all interfaces (`CONSOLE_BIND`) so the container can reach it.

Not verified: the microphone inside the Wails WebView on a real machine (the source suggests it is allowed), and the console pane itself (type-checked and built, not clicked through). Not built: V3 (barge-in, turn detection by meaning), the narrator and the engine behind the call (the PoC uses the mock agent), the check of the voice module in CI and in `scripts/dependency-licenses.ps1`.

**Update (2026-11-14):** the `voice` module is part of `scripts/dependency-licenses.ps1` and has its own CI job (`voice gateway`: vet and race tests, with libopus and libsoxr installed); neither has run in CI yet. V3 (barge-in, the interrupted marker, turn detection) has no agreed design and is not built. The call can now carry progress lines and choice answers only once the gateway speaks ephemeral frames and the binder is behind the call (V5), which is not built either.

**Update (2026-11-30):** the statements above that V3 has no agreed design and is not built are history. The design is agreed and V3a is built, off by default (`BARGE_IN=on`); the interrupted marker (V3b) and turn detection (V3c) are still not built. See [design-voice-barge-in.md](design-voice-barge-in.md), also for what was measured and what was not.

**Licence note (2026-11-14):** `libsoxr` (LGPL-2.1, pulled in by LiveKit's media helpers through cgo) is used only temporarily, for the PoC. It is not a permanent dependency: before the voice module ships, the resampling is to be replaced by a permissively licensed implementation, or the gateway's image is to be covered by a recorded licence decision (AGENTS.md, "Licensing"). Until then the module stays out of any release.
