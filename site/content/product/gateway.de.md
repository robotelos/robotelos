---
title: "Gateway & RoboCoP"
description: "Unterhaltungen, Zustellungen, Freigaben und Clients des Multi-Client-Protokolls."
weight: 50
tag: "Protokoll"
headline: "Agentenarbeit mit belegbarem Zustand ausliefern"
mascot: "mail"
cta:
  - label: "Protokoll-Referenz"
    url: "/docs/reference/protocol/"
    primary: true
  - label: "RoboCoP-Spezifikation"
    url: "/docs/specification/"
---

Das Gateway verantwortet das Unterhaltungsprotokoll (RoboCoP): geordnete Frames abonnieren, Freigaben mit genau der angezeigten Nutzlast beantworten und Client-Reconnects überstehen, ohne den Fortschritt der Engine zu verlieren.

## Einsatz

- Sie bauen Chat-, Voice- oder eigene Clients auf WebSocket, gRPC oder HTTP/SSE.
- Sie bauen eine Anwendung, die über das Protokoll mit Agents spricht.

## Weiterlesen

- [Ersten Agent erstellen](/docs/getting-started/create-your-first-agent/).
- [Protokoll-Referenz](/docs/reference/protocol/).
- [Spezifikation](/docs/specification/).
