---
id: FR-008
type: functional-requirement
title: Manage secrets and credentials safely
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-001-control-plane]]", "[[BB-004-fleet-agent]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
delivery:
delivery-checked:
---

# Manage secrets and credentials safely

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to store and revoke credentials for my fleets without exposing them**, so that **agents use only credentials that are granted and still valid**.

**PROBLEM / GOAL**

Agents act with credentials for external services. A leaked or stale credential lets someone act as the customer, so credentials must be stored encrypted, scoped to a fleet and revocable at once.

Sources: robotelos secrets issues; ADR 0016.

**Success metric(s).**

No objective yet. Proposed measure: 0 plaintext credentials in the database, logs or releases, and a revoked credential is refused on the next call. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-052-a-person-can-store-a-credential-in-a-fleet-through-a-signed]], [[FR-071-a-fleet-s-own-intake-stores-a-credential-once-for-a-valid-gr]], [[FR-072-a-revoked-fleet-secret-version-stops-resolving-and-its-state]].

> [!note] Open points
> The measure was proposed by the agent and confirmed by the owner on 2026-12-08.

## History
