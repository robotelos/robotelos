---
id: FR-084
type: functional-requirement
title: A call is recorded only when the caller process and the start request both allow it
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-209]
stereotype: agile
level: story
parent: ["[[FR-007-talk-to-agents-by-voice]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A call is recorded only when the caller process and the start request both allow it

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a test call recorded only when both the caller process and the start request allow it**, so that **nobody is recorded by accident**.

Issue: [robotelos#209](https://github.com/robotelos/robotelos/issues/209).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given CALLER_RECORDING=on and a start request with the new field, when the call ends, then the recording routes return the three audio files and the timeline.
- *(negative)* Given the variable is not set, then a start request with the field is refused with a clear error.
- *(negative)* Given a call started without the field, then no recording exists and the routes say so.
- *(negative)* Given a recording route called without the caller's token, then the answer is 401.
- *(negative)* Given a call longer than 120 s, then the recording stops at 120 s and reports truncation.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
