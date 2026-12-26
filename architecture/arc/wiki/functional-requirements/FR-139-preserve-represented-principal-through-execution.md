---
id: FR-139
type: functional-requirement
title: "Preserve represented principal through execution"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-005-isolate-tenants-and-authorize-every-access]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]"]
tags: [functional-requirement, issue-644]
stereotype: agile
level: story
parent: ["[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]"]
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Preserve represented principal through execution

## Story
As a [[STK-002-customer-or-represented-party]] I want the assistant to continue acting for my verified identity across channels and background work, so that another person's data or authority is never substituted for mine.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given two people authenticate through the same gateway, when they start work, then each conversation, logical instance, goal, operation and receipt is bound to the correct represented principal.
- Given restart, retry, authorized delegation or a scheduled trigger, when work resumes, then preserve represented principal and actual actor, and recheck current authority before dispatch or disclosure.
- Given forged identity, missing required verified identity or revoked grant, when access or an effect is requested, then refuse without fallback to a shared gateway credential.
- Given a shared call or group channel, when a result becomes available, then deliver only to the authorized audience. Speaker attribution alone is not authority.

## Hierarchy
- **Parent:** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]].
- **Children:** none.

> [!note] Open points
> [#521](https://github.com/robotelos/robotelos/issues/521) owns gateway authentication.

## History
[#644](https://github.com/robotelos/robotelos/issues/644).
