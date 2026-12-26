---
id: FR-087
type: functional-requirement
title: Gate Q6 passes on three consecutive main runs of the voice chain
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-213]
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

# Gate Q6 passes on three consecutive main runs of the voice chain

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **barge-in to pass its quality gate on three consecutive main runs**, so that **interrupting the agent can be turned on by default**.

Issue: [robotelos#213](https://github.com/robotelos/robotelos/issues/213).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the five conditions, when the CI voice chain runs on main three times in a row, then all three runs pass.
- *(negative)* Given one of the three runs fails, then the gate is not passed and the count starts again.
- *(negative)* Given BARGE_IN=off, then each barge-in spec fails on its own criterion only.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
