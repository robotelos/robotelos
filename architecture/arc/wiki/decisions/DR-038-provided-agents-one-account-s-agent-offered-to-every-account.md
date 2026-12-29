---
id: DR-038
type: decision-record
title: "Provided agents: one account's agent offered to every account"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0034]
aliases: ["ADR 0034"]
kind: architecture
decided: 2026-11-27
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Provided agents: one account's agent offered to every account

> follows [[MADR]]. Mirrors robotelos [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-provided-agents.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The earlier product offered its assistant to every workspace through a publisher account. In Robotelos an agent belongs to one account.

Details: [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-provided-agents.md), section "Context".

## Considered Options

- Build provided agents now
- Accept the direction and defer it

The reasons for and against each are in [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-provided-agents.md).

## Decision Outcome

Robotelos will be able to offer one account's agent to every account, but it is deferred. Until then the assistant lives in one account.

- **robotelos status:** Accepted as direction
- **Implemented:** no

## More Information

Status line of the ADR: Accepted as direction, 2026-11-27 (owner decision C of that day). Deferred to a later point. The design is OPEN.
