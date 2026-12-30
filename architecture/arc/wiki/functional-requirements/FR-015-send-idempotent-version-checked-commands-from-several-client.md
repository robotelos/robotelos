---
id: FR-015
type: functional-requirement
title: Send idempotent, version-checked commands from several clients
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

# Send idempotent, version-checked commands from several clients

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to send idempotent, version-checked commands from several clients**, so that **a double click, a retry or a second device never triggers the same action twice**.

**PROBLEM / GOAL**

Networks resend, people click twice, and two clients may act on the same question. Without idempotent, version-checked commands, one intent could become two bookings.

**Success metric(s).**

Duplicate deliveries that cause a second effect: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** the same command delivered twice **when** both arrive **then** one receipt is recorded and the effect happens once.
- **Given** a stale version on an action **when** it is sent **then** it is refused.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> None.

## History
