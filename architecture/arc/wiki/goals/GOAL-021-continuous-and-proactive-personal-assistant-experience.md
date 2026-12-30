---
id: GOAL-021
type: goal
title: "Continuous and proactive personal assistant experience"
status: draft
created: 2026-12-16
updated: 2026-12-19
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]","[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]"]
related: ["[[GOAL-003-continue-any-conversation-on-any-client]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]","[[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]]","[[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]","[[STK-003-agent-builder]]","[[STK-006-integrator]]"]
short-title: Personal assistant continuity
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference personal-assistant journeys completed without manual session management, lost updates or unintended interruption of other work"
baseline:
target:
horizon:
---

# Continuous and proactive personal assistant experience

## Objective

- **Purpose.** People communicate with a persistent assistant rather than managing chat sessions. The assistant continues independent work and proactively reports relevant results or requests decisions, including while the person is away.
- **Advantage.** People spend less time repeating context, finding prior work or manually checking its progress. Builders can offer this experience using standard platform interfaces.
- **Metric.** Percentage of reference personal-assistant journeys completed without manual session management, lost updates or unintended interruption of other work.

**Example.** A user starts dinner planning and a report, checks an unrelated question, closes the app, receives an update, and later resumes the same assistant on a phone.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

**Shared-definition extension.** The same personalized instance is discovered across authenticated channels, including IMS. The definition and revision may be shared across many principals; private state and audience remain isolated. See [[GOAL-022-personalize-shared-agent-definitions-at-scale]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]], [[STK-003-agent-builder]], [[STK-006-integrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define reference journeys and baseline before setting numerical target and horizon. This is the end-user interaction outcome, distinct from underlying memory, execution and channel quality objectives.

**Reference journeys.** The everyday acceptance catalog is in [[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]. The first scope is owner-only communication ([[CON-013-personal-assistant-communicates-only-with-its-owner]]); research quality is measured separately by [[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]].
