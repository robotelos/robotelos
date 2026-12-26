---
id: DT-025
type: domain-term
title: Runtime pool
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [domain-term]
aliases: ["AgentRuntimePool"]
translations: {}
bounded-context: Delivery of releases
agreed: false
stereotype:
---

# Runtime pool

**Definition.** A group of shared worker processes, defined by a runtime profile (image, capacity, placement), on which many agents run.

**In context.** Robotelos never starts a workload per agent: publishing an agent changes data in the release store, not Kubernetes objects ([[DR-014-shared-runtime-pools-no-workload-per-agent]]). On Kubernetes a pool is an `AgentRuntimePool` resource that the operator reconciles.

**Distinguish from.** A [[DT-012-release]] is what runs; a runtime pool is where it runs.
