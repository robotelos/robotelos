---
id: FR-001
type: functional-requirement
title: Manage agents and releases declaratively
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-001-control-plane]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]","[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
delivery:
delivery-checked:
---

# Manage agents and releases declaratively

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to manage agents, models, prompts, skills, environments and rollouts as versioned declarative resources**, so that **new work runs on the release I chose and a rollback never changes a step already started**.

**PROBLEM / GOAL**

Agents change often, but work that a customer already started must finish a started step on the version it began with. Without versioned, declarative resources, a change or rollback could alter running work, and nobody could say which version produced a given result.

Sources: PRD 5.1; acceptance outcome 3.

**Success metric(s).**

PRD acceptance outcome 3 is demonstrated: a version is published and pinned, and promotion and rollback change only new work and, for goals, the next safe point ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md)). Measured as the number of steps that ran on a release other than their recorded one; target 0. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]], [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]], [[FR-037-a-revoked-rollout-can-be-deleted-with-its-history-so-the-age]], [[FR-094-a-prompt-or-skill-name-identifies-one-resource-in-its-accoun]], [[FR-095-no-named-resource-takes-a-uuid-shaped-name]].

> [!note] Open points
> No success metric in the sources.

## History
