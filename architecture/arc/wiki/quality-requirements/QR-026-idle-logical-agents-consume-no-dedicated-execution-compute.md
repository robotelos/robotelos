---
id: QR-026
type: quality-requirement
title: "Idle logical agents consume no dedicated execution compute"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [quality-requirement]
dimensions: ["efficient","flexible"]
priority: should
testable: false
---

# Idle logical agents consume no dedicated execution compute

**Q42 dimensions.** Efficient, Flexible.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A fleet hosts many independent logical agents.
- **Stimulus.** Agents become idle or wait for external input; a later event resumes work.
- **Environment.** Shared runtime pool with API-only and optional isolated workloads.
- **Response.** Retain durable logical state, reclaim unnecessary dedicated execution resources, and resume through eligible capacity.
- **Measure.** Proposed: 0 per-agent pods or Actors for 1,000 idle API-only agents; a test sandbox configured for idle release has no active dedicated worker allocation after its configured expiry plus documented reconciliation bound. Record CPU, memory, snapshot storage and cold/warm resume p50/p95/p99; numerical latency and cost budgets await baseline.

> [!note] Draft acceptance measure, not a measured result or accepted SLO. Set `testable: true` only after the scenario is verified under the repository's convention.

**Applies to.** [[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]], [[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]].
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]]; warm capacity and resume time trade off against cost.
