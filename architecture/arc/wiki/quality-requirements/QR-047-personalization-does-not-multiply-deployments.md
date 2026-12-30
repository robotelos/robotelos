---
id: QR-047
type: quality-requirement
title: "Personalization does not multiply deployments"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[QR-043-long-lived-assistants-remain-efficient-and-portable]]","[[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]]","[[QR-023-effective-revision-reproducibility]]"]
tags: [quality-requirement]
dimensions: [efficient, flexible]
priority: must
testable: false
---

# Personalization does not multiply deployments

**Q42 dimensions.** Efficient, flexible.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator and load harness.
- **Stimulus.** Increase eligible principal count, concurrent active sessions and preference updates, then promote or roll back the shared definition.
- **Environment.** Same account/environment, shared release cache and runtime pools; report hardware, workload and versions.
- **Response.** Share immutable release data, isolate personal state, allocate active compute on demand; preference-only changes do not create deployable revisions.
- **Measure (proposed).** Zero additional definitions, deployable revisions or dedicated idle workers solely from adding eligible principals or modifying preferences. Measure admission p50/p95/p99, active and idle memory/CPU, shared cache entries, throughput and personalization overhead against a non-personalized baseline; agree performance budgets before release qualification.

**Applies to.** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]], [[FR-138-resolve-typed-personalization-and-conditional-capabilities]], [[FR-141-manage-personal-assistant-preferences]].
**Tensions.** Shared caches may contain only appropriately scoped immutable data.

> [!note] No capacity or latency claim until measured. [#648](https://github.com/robotelos/robotelos/issues/648).
