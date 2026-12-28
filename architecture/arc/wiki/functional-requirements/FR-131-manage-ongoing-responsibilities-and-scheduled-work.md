---
id: FR-131
type: functional-requirement
title: "Manage ongoing responsibilities and scheduled work"
status: draft
created: 2026-12-16
updated: 2026-12-27
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]","[[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]]","[[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]]","[[FR-106-book-on-a-schedule-through-a-standing-concern]]","[[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]]","[[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]]","[[DR-049-dates-read-from-documents-the-owner-shares]]","[[DR-051-a-graph-of-the-things-that-capabilities-return]]"]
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

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]], [[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]], [[DR-049-dates-read-from-documents-the-owner-shares]], [[DR-051-a-graph-of-the-things-that-capabilities-return]].
- **Scenario plan:** sections 3.20 to 3.28, 3.33, 3.35, 3.43 to 3.45, 3.51 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestPB2_OneBriefingPerSlotThroughADuplicateWakeACrashARestartAndAPause`, `TestGS8_AScheduleThatPausedItselfIsOneGoal`, `TestPAJ06_TheWeeklyViewTellsEachItemOnceAcrossRounds`, `TestI1_ASignedDeliveryWakesTheWatchOnceAndNothingElseDoes` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
