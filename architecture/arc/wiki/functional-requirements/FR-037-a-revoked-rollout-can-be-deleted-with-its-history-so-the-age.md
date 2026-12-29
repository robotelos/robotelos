---
id: FR-037
type: functional-requirement
title: A revoked rollout can be deleted with its history, so the agent can be deleted
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-63]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A revoked rollout can be deleted with its history, so the agent can be deleted

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to delete a revoked rollout together with its history**, so that **I can remove an agent I no longer use**.

Issue: [robotelos#63](https://github.com/robotelos/robotelos/issues/63).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an `ACTIVE` rollout, when delete is called, then `FAILED_PRECONDITION` ("revoke the rollout first") and no row is removed. (negative)
- Given a `REVOKED` rollout with revisions and observations, when delete is called, then the rollout, its revisions and observations are gone, and exactly one `rollout.delete` audit record and one `rollout.deleted` event exist.
- Given a rollout already deleted, when delete is called again, then `NOT_FOUND`. (negative)
- Given a stale `expected_generation`, when delete is called, then `ABORTED`. (negative)
- Given an agent in another account, when delete is called, then `NOT_FOUND`. (negative)
- Given a revoked rollout in one environment and an active one in another, when the revoked one is deleted, then the active one is unchanged.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
