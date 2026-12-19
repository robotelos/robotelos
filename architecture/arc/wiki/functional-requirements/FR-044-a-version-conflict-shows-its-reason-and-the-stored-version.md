---
id: FR-044
type: functional-requirement
title: A version conflict shows its reason and the stored version
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-97]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A version conflict shows its reason and the stored version

## Story

As a [[STK-003-agent-builder|agent builder]] I want **a version conflict to show its reason and the stored version**, so that **I know how to fix the conflict without guessing**.

Issue: [robotelos#97](https://github.com/robotelos/robotelos/issues/97).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *Given* a fake whose `UpdateModel` returns ABORTED with message `conflict: the model is at version 2, not 1: reload it and apply again` and an `ErrorInfo` with reason `VERSION_CONFLICT` and metadata `current_version` = `2`, *when* `model update <account-id> <model-id> --expected-version 1` runs, *then* the error text contains `VERSION_CONFLICT` and `2`, and still contains the original message.
- *Given* the same fake, *when* `channel update` runs against a stale version, *then* the error text contains `VERSION_CONFLICT` (the same function serves every platform command).
- *(negative)* *Given* a fake that returns ABORTED with no `ErrorInfo`, *when* any platform command runs, *then* the error text is the same as before this change (`Aborted: <message>`).
- *(negative)* *Given* a fake that returns ABORTED with an `ErrorInfo` whose reason is not `VERSION_CONFLICT`, *when* the command runs, *then* the error text names that reason and does not say that the version conflicted.
- *Given* the existing CLI tests, *when* the suite runs, *then* they pass unchanged, except any test that pins the exact text of a conflict error, which is updated in the pull request.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
