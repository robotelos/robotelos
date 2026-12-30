---
id: FR-030
type: functional-requirement
title: The next fallback choice runs only after a refusal with evidence
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-46]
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

# The next fallback choice runs only after a refusal with evidence

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the second choice of my alternatives tried only when the first was clearly refused**, so that **I never end up with two bookings when the first result was merely unclear**.

Issue: [robotelos#46](https://github.com/robotelos/robotelos/issues/46).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a set of Friday then Saturday, when Friday is refused with `NOT_APPLIED` and a reason, then Saturday is sent once. (regression: green today)
- Given Friday applied with an unreadable result, then nothing more is sent and the run stops as uncertain; the person is told what may have been done. (red today: Saturday is sent)
- Given Friday's approval lapses, then Saturday is not sent and the set ends as expired. (red today)
- Given Friday's approval is said no, then Saturday is sent. (negative: a refusal with evidence still moves on)
- Given a `FAILED` result with no reason, then the set does not move on. (negative)
- Given a plan admitted under lowering version 1, then its decisions are unchanged.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
