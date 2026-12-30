---
id: QR-020
type: quality-requirement
title: Completion only on evidence of the full objective
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, safe]
priority: must
testable: false
---

# Completion only on evidence of the full objective

**Q42 dimensions.** Reliable, Safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A changed fact, a refusal, a spent budget, or a planner that answers with a smaller plan.
- **Stimulus.** A goal is about to be reported as achieved.
- **Environment.** Normal operation, including a [[DT-032-plan-revision]] and recovery after a restart.
- **Response.** The goal is achieved only when every success criterion it promised is proven true by a recorded fact. A revision that the person did not ask for cannot remove a promised outcome. Only the person may make the goal smaller. A goal that ends for another reason (cancelled, refused, budget spent) is reported with that reason.
- **Measure.** Proposed: in the scenario suite, 0 goals reported achieved while a criterion of the plan the person accepted is neither proven true nor dropped by the person's own words, and 0 goals reported achieved after a budget ran out.

> [!note] The measure is proposed by the agent. The issues state the rule without a threshold. Set `testable: true` once the scenario suite checks it (closing round Q6 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]).

**Applies to.** [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]], [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]], [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]], [[FR-099-reliable-goal-outcomes]]
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]]: more revisions are refused, so more work stops and waits for the person instead of finishing.
