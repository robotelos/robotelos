---
id: FR-085
type: functional-requirement
title: A voice run keeps its audio with one flag
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-211]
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

# A voice run keeps its audio with one flag

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a voice test run to keep its audio with one flag**, so that **I can listen to a failed run instead of rebuilding it from logs**.

Issue: [robotelos#211](https://github.com/robotelos/robotelos/issues/211).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given --channel voice --record-audio --record-dir D, when a run ends, then the directory D holds four files for the run (three audio files and the timeline), and the report names them.
- *(negative)* Given the flag is not given, then there are no files and the report has no recording field.
- *(negative)* Given --channel text with the flag, then the run is refused before it starts.
- *(negative)* Given an environment other than local with the flag, then the run is refused before it starts.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
