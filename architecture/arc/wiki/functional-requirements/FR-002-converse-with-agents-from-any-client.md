---
id: FR-002
type: functional-requirement
title: Converse with agents from any client
status: draft
created: 2026-12-08
updated: 2026-12-16
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]","[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-002-data-plane]]"]
priority: Must
lane: backbone
order:
goal: ["[[GOAL-003-continue-any-conversation-on-any-client]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]"]
delivery:
delivery-checked:
---

# Converse with agents from any client

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to start work in one channel and continue it on another device or client**, so that **I never lose or repeat a conversation, whatever happens to my connection**.

**PROBLEM / GOAL**

People switch devices and lose connections. If a conversation is tied to one connection, a reconnect loses messages or makes the person repeat a request, and the agent may do the work twice.

Sources: PRD 5.5; acceptance outcome 5.

**Success metric(s).**

See [[GOAL-003-continue-any-conversation-on-any-client]]: the two-client attach scenario (PRD acceptance outcome 5) passes with identical committed state on every main run. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]], [[FR-015-send-idempotent-version-checked-commands-from-several-client]], [[FR-016-see-progress-and-approvals-without-private-model-data]], [[FR-053-a-turn-s-span-carries-the-load-run-id-so-the-run-link-finds]], [[FR-058-harden-robocop-realtime-delivery-recovery-and-backpressure-c]], [[FR-073-a-voice-client-can-record-how-much-of-an-agent-message-was-h]], [[FR-074-a-message-shows-whether-it-was-interrupted]], [[FR-076-a-spoken-answer-does-not-bind-to-a-choice-the-person-did-not]], [[FR-077-an-unheard-choice-is-asked-again-and-the-old-question-is-sup]], [[FR-078-the-model-is-told-which-replies-were-cut-off]], [[FR-080-conversation-messages-say-whether-they-were-interrupted]], [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].

> [!note] Open points
> No success metric in the sources.

## History
