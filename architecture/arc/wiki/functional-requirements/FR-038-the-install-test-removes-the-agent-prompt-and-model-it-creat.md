---
id: FR-038
type: functional-requirement
title: The install test removes the agent, prompt and model it creates
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-64]
stereotype: agile
level: story
parent: ["[[FR-011-keep-the-platform-verifiably-correct]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The install test removes the agent, prompt and model it creates

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the install test to remove the agent, prompt and model it creates**, so that **test environments don't fill up with leftovers**.

Issue: [robotelos#64](https://github.com/robotelos/robotelos/issues/64).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a successful install test run, when the test ends, then the agent, prompt and model it created no longer exist.
- Given cleanup fails for one resource, when the test ends, then the test fails and names that resource. (negative)
- Given a previous run left nothing behind, when the test runs again, then it passes without touching resources from earlier runs.
- Given the gateway after cleanup, when a request for that agent is sent, then it is refused. (negative)

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
