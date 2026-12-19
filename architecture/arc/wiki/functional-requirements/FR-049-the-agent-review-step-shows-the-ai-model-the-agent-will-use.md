---
id: FR-049
type: functional-requirement
title: The agent review step shows the AI model the agent will use
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-110]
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

# The agent review step shows the AI model the agent will use

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the review step of Create Agent to show the AI model the agent will use**, so that **I can check the model before I create the agent**.

Issue: [robotelos#110](https://github.com/robotelos/robotelos/issues/110).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a model chosen in the Model step, when Review opens, then the review shows that model's name.
- Given no model chosen, when Review opens, then the review says the newest active model is used, and not "Not provided" (negative).
- Given the agent is created, then the model it uses is the one the review showed (negative: no mismatch).

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
