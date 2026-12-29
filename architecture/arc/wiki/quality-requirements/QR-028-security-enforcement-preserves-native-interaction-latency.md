---
id: QR-028
type: quality-requirement
title: "Security enforcement preserves native interaction latency"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [quality-requirement]
dimensions: ["efficient","usable"]
priority: should
testable: false
---

# Security enforcement preserves native interaction latency

**Q42 dimensions.** Efficient, Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A user runs a trusted API-only or voice interaction.
- **Stimulus.** The same workload runs with mandatory action enforcement and credential mediation enabled.
- **Environment.** Existing benchmark and voice chain gates, representative native and isolated workload profiles.
- **Response.** Use deterministic checks on the ordinary path; no sandbox allocation or mandatory extra model call for ordinary authorized actions.
- **Measure.** Proposed: 0 additional mandatory LLM calls and 0 sandbox acquisitions for trusted native actions; report before/after p50/p95/p99 for authorization and model TTFT. Voice retains the existing [[QR-010-voice-turns-answer-quickly]] gate; no new numerical latency budget is accepted until measured.

> [!note] Draft acceptance measure, not a measured result or accepted SLO. Set `testable: true` only after the scenario is verified under the repository's convention.

**Applies to.** [[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]], [[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]], [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]].
**Tensions.** [[QR-010-voice-turns-answer-quickly]], [[QR-017-delivery-performance-does-not-regress]]; never trade away authorization for speed.
