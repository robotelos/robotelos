---
id: FR-149
type: functional-requirement
title: "Compare eligible offers and their total costs"
status: draft
created: 2026-12-19
updated: 2026-12-19
sources: ["[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]"]
related: ["[[FR-148-research-current-information-with-verifiable-sources]]","[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]"]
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

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement; see [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] and [[CON-013-personal-assistant-communicates-only-with-its-owner]].
