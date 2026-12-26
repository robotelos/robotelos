---
id: DN-007
type: deployment-node
title: Web UI pod
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: container
parent: "[[DN-001-kubernetes-cluster]]"
hosts: ["[[BB-006-web-ui]]"]
connects:
  - to: "[[DN-006-control-plane-pod]]"
    protocol: HTTPS (Control API)
technology: "robotelos-ui image"
decisions: ["[[DR-012-next-js-web-application-with-go-control-api]]"]
state: current
superseded-by:
---

# Web UI pod

> follows [[arc42]] (section 7)

## Purpose

See the Helm chart in deploy/helm.
