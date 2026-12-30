---
id: SOL-008
type: solution-strategy
title: Scale out on PostgreSQL, colocated by conversation and owner
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]"]
decisions: ["[[DR-003-scale-out-with-table-partitioning-read-replicas-and-citus]]"]
state: planned
superseded-by:
---

# Scale out on PostgreSQL, colocated by conversation and owner

> follows [[arc42]] (section 4)

**In short.** Growth stays on PostgreSQL instead of adding another database. Data that belongs to one conversation lives together on one shard, and goal data lives together by account and owner ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8), so transactions and row-level security keep working at large scale.

## Strategy

- Grow on PostgreSQL instead of adding a second store: partitioning, read replicas, then Citus with colocation by conversation_id for the journal and by account and owner for goal data ([[DR-003-scale-out-with-table-partitioning-read-replicas-and-citus]], proposed).
- Keeps transactions and row-level security intact as volume grows; partly built.
