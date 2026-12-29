---
id: FR-136
type: functional-requirement
title: "Use a reference personal assistant through public interfaces"
status: draft
created: 2026-12-16
updated: 2026-12-27
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-009-work-and-inspect-in-the-web-console]]","[[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]]","[[FR-061-build-a-reusable-agent-activity-transcript-and-execution-tim]]","[[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]]","[[FR-067-compose-a-resizable-conversation-and-execution-workspace]]","[[FR-018-decompose-a-goal-into-tasks-and-delegate-within-an-attenuate]]","[[FR-148-research-current-information-with-verifiable-sources]]","[[FR-149-compare-eligible-offers-and-their-total-costs]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]","[[CON-013-personal-assistant-communicates-only-with-its-owner]]","[[CON-014-first-personal-assistant-journeys-use-goal-task]]","[[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]]","[[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]]","[[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]]","[[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]]","[[DR-049-dates-read-from-documents-the-owner-shares]]","[[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]","[[DR-051-a-graph-of-the-things-that-capabilities-return]]"]
tags: [functional-requirement, issue-598]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-016-an-open-ecosystem-of-reusable-agent-capabilities]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
delivery:
delivery-checked:
---

# Use a reference personal assistant through public interfaces

## Story

As a [[STK-002-customer-or-represented-party]] I want **to use a reference assistant built with the same public interfaces as customers**, so that **I can validate the complete experience and reuse the integration patterns**.

Issue: [robotelos#598](https://github.com/robotelos/robotelos/issues/598).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Reference UI has primary conversation, activities, approvals, artifacts, memory, responsibilities, schedules and notification settings using documented public APIs and SDKs.
- A deterministic multi-day journey exercises concurrent tasks, offline updates, memory correction, authorized event activation, channel handover and release continuity; failures, duplicate events and access denials are covered.
- Developer playground, session, group and task/A2A flows retain their existing semantics; no private UI-only execution path.
- Dates in documents the owner shares are read only from folders the owner allowed, each one written in the document text; the owner's correction is kept and used by the next read. (added from [[DR-049-dates-read-from-documents-the-owner-shares]]; see [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Decisions while grilling]])

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].

## Reference acceptance journeys

These IDs are product journey identifiers, not replacements for the existing S-series scenario catalog. Detailed fixtures and acceptance checks are in the linked issues. P0/P1/P2 are proposed scenario priorities, not permission to bypass delivery dependencies.

| Journey | Priority | Observable outcome | Requirement IDs |
|---|---|---|---|
| [PA-J01: Morning briefing](https://github.com/robotelos/robotelos/issues/780) | P0 | Relevant calendar conflicts, delivery and travel alerts; one briefing per eligible schedule; silence for irrelevant changes. | FR-129/130/131 |
| [PA-J02: Dinner with friends](https://github.com/robotelos/robotelos/issues/781) | P0 | Owner provides participant availability; approved structured booking; constraints and evidence survive changes. | FR-128/150, FR-099–106 |
| [PA-J03: Family vacation](https://github.com/robotelos/robotelos/issues/782) | P2 | Sourced options within budget; persistent itinerary; owner chooses; monitor changes after approval. | FR-148/149/131/135 |
| [PA-J04: Warranty claim](https://github.com/robotelos/robotelos/issues/783) | P0 | Extract invoice, draft claim, wait for owner's reply and verify remedy evidence. | FR-150/128/129 |
| [PA-J05: Household savings](https://github.com/robotelos/robotelos/issues/784) | P2 | Identify material recurring cost changes; compare terms; owner decides. | FR-148/149/131 |
| [PA-J06: Family coordination](https://github.com/robotelos/robotelos/issues/785) | P1 | Extract school dates, detect conflicts, correct context and show weekly plan. | FR-132/135/131 |
| [PA-J07: Product price watch](https://github.com/robotelos/robotelos/issues/786) | P1 | Find suitable product, revalidate threshold and notify only on meaningful eligible offers. | FR-148/149/131 |
| [PA-J08: Household repair](https://github.com/robotelos/robotelos/issues/787) | P1 | Start in voice, upload image, compare providers, draft inquiry; owner supplies confirmation. | FR-135/150/128 |
| [PA-J09: Maintenance and renewals](https://github.com/robotelos/robotelos/issues/788) | P2 | Track dates and deadlines, correct obsolete information, pause future reminders. | FR-131/132/134 |
| [PA-J10: Administrative inbox](https://github.com/robotelos/robotelos/issues/789) | P2 | Authorized read-only intake, prioritize obligations, prepare drafts, never contact third parties. | FR-150/132/129 |
| [PA-J11: One week with one assistant](https://github.com/robotelos/robotelos/issues/790) | P1 integrated | Concurrent goals, offline results, voice handover, failure/upgrade, correction and pause; same assistant throughout. | FR-126–136 |
| [PA-J12: Electricity tariff research](https://github.com/robotelos/robotelos/issues/791) | P0 | Compare eligible verified total costs, bonuses and ongoing cost; no switch. | FR-148/149 |
| [PA-J13: Internet/mobile offers](https://github.com/robotelos/robotelos/issues/792) | P1 | Compare speed, fees, promotional and ongoing terms, unknown eligibility explicit. | FR-148/149 |
| [PA-J14: Energy renewal watch](https://github.com/robotelos/robotelos/issues/793) | P1 | Notify when verified savings exceed threshold; stop on expiry/pause; no switch. | FR-131/149/130 |

**Cross-journey acceptance.** The owner uses the same assistant without manual thread management. Concurrent work is independent; results and requests for decisions survive disconnection. The assistant does not contact third parties, fabricate completed actions, expose private data or perform unauthorized effects. The integrated week exercises the individual journeys with restart, duplicate event, revocation, release and cross-device tests. Separate deterministic platform checks from live-model usefulness evaluations. Unimplemented or gated cases remain explicitly blocked. See [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] for implementation ordering.

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-045-unattended-work-observations-wake-standing-goals-repeat-an-u]], [[DR-046-read-state-per-person-shared-by-their-devices-and-notificati]], [[DR-047-widgets-generated-from-capability-results-and-buttons-that-a]], [[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]], [[DR-049-dates-read-from-documents-the-owner-shares]], [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]], [[DR-051-a-graph-of-the-things-that-capabilities-return]].
- **Scenario plan:** sections 3.36 to 3.43, 3.52 to 3.58 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestProactiveSpecs`, `TestResearchSpecs`, `TestSpecs` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
