---
id: DR-003
type: decision-record
title: "Scale out with table partitioning, read replicas and Citus"
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0003]
aliases: ["ADR 0003"]
kind: architecture
decided: 2026-11-13
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Scale out with table partitioning, read replicas and Citus

> follows [[MADR]]. Mirrors robotelos [ADR 0003](https://github.com/robotelos/robotelos/blob/main/docs/adr/0003-scale-out-with-partitioning-replicas-and-citus.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Robotelos is meant to carry the telephony core of a very large telecom customer and other high-volume channels. The largest tenant is the hot one, so the scaling strategy cannot rely on spreading load by account.

Details: [ADR 0003](https://github.com/robotelos/robotelos/blob/main/docs/adr/0003-scale-out-with-partitioning-replicas-and-citus.md), section "Context".

## Considered Options

- Shard by account
- A different engine or log (Temporal, Restate, Kafka, distributed SQL)
- Application-level sharding of plain PostgreSQL
- Partitioning, read replicas and Citus, distributed by conversation

The reasons for and against each are in [ADR 0003](https://github.com/robotelos/robotelos/blob/main/docs/adr/0003-scale-out-with-partitioning-replicas-and-citus.md).

## Decision Outcome

Scale out in stages: table partitioning and read replicas first, then Citus. The distribution key is the conversation, not the account, and everything that commits atomically with a conversation (events, approvals, the engine's runs and Operation ledger) sits on the same shard.

- **robotelos status:** Proposed
- **Implemented:** partly

## More Information

Amended by [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): goal data (goals, goal events, runs, Operations, standing goals and their slots) is colocated by account and owner. The conversation journal stays colocated by conversation. The decision above is unchanged.

Status line of the ADR: Proposed. The strategy (partitioning, read replicas, Citus) was set by the project owner on 2026-11-13; the details below are to be validated by the spikes at the end before this is accepted.
