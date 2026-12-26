---
id: QR-033
type: quality-requirement
title: "The same AI AS interoperates with two IMS cores"
status: draft
created: 2026-12-12
updated: 2026-12-17
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [quality-requirement]
dimensions: [flexible, suitable]
priority: should
testable: true
---

# The same AI AS interoperates with two IMS cores

## Separate media-provider portability

The same applicable media participation contract tests must be reusable against independently implemented providers. Asterisk is the baseline; RTPengine is a candidate subject to [#619](https://github.com/robotelos/robotelos/issues/619) qualification and [#622](https://github.com/robotelos/robotelos/issues/622) contract evidence. Record provider version/digest, capability profile, signalling/anchor owner and authoritative event source. Independently decode human and AI audio, verify consent, assistant-only removal and AI-only failure isolation. Optional selective injection and attributable streams require separate evidence. Two IMS cores using the same media backend establish no media-provider portability claim; a second provider is not a prerequisite to the existing two-core gate.

**Why this matters.** Vendor independence means a network operator can deploy Robotelos without buying a specific TAS/AI platform or replacing its existing IMS core and MRF. It does not mean all optional features of every IMS implementation are supported.

**Q42 dimensions.** Flexible, suitable.

## Scenario — move to a second independent IMS

- **Source.** Network integrator.
- **Stimulus.** Deploy the same version of the Robotelos AI AS and voice gateway against another independently implemented IMS.
- **Environment.** Two independent pinned IMS implementations with provisioned subscriber iFC, a declared common profile and equivalent endpoints. Kamailio IMS is the initial candidate. The second one is not chosen: OpenSIPS IMS CE is deferred since 2026-12-17, so this requirement stays open. Qualify any second candidate with originating and terminating ISC invocation and service-chain return traces before counting it. Asterisk or another external media server may supply lab conferencing; state exactly which interface was used.
- **Response.** Configure network addresses, trust, service profile and provider adapters without editing the shared AI AS, voice session or agent engine; run the same black-box scenarios.
- **Measure.** Same AS and voice-gateway artifact versions/digests pass 100% of the mandatory common-profile scenarios on both IMS implementations: originating and terminating ISC invocation and correct return to the service chain; A–B call established before AI activation; authorized agent join and bidirectional media; removal and continued A–B audio; hang-up cleanup; unauthorized activation rejected; AI-side failure isolation. Native profile starts with no LiveKit server, no WebRTC and no named commercial TAS/AI service. Capture SIP traces, media assertions, exact configuration differences and adapter-specific changes. A missing second qualifying core or an unsupported mandatory scenario leaves the portability gate open. Hand-written SIP routing can be used for a simulation report.

**Evidence boundaries.** Generic SIP/Asterisk-only tests prove media/feature behavior, not ISC/iFC interoperability. IMS core tests prove only the stated lab profile; they do not prove handset VoLTE/VoNR, IMS AKA, charging, roaming, emergency or carrier MRF interoperability unless separately exercised. A second independently implemented media-control provider is useful to demonstrate MRF portability; do not claim that property from two IMS cores sharing the same Asterisk adapter. Record standards release and optional deviations in the compatibility matrix.

**Hold the other variables fixed.** Record the signaling engine, conference/MRF provider and audio transport for both runs. Keep them fixed with the AS and voice artifacts and the common fixture. A replay with a shared Asterisk mixer can satisfy the IMS-core gate when real ISC scenarios pass on both cores. A signaling-engine, media-provider or audio-transport swap needs its own controlled replay. Keep the fixture and artifact digests and the per-direction network trace with the result.

## Scenario — independently verify declared AS compatibility

- **Source.** Developer or network integrator.
- **Stimulus.** Run the versioned compatibility kit against a declared AS role and media/AI capability profile.
- **Environment.** Pinned standards and fixtures; independent SIPp/raw-wire probes for standalone stateless proxy/ISC simulation, native media probes, real IMS core for integration, operator-specific security/charging/capacity profile where applicable. No mandatory TITAN, LiveKit or IMS CONF.
- **Response.** Record normative clause/version, applicability and test-purpose IDs where verified; report pass, fail, open, missing, blocked or reasoned N/A with independently observed evidence and build provenance. Distinguish restricted UDP/PCMU lab from full or carrier profile: a restricted verdict lists every known deviation with its clause and issue, and the same deviation blocks the full and the operator profile.
- **Measure.** 100% of applicable mandatory cases pass before claiming the stated profile. A restricted verdict tolerates only the listed deviations, with exactly the observed behavior. Missing mandatory evidence or an unverified profile blocks a pass; an open result never passes. Optional unsupported capabilities explicitly declared; synthetic simulated ISC is not real-core qualification. Test failure and mislabeled evidence are rejected by the grader. Same catalog and existing Test SDK/CLI are reused, with no second runner.

This derived compatibility kit is not formal ETSI certification. See [Robotelos #620](https://github.com/robotelos/robotelos/issues/620), [#621](https://github.com/robotelos/robotelos/issues/621), [#622](https://github.com/robotelos/robotelos/issues/622), [#623](https://github.com/robotelos/robotelos/issues/623) and [design PR #624](https://github.com/robotelos/robotelos/pull/624).

## Distributed participation evidence

Run the same applicable controller ownership, restart, permission expiry, stale-event and ambiguous-effect cases from QR-030 and QR-032 against each declared media-provider profile. Record actual event source, provider fencing or safe resource-isolation mechanism, observed audio and durable receipts. Standalone AS protocol compatibility, real IMS interoperability, media-provider compatibility and distributed-controller recovery are separate verdicts. A successful single-process test cannot establish replica safety.

**Applies to.** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]], [[FR-114-join-and-leave-with-native-telephony-media]], [[CON-007-native-ims-does-not-require-a-vendor-ai-platform]], [[CON-008-native-telephony-does-not-require-webrtc]].

This is a proposed measurable minimum portability gate, not a claim that either lab is already passing.

Source and implementation: [Robotelos epic #449](https://github.com/robotelos/robotelos/issues/449).
