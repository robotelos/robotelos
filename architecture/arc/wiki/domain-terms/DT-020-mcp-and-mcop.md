---
id: DT-020
type: domain-term
title: MCP and MCoP
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["MCoP"]
translations: {}
bounded-context: Words with more than one meaning
agreed: false
stereotype:
---

# MCP and MCoP

**Definition.** MCP is the Model Context Protocol, an open standard through which a model calls tools on external servers; MCoP is the Robotelos Conversation Protocol, through which clients and channels take part in a conversation.

**In context.** It appears in three roles: Robotelos as an MCP server (mcp-clients.md), MCP servers as resources (mcp-servers-slice.md), MCP tools at run time (`react`). MCoP is the Robotelos Conversation Protocol (protocol-v1-proposal.md); newer text also says "Robotelos Conversation API".

**Distinguish from.** MCP connects a model to tools and data; MCoP connects people, channels and agents to a [[DT-005-conversation]]. They are unrelated protocols with similar names.
