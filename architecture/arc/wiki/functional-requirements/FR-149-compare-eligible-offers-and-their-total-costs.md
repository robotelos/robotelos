---
id: FR-149
type: functional-requirement
title: "Compare eligible offers and their total costs"
status: draft
created: 2026-12-19
updated: 2026-12-27
sources: ["[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-148-research-current-information-with-verifiable-sources]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]","[[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]]","[[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Compare eligible offers and their total costs

## Story

As a [[STK-002-customer-or-represented-party]] I want **to compare relevant offers against my requirements and current costs**, so that **I can choose an option based on its real cost and conditions**.

Tracker: [robotelos#791](https://github.com/robotelos/robotelos/issues/791).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given electricity postcode, annual kWh and current tariff, when candidate offers are researched, then applicable terms are verified or marked unknown. Ineligible or stale offers are not presented as valid.
- Given an eligible fixed-price offer, then the comparison uses deterministic base and consumption charges, tax-inclusive comparable assumptions, fees and conditional bonuses; first-year and recurring costs are separate. Dynamic tariffs require explicit assumptions or separate comparison.
- Given no verified coverage of the full market, then ranking is limited to the verified set; no claim of market-wide cheapest offer. Source, retrieval timestamp and eligibility uncertainty are visible.
- Given a user requests monitoring, then the assistant uses the authorized responsibility contract in FR-131 after the existing activation gate; threshold, horizon, revalidation and no-action cases are explicit. No purchase or switch in research-only journeys.
- Services are compared like products: a call-out fee and an hourly rate at the hours the seller states, and a condition such as serving a brand only with evidence. (added from [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]]; see [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Decisions while grilling]])

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement; see [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] and [[CON-013-personal-assistant-communicates-only-with-its-owner]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]], [[DR-050-a-repair-arranged-from-voice-text-and-a-photo]].
- **Scenario plan:** sections 3.30, 3.36 to 3.40, 3.54 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestPAJ13_PlansAreComparedFromTermsAndPagesWithWhatWasAsked`, `TestPAJ14_AVerifiedSavingIsToldOnceAndNoBonusAlone` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

Open code findings of the genericity review: [robotelos#991](https://github.com/robotelos/robotelos/issues/991) (needs read without words of one language) and [robotelos#992](https://github.com/robotelos/robotelos/issues/992) (a domain-neutral offers query); they stay in GitHub ([[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Closing round]], Q2).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
