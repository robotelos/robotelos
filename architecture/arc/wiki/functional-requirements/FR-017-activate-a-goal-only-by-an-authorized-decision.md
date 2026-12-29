---
id: FR-017
type: functional-requirement
title: Activate a goal only by an authorized decision
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-003-have-goals-pursued-through-planned-tasks]]"]
building-blocks: []
priority: Should
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Activate a goal only by an authorized decision

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to activate a goal only by an authorized decision**, so that **asking again, or a message that only sounds like a request, never starts duplicate or unwanted work**.

**PROBLEM / GOAL**

A model reading a conversation may think a goal was requested when it wasn't, or the person may repeat a request that is already being handled. Only an authorized, checked decision may start work.

**Success metric(s).**

Duplicate goals created by a repeated request: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a goal already satisfied **when** the person asks again **then** no duplicate work is created.
- **Given** a turn with no verified principal **when** work is requested **then** no goal starts and the agent says so in words. Questions are still answered ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 2). Not built yet.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> None.

## History
