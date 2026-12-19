---
id: FR-135
type: functional-requirement
title: "Continue personal work across modalities and channels"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-007-talk-to-agents-by-voice]]","[[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]","[[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]]","[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]","[[FR-113-authorize-and-bind-a-personal-agent]]"]
tags: [functional-requirement, issue-598]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-012-seamless-native-multimodal-agent-experiences]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Continue personal work across modalities and channels

## Story

As a [[STK-002-customer-or-represented-party]] I want **to start and continue work through text, voice, files and interactive UI**, so that **I can use the best channel without losing context**.

Issue: [robotelos#598](https://github.com/robotelos/robotelos/issues/598).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- A voice-started goal can be continued via text and an authorized approval card; ending the call does not cancel accepted work.
- Files, artifacts and interactive surfaces remain accessible to authorized clients after reconnect, with accessible fallback for unsupported capabilities.
- Channel binding verifies identity and audience; private personal context is never implicitly injected into group calls or other external channels.

**Shared concierge acceptance.** Authenticated web/mobile and qualified IMS interactions resolve the same logical instance and compatible personal preferences. A call may restrict capabilities and audience without creating a new personal identity. See [[FR-139-preserve-represented-principal-through-execution]].

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
