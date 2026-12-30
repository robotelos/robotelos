---
id: GOAL-017
type: goal
title: "Continuous evaluation and improvement of customer-defined agents"
status: draft
created: 2026-12-15
updated: 2026-12-27
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-011-keep-the-platform-verifiably-correct]]","[[GOAL-007-planner-quality-proven-with-small-models]]","[[SOL-011-architecture-rules-enforced-by-tests-and-gates]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]","[[STK-004-tenant-administrator]]","[[STK-005-operator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of in-scope customer-defined agent releases promoted after passing the required versioned behavioral evaluation suite"
baseline:
target:
horizon:
---

# Continuous evaluation and improvement of customer-defined agents

## Objective

- **Purpose.** Teams can evaluate their own agents before deploying changes to models, instructions, skills or orchestration, using reproducible behavioral scenarios and release evidence.
- **Advantage.** Builders detect regressions and administrators can promote versions with evidence that the agent still meets its requirements.
- **Metric.** Percentage of in-scope customer-defined agent releases promoted after passing the required versioned behavioral evaluation suite.

**Example.** Before changing a service agent's model, a team reruns representative billing, safety and handover scenarios and blocks promotion if required outcomes regress.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-003-agent-builder]], [[STK-004-tenant-administrator]], [[STK-005-operator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define the evaluation and promotion policy, suite and denominator. Platform CI tests are separate from customer-agent evaluation; FR-011 covers the former. Dedicated customer-agent evaluation requirements still need refinement. Baseline, target and horizon remain open.

## Evidence

The personal assistant journeys are measured in two lanes: a live-model evaluation of usefulness (section 3.57) and baselines of the success measures (section 3.58) of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md). Numerical targets follow once the live lane has a result ([[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Closing round]], Q3).
