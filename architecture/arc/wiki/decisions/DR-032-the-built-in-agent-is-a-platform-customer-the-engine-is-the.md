---
id: DR-032
type: decision-record
title: "The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0030]
aliases: ["ADR 0030"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects

> follows [[MADR]]. Mirrors robotelos [ADR 0030](https://github.com/robotelos/robotelos/blob/main/docs/adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A platform with a built-in assistant can make it privileged or one agent among others, and a system with a planner can have one or several owners of goals and effects. These early choices had no record.

Details: [ADR 0030](https://github.com/robotelos/robotelos/blob/main/docs/adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md), section "Context".

## Considered Options

- A private assistant framework or direct admin tools
- Agent-local goals or a second planner service
- The assistant as a platform customer, the engine as the only goal authority

The reasons for and against each are in [ADR 0030](https://github.com/robotelos/robotelos/blob/main/docs/adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md).

## Decision Outcome

The built-in assistant uses the same APIs, runtime, authorization and ledger as customer agents, with no privileged path. The engine is the only authority over goals, and revising a goal keeps the effects already done.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted. Recorded in `ROBOTELOS-AGENT-ADRS.md` as ADR-MA-001, ADR-MA-002 and ADR-MA-008, each "accepted direction" or "accepted product invariant" (mission constraint, `docs/PRD.md`, ADR 0002). Recorded as a numbered ADR on 2026-11-25 without a change of content.
