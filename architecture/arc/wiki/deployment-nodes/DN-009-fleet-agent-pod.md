---
id: DN-009
type: deployment-node
title: Fleet agent pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-004-fleet-agent]]"]
connects:
  - to: "[[DN-006-control-plane-pod]]"
    protocol: gRPC (fleet sync)
  - to: "[[DN-005-data-database]]"
    protocol: PostgreSQL
technology: "robotelos-fleet-agent image"
decisions: ["[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]", "[[DR-038-provided-agents-one-account-s-agent-offered-to-every-account]]"]
state: current
superseded-by:
---

# Fleet agent pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
