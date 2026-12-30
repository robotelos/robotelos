---
id: FR-079
type: functional-requirement
title: The chat shows that a reply was interrupted
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-203]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The chat shows that a reply was interrupted

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the terminal chat to show that a reply was interrupted**, so that **I read the conversation as the person experienced it**.

Issue: [robotelos#203](https://github.com/robotelos/robotelos/issues/203).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an interrupted agent message with heard text, when the chat renders it, then the output shows "(interrupted)" and the heard text.
- *(negative)* Given an agent message without a record, then the output is the same as before (golden comparison).
- *(negative)* Given a record with empty heard text, then the output shows "(interrupted)" and prints no heard text.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
