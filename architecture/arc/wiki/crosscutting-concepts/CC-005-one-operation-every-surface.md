---
id: CC-005
type: crosscutting-concept
title: One operation, every surface
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: user-experience
applies-to: ["[[BB-001-control-plane]]", "[[BB-006-web-ui]]", "[[BB-007-cli]]", "[[BB-008-mcp-server]]"]
drivers: []
decisions: ["[[DR-012-next-js-web-application-with-go-control-api]]"]
state: current
superseded-by:
---

# One operation, every surface

> follows [[arc42]] (section 8)

- API, CLI, UI and MCP are adapters over the same application operations and the same authorization.
- Parity tests enforce it; exceptions are listed in the SDK design document.
