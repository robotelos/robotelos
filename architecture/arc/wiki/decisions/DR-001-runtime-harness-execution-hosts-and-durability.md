---
id: DR-001
type: decision-record
title: "Runtime, Harness, execution hosts, and durability"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0001]
aliases: ["ADR 0001"]
kind: architecture
decided: 2026-11-10
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Runtime, Harness, execution hosts, and durability

> follows [[MADR]]. Mirrors robotelos [ADR 0001](https://github.com/robotelos/robotelos/blob/main/docs/adr/0001-runtime-harness-host-and-durability.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Robotelos has to keep customer work, the mechanics of one agent run, durable replay and physical hosting apart, so that hosts and languages can change without moving the authority over work. The question was which part owns what, and which part is deployed where.

Details: [ADR 0001](https://github.com/robotelos/robotelos/blob/main/docs/adr/0001-runtime-harness-host-and-durability.md), section "Context".

## Considered Options

- One process that admits work and runs agents
- A runtime that admits and coordinates work, and a separate harness that runs one agent run on an execution host

The reasons for and against each are in [ADR 0001](https://github.com/robotelos/robotelos/blob/main/docs/adr/0001-runtime-harness-host-and-durability.md).

## Decision Outcome

The runtime (admission, policy, registry, coordination) and the harness (one run on a host) are separate responsibilities and deployables. The durability part of this record was later replaced by [[DR-002-engine-owned-progression-and-a-single-operation-ledger]].

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted direction. Partly superseded by [ADR 0002](https://github.com/robotelos/robotelos/blob/main/docs/adr/0002-engine-owned-progression-and-operation-ledger.md): the Harness no longer owns durable progression, and the durability records merge into one Operation ledger. The choice of a durable engine, left open here, was settled by ADR 0002: no external durable engine is adopted. Everything else here stands.
