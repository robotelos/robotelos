---
id: GOAL-022
type: goal
title: "Personalize shared agent definitions at scale"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[GOAL-015-economical-operation-at-scale]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[QR-046-personalization-is-isolated-and-reproducible]]","[[QR-047-personalization-does-not-multiply-deployments]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-003-agent-builder]]","[[STK-005-operator]]","[[STK-002-customer-or-represented-party]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Additional agent definitions, deployment revisions and dedicated idle workers created solely by adding or personalizing eligible principals"
baseline: "Not measured"
target: "0 additional definitions, deployment revisions or dedicated idle workers caused only by onboarding or changing personal preferences"
horizon: "First release claiming shared principal-scoped concierge support (proposed)"
---

# Personalize shared agent definitions at scale

## Objective
- **Purpose.** An organization configures and operates one concierge product for many authenticated people. Each person receives their own stable assistant identity, preferences and authorized context.
- **Advantage.** Builders change shared behavior once; customers retain personal continuity without per-customer deployments.
- **Metric.** Count additional definitions, revisions and dedicated idle workers caused solely by adding eligible principals or changing preferences.

**Example.** Alice calls her concierge Luna in German. Bob calls his Max in English. Both use the same released definition and separate authorized resources.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact
- **Addressed stakeholders:** see beneficiary.
- **Served by:** projected from FRs naming this goal.

> [!note] Open points
> Baseline, active concurrency and latency/resource budgets require measurement. No million-user capacity claim.
