---
id: FR-024
type: functional-requirement
title: An open question is told even when its report cannot be written
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-40]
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

# An open question is told even when its report cannot be written

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the agent to still ask me its open question when writing the question message fails**, so that **I am never left waiting for a question that never comes**.

Issue: [robotelos#40](https://github.com/robotelos/robotelos/issues/40).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given facts `user.message` and `plan.needs_input`, when the narrator answers, then the schema offers only `REPLY` and `NEEDS_INPUT`. (L1a)
- Given a model that answers `CANCELLED` for that fact, then the answer is not accepted by the schema. (L1a, negative)
- Given a reporter that always fails for the ask report, then the run stays `RUNNING` and the wait is recorded as untold; today the run is `PAUSED` and the wait `OPEN`. (L1b)
- Given the person's next message (for example a greeting), then the reply carries the open question. (L1b)
- Given that message is an answer, then the answer is applied. (L1b, regression)
- Given a paused run with an open wait, then the wait is not listed and a reply is not recorded as its answer. (L1c, negative)
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
