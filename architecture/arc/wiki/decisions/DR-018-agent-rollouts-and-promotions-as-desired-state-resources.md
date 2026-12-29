---
id: DR-018
type: decision-record
title: "Agent rollouts and promotions as desired-state resources"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0018]
aliases: ["ADR 0018"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Agent rollouts and promotions as desired-state resources

> follows [[MADR]]. Mirrors robotelos [ADR 0018](https://github.com/robotelos/robotelos/blob/main/docs/adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Users changed what runs through commands (deploy, promote, rollback), each with its own flags. Upcoming needs (canary share, pauses, gates) would each add flags, and nothing was declarative or watchable.

Details: [ADR 0018](https://github.com/robotelos/robotelos/blob/main/docs/adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md), section "Context".

## Considered Options

- Keep commands and add flags
- A file format for the command arguments
- Two kinds of resource, AgentRollout and Promotion
- One desired-state resource applied with `robotelos apply`

The reasons for and against each are in [ADR 0018](https://github.com/robotelos/robotelos/blob/main/docs/adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md).

## Decision Outcome

Putting a version into an environment is a resource with a spec (what we want) and a status (what is true), applied with `robotelos apply -f`. The old deploy and promote commands go away once the resources exist.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-18; the direction (desired state over commands, one way to do each thing, a small CLI) is the project owner's.
