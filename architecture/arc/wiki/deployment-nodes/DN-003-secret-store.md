---
id: DN-003
type: deployment-node
title: Secret store
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: ["[[EIF-005-secret-and-key-backend]]"]
tags: [deployment-node]
stereotype: service
parent: "[[DN-001-kubernetes-cluster]]"
hosts: []
connects: []
technology: "mounted files today; OpenBao proposed"
decisions: ["[[DR-016-openbao-as-a-portable-secrets-and-key-backend]]"]
state: current
superseded-by:
---

# Secret store

> follows [[arc42]] (section 7)

## Purpose

Secret references resolve here; OpenBao is a proposal (ADR 0016).
