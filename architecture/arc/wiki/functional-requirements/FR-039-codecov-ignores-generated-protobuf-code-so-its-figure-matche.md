---
id: FR-039
type: functional-requirement
title: Codecov ignores generated protobuf code, so its figure matches the gate
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-65]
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

# Codecov ignores generated protobuf code, so its figure matches the gate

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **Codecov to ignore generated protobuf code**, so that **the coverage figure people see matches the figure our gate enforces**.

Issue: [robotelos#65](https://github.com/robotelos/robotelos/issues/65).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *Given* `codecov.yml` is on `main`, *when* the coverage job uploads the profile for `main`, *then* the Codecov figure for `main` is at least 86% (the reported figure without generated code is 86.3%; not checked until the upload runs).
- *Given* this change, *when* someone runs `git diff` on `.testcoverage.yml`, *then* the file is unchanged.
- *(negative)* *Given* a hand-written Go file with no tests in a package that is not generated, *when* the Codecov report is built, *then* its lines still count as missed.
- *Given* this change, *when* CI runs on the pull request, *then* every check that ran before still runs and passes.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
