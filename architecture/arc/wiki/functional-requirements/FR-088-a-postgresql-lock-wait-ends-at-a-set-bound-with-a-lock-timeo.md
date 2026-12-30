---
id: FR-088
type: functional-requirement
title: A PostgreSQL lock wait ends at a set bound with a lock-timeout error
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-215]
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

# A PostgreSQL lock wait ends at a set bound with a lock-timeout error

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **every PostgreSQL lock wait to end at a set bound with a clear error**, so that **a stuck lock holder can't block requests, migrations or workers for minutes**.

Issue: [robotelos#215](https://github.com/robotelos/robotelos/issues/215).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a second database session holds a row lock that a control-plane transaction needs, When the transaction waits, Then it returns a lock-timeout error within the configured bound. (PostgreSQL integration test, `-tags=integration`.)
- Given a second session holds a row lock that the retention purge needs, When the sweep runs, Then the sweep returns within the bound and the affected row is skipped or reported, not waited on.
- Given a second session holds a lock that blocks a migration statement, When the migration runs, Then the statement fails with a lock-timeout error within the bound and the migration is not recorded as applied.
- Given a second session holds the migration advisory lock, When a second migrate run starts, Then it returns a lock error within the bound and does not wait for the full 2 minute command timeout.
- Given a second session holds the row that a conversation lease extension updates, When the extension runs, Then it returns an error within the bound and does not report the lease as extended.
- (negative) Given a holder releases its lock 1 second before the bound, When the waiter runs, Then the waiter succeeds and no timeout error is returned.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
