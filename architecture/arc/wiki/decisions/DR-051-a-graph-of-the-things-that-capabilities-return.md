---
id: DR-051
type: decision-record
title: A graph of the things that capabilities return
status: draft
created: 2026-12-27
updated: 2026-12-29
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]","[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: []
tags: [decision-record, adr-0059]
aliases: ["ADR 0059"]
kind: architecture
decided: 2026-12-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-128-manage-independent-activities-while-conversing]]", "[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]"]
amends: []
superseded-by: []
---

# A graph of the things that capabilities return

> follows [[MADR]]. Mirrors robotelos [ADR 0059](https://github.com/robotelos/robotelos/blob/main/docs/adr/0059-a-graph-of-the-things-capabilities-return.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A table booked on Monday, a taxi to it on Tuesday and a reminder on Wednesday are three goals; when the restaurant cancels, nothing linked them, because facts belonged to one goal.

Details: [ADR 0059](https://github.com/robotelos/robotelos/blob/main/docs/adr/0059-a-graph-of-the-things-capabilities-return.md), section "Context".

## Considered Options

- Facts stay per goal
- Things with identity that capabilities declare they make, linked across goals (chosen)

The reasons for and against each are in [ADR 0059](https://github.com/robotelos/robotelos/blob/main/docs/adr/0059-a-graph-of-the-things-capabilities-return.md).

## Decision Outcome

A capability declares the thing it makes (`Makes`); the engine keeps it with its identity and time, so later goals can refer to it and a cancellation can reach every goal that depends on it. Slice 1 keeps one thing per result and is off by default.

An amendment of 2026-12-29 (Proposed, decisions 14 to 17) adds: things of one request are related too; to undo something is a new goal with a yes of its own; a thing from a document is kept only for a reason and as a reference; a graph database needs a measured reason.

- **robotelos status:** Accepted
- **Implemented:** in part (slice 1; off by default, local and dev only)

## More Information

Status line of the ADR: Accepted, 2026-12-25. The owner took every recommendation of decisions 1 to 13 and answered the four open questions. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
