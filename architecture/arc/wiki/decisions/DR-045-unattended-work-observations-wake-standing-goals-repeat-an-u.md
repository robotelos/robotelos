---
id: DR-045
type: decision-record
title: "Unattended work: observations wake, standing goals repeat, an undone goal gets a successor"
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0052]
aliases: ["ADR 0052"]
kind: architecture
decided: 2026-12-21
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]", "[[FR-130-receive-and-manage-authorized-offline-notifications]]"]
amends: []
superseded-by: []
---

# Unattended work: observations wake, standing goals repeat, an undone goal gets a successor

> follows [[MADR]]. Mirrors robotelos [ADR 0052](https://github.com/robotelos/robotelos/blob/main/docs/adr/0052-unattended-work-observations-standing-goals-and-successors.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The assistant should keep working while the person is away: watch a price, repeat a briefing, react when something changes. Issue #294 proposed one shape for this; most of the engine side was built for epic #592, partly differently. The open question was what unattended work may do and how events reach it.

Details: [ADR 0052](https://github.com/robotelos/robotelos/blob/main/docs/adr/0052-unattended-work-observations-standing-goals-and-successors.md), section "Context".

## Considered Options

- A separate goal manager service with its own priorities
- An event decides a watch from its own value
- An event only wakes a run, and an authorised reading decides (chosen)
- A continuous model loop or a judge model for completion

The reasons for and against each are in [ADR 0052](https://github.com/robotelos/robotelos/blob/main/docs/adr/0052-unattended-work-observations-standing-goals-and-successors.md).

## Decision Outcome

The engine stays the only authority of progression. An observation arrives signed per source and account, and only wakes runs; the next authorised reading decides. Repeated work is a standing goal (a period or observation keys), each slot is decided once, with a firing limit (default 4 per day). An achieved goal whose effect is undone gets a successor that asks the person and does only what was undone again, taken by code from the stored plan; it is never reopened. Unattended work is read-only unless the person gave an allowance in advance.

- **robotelos status:** Accepted
- **Implemented:** yes (slices 1 to 5; see the ADR)

## More Information

Status line of the ADR: Accepted, 2026-12-21. The owner took every recommendation of decisions 1 to 9 and decided decision 10. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
