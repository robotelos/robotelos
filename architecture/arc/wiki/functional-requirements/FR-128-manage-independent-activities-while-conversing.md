---
id: FR-128
type: functional-requirement
title: "Manage independent activities while continuing the conversation"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-016-see-progress-and-approvals-without-private-model-data]]","[[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]]","[[FR-061-build-a-reusable-agent-activity-transcript-and-execution-tim]]","[[FR-100-cancel-work-that-stopped]]","[[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]"]
tags: [functional-requirement, issue-594]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-020-operational-transparency-and-safe-intervention]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Manage independent activities while continuing the conversation

## Story

As a [[STK-002-customer-or-represented-party]] I want **to ask questions and manage several independent activities**, so that **one long-running task does not block unrelated work**.

Issue: [robotelos#594](https://github.com/robotelos/robotelos/issues/594).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- While A awaits input, B completes and ordinary conversation remains responsive; each activity has an authoritative identity, status, result and pending decisions.
- An explicit amendment, pause, cancellation or approval affects only its intended activity; ambiguous references ask for clarification without modifying work.
- Completion or failure of B cannot suppress A's relevant progress; reconnect restores the same activity state without exposing hidden reasoning or secrets.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
