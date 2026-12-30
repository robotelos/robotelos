---
id: FR-154
type: functional-requirement
title: "Find each restaurant once and keep every follow-up with its provider"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]", "[[QR-055-a-follow-up-reaches-only-the-provider-that-holds-the-item]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-153-use-several-booking-services-as-one]]"]
building-blocks: []
priority: Should
lane: backbone
order:
goal: ["[[GOAL-014]]", "[[GOAL-016]]"]
delivery:
delivery-checked:
---

# Find each restaurant once and keep every follow-up with its provider

## Story

As a [[STK-002-customer-or-represented-party]] **customer** I want **one list without duplicates, to be told which service takes my booking, and changes to go to that service**, so that **I never cancel or change at the wrong place**.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a restaurant that two services list **when** the customer searches **then** it appears once, and a difference is named only where it matters for the choice.
- **Given** a booking about to be made **when** the customer is asked for a yes **then** the question names the service that receives the data.
- **Given** a booking at one of two services **when** the customer asks how it stands, changes it or cancels it **then** only that service is called and it is named.
- **Given** a service that is no longer pinned or connected **when** the customer wants to cancel **then** they are told so, and no other service is called.
- **Given** an unclear outcome of a booking **when** another service offers the same restaurant **then** it is not tried.

## Hierarchy

- **Parent:** see `parent:`.

> [!note] Open points
> Restaurants are matched by name and address; two spellings stay two entries.

## History

- 2026-12-30: written from the conversation with the owner; not an implementation claim.
