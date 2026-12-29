---
id: FR-013
type: functional-requirement
title: Roll out, promote, pause and roll back a release by cohort
status: draft
created: 2026-12-08
updated: 2026-12-29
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

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to roll out, promote, pause and roll back a release by cohort**, so that **I can try a new version on part of the traffic and back out quickly without stopping a step already started**.

**PROBLEM / GOAL**

A new agent version can be worse than the old one. Releasing it to everyone at once makes a bad version hit every customer; rolling back must not break conversations already running.

**Success metric(s).**

A rollback takes effect for new work, and for goals at their next safe point, without a redeployment, and changes 0 steps already started.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a rollout **when** it is rolled back **then** future admission changes, and goals and standing goals move back at their next safe point. A step already started is not changed.
- **Given** a paused rollout **when** new work arrives **then** it is admitted to the previous release.
- **Given** a rollout with a candidate **when** an assistant is chosen **then** the share counts persons (instances), not conversations ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md) decision 3). The split of goal runs is stable per owner for every agent. A chat with exactly one principal uses the owner's cohort. A chat with several principals keeps the per-conversation split ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8). Built today only for a personal assistant's direct conversation.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> None.

## History
