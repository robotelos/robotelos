---
id: FR-054
type: functional-requirement
title: A number that is not a time must not prove a time
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-128]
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

# A number that is not a time must not prove a time

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a number that isn't a time of day (an address, a party size) never to count as a time**, so that **I'm asked for the time instead of getting a booking at a time I never said**.

Issue: [robotelos#128](https://github.com/robotelos/robotelos/issues/128).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the request "Book a table for two at 5th Avenue" and a time of 17:00, when the plan is checked, then the time is asked back with 17:00 offered and no booking is sent. (negative)
- Given the request "Book a table for two at one of the places" and a time of 13:00, when the plan is checked, then the time is asked back. (negative)
- Given the request "Reserve a table at 2 people" and a time of 14:00, when the plan is checked, then the time is asked back. (negative)
- Given the request "Book a table for four at 5 pm" and a time of 17:00, when the plan is checked, then the time is filled and nothing is asked.
- Given the request "Book a table for four at 5" and a time of 17:00, then the time is filled and nothing is asked.
- Given the request "Book a table for four at 5:30" and a time of 17:30, then the time is filled and nothing is asked.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
