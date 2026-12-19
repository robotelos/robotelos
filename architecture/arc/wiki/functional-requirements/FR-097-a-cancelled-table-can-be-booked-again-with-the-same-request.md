---
id: FR-097
type: functional-requirement
title: A cancelled table can be booked again with the same request
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-258]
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

# A cancelled table can be booked again with the same request

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to book a cancelled table again with the same request**, so that **cancelling once doesn't block me from booking later**.

Issue: [robotelos#258](https://github.com/robotelos/robotelos/issues/258).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a conversation with a reservation for table X at 19:00 that is confirmed,
- When the person cancels it and asks for table X at 19:00 again,
- Then the provider records two reserve effects and one cancel effect, and exactly one booking is active at 19:00.
- Given a conversation with a reservation for table X at 19:00 that is confirmed,
- When the same request for table X at 19:00 is made again with no cancel in between,
- Then the provider records one reserve effect and the second request is answered with the first booking.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
