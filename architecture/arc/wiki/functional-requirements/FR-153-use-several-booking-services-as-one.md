---
id: FR-153
type: functional-requirement
title: "Use several booking services as one"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]", "[[FR-154-find-each-restaurant-once-and-keep-every-follow-up-with-its]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: []
building-blocks: []
priority: Should
lane: backbone
order:
goal: ["[[GOAL-009]]", "[[GOAL-016]]"]
delivery:
delivery-checked:
---

# Use several booking services as one

## Story

As a [[STK-002-customer-or-represented-party]] **customer** I want **to book through whichever booking service has my restaurant**, so that **I do not have to know which service that is**.

**PROBLEM / GOAL**

Restaurants are listed with different booking services, partly with several. Each has its own interface and data model. The agent sees one model and one set of capabilities (ADR 0058, ADR 0069).

**Success metric(s).**

The same booking, status and cancel scenarios pass against two unrelated mock services without a change to the agent.

**Scope.** in: search, availability, booking, status and cancellation of a table through two or more services; the same pattern for a person's accounts of mail, calendar and documents · out: a connection to a real service, merging of mail, events or documents.

## Hierarchy

- **Parent:** see `parent:`.
- **Children:** [[FR-154-find-each-restaurant-once-and-keep-every-follow-up-with-its]]

> [!note] Open points
> No service was tried with an account. No public interface of DISH was found. Tracked in [robotelos#1149](https://github.com/robotelos/robotelos/issues/1149).

## History

- 2026-12-30: written from the conversation with the owner; not an implementation claim.
