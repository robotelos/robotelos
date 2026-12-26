---
id: QR-024
type: quality-requirement
title: "Reliable propagation of dependency changes"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, operable]
priority: must
testable: true
---

# Reliable propagation of dependency changes

**Quality goal / stakeholder benefit.** An administrator can update a shared resource once and trust that every affected agent is identified and receives the intended update proposal or candidate, even if the control plane fails halfway through.

**Q42 dimensions.** Reliable, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Tenant administrator and dependency worker.
- **Stimulus.** An administrator changes a connection used by 50 agents. The worker commits candidates for 23 agents and crashes. Duplicate or reordered notifications arrive after restart.
- **Environment.** Several control-plane replicas, multiple tenants and environments, with some dependencies pinned or shadowed by environment-specific bindings. The database and worker eventually recover.
- **Response.** Without manual repair, Robotelos continues processing the remaining eligible agents, reconciles the latest authorized desired state and does not create duplicates for agents already processed. Explicitly pinned consumers receive an available-update indication rather than an unauthorized pin change. Unrelated or shadowed configurations remain unchanged. No serving revision changes just because a candidate is created.
- **Measure (acceptance targets).**
  - All expected affected agent/environment pairs in the fault-test fixture reach their correct terminal preparation outcome (candidate, proposal, fixed pin or explicitly blocked) within the configured test timeout after faults are removed and inputs stop changing. Zero missing pairs.
  - 0 unrelated agent/environment pairs incorrectly updated; 0 unauthorized changes to fixed dependency pins.
  - 0 duplicate effective revisions for identical canonical configurations within the same agent/environment, even if processing is retried.
  - The fault test completes without manual intervention after transient faults are removed. A test timeout is not a production convergence SLO. A time budget for large changes is a separate proposed requirement, [[QR-039-scalable-dependency-updates]].

**Applies to.** [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-119-generate-candidates-after-dependency-changes]].
**Related quality scenarios.** [[QR-016-fleet-sync-survives-network-and-pod-faults]], [[QR-003-tenant-isolation]].
**Tensions.** None identified.

> [!note] The 50/23 example is an illustrative test fixture. Delivery may be asynchronous; duplicate processing attempts are acceptable, duplicate logical revisions are not. This requirement concerns control-plane impact and candidate creation, not fleet delivery or automatic production activation. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
