---
id: FR-143
type: functional-requirement
title: "Enable numberless web and app access"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[FR-113-authorize-and-bind-a-personal-agent]]","[[FR-139-preserve-represented-principal-through-execution]]"]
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

# Enable numberless web and app access

## Story
As a [[STK-002-customer-or-represented-party]] I want to speak with an eligible assistant from a web or app account without supplying a phone number, SIM or mobile subscription.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a verified web identity without an E.164 number, admit the eligible session and resolve the authorized assistant. Direct WebRTC need not register in IMS.
- Given a qualified operator access profile, use authorized SIP identities, scoped temporary allocations or a gateway-owned SIP leg. Report the actual method.
- Given an expired, reassigned or revoked transport identity, refuse prior authority and prevent cross-session leakage. Guests, if enabled, access only permitted services.
- For PSTN reachability, require an authorized operator identity and routing policy, not the customer's own number.

## Hierarchy
- **Parent:** [[FR-142-provide-programmable-multimedia-communication]].
- **Children:** none.

## History
[Product proposal #697](https://github.com/robotelos/robotelos/pull/697).
