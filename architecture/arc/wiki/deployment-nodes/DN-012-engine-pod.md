---
id: DN-012
type: deployment-node
title: Engine pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-016-engine-role]]", "[[BB-017-execution-providers]]"]
connects:
  - to: "[[DN-005-data-database]]"
    protocol: PostgreSQL
  - to: "[[DN-003-secret-store]]"
    protocol: file mount
technology: "robotelos-data-plane image, role engine"
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]"]
state: current
superseded-by:
---

# Engine pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
