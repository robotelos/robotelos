---
id: FR-027
type: functional-requirement
title: A day given in one message and a time in another make one reminder
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-43]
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

# A day given in one message and a time in another make one reminder

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to give the day and the time of a reminder in separate messages**, so that **I can talk naturally and still get one correct reminder**.

Issue: [robotelos#43](https://github.com/robotelos/robotelos/issues/43).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given "Remind me to call the dentist." and then "tomorrow" and then "at 9", when the answers come, then one question for the time is asked and the reminder is created at 09:00 of the day after the first message. (negative: no second refusal)
- Given "at 9" and then "tomorrow", then one question for the day is asked and the result is the same.
- Given "tomorrow" said at 23:58 and "at 9" said at 00:02, then the day is the day after the first message.
- Given a half delivered twice, then it is kept once and nothing is created twice.
- Given a half from someone who is not the responder, then it is ignored.
- Given an invalid half ("at 25:00"), then it is not kept and is asked again with its reason. (negative)
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
