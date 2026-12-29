---
id: FR-086
type: functional-requirement
title: A failed voice chain keeps its recordings for seven days
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-212]
stereotype: agile
level: story
parent: ["[[FR-011-keep-the-platform-verifiably-correct]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A failed voice chain keeps its recordings for seven days

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a failed voice chain in CI to keep its recordings for seven days**, so that **a failure can be heard and diagnosed after the job ends**.

Issue: [robotelos#212](https://github.com/robotelos/robotelos/issues/212).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the voice chain fails, when the job ends, then the recordings directory is an artifact with 7 days retention.
- *(negative)* Given the voice chain passes, then no artifact is uploaded.
- *(negative)* Given a directory over 50 MB, then no artifact is uploaded and the log states the size.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
