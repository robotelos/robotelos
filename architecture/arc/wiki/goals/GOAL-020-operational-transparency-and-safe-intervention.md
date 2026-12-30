---
id: GOAL-020
type: goal
title: "Operational transparency and safe intervention"
status: draft
created: 2026-12-15
updated: 2026-12-15
sources: ["[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]"]
related: ["[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]","[[FR-009-work-and-inspect-in-the-web-console]]","[[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]]","[[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]]","[[FR-066-add-operational-dashboards-using-existing-telemetry-and-exec]]","[[FR-100-cancel-work-that-stopped]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-005-operator]]","[[STK-003-agent-builder]]","[[STK-004-tenant-administrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference incident scenarios in which an authorized operator diagnoses the cause and completes the expected safe intervention using supported interfaces"
baseline:
target:
horizon:
---

# Operational transparency and safe intervention

## Objective

- **Purpose.** Authorized operators can understand agent progress, blocking conditions, release versions, costs, decisions and external outcomes, then intervene safely without direct database edits or exposure of secrets or hidden model reasoning.
- **Advantage.** Operators diagnose incidents and control work in production; builders use recorded evidence to improve agents.
- **Metric.** Percentage of reference incident scenarios in which an authorized operator diagnoses the cause and completes the expected safe intervention using supported interfaces.

**Example.** A booking remains uncertain after a timeout. The operator sees the operation, attempted calls, permission and evidence, then initiates supported reconciliation rather than retrying the booking blindly.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-005-operator]], [[STK-003-agent-builder]], [[STK-004-tenant-administrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define the incident suite, supported interventions and redacted diagnostic data. Track time to diagnosis and recovery as secondary measures. Baseline, target and horizon remain open.
