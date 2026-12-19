---
id: FR-035
type: functional-requirement
title: Coverage and security scores show on the README and in Security
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-54]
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

# Coverage and security scores show on the README and in Security

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **coverage and security scores shown on the README and in GitHub Security**, so that **anyone can judge the project's test and security practice without running anything**.

Issue: [robotelos#54](https://github.com/robotelos/robotelos/issues/54).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *Given* PR #27 is merged to `main`, *when* someone opens the README on GitHub, *then* the ci, codecov and OpenSSF Scorecard badges render with a value. The Scorecard badge may show a value only after its first run on `main`.
- *Given* the coverage job has run on `main` with `CODECOV_TOKEN` set, *when* someone opens the repository on codecov.io, *then* a coverage figure for `main` is shown, and it matches the total reported in the job log.
- *Given* a pull request that changes only `README.md`, *when* CI runs, *then* `coverage floors` is skipped and `ready to merge` is green.
- *(negative)* *Given* a pull request that changes one Go file, *when* CI runs, *then* `coverage floors` runs and is not skipped.
- *(negative)* *Given* a pull request from a fork, which has no `CODECOV_TOKEN`, *when* the coverage job runs, *then* the upload step may fail, but the coverage job still passes or fails only on the floors in `.testcoverage.yml`.
- *Given* the Scorecard workflow has run on `main`, *when* someone opens the Security tab or https://scorecard.dev/viewer/?uri=github.com/robotelos/robotelos, *then* the Scorecard result is shown.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
