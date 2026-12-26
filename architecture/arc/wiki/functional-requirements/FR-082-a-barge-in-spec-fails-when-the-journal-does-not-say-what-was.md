---
id: FR-082
type: functional-requirement
title: A barge-in spec fails when the journal does not say what was heard
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-206]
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

# A barge-in spec fails when the journal does not say what was heard

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the barge-in test to fail when the journal doesn't record what was heard**, so that **the heard-state feature can't silently regress**.

Issue: [robotelos#206](https://github.com/robotelos/robotelos/issues/206).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given barge-in on, when interrupt.json runs, then the check passes when the record's played length is within the stated tolerance of the caller's measured agent audio.
- Given BARGE_IN=off, when interrupt.json runs, then it fails on this check only.
- *(negative)* Given a text channel run, then the check reports "not applicable", not passed.
- *(negative)* Given a negative tolerance in a spec, then the spec lint rejects it.
- *(negative)* Given a run with no record, then the check fails and the report names the missing record.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
