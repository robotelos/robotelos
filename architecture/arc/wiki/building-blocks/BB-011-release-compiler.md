---
id: BB-011
type: building-block
title: Release compiler
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-001-control-plane]]"
drivers: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]"]
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-041-release-versioning-and-publishing]]"]
uses: ["[[BB-010-resource-management]]"]
location: "runtime/controlplane/releases"
state: current
superseded-by:
---

# Release compiler

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Compiles a published agent version into an immutable, content-addressed release (schema 4) that is the same artifact in every environment.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
