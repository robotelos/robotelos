---
id: FR-145
type: functional-requirement
title: "Transfer to external human services"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-030-ai-failure-does-not-end-the-human-call]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-142-provide-programmable-multimedia-communication]]"]
building-blocks: ["[[BB-009-voice-gateway]]","[[BB-002-data-plane]]"]
priority: Should
lane: platform
order:
goal: ["[[GOAL-023-programmable-carrier-multimedia-access]]","[[GOAL-024-reliable-external-human-handover]]"]
delivery:
delivery-checked:
---

# Transfer to external human services

## Story
As a [[STK-002-customer-or-represented-party]] I want an assistant to connect me to an external human service when requested or required, without repeating authorized information.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Request policy-approved cold transfer or supported warm consultation/bridge from the actual call owner or CCaaS adapter. Distinguish provider acceptance, queueing, connection and confirmation.
- Provide minimal authorized context or a scoped correlation reference. External staff authentication and permissions still apply.
- Release only the AI-owned leg after the profile's required confirmation. On destination failure, keep the customer connected where possible and offer configured alternative or callback.
- On retry/restart or unknown outcome, reconcile the same handover identity. No duplicate transfer or false connected claim.
- External CCaaS owns staff, queue and workforce operations.

## Hierarchy
- **Parent:** [[FR-142-provide-programmable-multimedia-communication]].
- **Children:** none.

## History
[Product proposal #697](https://github.com/robotelos/robotelos/pull/697).
