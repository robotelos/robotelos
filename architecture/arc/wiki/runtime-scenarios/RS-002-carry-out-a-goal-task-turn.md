---
id: RS-002
type: runtime-scenario
title: Carry out a goal_task turn
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[STK-002-customer-or-represented-party]]", to: "[[BB-015-gateway-role]]", message: "send a message"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-016-engine-role]]", message: "queue the turn as a run command"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-018-goal-manager]]", message: "update goal state"}
  - {from: "[[BB-018-goal-manager]]", to: "[[BB-019-task-planner]]", message: "plan tasks"}
  - {from: "[[BB-019-task-planner]]", to: "[[BB-020-behavior-tree]]", message: "lower the plan to behavior"}
  - {from: "[[BB-020-behavior-tree]]", to: "[[BB-021-semantic-capability-layer]]", message: "invoke a capability"}
  - {from: "[[BB-021-semantic-capability-layer]]", to: "[[BB-017-execution-providers]]", message: "dispatch the Operation (AUTHORIZED, then DISPATCHING)"}
  - {from: "[[BB-017-execution-providers]]", to: "[[BB-016-engine-role]]", message: "result recorded as a fact"}
  - {from: "[[BB-016-engine-role]]", to: "[[BB-015-gateway-role]]", message: "events for the conversation"}
  - {from: "[[BB-015-gateway-role]]", to: "[[STK-002-customer-or-represented-party]]", message: "reply and progress"}
realizes: ["[[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-029-typed-ports-derivation-and-progressive-disclosure]]"]
state: current
superseded-by:
---

# Carry out a goal_task turn

> follows [[arc42]] (section 6)

## Notes

The engine commits each decision only if epoch, progress version and fact sequence are unchanged.
