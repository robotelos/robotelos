---
id: FR-061
type: functional-requirement
title: Build a reusable agent activity transcript and execution timeline
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-167]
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

# Build a reusable agent activity transcript and execution timeline

## Story

As a [[STK-005-operator|operator]] I want **one reusable activity transcript and timeline per run**, so that **I can follow and share what an agent did, step by step**.

Issue: [robotelos#167](https://github.com/robotelos/robotelos/issues/167).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- History/live overlap, duplicate events, ordering and reconnect are covered by deterministic tests.
- Pending inputs and approvals resolve consistently across multiple clients; mutations use existing commands.
- Sensitive model reasoning, credentials and unauthorized details are never exposed.
- Long transcripts remain usable; lazy loading, stable scrolling and accessibility are tested.
- Update event-to-presentation mapping documentation.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
