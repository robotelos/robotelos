---
id: FR-119
type: functional-requirement
title: "Automatically prepare agent candidates when dependencies change"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-011-release-compiler]]","[[BB-012-rollouts-and-environments]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]"]
delivery:
delivery-checked:
---

# Automatically prepare agent candidates when dependencies change

## Story

As a [[STK-003-agent-builder|agent builder]] I want **to have eligible dependency changes produce a new agent candidate or update proposal**, so that **I can evaluate the change without manually editing every affected agent**.

A candidate is an immutable configuration available for testing, not necessarily an active canary. Initial recommended policy is automatic preparation for eligible updates with existing explicit rollout controls; exact policy defaults remain open in [[ISS-002-confirm-effective-revision-and-quality-targets]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a new connection binding or customer-supplied credential version has been committed and made eligible for updates, **when** automatic processing completes, **then** each affected agent/environment has a candidate or proposal according to its update policy, with its initiating change and previous/new configuration diff. The serving configuration is unchanged.
- **Given** the same change is processed twice or a worker stops after creating some candidates, **when** processing resumes, **then** the remaining work completes without manual repair or duplicate effective revisions.
- **Given** a second dependency change or concurrent draft edit arrives while a candidate is being tested or approved, **when** the system prepares an update, **then** it preserves that candidate and records a separate proposal or an explicitly authorized supersession; approvals do not transfer to a different configuration.
- **Given** a dependency is missing, incompatible or has not arrived in a required fleet, **when** a candidate is prepared, **then** the administrator sees the blocking reason; no incomplete candidate is activated.
- **Given** the same dependency configuration is already published, **when** a duplicate or no-op update arrives, **then** it does not create another candidate or start another rollout.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
