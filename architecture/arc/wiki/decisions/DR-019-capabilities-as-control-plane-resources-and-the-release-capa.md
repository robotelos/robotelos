---
id: DR-019
type: decision-record
title: "Capabilities as control-plane resources and the release capability list (goal_task only)"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0019]
aliases: ["ADR 0019"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Capabilities as control-plane resources and the release capability list (goal_task only)

> follows [[MADR]]. Mirrors robotelos [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The capability catalog was Go code, one per engine process, and every account could use every capability. That blocks scoping capabilities per release and customer-published capabilities.

Details: [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md), section "Context".

## Considered Options

- Keep the catalog in code
- Discover capabilities at run time
- A capability graph in PostgreSQL
- Capabilities as control-plane resources, listed in the release

The reasons for and against each are in [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md).

## Decision Outcome

Capabilities belong to the `goal_task` strategy only. A release of such an agent lists the capability ids it may use, and the engine checks against that list before planning. In the next stage, capabilities become versioned control-plane resources that customers can publish.

- **robotelos status:** Accepted
- **Implemented:** no

## More Information

Status line of the ADR: Accepted, 2026-11-25. The project owner accepted decision 1 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 ("make capabilities control-plane resources resolved into the release") and, in the consolidation of the same day, decision O8 (the release scope is a list of capability ids now, the resource later) and O2 (capabilities belong to the `goal_task` strategy only). **Amended in the fix round of 2026-11-25** by owner decision O14: stage 2 is planned work with an earlier priority, and its first implementation type is `mcp` (decision 3a); decision 8 is reworded so that it does not govern `react` tools.
