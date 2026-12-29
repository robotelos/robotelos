---
id: DR-034
type: decision-record
title: "MCP connection changes roll out on the connection, with versioned credentials"
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]","[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [decision-record, adr-0032]
aliases: ["ADR 0032"]
kind: architecture
decided: 2026-11-26
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# MCP connection changes roll out on the connection, with versioned credentials

> follows [[MADR]]. Mirrors robotelos [ADR 0032](https://github.com/robotelos/robotelos/blob/main/docs/adr/0032-connection-rollout-and-versioned-credentials.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Re-applying an agent rollout after an MCP connection changed created no new generation, so a new URL or credential never reached the environment.

Details: [ADR 0032](https://github.com/robotelos/robotelos/blob/main/docs/adr/0032-connection-rollout-and-versioned-credentials.md), section "Context".

## Considered Options

- Roll connection changes out through agent rollouts
- A separate rollout on the connection

The reasons for and against each are in [ADR 0032](https://github.com/robotelos/robotelos/blob/main/docs/adr/0032-connection-rollout-and-versioned-credentials.md).

## Decision Outcome

A change of URL or credential gets its own gradual rollout on the connection, and credentials are versioned. Tool changes still go through a new server version and an agent rollout.

- **robotelos status:** Accepted as direction
- **Implemented:** no

## More Information

Status line of the ADR: Accepted as direction, 2026-11-26 (owner decision D5 of that day). The design is open and needs its own document.

> [!note] Target direction changed on 2026-12-12: the owner wants connection and credential versions to be agent dependencies and one AgentRollout. See [[SOL-015-dependency-aware-agent-progressive-delivery]] and [[ISS-001-align-agent-delivery-adrs-with-owner-direction]]. The proposed [ADR 0046](https://github.com/robotelos/robotelos/pull/452) is not yet merged. This page still reflects the existing robotelos authority pending ADR alignment.
