---
id: FR-013
type: functional-requirement
title: Roll out, promote, pause and roll back a release by cohort
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: []
priority: Should
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Roll out, promote, pause and roll back a release by cohort

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to roll out, promote, pause and roll back a release by cohort**, so that **I can try a new version on part of the traffic and back out quickly without touching work already in progress**.

**PROBLEM / GOAL**

A new agent version can be worse than the old one. Releasing it to everyone at once makes a bad version hit every customer; rolling back must not break conversations already running.

**Success metric(s).**

A rollback takes effect for new work without a redeployment, and changes 0 accepted runs.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a rollout **when** it is rolled back **then** only future admission changes.
- **Given** a paused rollout **when** new work arrives **then** it is admitted to the previous release.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> None.

## History
