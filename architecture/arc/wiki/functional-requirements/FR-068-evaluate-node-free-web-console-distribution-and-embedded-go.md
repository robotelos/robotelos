---
id: FR-068
type: functional-requirement
title: Evaluate Node-free web console distribution and embedded Go assets
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-174]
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

# Evaluate Node-free web console distribution and embedded Go assets

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **an evaluation of shipping the web console without a Node runtime**, so that **the decision on console distribution rests on evidence**.

Issue: [robotelos#174](https://github.com/robotelos/robotelos/issues/174).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- ADR lists concrete incompatible routes/features and migration cost, security and operations trade-offs.
- PoC demonstrates deep links, auth/cookies/origin checks, API routing, SSE/reconnect and cache headers with Go-served assets.
- Compare embedded versus independently deployed UI; document appropriate binary/image ownership and build-tag strategy.
- Decision includes rollback, testing and distribution approach; implementation only in separate approved follow-up.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
