---
# Import adaptation (2026-12-19): restored the missing `sources:` key so the pinned source references remain typed metadata.
id: GOAL-013
type: goal
title: "Portable agents across infrastructure and AI providers"
status: draft
created: 2026-12-15
updated: 2026-12-17
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[GOAL-005-install-and-run-fully-self-hosted]]","[[FR-006-run-robotelos-self-hosted]]","[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-004-tenant-administrator]]","[[STK-005-operator]]","[[STK-006-integrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of required deployment and compatible-provider substitution scenarios passing the same domain conformance suite"
baseline:
target:
horizon:
---

# Portable agents across infrastructure and AI providers

## Objective

- **Purpose.** Organizations can run the same agent definition on different supported infrastructure and replace compatible model, tool or execution providers without rewriting business logic. Kubernetes is an option, not a mandatory agent domain model. Communication providers are also replaceable within declared capability profiles. A qualified alternative to LiveKit is a target, not a mandate to replace the carrier network or offer every optional media feature. See [[GOAL-023-programmable-carrier-multimedia-access]].
- **Advantage.** Teams retain deployment choice and avoid unnecessary infrastructure or provider lock-in.
- **Metric.** Percentage of required deployment and compatible-provider substitution scenarios passing the same domain conformance suite.

**Example.** A developer runs an agent locally and later deploys its unchanged business definition to Kubernetes or an on-premises server, with environment-specific model and credential bindings.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-004-tenant-administrator]], [[STK-005-operator]], [[STK-006-integrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Propose Kubernetes and standalone managed deployments plus compatible model and execution-provider substitutions. Define the conformance suite and explicit capability differences; do not promise identical behavior from every model. GOAL-005 covers self-hosting. Baseline, target and horizon remain open.
