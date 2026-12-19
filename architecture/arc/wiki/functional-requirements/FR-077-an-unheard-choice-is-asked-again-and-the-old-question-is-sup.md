---
id: FR-077
type: functional-requirement
title: An unheard choice is asked again, and the old question is superseded
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-201]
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

# An unheard choice is asked again, and the old question is superseded

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **a choice I didn't hear to be asked again, replacing the old question**, so that **I can still answer, and the old question can't be acted on**.

Issue: [robotelos#201](https://github.com/robotelos/robotelos/issues/201).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a refused spoken answer to an unheard choice, when the agent turn raises the choice again, then the obligation has a higher version and is open, and the earlier version has status superseded.
- Given an answer sent to the superseded version, then it is refused as STALE.
- *(negative)* Given a tap that answers the choice, then the mock agent does not raise the choice again.
- *(negative)* Given a choice that was heard and answered, then it is not raised again.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
