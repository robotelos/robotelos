---
id: SOL-010
type: solution-strategy
title: Conversations as a durable journal with live delivery
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]"]
decisions: ["[[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]", "[[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]]"]
state: current
superseded-by:
---

# Conversations as a durable journal with live delivery

> follows [[arc42]] (section 4)

**In short.** A conversation is a durable, ordered log. A client that reconnects catches up from where it left off, and live updates only tell clients that something new is there. On voice calls, Robotelos records what the person actually heard before they interrupted.

## Strategy

- The conversation is a durable, ordered journal; clients attach with snapshot and replay; notifications are wakeups only → any client can reconnect without losing or repeating work ([[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]).
- An in-house delivery layer instead of a third-party realtime service ([[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]).
- Voice records what the person actually heard before a barge-in, so answers bind only to heard choices ([[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]]).
