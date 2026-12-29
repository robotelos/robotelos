---
id: SRC-010
type: source
title: "Vendor-neutral IMS assistant (issue 449)"
status: ingested
created: 2026-12-12
updated: 2026-12-15
tags: [source]
source-type: ticket
origin: https://github.com/robotelos/robotelos/issues/449
captured: 2026-12-12
sha256: n/a
ingested-pages: ["[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]","[[FR-113-authorize-and-bind-a-personal-agent]]","[[FR-114-join-and-leave-with-native-telephony-media]]","[[FR-115-continue-authorized-work-after-the-call]]","[[QR-030-ai-failure-does-not-end-the-human-call]]","[[QR-031-ims-integration-adds-bounded-latency]]","[[QR-032-call-audio-and-private-agent-data-remain-authorized]]","[[QR-033-the-same-ai-as-interoperates-with-two-ims-cores]]","[[CON-007-native-ims-does-not-require-a-vendor-ai-platform]]","[[CON-008-native-telephony-does-not-require-webrtc]]","[[SOL-014-standards-based-ims-assistant-with-external-media]]","[[FR-007-talk-to-agents-by-voice]]","[[CTX-001-robotelos-platform-scope]]","[[FR-116-integrate-the-ai-service-into-an-ims-network]]","[[QR-034-telephony-remains-available-under-ai-overload-and-drain]]"]
---

# Vendor-neutral IMS assistant (issue 449)

[Robotelos implementation epic #449](https://github.com/robotelos/robotelos/issues/449) captures the requested native, vendor-independent personal assistant integration and proposed implementation/test strategy.

## Decisions while grilling
- The owner requested vendor independence and an implementation issue plus ARC PR for the personal assistant joining an existing call. A Go AI IMS AS, external media reuse and no mandatory WebRTC/LiveKit server are the proposed solution strategy.
- Proposed rather than confirmed: exact activation mechanism, signaling B2BUA vs focus control, numeric latency budgets, MRF protocol and recovery envelope. Existing voice/tenant/engine invariants remain in force.

## Closing round
Review in this PR: the owner requested clearer quality goals. Separate AI-only failures from infrastructure faults, ordinary call setup from assistant join and speech latency, activation authorization from media revocation and shared-audience disclosure, and IMS portability from MRF and mobile-network conformance. Proposed numerical thresholds, sample counts and supported topology still need confirmation; no new accepted ADR or implementation claim. The source is an external GitHub issue, not a local captured file; no local-file hash.

Review refinement: distinguish user-visible join/dismiss, authorization, media, durable continuation and operator service integration. Added a proposed overload/drain quality scenario; the exact capacity and production limits remain operator decisions. Strategy now maps the requirements to concrete components and proof stages. No owner approval of new numerical limits or architecture alternatives is implied.

Follow-up review: the owner asked for additional standards-based implementation findings and public Java research references without a dependency on a proprietary TAS. Clarified logical call continuity versus SIP dialog replacement, operator profiles, conference conversion, call-leg/state ownership, overload protection and reference-only library evaluation. This does not select an untested conference or recovery profile.

## Topology and SIP library decision (2026-12-15)

The owner decided two points in conversation: an external mixer is the first topology, and sipgo is the SIP library. The owner also approved updating [[SOL-014-standards-based-ims-assistant-with-external-media]]. Recorded in [ADR 0048](https://github.com/robotelos/robotelos/blob/main/docs/adr/0048-ims-assistant-participation-and-call-control.md) and [ADR 0051](https://github.com/robotelos/robotelos/blob/main/docs/adr/0051-sipgo-as-the-sip-library.md). This replaces "signaling B2BUA vs focus control" in the list of proposed points above. The other points of ADR 0048 were accepted with the document and were not reviewed one by one. The operator profile and the recovery envelope stay open.
