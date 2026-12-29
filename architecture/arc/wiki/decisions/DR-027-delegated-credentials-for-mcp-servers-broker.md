---
id: DR-027
type: decision-record
title: "Delegated credentials for MCP servers (broker)"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0025]
aliases: ["ADR 0025"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Delegated credentials for MCP servers (broker)

> follows [[MADR]]. Mirrors robotelos [ADR 0025](https://github.com/robotelos/robotelos/blob/main/docs/adr/0025-delegated-credentials-for-mcp-servers.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Some MCP servers expect the caller's own token, so their data access is scoped to that person. Work that outlives the request has no valid caller token.

Details: [ADR 0025](https://github.com/robotelos/robotelos/blob/main/docs/adr/0025-delegated-credentials-for-mcp-servers.md), section "Context".

## Considered Options

- Forward the live caller token
- Store the user's refresh token
- Token exchange or a broker

The reasons for and against each are in [ADR 0025](https://github.com/robotelos/robotelos/blob/main/docs/adr/0025-delegated-credentials-for-mcp-servers.md).

## Decision Outcome

Robotelos stores no user credential. In the first round, a call to such a server fails closed with the reason `needs_live_session`, and the model continues without it. The source of a delegated credential is decided later.

- **robotelos status:** Proposed
- **Implemented:** no

## More Information

Status line of the ADR: Proposed, 2026-11-25. Open. Two parts are already decided and are stated as such: the constraint (no stored user credential, ADR-MA-009, approved 2026-11-22) and the behaviour of round one (fail closed, the project owner's answer Q7 of 2026-11-25). The broker itself is not designed and nothing here is agreed beyond those two.
