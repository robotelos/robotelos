---
id: DN-002
type: deployment-node
title: Identity provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: ["[[EIF-004-identity-provider]]"]
tags: [deployment-node]
stereotype: service
parent: "[[DN-001-kubernetes-cluster]]"
hosts: []
connects: []
technology: "OIDC; Keycloak in development"
decisions: ["[[DR-007-web-architecture-and-identity]]"]
state: current
superseded-by:
---

# Identity provider

> follows [[arc42]] (section 7)

## Purpose

The organization's own OIDC identity provider. The dev chart ships Keycloak.
