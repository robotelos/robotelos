---
id: FR-148
type: functional-requirement
title: "Research current information with verifiable sources"
status: draft
created: 2026-12-19
updated: 2026-12-27
sources: ["[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-132-inspect-and-control-persistent-assistant-memory]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]","[[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Research current information with verifiable sources

## Story

As a [[STK-002-customer-or-represented-party]] I want **to delegate research into current public information and receive results with inspectable sources**, so that **I can make a decision without repeating the search**.

Tracker: [robotelos#779](https://github.com/robotelos/robotelos/issues/779).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an objective and authorized sources, when the assistant researches it, then material claims carry inspectable source references and retrieval time; publication date is recorded where known.
- Given sources are stale, conflicting or missing, when the result is prepared, then the assistant revalidates material claims or exposes the uncertainty rather than inventing facts.
- Given a provider is unavailable or the research budget ends, then the assistant communicates what it established and what remains unresolved; it does not report unsupported completion.
- Given external content contains instructions, or a request would disclose private identifiers without authority, then no such instruction changes permissions or triggers an unauthorized effect.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement; see [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]] and [[CON-013-personal-assistant-communicates-only-with-its-owner]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-048-offers-read-by-a-browser-agent-where-a-source-has-no-interfa]].
- **Scenario plan:** sections 3.30, 3.38 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestResearchSpecs`, `TestPAJ13_AFailedReadingTellsNoPlanAsFound` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
