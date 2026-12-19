---
id: QR-022
type: quality-requirement
title: No-progress detection for plan revisions
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, efficient]
priority: should
testable: false
---

# No-progress detection for plan revisions

**Q42 dimensions.** Reliable, Efficient.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** The planner model, asked to revise a plan after a step was refused.
- **Stimulus.** The revision proposes the refused step again, with the same capability and the same input.
- **Environment.** A [[DT-032-plan-revision]] of [[DT-031-stopped-work]].
- **Response.** Code detects the repeat by comparing the identity of the steps. No model judges progress. The planner is asked again and told what it repeated. When the repair budget is spent, the revision is refused and the person is told that the change could not be planned.
- **Measure.** 0 requests sent to a provider for a step that repeats a refused one. At most 3 planning calls per revision and 2 revisions per run, then the person is told.

> [!note] The limits 3 and 2 are today's constants in the code (`MaxPlanningCalls`, `MaxPlanRevisions`). Set `testable: true` once the scenario of [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] checks the measure.

**Applies to.** [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]]: a refused revision stops the work and hands it back to the person instead of trying further.
