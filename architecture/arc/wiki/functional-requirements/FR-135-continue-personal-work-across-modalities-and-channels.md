---
id: FR-135
type: functional-requirement
title: "Continue personal work across modalities and channels"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-007-talk-to-agents-by-voice]]","[[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]","[[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]]","[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]","[[FR-113-authorize-and-bind-a-personal-agent]]","[[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]]","[[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]"]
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
- Everything the person can do works in plain words, also on a phone call with no screen. Generated UI supports the conversation ([PRD invariant 11](https://github.com/robotelos/robotelos/blob/main/docs/PRD.md)).
- For a goal the owner started in a call, its questions and its result go into that call while it lasts and the owner is in it. In a group chat only the answer to the owner's own message goes there. Everything else, also any goal started elsewhere, goes to the owner's own stream ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 5).
- Files, artifacts and interactive surfaces remain accessible to authorized clients after reconnect, with accessible fallback for unsupported capabilities.
- Channel binding verifies identity and audience; private personal context is never implicitly injected into group calls or other external channels.
- A photo the owner shares in the conversation is read by a capability; what is written on it is kept apart from what is guessed, and a guess is confirmed by the owner before it is used. (added from [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]; see [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Decisions while grilling]])
- A result can come with a widget whose buttons act through the conversation; everything a button does can also be done in words. (added from [[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]]; see [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Decisions while grilling]])

**Shared concierge acceptance.** Authenticated web/mobile and qualified IMS interactions resolve the same logical instance and compatible personal preferences. A call may restrict capabilities and audience without creating a new personal identity. See [[FR-139-preserve-represented-principal-through-execution]].

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]], [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]].
- **Scenario plan:** sections 3.34, 3.35, 3.52 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestPAJ08_TheAppointmentIsEnteredAtTheOfferedTimeOnlyAfterTheYes`, `TestG2_AQuestionThatNeedsTheirYesReachesAnOfflinePersonAndTheYesFromANewClientWorks` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
