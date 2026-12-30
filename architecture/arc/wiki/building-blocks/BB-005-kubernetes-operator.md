---
id: BB-005
type: building-block
title: Kubernetes operator
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: ["[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
decisions: ["[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-037-fleet-agent-and-kubernetes-operator-ownership]]"]
uses: []
location: "cmd/robotelos-operator, operator/"
state: current
superseded-by:
---

# Kubernetes operator

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Kubernetes controller for the AgentRuntimePool resource.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
