---
id: DR-039
type: decision-record
title: "Fine-grained authorization: extend the native model, no relationship store now"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0035]
aliases: ["ADR 0035"]
kind: architecture
decided: 2026-11-30
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Fine-grained authorization: extend the native model, no relationship store now

> follows [[MADR]]. Mirrors robotelos [ADR 0035](https://github.com/robotelos/robotelos/blob/main/docs/adr/0035-fine-grained-authorization.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Authorization is account roles, ownership rules and row-level security. The capability policy allows everything and is checked at plan admission rather than at dispatch.

Details: [ADR 0035](https://github.com/robotelos/robotelos/blob/main/docs/adr/0035-fine-grained-authorization.md), section "Context".

## Considered Options

- A. Extend the native model in PostgreSQL
- B. OpenFGA now
- C. Another relationship store

The reasons for and against each are in [ADR 0035](https://github.com/robotelos/robotelos/blob/main/docs/adr/0035-fine-grained-authorization.md).

## Decision Outcome

Extend the native model: rights, the ledger and fencing stay in one database and transaction. A relationship store like OpenFGA is not introduced now, because it could not check atomically with the ledger and would add a second source of truth.

- **robotelos status:** Proposed
- **Implemented:** no

## More Information

Status line of the ADR: Proposed, 2026-11-30. Not agreed by the owner, except the two decisions under "Agreed so far".
