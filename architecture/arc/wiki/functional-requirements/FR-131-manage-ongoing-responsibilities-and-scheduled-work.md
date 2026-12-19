---
id: FR-131
type: functional-requirement
title: "Manage ongoing responsibilities and scheduled work"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]","[[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]]","[[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]]","[[FR-106-book-on-a-schedule-through-a-standing-concern]]"]
tags: [functional-requirement, issue-597]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Manage ongoing responsibilities and scheduled work

## Story

As a [[STK-002-customer-or-represented-party]] I want **to delegate, inspect, edit and pause recurring responsibilities and one-time schedules**, so that **the assistant can help without repeated prompting**.

Issue: [robotelos#597](https://github.com/robotelos/robotelos/issues/597).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- A user creates or confirms a responsibility with trigger, scope, time zone, limits and expected behavior; list view shows state, last and next eligible occurrence.
- Changing or pausing a responsibility prevents future activations under the accepted policy; stopping existing work is a separate explicit decision.
- After the S34 ADR and prerequisites are accepted, authenticated observations and durable occurrences activate finite goals idempotently; irrelevant events do nothing, missed occurrences follow policy and writes require explicit authority.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
