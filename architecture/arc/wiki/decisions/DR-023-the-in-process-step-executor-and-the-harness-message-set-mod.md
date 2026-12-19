---
id: DR-023
type: decision-record
title: "The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`)"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0021]
aliases: ["ADR 0021"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`)

> follows [[MADR]]. Mirrors robotelos [ADR 0021](https://github.com/robotelos/robotelos/blob/main/docs/adr/0021-in-process-step-executor-and-the-harness-message-set.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The `react` strategy needs a loop: ask the model, run tools, ask again. Four documents described different owners for that loop, and the remote harness stream wasn't built.

Details: [ADR 0021](https://github.com/robotelos/robotelos/blob/main/docs/adr/0021-in-process-step-executor-and-the-harness-message-set.md), section "Context".

## Considered Options

- A framework loop (Genkit or ADK)
- Build the remote harness stream first
- An engine-owned loop with an in-process step executor

The reasons for and against each are in [ADR 0021](https://github.com/robotelos/robotelos/blob/main/docs/adr/0021-in-process-step-executor-and-the-harness-message-set.md).

## Decision Outcome

The engine owns the loop. A strategy is a pure decision over committed state, and Genkit performs one model step without running tools. The harness speaks four messages (Model, Invoke, Emit, Yield), executed in-process for now.

- **robotelos status:** Accepted
- **Implemented:** no

## More Information

Status line of the ADR: Accepted, 2026-11-25. The project owner's answers Q1 and Q2 to the ReAct plan, decision S-a, and decisions 12 and 14 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12, all of 2026-11-25.
