---
id: FR-118
type: functional-requirement
title: "Automatically identify affected agents and environments"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-011-release-compiler]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]"]
delivery:
delivery-checked:
---

# Automatically identify affected agents and environments

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to see which agents and environments will be affected by a dependency update**, so that **I can change a shared dependency once without overlooking consumers or accidentally updating unrelated agents**.

Impact discovery is automatic even when the update policy requires manual approval. It is not publication or production rollout. A dependency may be direct or reached through a capability, model or MCP server.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** Concierge and Travel use the same restaurant MCP server indirectly through a capability, while Billing does not, **when** the restaurant connection version changes, **then** the platform identifies Concierge and Travel in every affected environment and not Billing.
- **Given** a production-specific binding overrides a binding for all environments, **when** the shared binding changes, **then** production is excluded if its effective configuration is unchanged.
- **Given** production inherits the shared binding, **when** an override is added or an existing override is removed, **then** impact identifies the production consumers whose binding changes, even when the new binding had no previous consumers.
- **Given** one agent follows eligible dependency updates and another is explicitly fixed to an older version, **when** a newer version is available, **then** both relevant consumers are discoverable, but their results distinguish an eligible configuration change from an available update requiring a pin change. Neither fixed pins nor unrelated configurations are changed.
- **Given** an authorized administrator requests impact, **when** the results are returned, **then** they include the affected agent, environment, dependency path, old/new versions and why it is eligible, fixed or blocked; inaccessible tenants and resources are not disclosed.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
