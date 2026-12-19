---
id: FR-096
type: functional-requirement
title: The two Rounds scenario tests pass in the coverage check on every open PR
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-249]
stereotype: agile
level: story
parent: ["[[FR-011-keep-the-platform-verifiably-correct]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# The two Rounds scenario tests pass in the coverage check on every open PR

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the two Rounds scenario tests to pass in the coverage check on every open PR**, so that **a change can't break those scenarios unnoticed**.

Issue: [robotelos#249](https://github.com/robotelos/robotelos/issues/249).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a pull request whose head contains commit 3cfd587 or a later commit of origin/main, when the coverage floors check runs on it, then the package line for `runtime/internal/scenarios` shows `ok` and neither test is reported as failed.
- Given that same head, when someone runs `go test -tags=integration -count=10 -run 'TestRoundsFiveValuesAreOneRound|TestRoundsAValueThatWasCutAloneStillHoldsItsStep' -timeout 30m ./runtime/internal/scenarios` (how the test database is provided is not checked), then all 10 runs pass.
- Given three consecutive coverage floors runs on open pull requests that contain 3cfd587 or a later commit, when they finish, then none reports these two tests as failed. (positive)
- Given a pull request whose head does not contain 3cfd587, when the coverage floors check runs on it, then it reports these two tests as failed. This documents the cause and is expected to fail until the branch is updated. (negative)
- Given the time rule in `runtime/internal/planning/taskplanner/grounding.go`, when the change is reviewed, then the diff does not touch it. (negative)

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
