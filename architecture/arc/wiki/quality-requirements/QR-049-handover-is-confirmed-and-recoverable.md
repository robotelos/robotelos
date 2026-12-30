---
id: QR-049
type: quality-requirement
title: "Handover is confirmed and recoverable"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-030-ai-failure-does-not-end-the-human-call]]","[[QR-001-accepted-work-survives-restarts-and-lost-clients]]"]
tags: [quality-requirement]
dimensions: [reliable, secure]
priority: must
testable: true
---

# Handover is confirmed and recoverable

**Q42 dimensions.** reliable, secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator, customer and independent test harness.
- **Stimulus.** Lose transfer reply, duplicate events, restart a controller, or fail the destination.
- **Environment.** Qualified hotline/CCaaS profile with independent media and provider observations.
- **Response.** Persist one intent, reconcile actual external interaction, preserve eligible customer connection until warm-transfer confirmation, use bounded policy fallback.
- **Measure (proposed).** Zero duplicate transfers, false confirmations, unauthorized context disclosure or unintended human release due to AI/controller-only fault. Observe exact final or pending state; measure connection/confirmation and failure-to-fallback latency against agreed provider-specific budget.

**Applies to.** [[FR-145-transfer-to-external-human-services]], [[FR-146-preserve-authorized-context-across-communication-links]].
**Tensions.** [[QR-030-ai-failure-does-not-end-the-human-call]], [[QR-001-accepted-work-survives-restarts-and-lost-clients]].

> [!note] Profile-specific budgets and baselines require review before a carrier claim.
