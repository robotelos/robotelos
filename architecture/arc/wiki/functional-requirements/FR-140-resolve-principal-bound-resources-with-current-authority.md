---
id: FR-140
type: functional-requirement
title: "Resolve principal-bound resources with current authority"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-117-version-and-lock-agent-dependencies]]","[[FR-123-revoke-credentials-without-a-rollout]]","[[FR-132-inspect-and-control-persistent-assistant-memory]]"]
tags: [functional-requirement, issue-645]
stereotype: agile
level: story
parent: ["[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]"]
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Resolve principal-bound resources with current authority

## Story
As a [[STK-002-customer-or-represented-party]] I want my concierge to use only my authorized personal connections and memory, so a shared definition can serve different people safely.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given two people use one released capability with separate authorized personal calendars, when each invokes it, then it accesses only the correct person's resource.
- Given a missing, expired or revoked personal binding, when an effect is requested or retried, then no unauthorized provider call is made; explain the missing authority.
- Given an uncertain external result, when work recovers, then reconcile the recorded operation and authorized resource identity rather than silently switching accounts or repeating the effect.
- Given a personal connection is added or revoked, when new work is admitted, then the shared definition does not need a new deployment revision. Shared deployable dependencies retain [[FR-117-version-and-lock-agent-dependencies]] guarantees.

## Hierarchy
- **Parent:** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]].
- **Children:** none.

> [!note] Open points
> ADR 0025 broker and #450 dependency boundary require agreement. No raw user login/refresh token storage is approved.

## History
[#645](https://github.com/robotelos/robotelos/issues/645).
