---
id: BB-001
type: building-block
title: Control plane
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: ["[[CON-006-go-control-plane-and-data-plane-on-postgresql]]", "[[QR-005-executions-are-pinned-to-an-immutable-release]]"]
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-012-next-js-web-application-with-go-control-api]]", "[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]"]
uses: []
location: "cmd/robotelos-control-plane, runtime/controlplane"
state: current
superseded-by:
---

# Control plane

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Manages accounts, agents, releases, environments, rollouts and the Control API; the declarative management and policy surface.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
