---
id: GOAL-018
type: goal
title: "Persistent agent identity, memory and context"
status: draft
created: 2026-12-15
updated: 2026-12-16
sources: ["[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]]","[[QR-003-tenant-isolation]]","[[FR-127-discover-and-resume-the-primary-assistant-conversation]]","[[FR-132-inspect-and-control-persistent-assistant-memory]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]","[[STK-003-agent-builder]]","[[STK-004-tenant-administrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference memory and identity continuity scenarios meeting expected recall, correction, deletion and access outcomes"
baseline:
target:
horizon:
---

# Persistent agent identity, memory and context

## Objective

- **Purpose.** Agents retain relevant authorized preferences, knowledge and context across conversations, executions and infrastructure changes. People can correct or remove personal information and control its use.
- **Advantage.** Users avoid repeating information, while organizations can provide personalized assistants without losing privacy or data control.
- **Metric.** Percentage of reference memory and identity continuity scenarios meeting expected recall, correction, deletion and access outcomes.

**Example.** A user tells an assistant about a dietary preference. In a later conversation on another device, the assistant uses it when relevant. A correction supersedes the earlier preference and another customer cannot retrieve it.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

**Shared-definition extension.** A stable personal identity belongs to the represented principal, not to an individually authored definition. See [[GOAL-022-personalize-shared-agent-definitions-at-scale]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]], [[STK-003-agent-builder]], [[STK-004-tenant-administrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define identity and memory scope, consent, retention, deletion, provenance and relevant recall criteria. Existing conversation and artifact requirements do not yet constitute a complete long-term memory contract. Baseline, target and horizon remain open.
