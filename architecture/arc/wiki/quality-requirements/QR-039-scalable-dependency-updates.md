---
id: QR-039
type: quality-requirement
title: "Scalable dependency updates"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient, operable]
priority: should
testable: false
---

# Scalable dependency updates

**Quality goal / stakeholder benefit.** An operator can change a dependency shared by thousands of agents without waiting indefinitely or overwhelming the control plane.

**Q42 dimensions.** Efficient, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Tenant administrator and control-plane worker.
- **Stimulus.** A tenant administrator updates a widely shared model or MCP binding and requests impact analysis and candidate generation.
- **Environment.** Representative PostgreSQL control plane with concurrent API requests, multiple tenants and 1,000 affected agent/environment pairs as a proposed initial load fixture.
- **Response.** Robotelos completes the eligible update work using bounded resources, reports progress and avoids starvation of unrelated operations and does not enqueue repeated work for an unchanged configuration. It does not confuse candidate creation time with rollout soak, evaluation or approval time.
- **Measure (acceptance targets).**
  - Measure time from committed eligible update to complete impact discovery and a durable preparation outcome for every affected pair (candidate, proposal, pinned or blocked), plus peak worker concurrency, database load and queue depth. Exclude time waiting on human action or external credential readiness; report that waiting separately.
  - Record p95 Control API latency against [[QR-006-control-api-stays-responsive-under-load]] and serving impact against [[QR-037-dependency-updates-do-not-slow-execution-admission]].
  - Propose and confirm a completion-time/resource budget after establishing the baseline; no numeric convergence SLO is asserted.

**Applies to.** [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-119-generate-candidates-after-dependency-changes]], [[FR-125-inspect-and-control-dependency-updates]].
**Related quality scenarios.** [[QR-006-control-api-stays-responsive-under-load]], [[QR-024-dependency-reconciliation-converges-after-faults]], [[QR-037-dependency-updates-do-not-slow-execution-admission]].
**Tensions.** Larger batches can increase contention or reduce fairness; preserving serving latency takes priority.

> [!note] The fixture size is a starting point, not a capacity claim. This measures control-plane throughput, whereas [[QR-024-dependency-reconciliation-converges-after-faults]] measures correctness/recovery and [[QR-037-dependency-updates-do-not-slow-execution-admission]] protects serving workloads. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
