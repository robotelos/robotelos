---
id: GOAL-005
type: goal
title: "Self-hosting on infrastructure the organization controls"
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]","[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[GOAL-013-infrastructure-and-provider-independence]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-005-operator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "calls to vendor-operated services during a documented on-premises install"
baseline: "not verified on a live cluster"
target: "0"
horizon: "first release v0.1.0"
---

# Self-hosting on infrastructure the organization controls

## Objective

- **Purpose.** Organizations can install and run the complete platform on their own infrastructure without a mandatory Robotelos-operated service.
- **Advantage.** Operators retain control of the platform and where customer work is processed, while choosing any external providers they explicitly authorize.
- **Metric.** calls to vendor-operated services during a documented on-premises install.

**Example.** An enterprise installs the platform with its own database, identity provider, secret store and locally hosted model. No Robotelos-operated service is necessary for the reference installation.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-005-operator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> The existing on-premises install target remains unchanged; optional external providers are a separate deployment choice. GOAL-013 covers portability. Existing target and horizon retained from the owner-confirmed 2026-12-08 baseline.
