---
id: FR-078
type: functional-requirement
title: The model is told which replies were cut off
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-202]
stereotype: agile
level: story
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The model is told which replies were cut off

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the model to be told which of its replies were cut off**, so that **its next answer doesn't rely on things I never heard**.

Issue: [robotelos#202](https://github.com/robotelos/robotelos/issues/202).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a history with an interrupted agent message that has a record, when the model input is built, then it contains the note and the full message text.
- Given the same history in the memory store and in PostgreSQL, then the markers returned are equal (storetest).
- *(negative)* Given a history with no record, then the model input is the same as before this change (a golden comparison).
- *(negative)* Given a record on a message of a person, then no note is added.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
