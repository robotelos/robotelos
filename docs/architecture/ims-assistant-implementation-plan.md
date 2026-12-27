# Implementation plan for the IMS personal assistant

> Status: PROPOSED | 2026-12-15 | The first topology and the SIP library are decided in [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md) and [ADR 0051](../adr/0051-sipgo-as-the-sip-library.md). The split of work for [native audio](#native-audio-who-does-what) is the owner's decision of 2026-12-16. The rest of this plan is still a proposal. It was reviewed against the voice gateway, PRD and accepted engine ADRs on 2026-12-12. Lab code exists for some tasks; no product code implements the IMS integration.

[Implementation epic #449](https://github.com/robotelos/robotelos/issues/449) · [ARC PR #6](https://github.com/robotelos/robotelos-arc/pull/6) · [SOL-014](https://github.com/robotelos/robotelos-arc/blob/main/wiki/solution-strategy/SOL-014-standards-based-ims-assistant-with-external-media.md)

## Shared principal-scoped concierge refinement — 2026-12-16

Use the generic [principal-aware-concierge-plan.md](principal-aware-concierge-plan.md) (robotelos/robotelos#640) for subscriber-to-principal identity linking, shared definition/instance resolution and scoped participation grant issuance (robotelos/robotelos#647). The controller validates the resolved identity/grant (robotelos/robotelos#532); the AS stays stateless. Personal settings and private resources follow the same principal across channels; no definition per subscriber. Keep ordinary call forwarding independent of identity/profile resolution. Operator identity and call membership evidence remain prerequisites (robotelos/robotelos#611). This is a proposed integration contract, not a change to the media topology or an implemented feature.

## Durable participation refinement — 2026-12-16

Keep initial stateless AS and independent real-time voice path. robotelos/robotelos#532 provides per-call controller ownership and authenticated idempotent admission; robotelos/robotelos#533 persists intent/receipts, ownership epoch and expiry, desired/observed/unknown provider effects before allocation and reconciles on restart; robotelos/robotelos#534 separately renews ownership and authorization, closes media on conservative expiry or revocation; robotelos/robotelos#601 deduplicates/reconciles trusted call generation and lifecycle events. Use one logical owner per tenant/call/generation, PostgreSQL atomic claims/uniqueness and existing durability patterns, no new lock service or per-packet DB writes. A durable fence does not fence an external command unless provider control enforces it or generation-scoped isolation/settlement is proven. Takeover may clean up but cannot admit new media before prior uncertain effects/access settle. Safe detachment then fresh authorized reattachment initially; no live RTP/STT migration requirement. robotelos/robotelos#622 reuses common TCK for concurrent replicas, crash before/after provider success, delayed effects, DB/network partition, stale owners, event replay and lease expiry; robotelos/robotelos#614 separately proves stateless signalling failover and controller recovery. Keep existing Gate A/B delivery and robotelos/robotelos#606 and robotelos/robotelos#615 fault envelopes. Agree lease durations, renewal margins and deadlines per profile; proposed timing targets unchanged. No new issue or duplicate runner.

The [design for durable participation](design-durable-participation.md) names the tables, the rule for an unclear result at the media server, the lab values agreed on 2026-12-16, and the slices P1 to P5. The tables (P1a), the store (P1b), the record in memory of `voice/participation` (P2a) and the record on PostgreSQL of `runtime/participation` (P2b-1) are built. Only `robotelos-participation` uses them (the sweep and the search); nothing deploys it yet, and no process lets an assistant in.

## RTPengine qualification refinement — 2026-12-16

Prioritize robotelos/robotelos#619 executable RTPengine PoC in parallel with Asterisk Gate A and standalone protocol work. Clarify ownership in robotelos/robotelos#618, extract common robotelos/robotelos#622 tests early, reuse them in robotelos/robotelos#619. Only after successful qualification record a promotion decision and create a production-quality Go NG adapter issue. robotelos/robotelos#600 and robotelos/robotelos#601 start with Asterisk and use qualified media participation and independently trusted lifecycle events; robotelos/robotelos#610 may qualify Gate B with Asterisk if RTPengine is not ready. Preserve existing work and all gates. Distinguish media-provider compatibility from IMS-core portability. See [compatibility kit](design-ims-as-compatibility-kit.md) and robotelos/robotelos#449 for the detailed checklist.

## Native audio: who does what

Owner's decision of 2026-12-16: RTPengine and Pion complement each other. Pion is a library inside our program. RTPengine is a separate server that carries the audio of the call.

| Part | Job | State |
| --- | --- | --- |
| `voice/rtp`, with `pion/rtp`, behind `voice.Transport` | The assistant's own audio: packets, pace, source check, PCMU to and from PCM | Built and tested for the lab profile (PCMU, 20 ms, one peer) |
| External media server: Asterisk today, RTPengine as the preferred candidate | The people's audio, forwarding, mixing, transcoding | Asterisk mixes PCMU in the lab; transcoding between call codecs is not tested. RTPengine is to be proven in robotelos/robotelos#619. |
| Go adapter for RTPengine's control protocol (NG) | Creates, connects and removes only the assistant's resources. Carries no audio. | Not built |

We write no media server, no mixer and no second RTP transport in Go.

**The assistant's leg at RTPengine** (expected; robotelos/robotelos#619 has to show it): the assistant gets a call of its own at RTPengine. RTPengine mixes both people into it and the assistant into the people's audio. `voice/rtp` then has one peer, as with Asterisk, and needs no change. RTPengine merges the two calls internally, so the proof must show that removing the assistant leaves the people's call intact. Separate streams for each person are an optional extra and would need one transport for each stream.

**Pion packages.** Checked on 2026-12-16 in the versions of `go.mod`. All are under the MIT license. A package is added only for a gap that a test has shown.

| Package | Used today | Gap | Decision |
| --- | --- | --- | --- |
| `pion/rtp` v1.10.6 | by `voice/rtp` | none | keep |
| `pion/sdp/v3` v3.0.20 | only inside LiveKit and WebRTC | RTPengine describes ports and formats in SDP, and our native code has no SDP reader | candidate for the NG adapter (robotelos/robotelos#619) and for offer and answer (robotelos/robotelos#600) |
| `pion/rtcp` v1.2.20 | only inside LiveKit and WebRTC | the `voice/rtp` Transport neither sends nor reads RTCP, so it reports no loss or jitter and cannot learn the loss of what it sends. `voice/rtp/rtcp` (robotelos/robotelos#748, adapted from xphone-go) now builds and parses SR, RR, SDES, BYE, PLI and FIR and keeps RFC 3550 receiver statistics, and `voice/rtp/jitter` and A-law exist beside it; all three are unit-tested; none is wired into the Transport, and all three are wired into `voice/softphone`, which sends SR/RR, CNAME and BYE and reports loss and jitter (`Call.MediaStats`, robotelos/robotelos#964) | not added: wiring the own package into the Transport is a follow-up; first see whether the numbers of RTPengine and Asterisk are enough |
| `pion/srtp/v3` v3.1.3 | only inside LiveKit and WebRTC | the native leg is not encrypted | belongs to robotelos/robotelos#613. Needs `pion/transport` and `pion/logging`, but not WebRTC, ICE or DTLS. |
| `pion/webrtc/v4` v4.2.29, ICE, DTLS | imported directly by `voice/livekit` only | none for native audio | not used by `voice/rtp`, `voice/asterisk` and `voice/participation`; a test that keeps it so is still to be added |

**How it has to be tested** (robotelos/robotelos#619 and robotelos/robotelos#622; not built for RTPengine): the people are independent probes that write and read RTP without Pion, as in the Asterisk lab today. The assistant is the real `voice/rtp`. Forwarding only, transcoding, and mixing the assistant in are measured separately.

## Outcome and delivery gates

A subscriber explicitly invites one personal assistant into an established two-person call. Both humans can hear and address the assistant with the required permissions. Dismissal leaves the same human call usable. A separately authorized action can complete after hang-up in the subscriber's authenticated Robotelos conversation.

| Gate | Claim | Evidence required |
| --- | --- | --- |
| A · Native SIP lab | An assistant can join and leave an established two-person call over native RTP | Asterisk lab with the human bridge established first, synthetic consent, actual bidirectional audio and mixed-speech isolation, and an authenticated action resumed after hang-up |
| A+ · Standalone protocol | The finished Application Server follows the SIP and ISC rules of the restricted lab profile | The cases of the [compatibility kit](design-ims-as-compatibility-kit.md), run against the program by an independent sender, with every known deviation listed |
| B · One IMS profile | The Robotelos AS integrates through actual ISC invocation and returns to the service chain on one qualified IMS core | Gate A+ and the full Gate A journey on the chosen profile, real originating and terminating iFC traces, ordinary-call bypass and AS-unavailable handling |
| C · Two-core portability | The same AS and voice artifacts run the common profile on two independent IMS implementations | The Gate B suite passes on both. Record artifact digests, config changes and the result of every mandatory scenario |
| Operator pilot | An operator can deploy a named production profile | Operator agreement on trust, consent, routing, media security, recovery, capacity and rollout. Validate network-specific emergency and supplementary-service behavior in the authorized operator environment |

Implement Gate A first using an isolated, pre-anchored Asterisk bridge, Asterisk ARI External Media with fixed PCMU over UDP/RTP and deterministic STT/TTS. Use the actual Robotelos data plane for durable work. Keep synthetic identities and permissions explicit. An IMS conference service, a B2BUA, LiveKit and WebRTC are optional ([ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md)). The initial prototype establishes both human SIP legs before attaching any assistant media. Human legs remain on that bridge after dismissal. Use the external focus as the first topology for Gate B. Consider an in-path signaling B2BUA only if the proof shows that the external focus cannot satisfy the IMS profile. This is a recommended lab sequence. [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md), accepted on 2026-12-15, owns the chosen IMS topology and operator profile.

DTMF activation, wake word, IMS Data Channel, direct-to-conference re-anchoring and mobile/carrier certification are separate follow-ups. Gate A covers the native audio feature. Gate B covers one ISC profile. Two IMS cores with a shared Asterisk adapter exercise core portability and leave conference-provider portability unverified.

## Code starting points and constraints

| Source | Reuse or change |
| --- | --- |
| [voice/voice.go](../../voice/voice.go), [voice/session.go](../../voice/session.go), [voice/playout.go](../../voice/playout.go) | Reuse `voice.Transport`, turn processing, interruption and STT/TTS. Convert PCMU to 16 kHz PCM for STT and 24 kHz PCM to PCMU for playback. Mixed PCM carries no speaker identity. Verify RTP pacing and remote playout limits independently of the current in-process queue. |
| [voice/gateway/gateway.go](../../voice/gateway/gateway.go), [cmd/voice-gateway](../../cmd/voice-gateway) | Current Start calls open conversations with a user's credential and allocate a LiveKit room/token. Extract a minimal session lifecycle seam, keep existing Start/Stop and data-lane behavior, and create a typed admission path that accepts a native transport and a constrained conversation. Use configured data-plane destinations. |
| [voice/agent/grant](../../voice/agent/grant), [voice/bridge](../../voice/bridge) | The existing room-dispatch grant has a different audience and lifecycle. Reuse an existing identity primitive only if it can bind tenant, principal, agent, call and participation. The bridge adds no authority. The native audio adapter exposes no room data lane or captions on the shared call. |
| [PRD §3](../PRD.md#3-product-invariants), [ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md), [voice E2E plan](voice-e2e-plan.md), [voice quality plan](voice-quality-test-plan.md) | The data plane owns conversations, grants and durable work. The Engine owns the operation ledger, progression, authorization and ambiguous effects. Use the existing RoboCoP reconnect/resume contract and verify against existing voice regressions. Use the accepted heard-state decision where the transport has evidence. See [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md). |

Keep SIP dialogs, provider resources, assistant participation, conversations and engine operations under separate identities. Start with one Go module and existing composition conventions. Introduce a consumer-owned conference controller seam only where Asterisk and deterministic fault fixtures exercise it. Keep SIP/media provider DTOs inside their adapters. Persist participation reconciliation metadata and stable provider identifiers before remote allocation. Store no RTP frames, credentials or sensitive transcript payloads in operational records.

## Participation, identity and access contract

The participation controller owns the assistant's participation, and Robotelos gives each human call its own stable ID. [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md#the-decision-in-short) decides both, together with the topology.

- Bind an opaque call reference to the operator profile, live dialog or conference context, eligible subscriber and ownership generation. The authenticated activation must match the network-established membership and the account-to-agent binding. Tenant, principal, agent release or allowed agent reference, call reference, consent version, activation ID, expiry and permitted audience are fixed at admission. Use synthetic issuer/identity fixtures in the lab and explicitly reject raw caller ID as authority.
- Define request semantics before exposing an API. A valid retry with the same activation ID and same authenticated intent returns the current or terminal participation. A conflicting payload or unrelated principal gets a refusal. A call has at most one nonterminal assistant participation. A second invite after completed dismissal carries a fresh ID. Keep replay records long enough to cover the accepted retry/grant window.
- Use explicit transitions from requested to authorized, joining, active, leaving and ended, with a failure result when appropriate. The [state table in ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md#state-names) connects these names to the names in the code. Keep cleanup pending when a provider outcome is uncertain. Hang-up and revocation immediately close media admission and invalidate the generation. Late success may trigger cleanup of the stable provider resource. It cannot make the participation active again. Receive-side revocation drops queued PCM and late transcripts. Send-side revocation drops queued output and fences writes at the transport boundary.
- Acquire bounded media authorization from the owning participation. The worker must stop media and transcript submission when it loses renewal or reaches expiry, even if conference control remains unreachable. The ADR defines the expiry and reporting semantics. Announce participation using the conference or another explicitly enabled mechanism before opening AI ingestion/output. Admission rechecks consent version and membership before opening both directions. The lab accepts explicit participation permissions from both synthetic callers through trusted fixtures.
- Use a separate shared-speech conversation scope with only explicitly approved public inputs and read-only public capability access in the lab. Permit only fixed lab prompts or typed approved public results to reach shared TTS. Pass input into it as mixed/unattributed. An authenticated owner command names the exact private action and uses the existing authorization and approval path. Keep the owner conversation and private results out of shared model context and the TTS/caption path. An owner approval for an effect does not authorize disclosure to the call.
- Verify post-call authorization at the final existing engine authorization/dispatch boundary and on any retry that could create a new effect. Closing the media subscription leaves authorized accepted work resumable. An already dispatched operation retains its identity and resolves uncertainty through the ledger. Add the narrowest call-specific authorization check at the existing boundary if the source review shows a gap.

## Run the labs locally and in CI

Use a disposable Ubuntu 24.04 VM, WSL2 distribution with systemd, or an Ubuntu GitHub-hosted runner. The native Asterisk script replaces local Asterisk lab configuration and restarts the service. Use the [native SIP lab branch](https://github.com/robotelos/robotelos/tree/3a811832230e195c5bb7f2cee5cc53c7f62c444c) while its [PR](https://github.com/robotelos/robotelos/pull/486) is open. Run it in the disposable guest, with the Asterisk version from the [mixer workflow](https://github.com/robotelos/robotelos/blob/3a811832230e195c5bb7f2cee5cc53c7f62c444c/.github/workflows/asterisk-mixer-lab.yml), Go from `go.mod`, and `curl` and `openssl`.

```bash
RUNNER_TEMP="$(mktemp -d)" bash scripts/test-asterisk-mixer-lab.sh
```

For the first IMS core, [the Compose lab](../../deploy/ims-lab/README.md) is the one definition, locally and in CI. Kamailio is the core, PyHSS holds the subscribers, the keys and the filter rules, MySQL and DNS support them. The mobile packet core is not started. Every image is pinned by digest or source commit; packages from `apt` and `pip` still float.

```bash
docker compose -f deploy/ims-lab/compose.yaml build
docker compose -f deploy/ims-lab/compose.yaml up -d --no-build --pull never --wait --wait-timeout 300
```

The [IMS core workflow](../../.github/workflows/ims-core-lab.yml) builds the images once and runs all [Go tests of the lab](../../ims/lab/calls_test.go): the profiles over Cx, the registration of six subscribers through the P-CSCF and of one more at the I-CSCF, the calls through the Application Server in both directions, a call without a rule, the calls in both directions while the server is stopped, is paused or answers 500, calls that are answered, hung up by each side, or cancelled while they ring, and calls that a second service gets after ours. It calls Compose directly. The phones, the Application Server and the packet capture run in the service `runner`; every run keeps its evidence in a directory of its own, and a failed run uploads it.

### Plan for the Compose lab (2026-12-17)

The owner decided on 2026-12-17: Kamailio and PyHSS in Compose are the reference lab; OpenSIPS waits; Asterisk and RTPengine are replaceable; none of these parts becomes a product dependency. The steps:

| Step | Issue | Content | Waits for |
| --- | --- | --- | --- |
| 1 | robotelos/robotelos#541 | **Built.** The lab builds and passes the old proof. The check for the callee only looks and never takes the port. One workflow, one build of the images | – |
| 2 | robotelos/robotelos#541 | **Built.** A service `runner` apart from PyHSS: it holds the SIP phones, the product under test and the packet capture, and talks to PyHSS over the network. Compose builds the Application Server. Every run keeps its SIP traces, logs and capture in a directory of its own. The old script is gone | step 1 |
| 3 | robotelos/robotelos#652 | **Built.** An additional Compose file for the [spoken call](../../deploy/ims-lab/README.md#spoken-call): Asterisk as the room, two phones with audio, the Application Server as a service of its own. Three spoken runs with a real agent passed on 2026-12-17, by hand | step 2 |
| 4 | robotelos/robotelos#539, then robotelos/robotelos#540 and robotelos/robotelos#603 | **Three parts built.** robotelos/robotelos#539: answered calls with ACK and BYE in both directions, a call between two subscribers, CANCEL, and an open record of what happens when the callee answers 503; see the [cases](../../scripts/testdata/ims-lab/README.md#calls-that-ring). robotelos/robotelos#540: the phone is reached in both directions when the server [fails](../../scripts/testdata/ims-lab/README.md#the-application-server-fails), and an open record of a restart while the phone rings. robotelos/robotelos#603: a [second service](../../scripts/testdata/ims-lab/README.md#a-second-service-after-ours) after ours in the filter rules still gets the call, in both directions, on the lab core. These results are not yet in a result file (step 5) and not yet mapped to the catalog of robotelos/robotelos#620. | step 2 |
| 5 | robotelos/robotelos#587, robotelos/robotelos#545, robotelos/robotelos#623 | The lab writes the result file, and `robotelos-e2e telephony` grades it | step 4 |
| 6 | robotelos/robotelos#619, robotelos/robotelos#622 | The shared audio cases with RTPengine | step 2 |

Work that needs no IMS core goes on beside it: the SIP cases against the finished server (robotelos/robotelos#621), and the participation with two controller processes (robotelos/robotelos#533, then robotelos/robotelos#532 and robotelos/robotelos#534). The call in which Alice and Bob each bring their own assistant from one shared definition needs the contract of robotelos/robotelos#642, which the owner approves first, and then robotelos/robotelos#521, robotelos/robotelos#643 and robotelos/robotelos#647.

Testcontainers for Go stays for single containers. Its Compose module (v0.45.0) could drive the same file, but it adds the libraries of Docker Compose, Buildx and BuildKit to our module. A Go test that needs the lab calls `docker compose`, so there is no second definition.

This lab is a restricted profile: UDP and TCP without encryption, synthetic subscribers, one core with two changes to its configuration. It says nothing about an operator's network.

[OpenSIPS IMS Community Edition](https://github.com/OpenSIPS/opensips-ims-ce/tree/e1208db04e9cd4a875f2fb5529b7b56663682dce) is not a second-core candidate at that commit. Its S-CSCF routes the `SERVICE` and `APPLICATION` dialplans to a `TODO` and answers 503, so it cannot establish ISC to an application server. Reconsider it only after a release implements the application-server route, and then first verify real iFC invocation and service-chain return on its S-CSCF. Sharing PyHSS and test tooling is compatible with testing distinct S-CSCF implementations. Keep the two cores in separate CI jobs and pass their report artifacts to the same two-core verifier. The reports must use the same test fixture and the same Robotelos AS and voice image digests.

## Ordered tasks

Slice 0 can start immediately. Slice 1 and the profile spike in Slice 0 can proceed independently once their boundaries are agreed. Gate A requires Slices 1–3. Gate A+ (the standalone protocol tests) runs in parallel with Gate A. Gate B additionally requires Slice 4, its portion of Slice 6, Gate A+ and the audio and assistant profiles of the [compatibility kit](design-ims-as-compatibility-kit.md). Gate C additionally requires Slice 5 and the common evidence in Slice 6.

### Slice 0 · Reproduce the profile and record the decision

- [x] **0.3a** Complete the [Go-first signaling gate](https://github.com/robotelos/robotelos/blob/7ce6fd6974ed3521edfbf1f85bede12a11a0cafb/docs/architecture/ims-signaling-reuse-study.md). Run common SIPp and decoded-audio scenarios against the pinned sipgo baseline and Sippy Go B2BUA. Compare dependency and build results, split stack-owned dialogs from Robotelos logical call and participation, and amend the [profile ADR](https://github.com/robotelos/robotelos/pull/457) with the observed selection. This gates 4.1 and 4.3. Keep the existing Asterisk, RTP and gateway work. Java and external engines are targeted references for unresolved Go gaps.
  - **Result, 2026-12-15:** The comparison is done. [ADR 0051](../adr/0051-sipgo-as-the-sip-library.md) selects sipgo for the first topology. Still open: the cases listed there under "Not proven", and the license script and `make check` at the first product import.

- [ ] **0.1** Trace the checked-out gateway entry point, transport, speech adapters, conversation credentials and Engine's effect authorization. Record the paths, actual contracts and baseline regression checks. Identify the allowed private action and its post-call authority fixture.
- [ ] **0.2** Pin an Asterisk lab build, SIP test endpoints and two human audio markers. Validate ARI bridge mixing, External Media send/receive, fixed PCMU and channel cleanup using disposable credentials. Capture A–B audio before a media channel exists.
- [ ] **0.3** Identify a supported Kamailio S-CSCF build/iFC profile and run early trace-only tests for originating, terminating and service return. Use a minimal downstream SIP service that records a synthetic trace marker to demonstrate that return actually continued the chain. Qualify an independent second core with the same trace checks; OpenSIPS IMS CE at the pinned commit has no S-CSCF application-server route. Record gaps and freeze exact images, standards release, endpoint fixtures and configuration. An iFC simulation may be used for development and recorded as such.
- [ ] **0.4** Propose the upstream ADR. Compare a controllable external focus with an in-path B2BUA, specifying what actually grants call control, initial human media anchoring, iFC triggers/order/return/default handling, peer trust, offer/answer and codec/keying profile, affinity, fault envelope, consent evidence and operator disablement. Include a decision table for what triggers B2BUA work. Link this plan and record evidence as each decision is accepted.
  - **Result, 2026-12-15:** [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md) is proposed and accepted. The external focus is the first topology, and the ADR says when an in-path B2BUA is considered again. Still open: the operator profile under "IMS qualification" in the ADR, with its lab evidence. This task stays open until then.

**Exit evidence.** Reproducible Asterisk spike and known baseline. The first IMS implementation proceeds when the target core and required topology have demonstrated the necessary network hooks in the isolated lab and the corresponding ADR decision is accepted. The ADR decision was accepted on 2026-12-15 (ADR 0048). The lab evidence is still open.

### Slice 1 · Reuse the voice session with native audio

- [ ] **1.1** Separate voice session creation/lifecycle from LiveKit room provisioning. Keep the existing room control API and regression suite. Add native composition with an injected transport, speech providers and restricted conversation context. Bind cleanup to transport and controller lifecycle. Enforce bounded queues and shutdown timeouts.
- [ ] **1.2** Implement PCMU RTP receive, resample, packetize and pace behind `voice.Transport`. Test known PCM vectors, timestamp and sequence wrap, bounded jitter/reordering and loss, packet sizing, source/codec validation for the isolated endpoint, output interruption and close during I/O. Report what local transmission proves about playout.
- [ ] **1.3** Wire the pinned Asterisk provider with configured RTP endpoints and codec. Keep offer/answer and SRTP as separate profile work in Slice 4. Prove synthetic markers reach both intended receivers, observe RTP and resource cleanup, and verify that the native executable starts with LiveKit unavailable and no LiveKit credentials.

**Exit evidence.** Two-way decoded audio with the fake speech pipeline, bounded RTP behavior and existing gateway/session regressions passing.

### Slice 2 · Authorize and control participation

- [ ] **2.1** Implement the scoped admission API and state machine. Return current status for authenticated retries, refuse conflicts and wrong calls/tenants, and reject unsupported topologies before allocation. Reserve per-call membership and capacity before side effects. Leave both gates closed until admission and announcement succeed.
- [ ] **2.2** Drive attach, readiness, dismissal and compensation through stable resource IDs. Exercise duplicate activation, new-ID activation while active, retry after response loss, revoke/BYE during join, stale generation and lost provider acknowledgements. Query before retry where the prior outcome is uncertain. Keep a cleanup record until the provider confirms removal.
- [ ] **2.3** Run a private fixture through mixed speech, TTS, captions, UI and logs. Verify shared speech cannot enter the owner's command path or invoke a private capability. Verify revocation at the RTP and STT boundaries, including late transcripts and renewal loss. Keep existing LiveKit and ordinary-call journeys in the regression suite.

**Exit evidence.** One observable AI leg at a time, zero unauthorized frames or outputs in the negative matrix, and continued A–B audio before, during and after tested join/dismissal.

### Slice 3 · Complete durable work across channels

- [ ] **3.1** Drive a shared conversation with synthetic speech. Use a typed authenticated companion command for one deterministic action with post-call authority. Await the engine's acceptance of the goal, capture its operation identity, then end the call while the operation is pending.
- [ ] **3.2** Reconnect as the owner via the existing RoboCoP client using its checkpoint or snapshot/replay path. Assert the same goal and operation IDs, progress or pending approval and one effective dispatch/application. Exercise an ambiguous provider reply and resolution through the existing ledger.
- [ ] **3.3** Run the complementary cases. Expire an exclusively call-scoped grant before dispatch or retry and verify denial. Confirm a second caller cannot resume the owner's conversation. Inspect shared audio/caption/log sinks for private result leakage. Exercise provider delay with both hang-up and explicit dismissal.

**Exit evidence.** Gate A demonstrates a real two-person SIP call with spoken exchange, independent durable work, teardown and privacy enforcement. Mock speech/models and external effects. Exercise the real protocol, policy, storage and engine paths.

### Slice 4 · Integrate one real IMS core

- [ ] **4.1** Implement the optional Go AS entry point and the agreed ISC service invocation/return profile. Record trusted peer identity, supervision and config validation. Test both iFC session cases, service return then a downstream service, eligible ordinary calls with zero AI traffic, ineligible/disabled/emergency fixtures and initial AS outage under the configured continuation and timer policy.
- [ ] **4.2** Connect the chosen supported focus/control path to the participation controller. Reuse the native media pipeline. Exercise actual SIP/SDP offer-answer and the profile's supported media protection, including rejection of unsupported offers, downgrade and wrong media peer. Test both call directions through authorized join/playback/removal.
- [ ] **4.3** Not needed for the first topology ([ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md)); only after a separate decision. If the approved profile requires an in-path B2BUA, test its two dialogs, route sets and transaction ownership against the pinned stack. Include ACK/CANCEL/BYE ordering, retransmission, early media, glare, one-leg acceptance and rollback before enabling that configuration. Capture unsupported shared-signaling/media recovery explicitly.
- [ ] **4.4** Produce the compatible profile manifest and synthetic SIP/RTP evidence. Turn off new feature admission and establish an ordinary call while existing dialogs continue on their owner to verify operator rollback.

**Exit evidence.** Real subscriber iFC/ISC invocation and return in both directions, supported media path and ordinary-call behavior on one core. Attach the Slice 6 evidence for Gate B.

### Slice 5 · Qualify an independent IMS core

- [ ] **5.1** Use the second candidate from 0.3 with the exact AS and voice image digests from the first core. Keep the common media profile and scenario suite. Record each configuration and topology difference.
- [ ] **5.2** Replay the mandatory two-core matrix including both ISC directions, bypass, A–B before join, authorized media, removal, hang-up cleanup, authorization denial and AI fault isolation. Publish pass/fail/blocked per core and scenario. If the second core cannot supply the profile, keep the portability gate open and record the exact missing operation or trace.

**Exit evidence.** Green common-profile matrix on two independent IMS cores for Gate C.

### Slice 6 · Faults, limits and release evidence

- [ ] **6.0** Reuse the [telephony extension to the existing Test SDK and E2E CLI](https://github.com/robotelos/robotelos/pull/458). Record decoded audio per receiving endpoint, assistant attach/remove and resource cleanup. Extend the same evidence path with correlated logical call and dialog replacement, failure compensation, authority, refresh, overload and drain observations. Require environment-specific IMS, MRF and carrier assertions before making their respective claims.

- [ ] **6.1** Run assistant-only worker, speech-provider and AI-leg faults, then shared MRF/IMS/AS faults as a separately reported recovery matrix. Measure human audio with bidirectional markers as well as SIP state. Include unacknowledged allocations and partial negotiation for the supported profile. Inventory provider resources after recovery.
- [ ] **6.2** Run matched ordinary-call latency with and without the AS plus authorized warm-join trials. Time consent, cold startup and end-of-speech to first audible reply separately. Report losses, setup/response errors, latency quantiles, concurrency and hardware against the quality scenarios.
- [ ] **6.3** Saturate admission for one tenant and globally. Prove ordinary-call routing and healthy existing media remain available, queues and reservations stay bounded and rejection is timely. Drain the deployment with active calls. Keep the instance routable for dialogs it owns or use a tested handover. On deadline, record and defer retirement while those dialogs remain.
- [ ] **6.4** Check in fixture manifests and commands, pinned versions, synthetic trace summaries, compatibility/fault matrices, redaction rules, metrics and a disable/rollback runbook. Add feature-disabled-by-default deployment config only for the verified profile. Close the epic only when the agreed gates have evidence or a separately tracked scope decision.

## Acceptance and measurement matrix

| Requirement | First proof and required result |
| --- | --- |
| [FR-112](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/functional-requirements/FR-112-invite-a-personal-agent-into-an-ongoing-call.md), [FR-114](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/functional-requirements/FR-114-join-and-leave-with-native-telephony-media.md), [CON-008](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/constraints/CON-008-native-telephony-does-not-require-webrtc.md) | Gate A proves ordinary A–B first, the consented assistant hears both humans and can be heard by both, mix-minus excludes assistant playback from STT, removal preserves the same A–B call, and no LiveKit/WebRTC service participates |
| [FR-113](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/functional-requirements/FR-113-authorize-and-bind-a-personal-agent.md), [QR-032](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/quality-requirements/QR-032-call-audio-and-private-agent-data-remain-authorized.md) | Gate A exercises two tenants and calls, wrong subject, stale/replayed grants, conflicting duplicate IDs, consent and revocation, lease expiry, late frames/transcripts and mixed-input/private-output restrictions. Zero unauthorized joins, frames, effects or disclosures. Proposed local event-to-gate acknowledgement p95 ≤ 100 ms. Measure audio already in the network separately |
| [FR-115](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/functional-requirements/FR-115-continue-authorized-work-after-the-call.md) | Gate A resumes the same goal and operation from an authenticated channel without a duplicate effect and rejects a call-only action after expiry |
| [FR-116](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/functional-requirements/FR-116-integrate-the-ai-service-into-an-ims-network.md), [CON-007](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/constraints/CON-007-native-ims-does-not-require-a-vendor-ai-platform.md) | Gate B records originating and terminating iFC selection and continued service chain, bypass, outage/default handling and disablement. No named commercial TAS/AI stack is required in the qualified lab |
| [QR-030](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/quality-requirements/QR-030-ai-failure-does-not-end-the-human-call.md) | Gate B runs at least 30 repeats per injected assistant-only fault per supported topology and phase. Zero unintended A/B releases. Proposed maximum transition audio gap ≤ 200 ms, reachable AI resources confirmed removed ≤ 5 s after fault detection. Report injection-to-detection and shared-infrastructure faults separately |
| [QR-031](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/quality-requirements/QR-031-ims-integration-adds-bounded-latency.md) | Gate B reports matched p95 setup difference ≤ 50 ms for INVITE to endpoint 200 OK, with 180/183 reported separately. Proposed warm, preauthorized activation to the later independently decoded inbound/outbound marker p95 ≤ 1 s. Report p50/p95/p99, error rates, existing voice quality, cold and interactive-consent timing. Proposed minimum 100 attempts per steady-state profile |
| [QR-033](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/quality-requirements/QR-033-the-same-ai-as-interoperates-with-two-ims-cores.md) | Gate C requires both independent IMS implementations to pass every common mandatory scenario with identical AS/voice artifacts |
| [QR-034](https://github.com/robotelos/robotelos-arc/blob/8910f488c2f743a206bcb024bcbc789192bf3210/wiki/quality-requirements/QR-034-telephony-remains-available-under-ai-overload-and-drain.md) | Gate B tests declared per-tenant/global limits and planned drain at the selected topology. Zero unintended human releases, zero new admissions on the drained owner, no exceeded bounds and no leaked reachable resources |

Use synthetic audio markers and deterministic test accounts. Include all attempts and label timed-out, denied, failed and unsupported cases. Report human-audio gaps at each receiver, subtracting or annotating matched baseline gaps using a documented rule. Define event timestamps, detector windows, offered load and topology in the benchmark manifest before collecting results. The numeric thresholds and repetition counts are proposed lab targets.

## Verification and handoff

For the initial shared voice changes run `go test ./voice/...`, `go test -race ./voice/...` and `go vet ./voice/...` from the root with the pinned toolchain. Run the existing native-tagged LiveKit integration tests from the voice build container with `bash voice/scripts/container-test.sh`. Extend commands to the actual new packages when named. Run the repo-required `make check` for changes to shared code, generated code or the gate. Use the repository PostgreSQL integration setup for the durability scenarios. Check in repeatable opt-in SIP conference, ISC and portability commands as those suites land and report their exact invocations in each PR.

Commit each implementation slice after its checks, record prerequisite and successor tasks in the epic, and link its evidence. Record the supported operator choices and any failed or blocked scenario before promoting architecture requirements. This plan has no implementation evidence yet.
