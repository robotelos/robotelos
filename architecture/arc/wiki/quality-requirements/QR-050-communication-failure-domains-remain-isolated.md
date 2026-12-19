---
id: QR-050
type: quality-requirement
title: "Communication failure domains remain isolated"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-030-ai-failure-does-not-end-the-human-call]]","[[QR-034-telephony-remains-available-under-ai-overload-and-drain]]"]
tags: [quality-requirement]
dimensions: [reliable]
priority: must
testable: false
---

# Communication failure domains remain isolated

**Q42 dimensions.** reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator, customer and independent test harness.
- **Stimulus.** Fail AI, speech provider, data plane, access, media worker or external service; saturate one tenant; drain and roll back.
- **Environment.** Declared multi-replica/AZ profile with independent operator routing, active sessions, baseline load and fault injection.
- **Response.** Keep ordinary IMS routing independent of AI. Close unauthorized access, route to operator-owned fallback where configured, reconcile accepted work; reconnect when media cannot survive.
- **Measure (proposed).** Zero unintended release of otherwise healthy human calls during AI-only faults; no accepted work loss or duplicated effect; verify operator fallback during complete AI outage. Report call survival, availability, error budget, recovery time and audio outage per failure domain. Agree numerical access/media/AI SLOs before qualification.

**Applies to.** [[FR-142-provide-programmable-multimedia-communication]], [[FR-144-invite-participants-and-negotiate-media]], [[FR-145-transfer-to-external-human-services]], [[FR-146-preserve-authorized-context-across-communication-links]].
**Tensions.** [[QR-030-ai-failure-does-not-end-the-human-call]], [[QR-034-telephony-remains-available-under-ai-overload-and-drain]].

> [!note] Profile-specific budgets and baselines require review before a carrier claim.
