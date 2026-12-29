---
id: GOAL-007
type: goal
title: "Reliable planning with resource-efficient AI models"
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]","[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[GOAL-011-reliable-and-cost-efficient-agent-intelligence]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "small-model benchmark protocol results"
baseline: "baseline per ADR 0028"
target: "no regression on any protected slice"
horizon: "before the goal_task and react strategies are compared"
---

# Reliable planning with resource-efficient AI models

## Objective

- **Purpose.** Agent builders can use smaller models without sacrificing the protected quality of goal planning.
- **Advantage.** Teams have more model choices and can lower inference cost without introducing undetected planning regressions.
- **Metric.** small-model benchmark protocol results.

**Example.** A new planner is tested with a small model on the same dinner and changed-fact scenarios. It must not regress any protected benchmark slice.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-003-agent-builder]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Keep the benchmark and comparison horizon from ADR 0028. GOAL-011 measures the broader economics of model reasoning; GOAL-017 covers evaluation of customer-defined agents. Existing target and horizon retained from the owner-confirmed 2026-12-08 baseline.
