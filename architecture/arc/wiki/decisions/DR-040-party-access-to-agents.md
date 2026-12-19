---
id: DR-040
type: decision-record
title: "Party access to agents"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0036]
aliases: ["ADR 0036"]
kind: architecture
decided: 2026-11-30
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Party access to agents

> follows [[MADR]]. Mirrors robotelos [ADR 0036](https://github.com/robotelos/robotelos/blob/main/docs/adr/0036-party-access-to-agents.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Tenants deploy agents that people who are not account members use, such as customers on a phone line. Only members could get a conversation token.

Details: [ADR 0036](https://github.com/robotelos/robotelos/blob/main/docs/adr/0036-party-access-to-agents.md), section "Context".

## Considered Options

- Make parties account members
- Parties as their own principals under one tenant

The reasons for and against each are in [ADR 0036](https://github.com/robotelos/robotelos/blob/main/docs/adr/0036-party-access-to-agents.md).

## Decision Outcome

A party is a person or organization under exactly one tenant, never automatically a member. Its identity comes from the tenant's system by token exchange, it may invoke an agent through the agent's audience, and it sees only its own conversations. This is accepted as direction; nothing is built.

- **robotelos status:** Accepted as direction
- **Implemented:** no

## More Information

Status line of the ADR: Accepted as direction, 2026-11-30 (owner decisions). The detailed design is open. Agreed are only "Agreed decisions" and the amendment of ADR 0029 that the owner confirmed (first paragraph of "Amendments and conflicts").
