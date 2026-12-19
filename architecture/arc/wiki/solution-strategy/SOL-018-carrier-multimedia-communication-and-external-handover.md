---
id: SOL-018
type: solution-strategy
title: "Carrier multimedia communication and external handover"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[SOL-014-standards-based-ims-assistant-with-external-media]]","[[SOL-017-principal-aware-agent-instance-resolution]]","[[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]]"]
tags: [solution-strategy]
drivers: ["[[GOAL-023-programmable-carrier-multimedia-access]]","[[GOAL-024-reliable-external-human-handover]]","[[FR-142-provide-programmable-multimedia-communication]]","[[FR-143-enable-numberless-web-and-app-access]]","[[FR-144-invite-participants-and-negotiate-media]]","[[FR-145-transfer-to-external-human-services]]","[[FR-146-preserve-authorized-context-across-communication-links]]","[[FR-147-expose-communication-capabilities-through-public-apis]]","[[QR-048-numberless-access-and-identity-reuse-remain-isolated]]","[[QR-049-handover-is-confirmed-and-recoverable]]","[[QR-050-communication-failure-domains-remain-isolated]]","[[QR-051-multimedia-meets-profile-quality-and-capacity-budgets]]","[[QR-052-communication-profiles-are-portable-and-independently-qualified]]","[[CON-012-no-internal-contact-center-or-general-media-platform]]"]
decisions: []
state: target
superseded-by:
---

# Carrier multimedia communication and external handover

> follows [[arc42]] (section 4). Proposed target; [product design #697](https://github.com/robotelos/robotelos/pull/697). Existing accepted IMS decisions remain unchanged.

## Strategy

- **Access.** Native IMS follows [[SOL-014-standards-based-ims-assistant-with-external-media]]. For browser/app, support direct WebRTC with web identity and either existing LiveKit or qualified Pion; no IMS registration required. Optional operator WebRTC IMS access uses authorized SIP identities or scoped pools (3GPP TS 23.228 Annex U, TS 24.371, TS 33.203 Annex X); alternatively gateway-owned SIP leg. No personal number required. Prove actual provider support, never infer Annex U compliance from SIP/WSS alone.
- **Identity and durability.** Reuse [[SOL-017-principal-aware-agent-instance-resolution]] and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]]. Distinguish principal, conversation, communication session, participant, call leg, track and connection; transport IDs do not authorize actions. Persist scoped intents/receipts and reconcile observed external state through existing data plane; keep live media affine and off the DB hot path. Pooled identities require fencing, revocation and settlement before reuse.
- **Media.** Extend existing voice/participation contracts only for qualified capabilities. External MRF/conference focus, RTPengine or SFU owns media allocation. TS 24.147 and TS 26.114 Annex S describe IMS conferencing/multistream; qualify audio first, then video, screen and data. Distinguish mixed vs selective tracks. No new full media server. The stateless ISC AS stays stateless; distinct stateful role only after a topology decision.
- **Handover.** Policy-approved SIP/CCaaS adapter requests cold/warm transfer, correlates minimal authorized context and observes outcome. Persist intent before effect, reconcile ambiguity, confirm before releasing AI-owned media as applicable. Sprinklr VoiceConnect is a candidate; messaging Thread Control is not voice control. External provider owns queues/staff.
- **Carrier quality.** Independent operator fallback, fault isolation, scoped leases, overload/drain, regional media and measured profile SLOs. Extend existing E2E SDK with SIPp, qualified test endpoints, browser clients and independent media evidence. Keep current #449 delivery gates; broader profile qualification is incremental.

> [!note] Open decisions
> Actual operator access/MRF APIs, session ownership placement, CCaaS test tenant, initial video/data profile and measured SLOs remain open. No new accepted ADR or implementation claim.
