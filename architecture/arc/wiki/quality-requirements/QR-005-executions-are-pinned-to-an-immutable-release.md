---
id: QR-005
type: quality-requirement
title: Executions are pinned to an immutable release
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, operable]
priority: must
testable: false
---

# Executions are pinned to an immutable release

**Q42 dimensions.** Reliable, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A tenant administrator rolls out or rolls back an agent release.
- **Stimulus.** Runs admitted under the earlier release are still in flight.
- **Environment.** Staged rollout.
- **Response.** Those runs keep their pinned definition, policy, environment and bindings; rollback changes only future admission.
- **Measure.** Proposed: 0 in-flight runs change release during rollout tests.

> [!note] The measure is a draft, proposed by the agent and kept as such by the core maintainer ([[raw/sources/SRC-001-robotelos-prd-2026-12-02]], closing round Q3); set `testable: true` once a test suite checks it. The PRD states the rule without a threshold.

**Applies to.** [[FR-001-manage-agents-and-releases-declaratively]], [[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]]
**Tensions.** None known.
