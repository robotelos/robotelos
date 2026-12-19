---
id: DT-019
type: domain-term
title: Control plane and data plane
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What runs an agent
agreed: false
stereotype:
---

# Control plane and data plane

**Definition.** The two servers of Robotelos: the control plane manages agents, releases and rollouts; the data plane runs agents and serves conversations ([[DR-011-two-servers-the-control-plane-and-the-data-plane]]).

**In context.** The control plane holds definitions, versions, releases and rollouts; the data plane serves conversations and runs agents from compiled releases, with its own database (ADR 0013). As built: `runtime/controlplane/cmd/controlplane`, `runtime/dataplane/cmd/dataplane` (roles `gateway`, `engine`, `dispatch`); migration chains `db/control`, `db/data`, `db/migrations`.

**Distinguish from.** The control plane is where people define and release agents; the data plane is where customers' conversations happen and agents run. A [[DT-024-fleet-and-fleet-agent]] connects the two.
