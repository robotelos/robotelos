---
id: FR-056
type: functional-requirement
title: The release robotelos links no server code, and dev up runs the released servers as child processes
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-139]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The release robotelos links no server code, and dev up runs the released servers as child processes

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the released CLI to contain no server code, with `dev up` running the released servers**, so that **the local stack runs the same binaries as production, without Docker**.

Issue: [robotelos#139](https://github.com/robotelos/robotelos/issues/139).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *(done, PR2)* Given fake server binaries that print their config, when dev up runs, then they start in order (migrations, data plane) and one config file exists per process.
- *(done, PR2)* Given a fake binary reporting a different version, when dev up runs, then it refuses before starting any process and names both versions.
- *(done, PR2)* Given a fake child that exits with an error during start, when dev up runs, then the other children are stopped and the command exits non-zero.
- *(done, PR2)* Given a running stack, when dev down runs twice, then all children have exited after the first run and the second run succeeds.
- *(done, PR2)* Windows job-object and Unix process-group paths are tested on their own platforms.
- *(PR3)* Given the CLI built without tags, when its dependency list is checked (architecture test), then the only server packages it links are the listed test command exceptions, and the list fails if an entry goes stale or a new package appears. No controlplane package remains.
- *(PR3)* Given robotelos-control-plane rotate-epoch --yes with the owner database URL, when run, then the epoch changes and every fleet revision is bumped, as db rotate-epoch did.
- *(by hand, once)* Given a machine with only the release archives and Docker for Postgres, when a person runs robotelos dev up, then the data plane answers on its address and logs/ holds its startup lines. Recorded in this issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
