---
id: DR-036
type: decision-record
title: "The Robotelos Assistant starts as a `react` agent"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0033]
aliases: ["ADR 0033"]
kind: architecture
decided: 2026-11-27
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# The Robotelos Assistant starts as a `react` agent

> follows [[MADR]]. Mirrors robotelos [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-robotelos-assistant-starts-as-a-react-agent.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The earlier product had a data-defined assistant (a prompt, skills and platform tools) and a hand-coded agent service. Robotelos needed a first version of its assistant.

Details: [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-robotelos-assistant-starts-as-a-react-agent.md), section "Context".

## Considered Options

- Port the hand-coded service
- Start with `goal_task`
- Port the data-defined assistant as a `react` agent

The reasons for and against each are in [ADR 0033](https://github.com/robotelos/robotelos/blob/main/docs/adr/0033-robotelos-assistant-starts-as-a-react-agent.md).

## Decision Outcome

The assistant starts as a `react` agent with its prompt, five skills and the platform MCP tools. A `goal_task` version follows later, and the two are compared.

- **robotelos status:** Accepted
- **Implemented:** no

## More Information

Status line of the ADR: Accepted, 2026-11-27 (owner decisions A and B of that day).
