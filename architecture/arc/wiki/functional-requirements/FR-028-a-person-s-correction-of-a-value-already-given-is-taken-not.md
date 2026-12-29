---
id: FR-028
type: functional-requirement
title: A person's correction of a value already given is taken, not dropped
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-44]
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

# A person's correction of a value already given is taken, not dropped

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **my correction of a value I gave earlier to replace the old value**, so that **the booking uses what I said last, not what I said first**.

Issue: [robotelos#44](https://github.com/robotelos/robotelos/issues/44).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given "at 8 pm" kept, when "no, 9 pm, on Friday" is answered, then the booking is Friday 21:00 after a confirmation. (red today: 20:00)
- Given a correction alone, then only the rest is asked.
- Given an invalid correction, then the old value stays and the person is told the new one was refused and why. (negative)
- Given a correction redelivered, then it is applied once.
- Given a stale version, then nothing is changed. (negative)
- Given a correction while an answer is pending, then it is not applied. (negative)
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
