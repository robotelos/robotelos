---
id: CC-001
type: crosscutting-concept
title: Tenant isolation with row-level security
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: safety-security
applies-to: ["[[BB-001-control-plane]]", "[[BB-002-data-plane]]", "[[DN-004-control-database]]", "[[DN-005-data-database]]"]
drivers: ["[[QR-003-tenant-isolation]]"]
decisions: ["[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]", "[[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]"]
state: current
superseded-by:
---

# Tenant isolation with row-level security

> follows [[arc42]] (section 8)

- Explicit `account_id` on every tenant row; row-level security forced in all three migration chains.
- Separate least-privilege database roles for the application roles and the engine.
- Tenant identity comes from the authenticated server context, set transaction-local; missing context denies.
- An agent of another account is unknown, never forbidden.
