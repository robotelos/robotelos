---
id: FR-117
type: functional-requirement
title: "Publish a fixed agent configuration with exact dependency versions"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]]"]
building-blocks: ["[[BB-010-resource-management]]","[[BB-011-release-compiler]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]"]
delivery:
delivery-checked:
---

# Publish a fixed agent configuration with exact dependency versions

## Story

As a [[STK-003-agent-builder|agent builder]] I want **to publish an agent configuration that records exactly which versions of its dependencies it uses**, so that **I can test, deploy and restore the same configuration without a dependency changing underneath it**.

An effective agent revision means the compiled release together with the exact dependency versions for one environment. It is not the rollout generation or a new authored definition. See [[SOL-015-dependency-aware-agent-progressive-delivery]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** an agent uses prompt v3, model v2 and an MCP server with production URL binding v4 and credential v2, **when** the builder publishes it for production, **then** its effective revision records those exact versions, the compiled release identity and the environment. The published configuration cannot be edited in place.
- **Given** only the production URL binding changes from v4 to v5, **when** the new configuration is published, **then** it has a new effective revision even though the authored agent version and compiled release are unchanged. The previous revision still references v4.
- **Given** the same agent, environment, compiled artifact and resolved configuration, **when** publication is repeated, **then** the platform returns the same effective revision identity rather than creating a duplicate.
- **Given** a published release is promoted from staging to production, **when** a production candidate is prepared, **then** the compiled artifact stays unchanged and production dependency versions are resolved and recorded separately; staging credentials are not reused.
- **Given** a new customer-supplied key or changed identity binding, **when** the update is published, **then** the new version is recorded without exposing its value. Routine renewal of OAuth/STS/certificates or encryption rewrap does not change the logical dependency version.

## Hierarchy

- **Parent:** [[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
