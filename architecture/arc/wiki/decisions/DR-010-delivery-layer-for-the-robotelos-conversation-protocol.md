---
id: DR-010
type: decision-record
title: "Delivery layer for the Robotelos Conversation Protocol"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0010]
aliases: ["ADR 0010"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[CON-005-adapters-never-redefine-domain-state]]"]
amends: []
superseded-by: []
---

# Delivery layer for the Robotelos Conversation Protocol

> follows [[MADR]]. Mirrors robotelos [ADR 0010](https://github.com/robotelos/robotelos/blob/main/docs/adr/0010-delivery-layer-for-the-protocol.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The conversation protocol pushes durable facts that must be replayable after a reconnect, and ephemeral frames (typing, token deltas) that are never replayed. The question was whether to keep the in-house delivery layer or adopt a messaging service.

Details: [ADR 0010](https://github.com/robotelos/robotelos/blob/main/docs/adr/0010-delivery-layer-for-the-protocol.md), section "Context".

## Considered Options

- A. Keep the in-house delivery layer (WebSocket, SSE, gRPC, a PostgreSQL bus)
- B. Centrifugo as the connection and fan-out layer under the protocol
- C. Centrifugo as the protocol itself

The reasons for and against each are in [ADR 0010](https://github.com/robotelos/robotelos/blob/main/docs/adr/0010-delivery-layer-for-the-protocol.md).

## Decision Outcome

Keep the protocol and the PostgreSQL journal, and keep option A for now, because the PostgreSQL bus already covers fan-out across nodes. Centrifugo (option B) is revisited when a measured need appears, such as more connections than one node can serve.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Written 2026-11-14 as a draft; the decision it proposed (keep the in-house delivery layer, option A; reject option C; revisit option B on a measured need) is what was built.
