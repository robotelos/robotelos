---
id: FR-048
type: functional-requirement
title: The playground offers the agents that have a rollout in the chosen environment
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-109]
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

# The playground offers the agents that have a rollout in the chosen environment

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the playground to offer the agents that have a rollout in the chosen environment**, so that **I test exactly what is deployed there**.

Issue: [robotelos#109](https://github.com/robotelos/robotelos/issues/109).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an install with no setting and support-triage deployed healthy in dev, when the playground opens for the account, then support-triage is listed with its environment.
- Given a draft agent with no rollout, when the playground opens, then it is not listed (negative).
- Given the setting is set, when the playground opens, then the page says the list comes from the setting, and the description does not claim deployed-only (negative control).
- Given the Control API fails to answer the rollout lookup, when the playground opens, then an error is shown and the setting's agents are not used silently (negative).

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
