---
id: DT-024
type: domain-term
title: Fleet and fleet agent
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [domain-term]
aliases: ["fleet", "fleet agent"]
translations: {}
bounded-context: Delivery of releases
agreed: false
stereotype:
---

# Fleet and fleet agent

**Definition.** A fleet is one data plane installation (a cluster or a host) that runs agents; the fleet agent is the small process in it that pulls compiled releases from the control plane and reports back what is active.

**In context.** The fleet agent always dials out, so a data plane behind a firewall needs no inbound connection. It keeps the last good releases when the control plane is unreachable, so running agents carry on ([[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]], [[DR-037-fleet-agent-and-kubernetes-operator-ownership]]).

**Distinguish from.** The Kubernetes operator ([[BB-005-kubernetes-operator]]) changes workloads; the fleet agent only activates releases and projects pool specs.
