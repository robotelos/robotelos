---
id: FR-047
type: functional-requirement
title: The prompt content editor fits its card in the create wizard
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-108]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The prompt content editor fits its card in the create wizard

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the prompt editor to fit its card in the create wizard**, so that **I can write and read a long prompt comfortably**.

Issue: [robotelos#108](https://github.com/robotelos/robotelos/issues/108).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the Create Prompt wizard at 1360x820, when the Content step is open and multi-line text is typed, then the editor and its label lie inside the card and the form has no horizontal clipping.
- Given the same step, when Fullscreen is clicked, then the editor fills the window; when it is exited, the card shows the same text.
- Given empty content, when the user leaves the step, then the error border and message show inside the card (negative).

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
