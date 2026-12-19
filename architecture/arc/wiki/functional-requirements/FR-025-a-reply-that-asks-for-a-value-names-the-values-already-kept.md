---
id: FR-025
type: functional-requirement
title: A reply that asks for a value names the values already kept
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-41]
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

# A reply that asks for a value names the values already kept

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **the agent to remember the values I already gave when it asks for the missing one**, so that **I am not asked again for something I already said**.

Issue: [robotelos#41](https://github.com/robotelos/robotelos/issues/41).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given "at 8 pm" kept and a day still asked, when the narrator is told the open question, then the fact lists the time under `kept` with `20:00` and asks only for the day.
- Given nothing kept, then the fact has no `kept` member. (negative)
- Given the same state on a turn that answers nothing, then the same `kept` list is in the fact.
- Given the narrator's reply in the three narrator cases, then it asks for no kept field in 3 of 3 runs.
- Given the committed narrator baseline, then no case gets worse.
- Live, `qwen3:8b`, three runs of "Please book a table for four.", "at 8 pm", "on the 31st of February", "on Friday": the third reply asks only for the day; the booking is Friday 20:00 after the confirmation. Technical errors reported apart.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
