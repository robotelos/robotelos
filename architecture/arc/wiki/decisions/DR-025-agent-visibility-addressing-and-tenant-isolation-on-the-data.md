---
id: DR-025
type: decision-record
title: "Agent visibility, addressing and tenant isolation on the data plane"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0023]
aliases: ["ADR 0023"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[QR-003-tenant-isolation]]"]
amends: []
superseded-by: []
---

# Agent visibility, addressing and tenant isolation on the data plane

> follows [[MADR]]. Mirrors robotelos [ADR 0023](https://github.com/robotelos/robotelos/blob/main/docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The gateway served one fixed agent chosen by an environment variable, and an agent deployed through the control plane never reached it. Visibility and tenant isolation of agents on the data plane were undefined.

Details: [ADR 0023](https://github.com/robotelos/robotelos/blob/main/docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md), section "Context".

## Considered Options

- Register every active agent in the gateway at start
- Keep the default visibility `internal`
- Read everything per agent at run time from the release store

The reasons for and against each are in [ADR 0023](https://github.com/robotelos/robotelos/blob/main/docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md).

## Decision Outcome

A rollout never needs a redeployment of the gateway or the engine (requirement R-DYN, see [[DT-028-r-dyn]]): everything that varies per agent is read at run time from the data plane's release store. An agent of another account is reported as unknown, never as forbidden.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25. The project owner's answer Q10, the binding answer to design note D1 and requirement R-DYN of `REACT-STRATEGY-PLAN.md` (sections 1, 1a and 4), and consolidation decision O3 on the visibility default, all of 2026-11-25. **Amended in the fix round of 2026-11-25:** O3-fix (personal agents, decision 8) and the owner's ruling that serving `goal_task` releases through the directory is required (decision 3).
