---
id: QR-052
type: quality-requirement
title: "Communication profiles are portable and independently qualified"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-033-the-same-ai-as-interoperates-with-two-ims-cores]]","[[GOAL-013-infrastructure-and-provider-independence]]"]
tags: [quality-requirement]
dimensions: [flexible, suitable]
priority: must
testable: true
---

# Communication profiles are portable and independently qualified

**Q42 dimensions.** flexible, suitable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator, customer and independent test harness.
- **Stimulus.** Run the same applicable public API catalog on an alternative compatible access/media provider and independent endpoint implementation.
- **Environment.** Pinned versions, actual SIP/IMS and browser endpoints, declared mandatory and optional capabilities, independent media and external handover evidence.
- **Response.** Use the same agent definition and domain API, vary configuration and adapters only. Report failed, missing, blocked and unsupported cases distinctly.
- **Measure (proposed).** 100% mandatory cases pass on every claimed profile. Demonstrate a non-LiveKit path for each independence claim and no mandatory number for web. Record digests, actual signaling and independent media observations. Retain the separate two-core IMS gate; no second core is inferred from two clients or media backends.

**Applies to.** [[FR-142-provide-programmable-multimedia-communication]], [[FR-143-enable-numberless-web-and-app-access]], [[FR-144-invite-participants-and-negotiate-media]], [[FR-147-expose-communication-capabilities-through-public-apis]].
**Tensions.** [[QR-033-the-same-ai-as-interoperates-with-two-ims-cores]], [[GOAL-013-infrastructure-and-provider-independence]].

> [!note] Profile-specific budgets and baselines require review before a carrier claim.
