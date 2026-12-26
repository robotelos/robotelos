---
id: GOAL-016
type: goal
title: "Reusable capabilities and open integrations"
status: draft
created: 2026-12-15
updated: 2026-12-15
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]","[[STK-006-integrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Engineering hours from receiving a documented reference integration contract to passing its conformance tests"
baseline:
target:
horizon:
---

# Reusable capabilities and open integrations

## Objective

- **Purpose.** Developers can integrate independently built skills, tools, channels and providers through documented contracts with predictable authorization and failure behavior.
- **Advantage.** Teams reuse existing integrations and domain capabilities rather than building platform-specific versions for each agent.
- **Metric.** Engineering hours from receiving a documented reference integration contract to passing its conformance tests.

**Example.** An integrator exposes a calendar capability once, and several agents can discover and use it within their own permissions.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-003-agent-builder]], [[STK-006-integrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define the reference integration, developer experience assumptions and conformance checks. GOAL-019 addresses coordination between agents, not merely integration of capabilities. Baseline, target and horizon remain open.
