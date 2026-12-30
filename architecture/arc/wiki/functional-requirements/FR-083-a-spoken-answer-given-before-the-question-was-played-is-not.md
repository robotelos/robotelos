---
id: FR-083
type: functional-requirement
title: A spoken answer given before the question was played is not taken
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-207]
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

# A spoken answer given before the question was played is not taken

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a test for an answer given before the question was played**, so that **the protection against answering unheard questions is proven**.

Issue: [robotelos#207](https://github.com/robotelos/robotelos/issues/207).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an open choice question, when the person's spoken answer is sent over the question, then the choice stays open and the agent asks the question again.
- Given the same run with the answer sent after the question was heard, then the answer is taken (control).
- *(negative)* Given the spec is run against a build where the bind rule is missing, then the first spec fails (the answer is taken, so the check catches it).

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
