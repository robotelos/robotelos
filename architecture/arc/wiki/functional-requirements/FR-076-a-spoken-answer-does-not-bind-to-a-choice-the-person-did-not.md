---
id: FR-076
type: functional-requirement
title: A spoken answer does not bind to a choice the person did not hear
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-200]
stereotype: agile
level: story
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A spoken answer does not bind to a choice the person did not hear

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a spoken answer not to bind to a choice I never heard**, so that **the agent doesn't act on an answer to a question nobody played to me**.

Issue: [robotelos#200](https://github.com/robotelos/robotelos/issues/200).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an open choice with no heard record, when the person's spoken answer reaches the server, then nothing is applied, the obligation stays open at its version, and the answer is refused with a reason.
- Given a heard record with played_ms above 0 from the same person for the question, when the same spoken answer arrives, then it binds with source voice.
- *(negative)* Given a heard record with played_ms 0, then the spoken answer does not bind.
- *(negative)* Given a heard record from another participant, then the spoken answer does not bind.
- *(negative)* Given a tap and a typed answer to an open choice with no heard record, then both bind as before.
- *(negative)* Given an answer at an old version, then the existing answer is STALE; this issue does not change that.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
