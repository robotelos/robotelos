---
id: DR-015
type: decision-record
title: "Fleet sync by watch, manifest and observation, and a synced-or-not view"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0015]
aliases: ["ADR 0015"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Fleet sync by watch, manifest and observation, and a synced-or-not view

> follows [[MADR]]. Mirrors robotelos [ADR 0015](https://github.com/robotelos/robotelos/blob/main/docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The fleet agent polled the coordinator every 200 ms per fleet and re-received every compiled release at each revision. The cost grew with the number of fleets, not with the number of changes.

Details: [ADR 0015](https://github.com/robotelos/robotelos/blob/main/docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md), section "Context".

## Considered Options

- Event-sourced desired state with deltas
- Keep polling with whole snapshots
- Level-based desired state with notifications, a manifest and observation streams

The reasons for and against each are in [ADR 0015](https://github.com/robotelos/robotelos/blob/main/docs/adr/0015-fleet-sync-watch-manifest-and-observation-streams.md).

## Decision Outcome

Desired state stays level-based and PostgreSQL stays authoritative. A notification stream only tells a fleet sooner, so a lost or duplicated notification can't make it wrong. A manifest lets a fleet fetch only what changed, and observations show whether a fleet is synced.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-17; direction agreed with the project owner in discussion (no autonomous mode; no log streams; a dashboard of what is deployed and synced and what is not yet up to date).
