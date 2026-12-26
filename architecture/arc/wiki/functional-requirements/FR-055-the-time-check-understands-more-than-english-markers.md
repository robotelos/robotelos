---
id: FR-055
type: functional-requirement
title: The time check understands more than English markers
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-129]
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

# The time check understands more than English markers

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the time check to understand languages other than English**, so that **non-English requests get the same protection against invented times**.

Issue: [robotelos#129](https://github.com/robotelos/robotelos/issues/129).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the German request "Erinnere mich morgen um 9 Uhr an den Anruf bei Mama" and a reminder time of 09:00 on the next day, when the plan is checked, then the time is filled. (Under option (b) this case stays asked back and the owner accepts the count.)
- Given the German request "Reserviere einen Tisch für zwei am Freitag um 19 Uhr" and a time of 19:00, when the plan is checked, then the time is filled under option (a). (negative under option (a): "für zwei" does not show a time.)
- Given a German request with no time and a time of 19:54 labelled derived, when the plan is checked, then the time is asked back. (negative)
- Given a `local-date-time` field with a day that the request does not state, when the plan is checked, then the day is asked back. (negative)
- Given the 17 committed German planner cases above, when the planner evalkit set runs, then the number of cases asked back for a time the request states is reported, and the owner has accepted it before merge.
- Given a planning call with a time equal to the clock and not shown in the request, when the plan is checked, then the counter `robotelos.planner.time_equals_clock` is recorded once. (requires the telemetry seam first)
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
