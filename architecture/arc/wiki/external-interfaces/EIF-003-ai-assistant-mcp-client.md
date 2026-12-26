---
id: EIF-003
type: external-interface
title: AI assistant (MCP client)
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-008-mcp-server]]", "[[CC-005-one-operation-every-surface]]"]
tags: [external-interface]
partner: "An AI assistant that uses Robotelos as an MCP server"
tier: demand
short-title: "AI assistant"
flows:
  - { data: "Control API operations as MCP tools (list, apply, deploy, read conversations)", direction: "inbound", format: "MCP over HTTPS, OIDC-authenticated", trigger: "The assistant, on behalf of a signed-in person", label: "operations" }
  - { data: "Results of those operations", direction: "outbound", format: "MCP", trigger: "Reply to each call", label: "results" }
---

# AI assistant (MCP client)

**Purpose.** Lets a person manage Robotelos from an AI assistant with the same operations the console and CLI offer.

**Flows.** The MCP server ([[BB-008-mcp-server]]) maps each tool to a Control API operation and acts with the person's own identity, so the assistant can do nothing the person couldn't ([[CC-005-one-operation-every-surface]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
