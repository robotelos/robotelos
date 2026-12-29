---
id: FR-126
type: functional-requirement
title: "Provide a persistent personal assistant interaction profile"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]","[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]","[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: ["[[FR-099-reliable-goal-outcomes]]","[[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]]","[[CON-013-personal-assistant-communicates-only-with-its-owner]]","[[CON-014-first-personal-assistant-journeys-use-goal-task]]"]
tags: [functional-requirement, issue-592]
stereotype: agile
level: feature
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]"]
delivery:
delivery-checked:
---

# Provide a persistent personal assistant interaction profile

## Story

As a [[STK-002-customer-or-represented-party]] I want **one persistent assistant that remembers relevant context, continues delegated work and proactively contacts me when useful**, so that **I do not need to organize my life into separate chat sessions**.

Tracker: [robotelos#592](https://github.com/robotelos/robotelos/issues/592).

**Scope.** Opt-in personal interaction profile; session, collaborative and task profiles remain supported. Logical assistant identity is not a process, VM or deployment. Existing engine and authorization are reused. Success is measured by [[GOAL-021-continuous-and-proactive-personal-assistant-experience]].

**Scope limits.** [[CON-013-personal-assistant-communicates-only-with-its-owner]] and [[CON-014-first-personal-assistant-journeys-use-goal-task]] apply. Research and owner-controlled handoffs are first-class capabilities; other platform interaction profiles are unchanged.

**Shared definition.** A personal profile may resolve a principal-scoped logical instance of a single shared released definition. See [[FR-137-serve-personalized-instances-from-shared-agent-definitions]]. Preserve owner-only authored agents and other profiles.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]], [[FR-127-discover-and-resume-the-primary-assistant-conversation]], [[FR-128-manage-independent-activities-while-conversing]], [[FR-129-receive-durable-agent-initiated-messages]], [[FR-130-receive-and-manage-authorized-offline-notifications]], [[FR-131-manage-ongoing-responsibilities-and-scheduled-work]], [[FR-132-inspect-and-control-persistent-assistant-memory]], [[FR-133-control-assistant-autonomy-and-lifecycle]], [[FR-134-upgrade-an-assistant-without-losing-identity-or-work]], [[FR-135-continue-personal-work-across-modalities-and-channels]], [[FR-136-use-a-reference-personal-assistant-through-public-interfaces]], [[FR-148-research-current-information-with-verifiable-sources]], [[FR-149-compare-eligible-offers-and-their-total-costs]], [[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]].

> [!note] Open points
> Target only. Identity and release selection are decided in [ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md) and [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md); #593 and #450 build them. Resolve proactive activation with the existing #294 decision gate before implementing affected slices.

## Acceptance evidence

Which tests show each acceptance criterion of the epic, or which issue blocks it, is kept in the table "Acceptance evidence" of [robotelos#592](https://github.com/robotelos/robotelos/issues/592), not copied here ([[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12#Closing round]], Q1).
