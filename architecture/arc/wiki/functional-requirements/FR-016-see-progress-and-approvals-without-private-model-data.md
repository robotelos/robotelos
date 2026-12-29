---
id: FR-016
type: functional-requirement
title: See progress and approvals without private model data
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Must
lane: backbone
order:
goal: ["[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# See progress and approvals without private model data

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to see progress and approvals without private model data**, so that **I can follow what the agent is doing for me without seeing internal reasoning or secrets**.

**PROBLEM / GOAL**

People want to see progress and answer approvals, but model reasoning, tool inputs and secrets must never leak into what clients see.

**Success metric(s).**

Projected timelines that contain model reasoning, tool inputs or secrets: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a projected timeline **when** it is read **then** it shows message parts, task progress, pending input and approvals, and no model reasoning, tool inputs or secrets.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> None.

## History
