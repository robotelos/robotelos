---
id: DR-026
type: decision-record
title: "ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0024]
aliases: ["ADR 0024"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling

> follows [[MADR]]. Mirrors robotelos [ADR 0024](https://github.com/robotelos/robotelos/blob/main/docs/adr/0024-react-on-the-operation-ledger.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

An earlier decision put ReAct on legacy scaffold tables, which have no fenced decisions and are marked not to be extended.

Details: [ADR 0024](https://github.com/robotelos/robotelos/blob/main/docs/adr/0024-react-on-the-operation-ledger.md), section "Context".

## Considered Options

- The legacy tables
- New ReAct tables
- The engine's own tables

The reasons for and against each are in [ADR 0024](https://github.com/robotelos/robotelos/blob/main/docs/adr/0024-react-on-the-operation-ledger.md).

## Decision Outcome

A `react` run is an ordinary engine run on the engine's tables; no table is added. Each harness message maps to an Operation in the ledger, which also covers serving connections, resolving secrets and lease handling.

- **robotelos status:** Accepted
- **Implemented:** no

## More Information

Status line of the ADR: Accepted, 2026-11-25: decisions 1 to 4 and 6 to 8 by the project owner's answers Q2, Q5, Q6, Q8, Q9, Q10b, Q12 and Q13 to the ReAct plan; decisions 5 (design note D3) and 9 (design note D2) by the project owner in the fix round of the same day (they were recorded as Proposed until then); decision 10 (trace shape, D4-fix) by the project owner in the fix round.
