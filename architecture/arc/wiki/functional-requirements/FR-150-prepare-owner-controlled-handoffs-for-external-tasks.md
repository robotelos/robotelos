---
id: FR-150
type: functional-requirement
title: "Prepare owner-controlled handoffs for external tasks"
status: draft
created: 2026-12-19
updated: 2026-12-29
sources: ["[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]","[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: ["[[FR-128-manage-independent-activities-while-conversing]]","[[FR-129-receive-durable-agent-initiated-messages]]","[[FR-135-continue-personal-work-across-modalities-and-channels]]","[[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Prepare owner-controlled handoffs for external tasks

## Story

As a [[STK-002-customer-or-represented-party]] I want **to receive drafts, checklists and clear next steps when my task requires contacting someone**, so that **I can carry out the external step myself without losing the activity's context**.

Tracker: [robotelos#783](https://github.com/robotelos/robotelos/issues/783).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a claim, invitation or repair inquiry requires communication outside the owner relationship, then the assistant prepares an owner-sendable artifact and records an explicit waiting-for-owner state rather than sending it.
- Given the owner provides a reply or proof of submission on another device, then the assistant correlates it to the correct activity and resumes without asking for already available information.
- Given a draft or proposed appointment exists without confirmation, then the assistant does not report the external action as completed. After the scheduling gate, authorized follow-up reminders go only to the owner.
- Given a separately permitted structured service action, then its authority and approval are enforced independently of the messaging restriction.
- An appointment is entered into the owner's calendar only at a time a recorded answer offered and only after the owner's yes; offered times that collide with the owner's busy times are named before the question. (added from [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]; see [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Decisions while grilling]])
- Given a contact address comes from a document, then the person confirms it before a draft uses it. (added from [[DR-051-a-graph-of-the-things-that-capabilities-return]]; see [[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]])

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement; see [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] and [[CON-013-personal-assistant-communicates-only-with-its-owner]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]].
- **Scenario plan:** sections 3.31, 3.54, 3.55 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestHO12_AChangeUnderTheHandoffHandsItOverAgain`, `TestHO16_AHandoffThatNeedsAYesIsAskedForItAfterTheValues`, `TestPAJ08_TheAppointmentIsEnteredAtTheOfferedTimeOnlyAfterTheYes` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
