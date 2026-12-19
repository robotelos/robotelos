---
id: QR-043
type: quality-requirement
title: "Long-lived assistants remain efficient and portable"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]]"]
tags: [quality-requirement]
dimensions: ["efficient","flexible"]
priority: must
testable: false
---

# Long-lived assistants remain efficient and portable

**Quality goal / stakeholder benefit.** Long-lived logical assistants do not impose unbounded work or dedicated idle compute.

**Q42 dimensions.** efficient, flexible.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** User, authorized operator or fault/adversarial test harness.
- **Stimulus.** Simulate long history, idle population, resume and new work after release upgrade.
- **Environment.** Shared pools and persistent store; increasing history and active workload sizes.
- **Response.** Use bounded context and paginated snapshots/replay, no idle dedicated native execution resource, correct authorized continuity.
- **Measure (proposed).** Zero dedicated compute allocations for idle native assistants in reference fixture; measure context tokens, replay p95, storage, admission latency against defined history sizes; budgets open.

**Applies to.** [[FR-127-discover-and-resume-the-primary-assistant-conversation]], [[FR-132-inspect-and-control-persistent-assistant-memory]], [[FR-134-upgrade-an-assistant-without-losing-identity-or-work]].
**Related quality scenarios.** [[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]].
**Tensions.** Reliability and personalization must respect authorization, resource limits and retention.

> [!note] Draft quality scenario; proposed criteria are not measured results or approved SLOs. Reference fixtures and performance budgets require review.

The shared-definition cardinality and personalization load scenario is specified separately in [[QR-047-personalization-does-not-multiply-deployments]].
