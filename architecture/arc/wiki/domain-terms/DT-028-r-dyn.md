---
id: DT-028
type: domain-term
title: R-DYN
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["dynamic agents requirement"]
translations: {}
bounded-context: Delivery of releases
agreed: false
stereotype:
---

# R-DYN

**Definition.** The requirement that a new agent, version or rollback never needs a redeployment or restart of the gateway or the engine.

**In context.** Everything that varies per agent (directory, tools, skills, settings, step limits) is read at run time from the data plane's release store, never from process configuration ([[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]). The name comes from ADR 0023.

**Distinguish from.** A platform upgrade (new binaries) may still need a rollout; R-DYN covers agent changes only.
