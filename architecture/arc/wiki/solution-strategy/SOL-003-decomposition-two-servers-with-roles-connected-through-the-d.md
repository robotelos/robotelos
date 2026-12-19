---
id: SOL-003
type: solution-strategy
title: "Decomposition: two servers with roles, connected through the database"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[CON-006-go-control-plane-and-data-plane-on-postgresql]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]", "[[QR-001-accepted-work-survives-restarts-and-lost-clients]]"]
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]", "[[DR-037-fleet-agent-and-kubernetes-operator-ownership]]"]
state: current
superseded-by:
---

# Decomposition: two servers with roles, connected through the database

> follows [[arc42]] (section 4)

**In short.** There are only two server programs. Each can run several roles, all together on a laptop or as separate deployments in production. The roles talk only through the database and versioned contracts, so they can be split apart later without a redesign. The data plane keeps running when the control plane is down, because it holds its own copy of every agent it runs.

## Strategy

- Two servers, control plane and data plane, each one binary with selectable roles (accounts, executions; gateway, engine) → one process for development, one Deployment per role in production ([[DR-011-two-servers-the-control-plane-and-the-data-plane]]).
- Roles talk through the database and versioned contracts, never in-process shortcuts → they can be split later without a redesign.
- Separate control and data databases; the control plane compiles a [[DT-012-release|flat release]] that the [[DT-024-fleet-and-fleet-agent|fleet agent]] pulls → the data plane runs on when the control plane is down ([[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]], [[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]).
- Shared [[DT-025-runtime-pool|runtime pools]], never a workload per agent; a Kubernetes operator owns the pools ([[DR-014-shared-runtime-pools-no-workload-per-agent]], [[DR-037-fleet-agent-and-kubernetes-operator-ownership]]).
