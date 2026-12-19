---
id: DR-004
type: decision-record
title: "Retention, erasure and GDPR"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0004]
aliases: ["ADR 0004"]
kind: architecture
decided: 2026-11-13
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Retention, erasure and GDPR

> follows [[MADR]]. Mirrors robotelos [ADR 0004](https://github.com/robotelos/robotelos/blob/main/docs/adr/0004-retention-erasure-and-gdpr.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The conversation journal is append-only for integrity and replay, while GDPR requires storage limitation and erasure. Conversations hold personal data, and the engine adds copies in transcripts, ledger rows, object storage, replicas and backups.

Details: [ADR 0004](https://github.com/robotelos/robotelos/blob/main/docs/adr/0004-retention-erasure-and-gdpr.md), section "Context".

## Considered Options

- A time-to-live per event
- Plain row deletion without encryption
- One encryption key per data subject
- Retention per conversation, with a key per conversation that can be destroyed

The reasons for and against each are in [ADR 0004](https://github.com/robotelos/robotelos/blob/main/docs/adr/0004-retention-erasure-and-gdpr.md).

## Decision Outcome

The unit of retention is the conversation, never the single event. A conversation moves from active to closed to expired to purged. Erasure destroys the conversation's key (crypto-shredding), so copies in backups and replicas become unreadable without breaking replay.

- **robotelos status:** Proposed
- **Implemented:** partly

## More Information

Status line of the ADR: Proposed, 2026-11-13. Partly built: retention classes, segment columns, the class-and-month partitioned journal (migration `20261113120700`), idle close, expiry purge with tombstones, and receipt and turn sweeps (`runtime/cmd/retention`, migration `20261113120900`). Segment rollover is built for the explicit-successor design (`conversation_ended` error with the successor id; `ConversationContent.predecessor` and `successor`; `protocol/server/segments.go`). The Go client SDK follows the successor (`protocol/client/robotelos`, `client.Successor`). Not built: other SDKs and channel adapters following it, a thread view across segments, encryption and key destruction, subject erasure and export, partition drops. Raised by the project owner while preparing the partitioning in ADR 0003. Not legal advice: the legal bases, retention periods and the Telekom-specific duties below must be confirmed by the data protection officer and counsel before this is accepted.
