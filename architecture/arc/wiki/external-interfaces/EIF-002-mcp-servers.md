---
id: EIF-002
type: external-interface
title: MCP servers
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-022-react-step-executor]]", "[[DT-011-tool]]", "[[DT-020-mcp-and-mcop]]", "[[DR-027-delegated-credentials-for-mcp-servers-broker]]", "[[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]]"]
tags: [external-interface]
partner: "Tool servers that tenants register (Model Context Protocol)"
tier: supply
short-title: "MCP servers"
flows:
  - { data: "Tool call with arguments", direction: "outbound", format: "MCP over HTTPS", trigger: "Engine, when a react run's model asks for a tool", label: "tool calls" }
  - { data: "Tool result", direction: "inbound", format: "MCP", trigger: "Reply to each call", label: "results" }
---

# MCP servers

**Purpose.** Lets `react` agents use tools that tenants or third parties provide, without Robotelos writing an integration for each.

**Flows.** Each tool call is an engine Operation. The server's address and credential come from the pinned [[DT-012-release]] and a secret reference, resolved per call by the [[DT-029-broker]]. A server that expects the end user's own token fails closed for now ([[DR-027-delegated-credentials-for-mcp-servers-broker]]). Connection changes roll out on the connection ([[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
