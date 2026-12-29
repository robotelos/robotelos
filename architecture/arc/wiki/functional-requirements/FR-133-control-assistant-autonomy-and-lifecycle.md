---
id: FR-133
type: functional-requirement
title: "Control assistant autonomy and lifecycle"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-100-cancel-work-that-stopped]]","[[FR-123-revoke-credentials-without-a-rollout]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]"]
tags: [functional-requirement, issue-598]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Control assistant autonomy and lifecycle

## Story

As a [[STK-002-customer-or-represented-party]] I want **to control my assistant's proactive behavior, permissions and lifecycle**, so that **autonomy remains my choice**.

Issue: [robotelos#598](https://github.com/robotelos/robotelos/issues/598).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- The user can change notification and personalization settings and pause new proactive work without silently cancelling accepted work.
- Revoke delegated authority, stop selected active work after asking first (stopping keeps what was booked, [ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) decisions 2 and 3), and reset or delete assistant data through distinct operations with explicit scope and consequences.
- Revocation prevents new unauthorized effects; unknown or already completed external effects are not falsely reported reversed; deletion respects the approved retention contract.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
