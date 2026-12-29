---
id: FR-045
type: functional-requirement
title: The pause cause of a failed stop check is named in the report
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-98]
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

# The pause cause of a failed stop check is named in the report

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the report of a failed barge-in stop check to name what made the agent pause**, so that **we can tell whether it reacted to the person's voice or to the speech recognizer**.

Issue: [robotelos#98](https://github.com/robotelos/robotelos/issues/98).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a run where `agent_paused_and_resumed` fails, When the report is printed, Then the failure line names the cause and the onset-to-pause time in ms (negative: a run whose cause is not recorded says "cause not recorded"; it does not guess).
- Given the change, When the full chain runs with `BARGE_IN=on` and `off`, Then every verdict is the same as on main.

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
