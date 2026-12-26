---
id: RS-004
type: runtime-scenario
title: Attach a second client to a running conversation
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [runtime-scenario]
steps:
  - {from: "[[STK-002-customer-or-represented-party]]", to: "[[BB-015-gateway-role]]", message: "attach with a cursor"}
  - {from: "[[BB-015-gateway-role]]", to: "[[BB-015-gateway-role]]", message: "snapshot at a committed watermark"}
  - {from: "[[BB-015-gateway-role]]", to: "[[STK-002-customer-or-represented-party]]", message: "ordered replay after the cursor, then live events"}
realizes: ["[[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]"]
decisions: ["[[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]"]
state: current
superseded-by:
---

# Attach a second client to a running conversation

> follows [[arc42]] (section 6)

## Notes

Notifications (LISTEN/NOTIFY) are wakeups only; durable rows are the truth (PRD 5.5).
