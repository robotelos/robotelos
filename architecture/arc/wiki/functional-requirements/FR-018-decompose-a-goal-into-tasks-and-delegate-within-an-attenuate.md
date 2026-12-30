---
id: FR-018
type: functional-requirement
title: Decompose a goal into tasks and delegate within an attenuated grant
status: draft
created: 2026-12-08
updated: 2026-12-15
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
goal: ["[[GOAL-016-an-open-ecosystem-of-reusable-agent-capabilities]]","[[GOAL-019-accountable-collaboration-between-specialized-agents]]"]
delivery:
delivery-checked:
---

# Decompose a goal into tasks and delegate within an attenuated grant

## Story

As a [[STK-003-agent-builder|agent builder]] I want **to decompose a goal into tasks and delegate within an attenuated grant**, so that **a large request is split into checked steps, and work handed to a sub-agent can never do more than the parent was allowed to**.

**PROBLEM / GOAL**

Big goals need several steps, and some steps are better done by a specialised agent. A delegated step must not gain rights, budget or a different release along the way.

**Success metric(s).**

Delegated tasks that exceed the parent's capability or budget: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** one goal **when** it is planned **then** it produces tasks, and a delegated task runs as a pinned child execution with attenuated capability and budget.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> None.

## History
