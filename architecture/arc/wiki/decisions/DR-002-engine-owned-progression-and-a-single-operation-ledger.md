---
id: DR-002
type: decision-record
title: "Engine-owned progression and a single Operation ledger"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0002]
aliases: ["ADR 0002"]
kind: architecture
decided: 2026-11-11
decision-makers: []
consulted: []
informed: []
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]"]
amends: []
superseded-by: []
---

# Engine-owned progression and a single Operation ledger

> follows [[MADR]]. Mirrors robotelos [ADR 0002](https://github.com/robotelos/robotelos/blob/main/docs/adr/0002-engine-owned-progression-and-operation-ledger.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The earlier TypeScript system had five records describing the progress of the same run (a workflow journal, a tick ledger, an outbox, a harness journal and an operation record), and three documents named the owner of retries differently. Recovery after a crash depended on which of them was right.

Details: [ADR 0002](https://github.com/robotelos/robotelos/blob/main/docs/adr/0002-engine-owned-progression-and-operation-ledger.md), section "Context".

## Considered Options

- Keep the harness as owner of progression, with three separate durability records
- Use Temporal or Restate as the workflow engine
- Use DBOS Go
- Let a Robotelos engine own progression, with one ledger in PostgreSQL

The reasons for and against each are in [ADR 0002](https://github.com/robotelos/robotelos/blob/main/docs/adr/0002-engine-owned-progression-and-operation-ledger.md).

## Decision Outcome

A Robotelos engine owns progression. It claims a run with a fence epoch, decides the next step and commits state, intents and wake-ups in one PostgreSQL transaction. The harness only runs a bounded step and keeps no authoritative state. One Operation ledger replaces all earlier progress records. Temporal and Restate were rejected because their state lives outside PostgreSQL, so no step could commit atomically with Robotelos data; DBOS was excluded by the owner.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted by the project owner on 2026-11-11. Supersedes ADR 0001 in part
