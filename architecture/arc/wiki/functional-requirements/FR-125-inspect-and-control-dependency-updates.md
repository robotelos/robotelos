---
id: FR-125
type: functional-requirement
title: "Understand dependency updates and control how they are released"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-011-release-compiler]]","[[BB-012-rollouts-and-environments]]","[[BB-006-web-ui]]","[[BB-007-cli]]","[[BB-008-mcp-server]]"]
priority: Should
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Understand dependency updates and control how they are released

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to inspect what changed and choose how eligible dependency updates are prepared and released**, so that **I can manage automated updates with the same permissions, visibility and production controls as manual releases**.

Core impact, status and decision reasons are required by the Must-priority stories and quality goals. Expanded policy modes and complete adapter UX are Should-priority increments; no parallel rollout workflow is required.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a shared dependency edit, **when** an authorized administrator views impact or candidate details, **then** the affected agents/environments, version diff, initiating actor or automation, readiness, rollout state and rollback availability are visible without secret values.
- **Given** a rollout is blocked, paused, promoted or rolled back, **when** its status is inspected, **then** the recorded reason, matching evaluation and approval evidence or the missing prerequisite are visible.
- **Given** a dependency is explicitly pinned or follows eligible updates, **when** an administrator chooses an authorized update policy, **then** the platform distinguishes notifications, proposals and automatic candidate preparation; changing the policy does not itself change a serving revision.
- **Given** automatic preparation or evaluation is enabled, **when** production activation or promotion is requested, **then** the existing environment's authorization and evidence gates still apply.
- **Given** authorized callers inspect or operate on the same revision through the API, CLI, web UI or MCP, **when** the same operation is supported, **then** they see consistent identifiers, reasons and generation checks; unauthorized callers cannot bypass restrictions through another adapter.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
