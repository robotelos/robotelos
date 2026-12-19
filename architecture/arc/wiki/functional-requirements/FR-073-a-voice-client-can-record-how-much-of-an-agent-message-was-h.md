---
id: FR-073
type: functional-requirement
title: A voice client can record how much of an agent message was heard
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-195]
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

# A voice client can record how much of an agent message was heard

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **a voice client able to record how much of an agent message was heard**, so that **the platform knows what the person actually heard**.

Issue: [robotelos#195](https://github.com/robotelos/robotelos/issues/195).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a conversation with an agent message and a member who joined it, when the member sends mark_heard with played_ms <= total_ms, a total_ms under the cap and a word-boundary prefix as heard_text, then the receipt is accepted and one robotelos.heard event with a relation to the message is in the journal, on the memory store and on PostgreSQL.
- Given the same command_id is sent again, then the same receipt is returned and no second event is written.
- Given the message event before and after the marker, then its content, identity and position are identical.
- *(negative)* Given played_ms greater than total_ms, then the command is refused and the journal is unchanged.
- *(negative)* Given heard_text that is not a prefix of the message or that ends inside a word, then the command is refused and the journal is unchanged.
- *(negative)* Given a total_ms over the cap, then the command is refused.
- *(negative)* Given the target is a message of a person, or a message of another conversation, then the command is refused and the journal is unchanged.
- *(negative)* Given a sender who is not a member, then the answer is unknown_conversation and the journal is unchanged.
- … 1 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
