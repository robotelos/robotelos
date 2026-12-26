---
id: BB-021
type: building-block
title: Semantic Capability Layer
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-016-engine-role]]"
drivers: ["[[QR-004-the-model-cannot-grant-authority]]"]
decisions: ["[[DR-019-capabilities-as-control-plane-resources-and-the-release-capa]]", "[[DR-029-typed-ports-derivation-and-progressive-disclosure]]"]
uses: ["[[BB-017-execution-providers]]"]
location: "runtime/dataplane/capabilities"
state: current
superseded-by:
---

# Semantic Capability Layer

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Capability contracts, typed ports, the release capability list and policy for goal_task; Go literals with an allow-all policy today.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
