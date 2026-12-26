---
id: DR-014
type: decision-record
title: "Shared runtime pools, no workload per agent"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0014]
aliases: ["ADR 0014"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
amends: []
superseded-by: []
---

# Shared runtime pools, no workload per agent

> follows [[MADR]]. Mirrors robotelos [ADR 0014](https://github.com/robotelos/robotelos/blob/main/docs/adr/0014-shared-runtime-pools-no-workload-per-agent.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

One option was a binary or Kubernetes workload per agent, reconciled like Argo CD applications. Agents delegate to sub-agents, and the harness is a stateless step.

Details: [ADR 0014](https://github.com/robotelos/robotelos/blob/main/docs/adr/0014-shared-runtime-pools-no-workload-per-agent.md), section "Context".

## Considered Options

- A workload per agent, configured through ConfigMaps
- Shared runtime pools

The reasons for and against each are in [ADR 0014](https://github.com/robotelos/robotelos/blob/main/docs/adr/0014-shared-runtime-pools-no-workload-per-agent.md).

## Decision Outcome

Agents run on shared runtime pools, defined by a runtime profile (image, capacity, placement) rather than by agent. Configuration is the compiled release in the data database, so a publish writes no Kubernetes object. Delegation is an engine operation.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-16; direction agreed with the project owner in discussion.
