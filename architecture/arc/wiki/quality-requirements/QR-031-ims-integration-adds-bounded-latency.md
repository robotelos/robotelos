---
id: QR-031
type: quality-requirement
title: "IMS integration adds bounded latency"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient, usable]
priority: should
testable: true
---

# IMS integration adds bounded latency

**Why this matters.** Subscribers who never activate an assistant must not pay an unnecessary call-setup or media-latency penalty. When they do activate it, they should not wait for an opaque background operation.

**Q42 dimensions.** Efficient, usable.

## Scenario A — ordinary call setup

- **Source.** Human caller.
- **Stimulus.** Establish an A–B call with the AI service enabled but not activated.
- **Environment.** Identical pinned IMS lab, network, endpoints and load; compare the AI-AS route with a control route without it. Use auto-answering endpoints or scripted ringing delays; compare like-for-like signaling.
- **Response.** Route the ordinary call without waiting for LLM, STT/TTS, model loading or agent execution.
- **Measure.** Measure INVITE-to-180/183 and INVITE-to-200 OK separately at the originating endpoint. Proposed p95 incremental setup delay <= 50 ms for INVITE-to-200 OK (p95 with AS minus p95 without AS under matched conditions); report ringing and setup p50/p95/p99, errors and timeouts.

## Scenario B — assistant joins an established call

- **Source.** Authorized subscriber.
- **Stimulus.** Submit an explicit mid-call activation with all necessary permissions already granted.
- **Environment.** Established two-party call; reachable external conference/media provider and provisioned voice capacity.
- **Response.** Establish the agent media leg and confirm usable bidirectional audio without restarting the call.
- **Measure.** Measure from AS receipt of the activation in a preauthorized warm run to the later of two synthetic media markers decoded at their intended receivers, one in each direction. Proposed p95 <= 1 s. Run cold starts and interactive consent separately and report wall-clock click-to-ready and click-to-first-audible-agent-response for those profiles. A runtime readiness signal is a separate observation.

## Scenario C — conversation and media quality

- **Stimulus.** Human speaks, interrupts the agent, or pauses during the joined call.
- **Response.** Keep RTP pacing and queues bounded, preserve existing turn detection and heard-state semantics.
- **Measure.** Reuse [[QR-010-voice-turns-answer-quickly]], [[QR-011-barge-in-stops-the-agent-at-once]] and [[QR-012-speech-is-understood-correctly]] using the native transport and its measured baseline. Report RTP jitter/loss, human media latency, audio gaps and end-of-speech to first audible response. Do not equate media readiness with AI answer latency.

**Benchmark protocol.** Report topology, codec, packetization, hardware, software versions, network conditions, warm/cold state, concurrency and sample counts (proposed minimum 100 attempts per steady-state profile). Include failures/timeouts and separate successful latency distributions; a fast error does not pass. Measure idle and increasing load, with declared admission limits; production budgets and capacity are pending operator validation.

## Scenario D — durable control without per-packet persistence

- **Stimulus.** Exercise ordinary setup and active voice under concurrent calls, ownership renewal, reconciliation and slow/unavailable participation storage.
- **Response.** Ordinary call forwarding does not wait on participation DB, speech or model services; real-time packet handling uses bounded in-memory state, not synchronous per-packet durable writes. Durable admission/ownership/permission transitions remain separate. On authority expiry close AI media.
- **Measure.** Apply existing scenario A–C latency and error measures under matched load. Report ownership/DB operation latency separately, plus packet pacing/jitter/loss, queue bounds and media-only versus AI-response latency. Verify no per-packet DB dependency and no AI allocation for ordinary inactive calls. No new numerical SLA.

**Applies to.** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]], [[FR-114-join-and-leave-with-native-telephony-media]].

The 50 ms and 1 s budgets are proposed engineering targets for the local lab, not established product or carrier SLAs.

Source and implementation: [Robotelos epic #449](https://github.com/robotelos/robotelos/issues/449).
