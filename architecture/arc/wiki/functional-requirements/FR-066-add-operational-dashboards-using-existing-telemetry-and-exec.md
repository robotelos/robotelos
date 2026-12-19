---
id: FR-066
type: functional-requirement
title: Add operational dashboards using existing telemetry and execution projections
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-172]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Add operational dashboards using existing telemetry and execution projections

## Story

As a [[STK-005-operator|operator]] I want **operational dashboards built from existing telemetry and execution data**, so that **I can watch the platform's health without extra tooling**.

Issue: [robotelos#172](https://github.com/robotelos/robotelos/issues/172).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Dashboard distinguishes no data, stale data and zero values; units, time ranges and definitions are explicit.
- All aggregations respect account scope and avoid unbounded queries or cardinality growth.
- Fixture tests validate counts and distributions; charts have accessible text/table equivalents.
- Usage/cost is labeled estimated when appropriate; no invented metrics or sensitive payloads.
- Document data sources and performance budget.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
