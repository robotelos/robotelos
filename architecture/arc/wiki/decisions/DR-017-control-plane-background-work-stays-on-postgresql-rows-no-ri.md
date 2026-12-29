---
id: DR-017
type: decision-record
title: "Control plane background work stays on PostgreSQL rows: no River, no DBOS"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0017]
aliases: ["ADR 0017"]
kind: architecture
decided: 2026-11-18
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Control plane background work stays on PostgreSQL rows: no River, no DBOS

> follows [[MADR]]. Mirrors robotelos [ADR 0017](https://github.com/robotelos/robotelos/blob/main/docs/adr/0017-control-plane-background-work-on-postgres-rows.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The PRD left open how the control plane runs background work such as rollouts and promotions. It already had an outbox, level-based reconcilers and locks.

Details: [ADR 0017](https://github.com/robotelos/robotelos/blob/main/docs/adr/0017-control-plane-background-work-on-postgres-rows.md), section "Context".

## Considered Options

- River for jobs
- DBOS for jobs and workflows
- River plus DBOS
- A workflow per rollout
- Rows in the control database advanced by reconcilers

The reasons for and against each are in [ADR 0017](https://github.com/robotelos/robotelos/blob/main/docs/adr/0017-control-plane-background-work-on-postgres-rows.md).

## Decision Outcome

Background work is rows in the control database, advanced by level-based reconcilers that are safe to repeat and to run in several replicas. Long-lived workflows are explicit state rows. No job framework is added.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-18. Drafted by an architecture review (not published) that compared River, DBOS, the Kubernetes work queue and the existing reconciler. Built so far: per-event isolation with backoff and parking, a progress deadline, outbox retention (`reconcile`) and the NOTIFY wake-up of the reconciler (`outbox_events` notifies per statement; `Worker.Run` listens and keeps its tick as the backstop; a deployment reached the fleet revision in 22 ms against an hour-long tick).
