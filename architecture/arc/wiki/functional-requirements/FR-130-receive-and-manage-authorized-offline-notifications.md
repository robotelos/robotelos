---
id: FR-130
type: functional-requirement
title: "Receive and manage authorized offline notifications"
status: draft
created: 2026-12-16
updated: 2026-12-27
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]","[[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]","[[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]]","[[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]]"]
tags: [functional-requirement, issue-595]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]"]
delivery:
delivery-checked:
---

# Receive and manage authorized offline notifications

## Story

As a [[STK-002-customer-or-represented-party]] I want **to receive relevant updates on approved devices and manage interruptions**, so that **I do not have to continually check the assistant**.

Issue: [robotelos#595](https://github.com/robotelos/robotelos/issues/595).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- An offline durable message can create one logical notification intent with an authorized deep link and synchronized read state across devices.
- Opt-in destinations, current authorization, urgency, quiet hours, frequency and deduplication policies are checked; a revoked or foreign destination is refused.
- Provider failure or ambiguity is observable and retried or reconciled under its delivery contract; do not claim exactly-once physical delivery. Sensitive lock-screen content is absent by default.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]], [[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]].
- **Scenario plan:** sections 3.29 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestN1_AnOfflinePersonIsNotifiedOnTheirChannelWithoutTheText`, `TestN8_ConcurrentWorkersDeliverOnce`, `TestN9_ACrashAfterTheIntentWasStoredNeverSendsTwice`, `TestPB1_TheMorningBriefingTellsTheOverlapsAndReachesAnOfflinePersonOnce` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
