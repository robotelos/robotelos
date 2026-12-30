---
id: BB-013
type: building-block
title: Fleet sync
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-001-control-plane]]"
drivers: []
decisions: ["[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]"]
uses: ["[[BB-012-rollouts-and-environments]]"]
location: "runtime/controlplane/fleetsync"
state: current
superseded-by:
---

# Fleet sync

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Serves desired state to fleet agents (watch, manifest, observation streams) with digest verification.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
