---
id: DN-006
type: deployment-node
title: Control plane pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-001-control-plane]]"]
connects:
  - to: "[[DN-004-control-database]]"
    protocol: PostgreSQL
  - to: "[[DN-002-identity-provider]]"
    protocol: OIDC
technology: "robotelos-control-plane image"
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]"]
state: current
superseded-by:
---

# Control plane pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
