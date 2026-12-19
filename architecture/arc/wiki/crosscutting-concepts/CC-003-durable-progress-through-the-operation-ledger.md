---
id: CC-003
type: crosscutting-concept
title: Durable progress through the Operation ledger
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: under-the-hood
applies-to: ["[[BB-016-engine-role]]"]
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]"]
state: current
superseded-by:
---

# Durable progress through the Operation ledger

> follows [[arc42]] (section 8)

- The ledger is the only authority for progress; no framework state or transcript is a source of truth.
- Intent before dispatch: an Operation is committed AUTHORIZED before anything is sent.
- Fenced decisions on epoch, progress version and fact sequence; a 75-second lease without heartbeat.
- An ambiguous outcome is UNKNOWN and is resolved by provider evidence, never by a fresh retry.
