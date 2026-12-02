---
title: "Gateway & MCoP"
description: "Conversations, deliveries, approvals, and multi-client protocol clients."
weight: 50
tag: "Protocol"
headline: "Deliver agent work with evidence-backed state"
mascot: "mail"
cta:
  - label: "Client SDK"
    url: "/docs/build/examples/client-sdk/"
    primary: true
  - label: "MCoP specification"
    url: "/docs/specification/"
---

The gateway owns conversation protocol (MCoP): subscribe to ordered frames, answer approvals with the payload you were shown, and survive client reconnects without losing engine progression.

## Use it when

- You build chat, voice, or custom clients on WebSocket, gRPC, or HTTP/SSE.
- You author agents that speak the protocol server SDK.

## What to read next

- [Client SDK example](/docs/build/examples/client-sdk/).
- [Server SDK example](/docs/build/examples/server-sdk/).
- [Specification](/docs/specification/).