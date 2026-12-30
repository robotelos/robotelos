---
id: RS-006
type: runtime-scenario
title: Revise the same goal after a refusal
status: draft
created: 2026-12-09
updated: 2026-12-29
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[STK-002-customer-or-represented-party]]", to: "[[BB-015-gateway-role]]", message: "ask for a table for two at 19:00"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-016-engine-role]]", message: "queue the request as a run"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "create the goal from the admitted plan"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-017-execution-providers]]", message: "reserve the table"}
  - {from: "[[BB-017-execution-providers]]", to: "[[EIF-006-capability-provider]]", message: "reserve the table at 19:00"}
  - {from: "[[EIF-006-capability-provider]]", to: "[[BB-017-execution-providers]]", message: "refused, with evidence that nothing was booked"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-020-behavior-tree]]", message: "evaluate the tree: no other branch is left, failure"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-015-gateway-role]]", message: "report the stop and its reason"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-016-engine-role]]", message: "pause the run as revisable"}
  - {from: "[[STK-002-customer-or-represented-party]]", to: "[[BB-015-gateway-role]]", message: "then try 20:00"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-016-engine-role]]", message: "record the change for the stopped work of this person and resume the run"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-019-task-planner]]", message: "ask for a revision: nothing done, 19:00 refused, change is 20:00"}
  - {from: "[[BB-019-task-planner]]", to: "[[BB-019-task-planner]]", message: "check that the answer does not repeat the refused step"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "revise the criteria of the same goal"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-017-execution-providers]]", message: "reserve the table at 20:00"}
  - {from: "[[BB-017-execution-providers]]", to: "[[EIF-006-capability-provider]]", message: "reserve the table at 20:00"}
  - {from: "[[EIF-006-capability-provider]]", to: "[[BB-017-execution-providers]]", message: "confirmed"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "achieve the goal"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-015-gateway-role]]", message: "report the achieved goal"}
  - {from: "[[BB-015-gateway-role]]", to: "[[STK-002-customer-or-represented-party]]", message: "the table is booked for 20:00"}
realizes: ["[[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]"]
state: target
superseded-by:
---

# Revise the same goal after a refusal

> follows [[arc42]] (section 6)

## Notes

Trigger: a refusal with evidence and no alternative in the plan. The state was set to `target` because step 11 needed an owner decision ([[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]).

Before robotelos#293 the run paused and could not be changed, and "then try 20:00" started a second goal. Today the starter's answer changes the stopped goal.

Error cases: a revision that proposes 19:00 again is repaired and then refused ([[QR-022-no-progress-detection-for-plan-revisions]]). Work that stopped with an [[DT-030-unknown-outcome]] is not resumed. The person can always cancel the stopped work ([[FR-100-cancel-work-that-stopped]]).
