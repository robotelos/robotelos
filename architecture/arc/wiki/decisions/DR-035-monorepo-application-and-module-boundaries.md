---
id: DR-035
type: decision-record
title: "Monorepo application and module boundaries"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0033]
aliases: ["ADR 0033"]
kind: architecture
decided: 
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Monorepo application and module boundaries

> follows [[MADR]]. Mirrors robotelos [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-monorepo-application-boundaries.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Entry points were spread across folders, and the internal package boundary didn't separate servers from clients, so applications could import each other.

Details: [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-monorepo-application-boundaries.md), section "Context".

## Considered Options

- Several Go modules
- One module with entry points under `cmd/` and checked boundaries

The reasons for and against each are in [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-monorepo-application-boundaries.md).

## Decision Outcome

One Go module, with every product binary under `cmd/`. Control plane, data plane, fleet agent, operator, MCP server and CLI stay independently buildable, and the web UI and site keep their own builds.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted
