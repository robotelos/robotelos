---
id: FR-041
type: functional-requirement
title: The LiveKit tone and captions test runs in CI instead of skipping
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-77]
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

# The LiveKit tone and captions test runs in CI instead of skipping

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the LiveKit voice and captions test to run in CI instead of skipping itself**, so that **a broken voice path fails the build instead of passing silently**.

Issue: [robotelos#77](https://github.com/robotelos/robotelos/issues/77).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the CI run on main, When the job that runs `voice/livekit` finishes, Then the log shows `TestTheAgentsAudioAndCaptionsReachThePersonInTheRoom` as PASS, not SKIP, and so do the other two tests in `voice/livekit/e2e_test.go`.
- Given the LiveKit server is not reachable in that job, When the tests run, Then the job fails (negative): a missing server must not pass as a skip.
- Given a local run of `voice/scripts/e2e.ps1`, When it runs, Then the same tests still pass (no regression of the local path).

## Hierarchy

- **Parent:** [[FR-007-talk-to-agents-by-voice]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
