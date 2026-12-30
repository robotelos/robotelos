---
id: BB-010
type: building-block
title: Resource management
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-001-control-plane]]"
drivers: []
decisions: ["[[DR-012-next-js-web-application-with-go-control-api]]", "[[DR-019-capabilities-as-control-plane-resources-and-the-release-capa]]"]
uses: []
location: "runtime/controlplane"
state: current
superseded-by:
---

# Resource management

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Versioned resources: model, prompt, personality, skill, MCP server and binding, agent and agent version. API, CLI, UI and MCP are adapters over the same operations.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
