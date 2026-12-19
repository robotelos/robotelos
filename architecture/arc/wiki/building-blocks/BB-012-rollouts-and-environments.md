---
id: BB-012
type: building-block
title: Rollouts and environments
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-001-control-plane]]"
drivers: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]"]
decisions: ["[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]"]
uses: ["[[BB-011-release-compiler]]"]
location: "runtime/controlplane"
state: current
superseded-by:
---

# Rollouts and environments

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Environments, AgentRollouts and Promotions as desired state per fleet, with immediate, canary and blue-green strategies.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
