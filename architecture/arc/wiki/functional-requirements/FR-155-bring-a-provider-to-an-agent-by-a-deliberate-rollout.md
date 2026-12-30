---
id: FR-155
type: functional-requirement
title: "Bring a provider to an agent by a deliberate rollout"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]", "[[DR-072-an-adapter-never-holds-a-provider-credential]]", "[[FR-121-check-dependency-readiness-in-target-fleets]]"]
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

# Bring a provider to an agent by a deliberate rollout

## Story

As a [[STK-005-operator]] **operator** I want **to add a provider and its credentials and roll it out to chosen agents**, so that **nothing new appears by itself and fails in front of a customer**.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a new adapter that is deployed and entered in the catalog **when** no release pins it **then** no agent uses it.
- **Given** a release that pins a provider **when** the target fleet lacks the provider or one of its credentials **then** the release is refused before it serves.
- **Given** a rolled out release **when** it is rolled back **then** bookings made with the removed provider can still be asked about and cancelled, or the operator is warned before.
- **Given** a rotated client secret **when** the next call is made **then** it uses the new one, without a release and without a restart.

## Hierarchy

- **Parent:** see `parent:`.

> [!note] Open points
> The engine does not read agent releases yet ([robotelos#1071](https://github.com/robotelos/robotelos/issues/1071)).

## History

- 2026-12-30: written from the conversation with the owner; not an implementation claim.
