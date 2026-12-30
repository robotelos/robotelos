---
id: QR-051
type: quality-requirement
title: "Multimedia meets profile quality and capacity budgets"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-031-ims-integration-adds-bounded-latency]]","[[QR-034-telephony-remains-available-under-ai-overload-and-drain]]","[[QR-047-personalization-does-not-multiply-deployments]]"]
tags: [quality-requirement]
dimensions: [efficient, usable, reliable]
priority: must
testable: false
---

# Multimedia meets profile quality and capacity budgets

**Q42 dimensions.** efficient, usable, reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator, customer and independent test harness.
- **Stimulus.** Increase sessions, participants and tracks; introduce jitter/loss, NAT changes and overload.
- **Environment.** Pinned codecs, provider versions, geographic/network profile, hardware, real browser/phone endpoints and measured baseline.
- **Response.** Keep media processing bounded and separate from durable store; apply admission, backpressure and negotiated degradation.
- **Measure (proposed).** Report setup, first audible response, barge-in, handover, audio loss/jitter/gaps, video startup/freeze, throughput, active/idle CPU/memory and cost per session-minute with p50/p95/p99 and failures. Reuse existing proposed IMS setup budget of <= 50 ms incremental p95; agree other profile thresholds before claiming qualification.

**Applies to.** [[FR-142-provide-programmable-multimedia-communication]], [[FR-144-invite-participants-and-negotiate-media]], [[FR-147-expose-communication-capabilities-through-public-apis]].
**Tensions.** [[QR-031-ims-integration-adds-bounded-latency]], [[QR-034-telephony-remains-available-under-ai-overload-and-drain]], [[QR-047-personalization-does-not-multiply-deployments]].

> [!note] Profile-specific budgets and baselines require review before a carrier claim.
