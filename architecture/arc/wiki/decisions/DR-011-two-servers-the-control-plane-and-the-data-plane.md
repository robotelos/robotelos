---
id: DR-011
type: decision-record
title: "Two servers, the control plane and the data plane"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0011]
aliases: ["ADR 0011"]
kind: architecture
decided: 2026-11-16
decision-makers: []
consulted: []
informed: []
drivers: ["[[CON-006-go-control-plane-and-data-plane-on-postgresql]]"]
amends: []
superseded-by: []
---

# Two servers, the control plane and the data plane

> follows [[MADR]]. Mirrors robotelos [ADR 0011](https://github.com/robotelos/robotelos/blob/main/docs/adr/0011-two-servers-control-and-data-plane.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Five server-like programs existed, with overlapping roles and unclear deployment units.

Details: [ADR 0011](https://github.com/robotelos/robotelos/blob/main/docs/adr/0011-two-servers-control-and-data-plane.md), section "Context".

## Considered Options

- Four deployment units from an earlier proposal
- Two servers: a control plane and a data plane

The reasons for and against each are in [ADR 0011](https://github.com/robotelos/robotelos/blob/main/docs/adr/0011-two-servers-control-and-data-plane.md).

## Decision Outcome

There are two servers. The control plane holds definitions, versions, deployments, policy, admission and identity. The data plane advances work and serves connections, hosting the conversation gateway and the engine. One data plane binary runs several roles.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted (decided with the product owner on 2026-11-16)
