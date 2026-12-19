---
id: BB-004
type: building-block
title: Fleet agent
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: ["[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]", "[[DR-037-fleet-agent-and-kubernetes-operator-ownership]]"]
uses: ["[[BB-001-control-plane]]"]
location: "cmd/robotelos-fleet-agent, fleet/"
state: current
superseded-by:
---

# Fleet agent

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Pulls compiled releases from the control plane and applies them in a cluster; reports observations.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
