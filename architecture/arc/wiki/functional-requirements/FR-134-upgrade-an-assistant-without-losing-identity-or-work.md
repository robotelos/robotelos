---
id: FR-134
type: functional-requirement
title: "Upgrade an assistant without losing its identity or work"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-117-version-and-lock-agent-dependencies]]","[[FR-120-roll-out-effective-agent-revisions]]","[[FR-123-revoke-credentials-without-a-rollout]]"]
tags: [functional-requirement, issue-593]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Upgrade an assistant without losing its identity or work

## Story

As a [[STK-002-customer-or-represented-party]] I want **to continue using the same assistant as its definition evolves**, so that **updates do not force a new identity or lose ongoing work**.

Issue: [robotelos#593](https://github.com/robotelos/robotelos/issues/593).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- After an authorized upgrade, the logical assistant address, relevant memory and interaction continuity persist.
- There is no silent change of what the person agreed to. Goals and standing goals move to the eligible release at the next safe point, the start of a step ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8). A step already started finishes on its release. A changed approved action needs a new yes. Current authority and revocation still win. New work follows an explicitly approved release selection policy. Today only the chat of a personal assistant's direct conversation moves, at the next turn. Moving goals is not built yet.
- Test rollback, withdrawn revision and stale client cases.

**Personalization acceptance.** An eligible release upgrade or rollback preserves the logical instance and compatible personal settings. Preference-only changes do not alter deployable release identity. Accepted work keeps its required context and moves only as described above, subject to current authority and approved migration/erasure rules. See [[FR-138-resolve-typed-personalization-and-conditional-capabilities]].

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
