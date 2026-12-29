---
id: FR-021
type: functional-requirement
title: Reconcile an ambiguous effect instead of retrying it
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: []
priority: Must
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Reconcile an ambiguous effect instead of retrying it

## Story

As a [[STK-005-operator|operator]] I want **to reconcile an ambiguous effect instead of retrying it**, so that **an external change is never done twice or reported as done when nobody knows**.

**PROBLEM / GOAL**

A process can fail after an external provider made a change but before Robotelos stored the answer. Retrying could duplicate it, and assuming success could be wrong.

**Success metric(s).**

Duplicate bookings in the commit-then-crash fault test: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a fault after the provider committed but before the response is stored **when** the run recovers **then** the effect is UNKNOWN, is reconciled by idempotency key or evidence, and causes no duplicate booking.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** none.

> [!note] Open points
> None.

## History
