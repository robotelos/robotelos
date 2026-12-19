---
id: FR-033
type: functional-requirement
title: A refused step stops only the steps that depend on it
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-49]
stereotype: agile
level: story
parent: ["[[FR-003-have-goals-pursued-through-planned-tasks]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A refused step stops only the steps that depend on it

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a refused step to stop only the steps that need it**, so that **unrelated parts of my request still get done**.

Issue: [robotelos#49](https://github.com/robotelos/robotelos/issues/49).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given three independent steps and the second failed, when the tree is evaluated, then the third is started. (red today)
- Given a step that depends on the failed one, then it is skipped and gets no Operation. (negative)
- Given a set among independent steps, then its branches keep their order.
- Given all steps succeeded, then the result is success.
- Given a plan admitted under lowering version 1, then its decisions are unchanged. (negative)
- Given the engine scenario with the reminder not depending on the taxi, then the stop report lists the reminder as done.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
