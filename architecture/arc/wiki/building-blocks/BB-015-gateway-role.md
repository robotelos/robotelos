---
id: BB-015
type: building-block
title: Gateway role
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-002-data-plane]]"
drivers: ["[[QR-003-tenant-isolation]]"]
decisions: ["[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]", "[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]"]
uses: ["[[BB-014-release-store]]", "[[BB-016-engine-role]]"]
location: "runtime/dataplane/gateway, protocol/server"
state: current
superseded-by:
---

# Gateway role

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Serves the conversation protocol to clients and channels, authenticates the principal, queues agent turns and delivers events. Serves one configured agent today; a release-store directory is TARGET.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
