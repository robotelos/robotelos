---
id: FR-138
type: functional-requirement
title: "Resolve typed personalization and conditional capabilities"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-092-an-agent-file-names-its-model-prompt-personality-skills-and]]","[[FR-134-upgrade-an-assistant-without-losing-identity-or-work]]"]
tags: [functional-requirement, issue-643]
stereotype: agile
level: story
parent: ["[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]"]
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]"]
delivery:
delivery-checked:
---

# Resolve typed personalization and conditional capabilities

## Story
As a [[STK-003-agent-builder]] I want to declare allowed personal settings and conditional capabilities in a shared definition, so behavior adapts to the authenticated person.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given Alice and Bob are authorized for the same release, when they interact, then each receives their own configured assistant name, language and supported voice/personality settings.
- Given a capability is conditional on entitlement, when the current entitlement does not permit it, then the capability is unavailable and cannot be invoked through a fabricated model request.
- Given missing or invalid values, when resolving the definition, then use a declared safe default or named refusal. User text cannot become executable policy or grant authority.
- Given a valid preference update, when the declared next interaction/run boundary arrives, then it applies without a deployment revision. Accepted work retains required context subject to current authority.

## Hierarchy
- **Parent:** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]].
- **Children:** none.

## History
[#643](https://github.com/robotelos/robotelos/issues/643).
