---
id: QR-041
type: quality-requirement
title: "Responsive conversations during concurrent background work"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[QR-010-voice-turns-answer-quickly]]"]
tags: [quality-requirement]
dimensions: ["efficient","usable"]
priority: must
testable: false
---

# Responsive conversations during concurrent background work

**Quality goal / stakeholder benefit.** People can continue interacting while other goals run.

**Q42 dimensions.** efficient, usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** User, authorized operator or fault/adversarial test harness.
- **Stimulus.** User sends an unrelated message while multiple goals execute or wait; voice interruption occurs.
- **Environment.** Concurrent goals, two clients, normal and saturated load.
- **Response.** Short interaction path remains responsive and targets the correct work; background work does not hold a conversation-wide execution lock.
- **Measure (proposed).** Compare p50/p95/p99 interaction and first-audio latency with idle baseline; zero wrong-target controls in the fixture. Set numerical latency budget after measurement.

**Applies to.** [[FR-128-manage-independent-activities-while-conversing]], [[FR-135-continue-personal-work-across-modalities-and-channels]].
**Related quality scenarios.** [[QR-010-voice-turns-answer-quickly]].
**Tensions.** Reliability and personalization must respect authorization, resource limits and retention.

> [!note] Draft quality scenario; proposed criteria are not measured results or approved SLOs. Reference fixtures and performance budgets require review.
