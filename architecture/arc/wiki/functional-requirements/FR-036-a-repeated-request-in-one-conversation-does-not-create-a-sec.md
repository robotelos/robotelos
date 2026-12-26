---
id: FR-036
type: functional-requirement
title: A repeated request in one conversation does not create a second booking
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-56]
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

# A repeated request in one conversation does not create a second booking

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a repeated request in the same conversation not to create a second booking**, so that **saying the same thing twice never gets me two taxis or tables**.

Issue: [robotelos#56](https://github.com/robotelos/robotelos/issues/56).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a booking made for wish W in run 1, when the person sends W again as a new message, then the effects service receives no second create for the same capability and input, and the reply names the existing booking.
- Same, but worded differently and asking for the same capability and values: still no second create. With the hesitant persona, one create per wish in every run (k=3, run one after the other).
- Two different wishes (a table and a taxi): each is created once.
- Negative: a create that ended UNKNOWN or was refused is not sent as a fresh create when the wish is repeated, until it is reconciled.
- Negative: a repeat inside one run after a plan revision is not sent again (existing ledger behaviour, stays green).

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
