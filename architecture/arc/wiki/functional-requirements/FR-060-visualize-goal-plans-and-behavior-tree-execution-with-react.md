---
id: FR-060
type: functional-requirement
title: Visualize goal plans and behavior-tree execution with React Flow
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-166]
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

# Visualize goal plans and behavior-tree execution with React Flow

## Story

As a [[STK-005-operator|operator]] I want **goal plans and behavior-tree execution shown as a graph**, so that **I can see at a glance which step a run is on and why it stopped**.

Issue: [robotelos#166](https://github.com/robotelos/robotelos/issues/166).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Deterministic goal/task/BT fixtures render correct hierarchy, node types, status and selected details.
- Live committed changes update graph without replacing stable node identities or losing selection.
- Large graph fixture has measured rendering cost and usable layout; keyboard-accessible textual alternative exists.
- No client-side mutation of the plan or orchestration; tests cover unknown node type and incomplete data.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
