---
id: FR-012
type: functional-requirement
title: Publish an immutable release and pin it to new work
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

# Publish an immutable release and pin it to new work

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to publish an immutable release and pin it to new work**, so that **a published release never changes, each step runs on exactly one recorded release, and I can always tell which version produced a result**.

**PROBLEM / GOAL**

If a published agent could change in place, a run started under it might behave differently halfway through, and nobody could reproduce what it did.

**Success metric(s).**

Steps that ran on a release other than the one recorded for them: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a published release **when** it is changed **then** a new version is created and the published one stays unchanged.
- **Given** work admitted under release 1 **when** release 2 is promoted **then** a step already started finishes on release 1, and goals and standing goals move to the eligible release at their next safe point ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8, not built yet for goals). A short conversation of an ordinary agent may finish on release 1.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> None.

## History
