---
id: FR-064
type: functional-requirement
title: Ship a contract-compatible standalone interactive demo
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-170]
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

# Ship a contract-compatible standalone interactive demo

## Story

As a [[STK-005-operator|operator]] I want **a standalone interactive demo that uses the real API contract**, so that **people can try the product without installing it**.

Issue: [robotelos#170](https://github.com/robotelos/robotelos/issues/170).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Demo works without Go backend, database or credentials; no requests to real production endpoints.
- Contract fixtures validate against existing schemas and exercise success, failure and reconnect.
- Production build cannot accidentally route to mock services or enable demo auth bypass.
- CI verifies demo build and Playwright journeys; document local use and public hosting configuration.
- Voice or multi-device simulation, if included, is clearly identified as simulated.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
