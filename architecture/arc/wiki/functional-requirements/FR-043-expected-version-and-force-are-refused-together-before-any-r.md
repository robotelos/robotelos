---
id: FR-043
type: functional-requirement
title: --expected-version and --force are refused together before any request is sent
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-96]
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

# --expected-version and --force are refused together before any request is sent

## Story

As a [[STK-003-agent-builder|agent builder]] I want **`--expected-version` and `--force` refused together before anything is sent**, so that **I can't send a contradictory change by mistake**.

Issue: [robotelos#96](https://github.com/robotelos/robotelos/issues/96).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *Given* `model update <account-id> <model-id> --expected-version 2 --force`, *when* the command runs, *then* it exits with an error that names both `--expected-version` and `--force`, and no request is sent.
- *Given* `channel update <account-id> <channel-id> --spec-file <file> --expected-version 2 --force`, *when* the command runs, *then* it exits with the same kind of error and no request is sent.
- *Given* `channel delete <account-id> <channel-id> --yes --expected-version 2 --force`, *when* the command runs, *then* it exits with the same kind of error and no request is sent.
- *Given* `model update <account-id> <model-id> --expected-version 2`, *when* the command runs, *then* the request carries expected version 2 and `force` unset (not a regression).
- *Given* `model update <account-id> <model-id> --force`, *when* the command runs, *then* the request carries `force` set and no expected version (not a regression).
- *(negative)* *Given* `--expected-version 0 --force` or `--expected-version abc --force`, *when* the command runs, *then* it exits with an error and no request is sent.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
