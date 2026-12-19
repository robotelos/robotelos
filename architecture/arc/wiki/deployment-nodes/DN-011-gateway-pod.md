---
id: DN-011
type: deployment-node
title: Gateway pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-015-gateway-role]]"]
connects:
  - to: "[[DN-005-data-database]]"
    protocol: PostgreSQL
technology: "robotelos-data-plane image, role gateway"
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]"]
state: current
superseded-by:
---

# Gateway pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
