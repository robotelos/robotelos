---
id: RS-005
type: runtime-scenario
title: Keep the taxi when the restaurant cancels the table
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[STK-002-customer-or-represented-party]]", to: "[[BB-015-gateway-role]]", message: "ask for a table at 19:00 and a taxi there"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-016-engine-role]]", message: "queue the request as a run"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "create the goal from the admitted plan: table confirmed, taxi confirmed"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-017-execution-providers]]", message: "reserve the table"}
  - {from: "[[BB-017-execution-providers]]", to: "[[EIF-006-capability-provider]]", message: "reserve the table at 19:00"}
  - {from: "[[EIF-006-capability-provider]]", to: "[[BB-017-execution-providers]]", message: "confirmed"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-015-gateway-role]]", message: "ask the person to approve the taxi"}
  - {from: "[[EIF-006-capability-provider]]", to: "[[BB-016-engine-role]]", message: "the table is cancelled (changed fact)"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-019-task-planner]]", message: "find the steps the change puts in question: the table took effect, the taxi was never sent"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-019-task-planner]]", message: "ask for a revision: table no longer valid, taxi outcome still pending"}
  - {from: "[[BB-019-task-planner]]", to: "[[BB-019-task-planner]]", message: "check coverage: the answer has the table only, the taxi outcome is missing"}
  - {from: "[[BB-019-task-planner]]", to: "[[BB-019-task-planner]]", message: "second answer: table at 20:00 and a taxi, accepted"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "revise the criteria: both outcomes stay promised"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-017-execution-providers]]", message: "reserve the table at 20:00, then book the taxi after approval"}
  - {from: "[[BB-017-execution-providers]]", to: "[[EIF-006-capability-provider]]", message: "reserve the table, book the taxi"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "achieve the goal: both criteria proven true"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-015-gateway-role]]", message: "report the achieved goal"}
  - {from: "[[BB-015-gateway-role]]", to: "[[STK-002-customer-or-represented-party]]", message: "table at 20:00 and taxi are booked"}
realizes: ["[[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-029-typed-ports-derivation-and-progressive-disclosure]]"]
state: target
superseded-by:
---

# Keep the taxi when the restaurant cancels the table

> follows [[arc42]] (section 6)

## Notes

Trigger: the restaurant takes the table back before the taxi is booked. How the change reaches the engine from outside is not built (step 8, see [[FR-103-decide-how-goals-react-to-the-world-without-a-message]]). Today only tests send it.

The planner's two answers (steps 11 and 12) are model calls inside the [[BB-019-task-planner]]. Code makes the coverage check.

Error cases: if the planner drops the taxi twice, the revision is refused, the person is told that the change could not be planned and the goal is not achieved ([[QR-020-completion-only-on-evidence-of-the-full-objective]]). If the person says "forget the taxi", the taxi is dropped without a check.

Today's behaviour differs at step 11: the smaller plan is accepted and the goal is reported achieved without a taxi.
