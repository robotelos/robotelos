---
id: DR-012
type: decision-record
title: "Next.js web application with Go Control API"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0012]
aliases: ["ADR 0012"]
kind: architecture
decided: 2026-11-16
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Next.js web application with Go Control API

> follows [[MADR]]. Mirrors robotelos [ADR 0012](https://github.com/robotelos/robotelos/blob/main/docs/adr/0012-react-web-and-go-backend.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The web application needed a backend that is open source, depends on no hosted backend service, and keeps product rules out of the UI.

Details: [ADR 0012](https://github.com/robotelos/robotelos/blob/main/docs/adr/0012-react-web-and-go-backend.md), section "Context".

## Considered Options

- Keep a backend-as-a-service
- Next.js with Go Control APIs on PostgreSQL

The reasons for and against each are in [ADR 0012](https://github.com/robotelos/robotelos/blob/main/docs/adr/0012-react-web-and-go-backend.md).

## Decision Outcome

Next.js stays the web application and owns routing and presentation. Product rules, tenant authorization and transactions live in Go Control APIs, which are protobuf-first and UI-agnostic, on PostgreSQL with Robotelos-owned row-level security. No paid starter-kit code is in the repository.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted direction, amended 2026-11-16
