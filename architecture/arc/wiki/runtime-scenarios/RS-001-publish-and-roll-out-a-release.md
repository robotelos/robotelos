---
id: RS-001
type: runtime-scenario
title: Publish and roll out a release
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[STK-004-tenant-administrator]]", to: "[[BB-010-resource-management]]", message: "publish an agent version"}
  - {from: "[[BB-010-resource-management]]", to: "[[BB-011-release-compiler]]", message: "compile the release"}
  - {from: "[[STK-004-tenant-administrator]]", to: "[[BB-012-rollouts-and-environments]]", message: "create an AgentRollout"}
  - {from: "[[BB-012-rollouts-and-environments]]", to: "[[BB-013-fleet-sync]]", message: "desired state of the fleet"}
  - {from: "[[BB-013-fleet-sync]]", to: "[[BB-004-fleet-agent]]", message: "manifest and release by digest"}
  - {from: "[[BB-004-fleet-agent]]", to: "[[BB-014-release-store]]", message: "write the release store"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-014-release-store]]", message: "pin stable or candidate at first admission"}
realizes: ["[[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]]", "[[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]]"]
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]", "[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]"]
state: current
superseded-by:
---

# Publish and roll out a release

> follows [[arc42]] (section 6)

## Notes

Verified up to the release store. R-DYN (no redeploy for a rollout) is TARGET: the gateway still serves a fixed agent.
