---
id: FR-146
type: functional-requirement
title: "Preserve authorized context across communication links"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[FR-135-continue-personal-work-across-modalities-and-channels]]","[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-142-provide-programmable-multimedia-communication]]"]
building-blocks: ["[[BB-009-voice-gateway]]","[[BB-002-data-plane]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-023-programmable-carrier-multimedia-access]]"]
delivery:
delivery-checked:
---

# Preserve authorized context across communication links

## Story
As a [[STK-002-customer-or-represented-party]] I want to continue the same authorized interaction when switching between phone, browser and app or reconnecting.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- A verified principal and eligible shared definition recover authorized conversation and accepted work without duplicating effects.
- Separate conversation, communication session, participant, call leg and transport lifetimes. Revalidate channel and audience authority before restoring media or disclosing history.
- A new media connection may be required. Do not claim seamless live media migration or grant private context to a human participant merely by joining.

## Hierarchy
- **Parent:** [[FR-142-provide-programmable-multimedia-communication]].
- **Children:** none.

## History
[Product proposal #697](https://github.com/robotelos/robotelos/pull/697).
