---
id: GOAL-019
type: goal
title: "Accountable collaboration between specialized agents"
status: draft
created: 2026-12-15
updated: 2026-12-15
sources: ["[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]"]
related: ["[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-016-an-open-ecosystem-of-reusable-agent-capabilities]]","[[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]]","[[QR-004-the-model-cannot-grant-authority]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]","[[STK-006-integrator]]","[[STK-002-customer-or-represented-party]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference multi-agent collaboration scenarios achieving the expected authorized outcome with traceable delegation and recovery"
baseline:
target:
horizon:
---

# Accountable collaboration between specialized agents

## Objective

- **Purpose.** Agents can delegate work to specialized agents and combine their results without losing the parent objective, authority, progress or responsibility for the outcome.
- **Advantage.** Organizations reuse specialized expertise and compose complex services without tightly coupling their implementations.
- **Metric.** Percentage of reference multi-agent collaboration scenarios achieving the expected authorized outcome with traceable delegation and recovery.

**Example.** A travel assistant delegates transport and accommodation research to specialist agents, checks their results against the budget, and asks for approval before any purchase. A failed child task can be recovered without losing the parent goal.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-003-agent-builder]], [[STK-006-integrator]], [[STK-002-customer-or-represented-party]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define delegation contracts, authority attenuation, cancellation, failure and evidence semantics. Existing FR-018 supports bounded delegation but is not evidence that every collaboration scenario is implemented. Baseline, target and horizon remain open.
