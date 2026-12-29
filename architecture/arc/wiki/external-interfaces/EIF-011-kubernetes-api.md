---
id: EIF-011
type: external-interface
title: Kubernetes API
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-004-fleet-agent]]", "[[BB-005-kubernetes-operator]]", "[[DN-001-kubernetes-cluster]]", "[[DR-037-fleet-agent-and-kubernetes-operator-ownership]]", "[[DT-025-runtime-pool]]"]
tags: [external-interface]
partner: "The Kubernetes API server of the cluster Robotelos runs in"
tier: support
short-title: "Kubernetes"
flows:
  - { data: "Desired runtime pools; pool Deployments, Services and autoscalers", direction: "outbound", format: "Kubernetes API", trigger: "Fleet agent on a new desired pool; operator on reconcile", label: "pools" }
  - { data: "Pool and workload status", direction: "inbound", format: "Kubernetes watch", trigger: "Status changes", label: "status" }
---

# Kubernetes API

**Purpose.** Runs and scales the shared runtime pools on a cluster.

**Flows.** The fleet agent writes only the desired pool spec; the operator reconciles the workloads and holds no control-plane credential ([[DR-037-fleet-agent-and-kubernetes-operator-ownership]]). A fleet without Kubernetes skips this interface.

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
