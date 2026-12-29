---
id: FR-080
type: functional-requirement
title: Conversation messages say whether they were interrupted
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-204]
stereotype: agile
level: story
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Conversation messages say whether they were interrupted

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **conversation messages read through MCP to say whether they were interrupted**, so that **an assistant reading a conversation knows what was really heard**.

Issue: [robotelos#204](https://github.com/robotelos/robotelos/issues/204).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the MCP server's tool list, when it is read, then either a tool returns conversation messages and this issue adds the fields, or the issue records that none exists and closes.
- *(negative)* Given no conversation tool, then no code is added.
- *(negative)* Given a tool that returns a message without a record, then its output is unchanged (golden comparison).

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
