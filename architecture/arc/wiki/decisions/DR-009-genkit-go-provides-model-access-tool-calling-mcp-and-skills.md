---
id: DR-009
type: decision-record
title: "Genkit Go provides model access, tool calling, MCP and skills, under the engine"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0009]
aliases: ["ADR 0009"]
kind: architecture
decided: 2026-11-16
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Genkit Go provides model access, tool calling, MCP and skills, under the engine

> follows [[MADR]]. Mirrors robotelos [ADR 0009](https://github.com/robotelos/robotelos/blob/main/docs/adr/0009-genkit-for-model-access-tools-and-skills.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Robotelos calls models for interpretation, planning and agent steps, and does not want to write provider clients or a tool-calling loop. A framework that owns the agent loop or its own durable sessions would compete with the engine.

Details: [ADR 0009](https://github.com/robotelos/robotelos/blob/main/docs/adr/0009-genkit-for-model-access-tools-and-skills.md), section "Context".

## Considered Options

- Write own provider clients
- Google ADK
- Other agent frameworks
- Genkit Go, used for one model step at a time

The reasons for and against each are in [ADR 0009](https://github.com/robotelos/robotelos/blob/main/docs/adr/0009-genkit-for-model-access-tools-and-skills.md).

## Decision Outcome

Genkit Go provides model access, tool calling, MCP and skills. It is used only for one model step at a time; its flows, agents and sessions are not used. The engine keeps progression, authorization, approvals and the Operation ledger, and tool calls run as engine Operations.

- **robotelos status:** Accepted for model access
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted for model access, 2026-11-16 (adapter built in `runtime/dataplane/models`, Ollama first). The project owner decided not to re-implement model access, multiple providers, tool calling or skills, and asked for a spike; the spike passed (below). Tools, MCP and skills are still not built.
