---
id: DR-022
type: decision-record
title: "Two execution strategies, `goal_task` and `react`: separate and comparable"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0020]
aliases: ["ADR 0020"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[QR-004-the-model-cannot-grant-authority]]"]
amends: []
superseded-by: []
---

# Two execution strategies, `goal_task` and `react`: separate and comparable

> follows [[MADR]]. Mirrors robotelos [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-two-execution-strategies-goal-task-and-react.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Robotelos had one execution path (goal, plan, behavior tree over capabilities). The owner wanted a second one that developers already know, a model loop with tools. Sharing machinery between the two would have made them impossible to compare.

Details: [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-two-execution-strategies-goal-task-and-react.md), section "Context".

## Considered Options

- One universal loop
- Strategy inferred from name or prompt
- One shared provider and policy per binding type
- Two separate strategies chosen by one field

The reasons for and against each are in [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-two-execution-strategies-goal-task-and-react.md).

## Decision Outcome

Agents choose `goal_task` or `react` with one field, and the immutable release pins it. The two strategies share the engine and ledger but no strategy-specific machinery, so they can be compared on the same tasks.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25. Decision O2 of the project owner in the architecture consolidation, together with the owner's answers Q0 to Q13 to the ReAct plan of the same day. The strategy field itself was decided on 2026-11-22 (ADR-MA-003). **Amended in the fix round of 2026-11-25:** owner decision O14 (the connection layer is shared, catalog and policy are not; decision 9) and the architect's decision on the engine's seams (decision 10, review finding M12); open points 2 and 3 are answered.
