---
id: FR-069
type: functional-requirement
title: Audit PostgreSQL locking, migration coordination and graceful shutdown
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-175]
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

# Audit PostgreSQL locking, migration coordination and graceful shutdown

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **an audit of PostgreSQL locking, migration coordination and graceful shutdown**, so that **the gaps that can stall or corrupt work are known and ticketed**.

Issue: [robotelos#175](https://github.com/robotelos/robotelos/issues/175).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Document file/line evidence and classify each finding as already correct, actionable bug or deferred risk.
- Regression tests reproduce any confirmed locking/deadlock/cancellation or shutdown defect using PostgreSQL integration tests where needed.
- Verify graceful termination respects Kubernetes grace period and leaves no orphaned ownership or goroutines.
- Do not duplicate realtime work in #151 or CLI release architecture in #139; link follow-up findings.
- Update architecture/runbook documentation with verified behavior.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
