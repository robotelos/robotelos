---
id: DR-043
type: decision-record
title: "Web console distribution: Next.js server, static export or Go-served SPA"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0039]
aliases: ["ADR 0039"]
kind: architecture
decided: 2026-12-06
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Web console distribution: Next.js server, static export or Go-served SPA

> follows [[MADR]]. Mirrors robotelos [ADR 0039](https://github.com/robotelos/robotelos/blob/main/docs/adr/0039-web-console-distribution.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

An issue asked whether the web console could ship without a Node runtime, as a static export or a single-page app served by Go.

Details: [ADR 0039](https://github.com/robotelos/robotelos/blob/main/docs/adr/0039-web-console-distribution.md), section "Context".

## Considered Options

- A. Keep the Next.js server
- B. Next.js static export
- C. A single-page app served by Go

The reasons for and against each are in [ADR 0039](https://github.com/robotelos/robotelos/blob/main/docs/adr/0039-web-console-distribution.md).

## Decision Outcome

Keep the Next.js server for now. A static export isn't feasible without removing server features, and a Go-served app would be a rewrite of the console's data layer. New code is written so that option C stays possible.

- **robotelos status:** Proposed
- **Implemented:** no

## More Information

Status line of the ADR: Proposed (2026-12-06). Decides issue #174. Needs review before any implementation.
