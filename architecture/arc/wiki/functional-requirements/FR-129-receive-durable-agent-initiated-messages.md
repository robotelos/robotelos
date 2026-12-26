---
id: FR-129
type: functional-requirement
title: "Receive durable agent-initiated messages"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[FR-016-see-progress-and-approvals-without-private-model-data]]","[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]"]
tags: [functional-requirement, issue-595]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-002-no-accepted-work-lost-no-effect-duplicated]]"]
delivery:
delivery-checked:
---

# Receive durable agent-initiated messages

## Story

As a [[STK-002-customer-or-represented-party]] I want **to receive important updates without sending a preceding message**, so that **I can follow delegated work even when I am offline**.

Issue: [robotelos#595](https://github.com/robotelos/robotelos/issues/595).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- An authorized milestone, completion, suggestion or required decision can be appended to the primary interaction independently of an active turn or client.
- Duplicate delivery or worker restart yields one logical durable message with cause and goal or concern relation; stale or cancelled work is not reported as current success.
- Transient progress may be discarded, but important results and obligations remain discoverable after reconnect. Proactive effects require existing authority.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
