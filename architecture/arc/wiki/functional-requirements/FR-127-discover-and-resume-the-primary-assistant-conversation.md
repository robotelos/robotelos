---
id: FR-127
type: functional-requirement
title: "Discover the same assistant and resume its primary conversation"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]","[[FR-113-authorize-and-bind-a-personal-agent]]"]
tags: [functional-requirement, issue-593]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-003-continue-any-conversation-on-any-client]]"]
delivery:
delivery-checked:
---

# Discover the same assistant and resume its primary conversation

## Story

As a [[STK-002-customer-or-represented-party]] I want **to find my authorized assistant on any device without creating a chat**, so that **I can continue work without remembering a conversation ID**.

Issue: [robotelos#593](https://github.com/robotelos/robotelos/issues/593).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Two authenticated devices concurrently resolve or initialize the same logical assistant; both receive the same primary logical interaction address.
- After clearing local storage or reconnecting, the principal finds the assistant, authorized history and activities; another same-account principal cannot discover private state.
- Session, group and task-oriented interactions remain available; the personal profile is opt-in. No requirement for a permanently allocated runtime.

**Shared definition acceptance.** Given two eligible principals resolve the same concierge definition, each discovers their distinct logical assistant; concurrent devices of one principal resolve the same instance. Neither creates a per-person definition or deployment. See [[FR-137-serve-personalized-instances-from-shared-agent-definitions]].

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
