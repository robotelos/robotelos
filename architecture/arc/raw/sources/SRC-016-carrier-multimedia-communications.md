---
id: SRC-016
type: source
title: "Carrier multimedia communications and numberless access (owner direction)"
status: ingested
created: 2026-12-17
updated: 2026-12-17
tags: [source]
source-type: transcript
origin: "Owner discussion, 2026-12-17; https://github.com/robotelos/robotelos/pull/697"
captured: 2026-12-17
sha256: n/a
ingested-pages: ["[[GOAL-023-programmable-carrier-multimedia-access]]","[[GOAL-024-reliable-external-human-handover]]","[[FR-142-provide-programmable-multimedia-communication]]","[[FR-143-enable-numberless-web-and-app-access]]","[[FR-144-invite-participants-and-negotiate-media]]","[[FR-145-transfer-to-external-human-services]]","[[FR-146-preserve-authorized-context-across-communication-links]]","[[FR-147-expose-communication-capabilities-through-public-apis]]","[[QR-048-numberless-access-and-identity-reuse-remain-isolated]]","[[QR-049-handover-is-confirmed-and-recoverable]]","[[QR-050-communication-failure-domains-remain-isolated]]","[[QR-051-multimedia-meets-profile-quality-and-capacity-budgets]]","[[QR-052-communication-profiles-are-portable-and-independently-qualified]]","[[CON-012-no-internal-contact-center-or-general-media-platform]]","[[SOL-018-carrier-multimedia-communication-and-external-handover]]","[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]","[[GOAL-013-infrastructure-and-provider-independence]]","[[CTX-001-robotelos-platform-scope]]"]
---

# Carrier multimedia communications and numberless access (owner direction)

Owner requests a carrier-grade alternative to compulsory third-party real-time communications platforms: phone/web/app AI services, multimedia and human handover, no personal number requirement for web users, no internally built CCaaS. [Product proposal #697](https://github.com/robotelos/robotelos/pull/697).

## Decisions while grilling

- Native IMS remains independent of WebRTC; allow direct application WebRTC, qualified operator WebRTC IMS access or a gateway SIP leg. No mandatory operator topology.
- Identity, consent, media/session and conversation lifetimes stay separate. Pooled SIP identities are not personal identity; safe reassignment requires settlement.
- Reuse existing carrier media resources and external CCaaS. Do not build IMS, full SFU/MRF or contact center. Preserve the existing native audio epic and broader agent vision.
- Standards references: [TS 23.228 Annex U](https://www.etsi.org/deliver/etsi_ts/123200_123299/123228/16.05.00_60/ts_123228v160500p.pdf), [TS 33.203 Annex X](https://www.etsi.org/deliver/etsi_ts/133200_133299/133203/18.00.00_60/ts_133203v180000p.pdf), [TS 26.114 Annex S](https://www.etsi.org/deliver/etsi_ts/126100_126199/126114/17.08.00_60/ts_126114v170800p.pdf), [Sprinklr VoiceConnect](https://www.sprinklr.com/help/articles/introduction-to-sprinklr-voiceconnect/sprinklr-voiceconnect-overview/6895d17ee57667741d6c6587). Standards define options, not verified production availability.

## Closing round

Owner requested this direction and documentation. Proposed priority, release order, SLO thresholds, operator access/identity profiles, actual MRF capabilities and external CCaaS API are open for review. No new accepted ADR, operator deployment claim or commitment to particular capacity. Formal closing interview remains outstanding.
