---
id: DN-001
type: deployment-node
title: Kubernetes cluster
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: ["[[EIF-011-kubernetes-api]]"]
tags: [deployment-node]
stereotype: environment
parent:
hosts: []
connects: []
technology: "Kubernetes; Helm charts robotelos-control and robotelos-data"
decisions: ["[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-038-provided-agents-one-account-s-agent-offered-to-every-account]]"]
state: current
superseded-by:
---

# Kubernetes cluster

> follows [[arc42]] (section 7)

## Purpose

The organization's own cluster. Control and data plane can run in one cluster or in separate ones.
