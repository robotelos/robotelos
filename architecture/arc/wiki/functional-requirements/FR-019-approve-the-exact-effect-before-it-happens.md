---
id: FR-019
type: functional-requirement
title: Approve the exact effect before it happens
status: draft
created: 2026-12-08
updated: 2026-12-12
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]]","[[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]]"]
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

# Approve the exact effect before it happens

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to approve the exact effect before it happens**, so that **nothing that matters happens without my consent, and my consent can't be reused for something else**.

**PROBLEM / GOAL**

Some effects (payments, bookings, messages to others) need a person's approval. An approval must bind to exactly that effect, by that actor, before it expires, and only once.

**Success metric(s).**

Approvals consumed twice or for a different effect: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** an approval **when** it is consumed **then** it binds to the actor, the effect fingerprint, the policy and the expiry, and cannot be used twice.

- **Given** an approved effect waits or is retried **when** its material parameters, grant validity or current authorization change **then** it is checked again at dispatch; stale approval does not authorize a new effect, and a prior ambiguous effect is reconciled rather than guessed.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> None.

## History

- 2026-12-11: proposed dispatch-time revalidation and replay constraints from [robotelos #389](https://github.com/robotelos/robotelos/issues/389).
