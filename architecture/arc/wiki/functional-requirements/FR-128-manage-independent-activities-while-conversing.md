---
id: FR-128
type: functional-requirement
title: "Manage independent goals while continuing the conversation"
status: draft
created: 2026-12-16
updated: 2026-12-30
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-016-see-progress-and-approvals-without-private-model-data]]","[[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]]","[[FR-061-build-a-reusable-agent-activity-transcript-and-execution-tim]]","[[FR-100-cancel-work-that-stopped]]","[[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]","[[DR-051-a-graph-of-the-things-that-capabilities-return]]"]
tags: [functional-requirement, issue-594]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-020-operational-transparency-and-safe-intervention]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Manage independent goals while continuing the conversation

## Story

As a [[STK-002-customer-or-represented-party]] I want **to ask questions and manage several independent goals**, so that **one long-running task does not block unrelated work**.

Issue: [robotelos#594](https://github.com/robotelos/robotelos/issues/594).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- While A awaits input, B completes and ordinary conversation remains responsive; each goal has an authoritative identity, status, result and pending decisions. A client sees a goal under one opaque handle, the same on every channel of its owner, and no internal id reaches it ([ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) decision 1).
- An explicit amendment, pause, cancellation or approval affects only its intended goal; ambiguous references ask for clarification without modifying work. Ending a goal needs the person's yes first ([ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) decision 2).
- A user interface can show the owner's current goals and their state beside the conversation, the same on every device of the owner. No client has to: the words of the conversation stay complete without it ([ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) decision 1).
- Completion or failure of B cannot suppress A's relevant progress; reconnect restores the same goal state without exposing hidden reasoning or secrets.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].

## Realization and evidence

Derived from [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]; the robotelos documents are the authority (`custom/conventions.md`).

- **Decisions:** [[DR-051-a-graph-of-the-things-that-capabilities-return]].
- **Scenario plan:** sections 3.32, 3.49, 3.53 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Tests:** `TestGS4_OneGoalIsPausedResumedAndStoppedWhileTheOthersGoOn`, `TestAbandoningOneGoalLeavesTheOtherActiveAndItFinishes`, `TestHO10_OtherWorkCanBeChangedWhileAHandoffIsOpen` in [runtime/internal/suites/scenarios](https://github.com/robotelos/robotelos/tree/main/runtime/internal/suites/scenarios).

No delivery state is recorded here: that is set by an Implement run with a criterion table (decisions while grilling, 4).
