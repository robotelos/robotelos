---
id: FR-031
type: functional-requirement
title: The first choice of a fallback is the one the person named first
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-47]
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

# The first choice of a fallback is the one the person named first

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the agent to try my first choice first**, so that **I get Friday when I asked for Friday, or Saturday only if Friday fails**.

Issue: [robotelos#47](https://github.com/robotelos/robotelos/issues/47).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given "on Friday, or on Saturday if Friday is not possible" and the model's answer listing Saturday first, when the plan is judged, then Friday is the first branch. (red today)
- Given the quotes do not decide (missing or equal), then the model's order stays and the plan is marked `order: model`. (negative)
- Given two reservations chained by a dependency with no set, then the feedback code `CHAINED_ALTERNATIVE` is returned. (red today)
- Given two independent reservations, then no issue is returned. (negative)
- Given a case with `alternativesFirst` and the branches swapped, then the evaluation fails that run.
- Given a plan admitted before this change, then its order is not changed.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
