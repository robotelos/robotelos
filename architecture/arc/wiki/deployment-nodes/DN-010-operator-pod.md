---
id: DN-010
type: deployment-node
title: Operator pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-005-kubernetes-operator]]"]
connects: []
technology: "robotelos-operator image"
decisions: ["[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-038-provided-agents-one-account-s-agent-offered-to-every-account]]"]
state: current
superseded-by:
---

# Operator pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
