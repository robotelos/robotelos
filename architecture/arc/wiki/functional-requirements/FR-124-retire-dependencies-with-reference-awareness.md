---
id: FR-124
type: functional-requirement
title: "Prevent deletion of dependency versions still needed by agents"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-011-release-compiler]]","[[BB-012-rollouts-and-environments]]","[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]"]
delivery:
delivery-checked:
---

# Prevent deletion of dependency versions still needed by agents

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to know whether a dependency version can be safely retired or removed**, so that **I do not accidentally break a serving agent, a valid rollback or an ongoing execution**.

Mandatory deletion guards protect the rollout promise. Automated housekeeping and rich retirement UI are follow-ups. See [[DR-033-version-retention-unused-old-versions-are-purged-by-a-housek]] and [[ISS-002-confirm-effective-revision-and-quality-targets]] for existing retention rules and unresolved limits.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** credential v2 is needed by a stable or candidate revision, an authorized rollback target or an eligible active execution, **when** normal deletion is requested, **then** deletion is blocked and the administrator can see the references that prevent it.
- **Given** a version is no longer needed and retention policy permits removal, **when** ordinary retirement completes, **then** it becomes unavailable to future revision preparation and the existing housekeeping policy may purge it.
- **Given** deletion and a new admission or rollback occur concurrently, **when** the operations complete, **then** either the dependency is retained for the authorized reference or the operation using it is refused; no accepted work receives an already-deleted version.
- **Given** an applicable fleet is offline or was restored and its reference state is unverified, **when** ordinary purge is requested, **then** the platform keeps the version and reports the missing closure acknowledgment. Revocation and mandatory erasure use their authorized emergency paths.
- **Given** mandatory erasure, emergency revocation or external invalidation, **when** the dependency is no longer authorized or usable, **then** safety takes precedence over normal retention and affected configurations are marked unavailable; no unsafe rollback is offered.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
