---
title: "MCP"
description: "IDE and tool hosts call account-scoped MCP tools against your gateway."
weight: 30
tag: "IDE"
headline: "Same tenancy rules inside your editor"
mascot: "tools"
cta:
  - label: "Connect Claude"
    url: "/docs/getting-started/create-your-first-agent/#way-3-ask-claude"
    primary: true
---

MCP connects editors and agent hosts to Robotelos with the same authorization boundaries as the console and CLI. Every tool call is scoped to the signed-in account, and the database enforces it.

## Use it when

- Developers trigger catalog or admin operations from Cursor, VS Code, or custom MCP hosts.
- You standardize on MCP for internal platform tools.

## What to read next

- [Create your first agent](/docs/getting-started/create-your-first-agent/#way-3-ask-claude): connect Claude and describe the agent you need.
- [Control plane API](/docs/reference/control-plane-api/): the REST API behind most tools.