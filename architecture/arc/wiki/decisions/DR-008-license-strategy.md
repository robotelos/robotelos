---
id: DR-008
type: decision-record
title: "License strategy"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0008]
aliases: ["ADR 0008"]
kind: architecture
decided: 2026-11-23
decision-makers: []
consulted: []
informed: []
drivers: ["[[CON-002-open-source-under-apache-2-0]]"]
amends: []
superseded-by: []
---

# License strategy

> follows [[MADR]]. Mirrors robotelos [ADR 0008](https://github.com/robotelos/robotelos/blob/main/docs/adr/0008-license-strategy.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The project had to choose between an OSI open-source licence and source-available licences, and wanted to keep the path to the Cloud Native Computing Foundation open.

Details: [ADR 0008](https://github.com/robotelos/robotelos/blob/main/docs/adr/0008-license-strategy.md), section "Context".

## Considered Options

- Source-available (FSL, BSL)
- AGPL
- Apache-2.0 for the whole repository

The reasons for and against each are in [ADR 0008](https://github.com/robotelos/robotelos/blob/main/docs/adr/0008-license-strategy.md).

## Decision Outcome

Everything in the repository is Apache-2.0, with no second licence for any directory. Every file carries an SPDX header or is covered by `REUSE.toml`, and a CI check enforces it.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-23. Apache-2.0 for the whole repository. The contribution and trademark questions below are open.
