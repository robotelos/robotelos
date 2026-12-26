---
id: FR-026
type: functional-requirement
title: An answer's time is taken only when the answer's words show it
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-42]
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

# An answer's time is taken only when the answer's words show it

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a time to be taken from my answer only when I actually said it**, so that **nothing is booked for a time I never named**.

Issue: [robotelos#42](https://github.com/robotelos/robotelos/issues/42).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the question "for which day and time?" and the answer "on Friday" with a model that adds `time: "00:00"`, when the answer is applied, then the step waits for a yes that names Friday and the time, and nothing is sent before it. (red today: booked)
- Given the answer "Friday at 8 pm" with time "20:00", then no yes is asked for the time. (negative)
- Given an answer recorded without words (older gateway), then it is judged as today. (negative: compatibility)
- Given a doubtful answer followed by "yes", then the composed value is sent once.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
