---
id: DN-004
type: deployment-node
title: Control database
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [deployment-node]
stereotype: service
parent: "[[DN-001-kubernetes-cluster]]"
hosts: []
connects: []
technology: "PostgreSQL"
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]"]
state: current
superseded-by:
---

# Control database

> follows [[arc42]] (section 7)

## Purpose

Control plane schema with row-level security.
