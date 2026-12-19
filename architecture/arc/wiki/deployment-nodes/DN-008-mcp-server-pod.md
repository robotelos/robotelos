---
id: DN-008
type: deployment-node
title: MCP server pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-008-mcp-server]]"]
connects:
  - to: "[[DN-006-control-plane-pod]]"
    protocol: gRPC (Control API)
technology: "robotelos-mcp-server image"
decisions: []
state: current
superseded-by:
---

# MCP server pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
