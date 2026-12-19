---
id: FR-123
type: functional-requirement
title: "Stop use of a compromised credential immediately where revocation is applied"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-008-manage-secrets-and-credentials-safely]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-012-rollouts-and-environments]]","[[BB-013-fleet-sync]]","[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Stop use of a compromised credential immediately where revocation is applied

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to revoke one credential version without waiting for any agent rollout**, so that **I can stop unsafe use of the compromised credential even if several agents or executions still reference it**.

Extends [[FR-072-a-revoked-fleet-secret-version-stops-resolving-and-its-state]] to the agent lifecycle. Generic secret lookup may have current-version semantics, but an execution with an exact version pin must not use that fallback. Already-sent external requests cannot be recalled by local revocation.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** credential v3 is pinned by stable, candidate and running revisions, **when** an authorized administrator revokes v3 and a fleet durably applies that revocation, **then** subsequent use/resolution of v3 is denied, including cached paths, and no other version is silently substituted.
- **Given** a disconnected fleet, **when** its bounded offline authorization expires before revocation can be received, **then** it fails closed according to policy and the administrator can see that revocation has not yet been applied there.
- **Given** an administrator inspects affected revisions, **when** revocation is recorded, **then** the platform reports blocked revisions and per-fleet revocation state; if an eligible replacement exists, it can prepare a new agent candidate through the ordinary update workflow.
- **Given** a rollback target requires v3, **when** rollback is requested, **then** it is rejected even if the historical configuration is retained.
- **Given** an unauthorized principal attempts revocation, **when** the request is made, **then** it is denied and neither credential nor rollout state changes.

## Hierarchy

- **Parent:** [[FR-008-manage-secrets-and-credentials-safely]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
