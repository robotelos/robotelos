---
id: FR-014
type: functional-requirement
title: Attach a client to a running conversation with snapshot and replay
status: draft
created: 2026-12-08
updated: 2026-12-08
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
goal: []
delivery:
delivery-checked:
---

# Attach a client to a running conversation with snapshot and replay

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to attach a client to a running conversation with snapshot and replay**, so that **I can switch devices or reconnect and pick up exactly where I left off**.

**PROBLEM / GOAL**

A client that reconnects or a second device that joins has to see the same conversation state, without asking the person to repeat the last message and without restarting work.

**Success metric(s).**

The two-client attach scenario passes on every main run.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a running conversation **when** a second client attaches **then** it receives a snapshot at a committed watermark and the ordered events after its cursor, without resubmitting the last turn.
- **Given** a client disconnects **when** another attaches **then** both observe the same committed messages, progress and pending approval while execution continues once.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> None.

## History
