---
id: DR-037
type: decision-record
title: "Fleet agent and Kubernetes operator ownership"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0034]
aliases: ["ADR 0034"]
kind: architecture
decided: 
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Fleet agent and Kubernetes operator ownership

> follows [[MADR]]. Mirrors robotelos [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-fleet-agent-and-operator-ownership.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Who writes what between the fleet agent and the Kubernetes operator was unclear, and the operator should not need control-plane credentials.

Details: [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-fleet-agent-and-operator-ownership.md), section "Context".

## Considered Options

- The operator reads the control plane directly
- The fleet agent projects desired pools, the operator reconciles them

The reasons for and against each are in [ADR 0034](https://github.com/robotelos/robotelos/blob/main/docs/adr/0034-fleet-agent-and-operator-ownership.md).

## Decision Outcome

The control database is authoritative for fleet intent. The fleet agent syncs outbound, activates releases and is the only writer of the desired pool spec. The operator reconciles Kubernetes objects for pools and holds no control-plane credential. Activating a release is kept separate from changing infrastructure.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted
