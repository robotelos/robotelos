---
id: FR-067
type: functional-requirement
title: Compose a resizable conversation and execution workspace
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-173]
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

# Compose a resizable conversation and execution workspace

## Story

As a [[STK-005-operator|operator]] I want **a resizable workspace that shows conversation and execution side by side**, so that **I can follow a conversation and its execution together**.

Issue: [robotelos#173](https://github.com/robotelos/robotelos/issues/173).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Users can inspect execution details without leaving the conversation; pending input remains actionable.
- Panel preferences survive reload without changing authoritative conversation state or affecting another client unexpectedly.
- Keyboard resizing, focus management and responsive layouts are verified; panels can be collapsed/restored.
- Existing conversation streaming and reconnect tests pass; no duplicate subscriptions or mutation paths.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
