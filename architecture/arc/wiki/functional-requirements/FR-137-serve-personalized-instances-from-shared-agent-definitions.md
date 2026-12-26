---
id: FR-137
type: functional-requirement
title: "Serve personalized instances from shared agent definitions"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-127-discover-and-resume-the-primary-assistant-conversation]]","[[FR-134-upgrade-an-assistant-without-losing-identity-or-work]]"]
tags: [functional-requirement, issue-642]
stereotype: agile
level: feature
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-015-economical-operation-at-scale]]"]
delivery:
delivery-checked:
---

# Serve personalized instances from shared agent definitions

## Story
As an [[STK-003-agent-builder]] I want to publish one concierge definition for many eligible principals, so each receives a personal assistant without creating a definition or deployment per customer.

**PROBLEM / GOAL** A shared definition describes behavior. The personal logical assistant belongs to a verified principal within the authorized account and environment; its identity survives reconnect and release changes.

**Success metric(s).** [[GOAL-022-personalize-shared-agent-definitions-at-scale]], [[QR-046-personalization-is-isolated-and-reproducible]].

**Scope.** Opt-in principal-scoped mode; preserve owner-only authored agents and session, group and task/A2A modes.

## Hierarchy
- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** [[FR-138-resolve-typed-personalization-and-conditional-capabilities]], [[FR-139-preserve-represented-principal-through-execution]], [[FR-140-resolve-principal-bound-resources-with-current-authority]], [[FR-141-manage-personal-assistant-preferences]].

> [!note] Open points
> Reuse [#593](https://github.com/robotelos/robotelos/issues/593) for identity and release selection. Exact instance key, environment continuity and migration remain ADR decisions.

## History
[#640](https://github.com/robotelos/robotelos/issues/640), [#642](https://github.com/robotelos/robotelos/issues/642).
