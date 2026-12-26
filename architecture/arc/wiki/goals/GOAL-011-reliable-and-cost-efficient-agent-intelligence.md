---
id: GOAL-011
type: goal
title: "High-quality agent outcomes with efficient model reasoning"
status: draft
created: 2026-12-15
updated: 2026-12-15
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[GOAL-007-planner-quality-proven-with-small-models]]","[[SOL-005-trusted-code-decides-the-model-only-proposes]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]","[[STK-005-operator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Total model inference cost across all attempts divided by the number of verified achieved goals on a fixed benchmark meeting the protected quality floor"
baseline:
target:
horizon:
---

# High-quality agent outcomes with efficient model reasoning

## Objective

- **Purpose.** Agents maintain outcome quality and adaptability while avoiding unnecessary model decisions when software can make them reliably.
- **Advantage.** Builders can choose suitable models and strategies, and operators reduce inference cost and avoidable latency.
- **Metric.** Total model inference cost across all attempts divided by the number of verified achieved goals on a fixed benchmark meeting the protected quality floor.

**Example.** A booking agent uses a model to interpret a request, but checks dates, allowed actions and task dependencies in software. Compare it with a model-driven loop on the same goals.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-003-agent-builder]], [[STK-005-operator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define the quality floor, model prices and failure accounting. Report calls, tokens and latency alongside cost. GOAL-007 protects the existing small-model benchmark; GOAL-015 measures infrastructure rather than inference cost. Baseline, target and horizon remain open.
