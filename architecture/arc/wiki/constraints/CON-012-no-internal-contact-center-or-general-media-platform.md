---
id: CON-012
type: constraint
title: "No internal contact center or general media platform"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[CON-007-native-ims-does-not-require-a-vendor-ai-platform]]","[[CON-008-native-telephony-does-not-require-webrtc]]"]
tags: [constraint]
category: technical
---

# No internal contact center or general media platform

**Constraint.** Robotelos shall not build a full IMS core, general MMTel TAS, MRF, SFU, CCaaS, staff/queue routing system, workforce management, human agent desktop or CRM. Use qualified external network/media and human-service providers. Native telephony shall not require WebRTC or LiveKit. Web access shall not require a customer's own telephone number or SIM.

**Rationale / origin.** Owner direction, 2026-12-17. Preserve provider choice and focus on reliable agent orchestration.

**Impact.** [[FR-142-provide-programmable-multimedia-communication]], [[FR-145-transfer-to-external-human-services]], [[QR-052-communication-profiles-are-portable-and-independently-qualified]]. A scoped signaling/media adapter or minimal direct WebRTC endpoint is in scope. No compulsory commercial provider or new accepted topology decision.
