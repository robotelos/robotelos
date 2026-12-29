---
id: FR-089
type: functional-requirement
title: The accounts, engine and gateway roles stop within a bound and report not ready first
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-216]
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

# The accounts, engine and gateway roles stop within a bound and report not ready first

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the accounts, engine and gateway roles to report not-ready first and then stop within a bound**, so that **rolling deployments don't drop work or hang**.

Issue: [robotelos#216](https://github.com/robotelos/robotelos/issues/216).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the accounts role with a native gRPC client that never ends its stream, When the role is cancelled, Then it returns within its documented bound and logs which step timed out. (negative: an open stream must not block the return)
- Given the accounts role is shutting down, When the platform readiness probe is requested, Then it answers not ready before the listener closes.
- Given the engine role receives SIGTERM, When its readiness probe is requested before the listener closes, Then it answers 503.
- Given a progress emitter whose sink blocks on every line, When the engine role stops, Then the stop returns within the overall bound and not after the sum of the per-line timeouts.
- Given a gateway whose data pool has a connection held by a stuck query, When the gateway closes, Then the close returns within its bound and logs the pool that did not close.
- Given a telemetry exporter for traces that hangs, When the flush runs, Then the metrics and log exporters still get their own share of the budget. (negative)
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-011-keep-the-platform-verifiably-correct]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
