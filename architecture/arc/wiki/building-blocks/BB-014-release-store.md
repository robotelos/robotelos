---
id: BB-014
type: building-block
title: Release store
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-002-data-plane]]"
drivers: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]"]
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]"]
uses: []
location: "db/data/migrations, releasestore"
state: current
superseded-by:
---

# Release store

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Compiled, serving and pinned releases in the data database; a conversation pins its release at first admission. Goals and standing goals move to the eligible release at the next safe point ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md), not built yet for goals).

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
