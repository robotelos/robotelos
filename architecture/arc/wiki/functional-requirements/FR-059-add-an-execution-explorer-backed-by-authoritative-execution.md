---
id: FR-059
type: functional-requirement
title: Add an Execution Explorer backed by authoritative execution state
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-165]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Add an Execution Explorer backed by authoritative execution state

## Story

As a [[STK-005-operator|operator]] I want **an Execution Explorer in the console, backed by the engine's real state**, so that **I can see what a run did without querying the database**.

Issue: [robotelos#165](https://github.com/robotelos/robotelos/issues/165).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Authorized user can find an execution and open the same canonical detail from all entry points.
- Status and progress are derived from persisted state; reload/reconnect does not reset them.
- Account isolation is enforced on list and detail queries; missing/unauthorized IDs are handled consistently.
- A deterministic dinner scenario demonstrates execution, pending input, completion and failure in Playwright.
- Document query contracts, ownership and UI navigation.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
