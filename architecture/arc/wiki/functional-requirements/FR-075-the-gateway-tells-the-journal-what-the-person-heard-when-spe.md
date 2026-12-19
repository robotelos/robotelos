---
id: FR-075
type: functional-requirement
title: The gateway tells the journal what the person heard when speech is cut off
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-198]
stereotype: agile
level: story
parent: ["[[FR-007-talk-to-agents-by-voice]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The gateway tells the journal what the person heard when speech is cut off

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the voice gateway to record what I heard when I cut the agent off**, so that **the agent doesn't assume I heard everything**.

Issue: [robotelos#198](https://github.com/robotelos/robotelos/issues/198).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given barge-in on and a message with a known event ID, when the person talks over it for two words, then exactly one record is sent for that event with interrupted true and the played and total numbers of robotelos/robotelos#197.
- Given queued messages dropped before anything was written, then one record each, with played 0.
- Given a choice question played in full, then one record is sent with played above 0.
- *(negative)* Given noise that the gateway does not treat as an interruption, then no record is sent.
- *(negative)* Given BARGE_IN=off, then no record is sent.
- *(negative)* Given a failed send, then the failure is logged, the session keeps running, and a spoken answer that depends on the record is not forwarded as an answer.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
