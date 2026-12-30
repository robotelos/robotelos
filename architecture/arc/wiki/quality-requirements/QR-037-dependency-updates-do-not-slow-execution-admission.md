---
id: QR-037
type: quality-requirement
title: "Uninterrupted agent operation during deployments"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient, reliable]
priority: should
testable: false
---

# Uninterrupted agent operation during deployments

**Quality goal / stakeholder benefit.** Customers should not notice that an administrator is publishing or updating agents while they are chatting, making calls or waiting for durable work to finish.

**Q42 dimensions.** Efficient, Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Tenant administrator and customers using the agent.
- **Stimulus.** A shared provider change causes candidate compilation and rollout work while existing text and voice workloads continue, and new work is admitted.
- **Environment.** Representative shared runtime pools with separate control and data planes. Compare otherwise identical workloads with and without a proposed 1,000 agent/environment candidate fan-out, using the same stable revision, cohort, external-provider conditions and comparable warm-up. Include a control-plane outage and recovery within the configured security and staleness policy.
- **Response.** Existing eligible work continues without infrastructure restarts or dependency changes. New work uses locally available authorized configuration, without a synchronous control-plane call. Deployment management does not materially degrade interaction latency or availability.
- **Measure (acceptance targets).**
  - 0 eligible existing executions interrupted solely by candidate compilation or configuration-only rollout; 0 serving process restarts required for that change.
  - 0 synchronous control-plane requests required for admission of eligible already-distributed revisions. Existing fleet staleness and revocation policy still applies. Measure normal operation and the disconnected period separately.
  - Proposed comparison: p95 execution-admission and first-audio latency with and without fan-out; an illustrative ceiling is <5% additional latency for each, pending baseline, workload definition and owner confirmation.

**Applies to.** [[FR-119-generate-candidates-after-dependency-changes]], [[FR-120-roll-out-effective-agent-revisions]].
**Related quality scenarios.** [[QR-006-control-api-stays-responsive-under-load]], [[QR-010-voice-turns-answer-quickly]], [[QR-016-fleet-sync-survives-network-and-pod-faults]], [[QR-019-a-rollout-needs-no-redeployment]].
**Tensions.** Resource limits and bounded reconciliation may slow background candidate generation; offline security expiry can intentionally stop further use.

> [!note] This requirement protects serving performance and continuity; time needed to generate candidates is measured separately in [[QR-039-scalable-dependency-updates]]. Absolute voice gates in [[QR-010-voice-turns-answer-quickly]] still apply. The 1,000 pairs and 5% are proposed benchmark inputs, not verified or approved SLOs. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
