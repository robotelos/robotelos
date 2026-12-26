---
id: FR-081
type: functional-requirement
title: The console and the web UI show an interrupted reply
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-205]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The console and the web UI show an interrupted reply

## Story

As a [[STK-005-operator|operator]] I want **the console and web UI to show an interrupted reply as interrupted**, so that **I don't mistake a cut-off reply for a complete one**.

Issue: [robotelos#205](https://github.com/robotelos/robotelos/issues/205).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an interrupted agent message with heard text, when the conversation renders, then the message shows "interrupted" and the heard text.
- *(negative)* Given an agent message without a record, then it renders as before.
- *(negative)* Given an event type or a field the page does not know, then the page still renders the rest of the conversation.
- *(negative)* Given a record on a message of a person, then nothing is marked.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
