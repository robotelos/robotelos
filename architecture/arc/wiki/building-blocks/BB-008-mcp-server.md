---
id: BB-008
type: building-block
title: MCP server
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: []
decisions: []
uses: ["[[BB-001-control-plane]]"]
location: "cmd/robotelos-mcp-server"
state: current
superseded-by:
---

# MCP server

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Exposes the Control API as an MCP server for agents and tools.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

> [!assumption] No ADR covers this block; its `uses:` is read from the code layout, not from a decision.
