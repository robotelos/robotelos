---
id: FR-032
type: functional-requirement
title: Four-step and longer plans are measured before the step limit is raised
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-48]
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

# Four-step and longer plans are measured before the step limit is raised

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **plans with four or more steps measured before the three-step limit is raised**, so that **raising the limit doesn't break requests that work today**.

Issue: [robotelos#48](https://github.com/robotelos/robotelos/issues/48).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the four-step answer, when it is compiled in the M0 test, then the test fails today with too many steps, and the failure is recorded in the report. (red, expected)
- Given a plan with seven missing values, then the M0 test fails with a placeholder sent (red today, recorded; the fix is issue https://github.com/robotelos/robotelos/issues/37).
- Given the scripted planner with a refusal at each step, then the order of Operations and the stop report are recorded for each position.
- Given M1, then a table reports the four-step and five-step cases per model, with counts of runs and their classes, and the numbers for both models are shown separately.
- Given M2, then per run the report lists effects, their values and order, and questions, and technical errors are listed apart. (negative: a technical error is not counted as a planning failure)
- Given the report is delivered, then it names the owner decision (issue https://github.com/robotelos/robotelos/issues/50) and includes no change to `MaxPlanSteps`.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
