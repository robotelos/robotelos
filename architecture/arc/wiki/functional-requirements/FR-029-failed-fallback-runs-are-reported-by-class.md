---
id: FR-029
type: functional-requirement
title: Failed fallback runs are reported by class
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-45]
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

# Failed fallback runs are reported by class

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **failed runs with alternatives ("Friday, or Saturday if not") reported by kind of failure**, so that **we fix the failure that happens most instead of guessing**.

Issue: [robotelos#45](https://github.com/robotelos/robotelos/issues/45).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the recorded fallback reports, when the report is generated, then every failed fallback run is in exactly one class, and the counts add up to the failed runs.
- Given a run that wrote the wanted set in the wrong order, then it is in "wrong order" and not in "no set". (negative)
- Given a run that wrote a set that was refused, then it is in "set refused". (negative: not counted as a wrong order)
- Given a run with no usable plan, then it is in "no usable plan".
- Given a run that fits none of the classes, then it is in "other" with its text and the report shows it.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
