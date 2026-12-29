---
id: DR-024
type: decision-record
title: "Execution providers, sandboxes and WebAssembly"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0022]
aliases: ["ADR 0022"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Execution providers, sandboxes and WebAssembly

> follows [[MADR]]. Mirrors robotelos [ADR 0022](https://github.com/robotelos/robotelos/blob/main/docs/adr/0022-execution-providers-sandboxes-and-webassembly.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The owner's target picture showed five execution columns (native Go, embedded Wasm, remote Wasm, stateful sandbox, remote service). The code had two abstractions, and the question was whether a third layer was needed.

Details: [ADR 0022](https://github.com/robotelos/robotelos/blob/main/docs/adr/0022-execution-providers-sandboxes-and-webassembly.md), section "Context".

## Considered Options

- A sandbox layer every execution passes through
- A provider-selection package
- Two abstractions: execution provider and sandbox provider

The reasons for and against each are in [ADR 0022](https://github.com/robotelos/robotelos/blob/main/docs/adr/0022-execution-providers-sandboxes-and-webassembly.md).

## Decision Outcome

There are two abstractions and no third. An execution provider runs one Operation. A sandbox provider manages an isolated environment that outlives a call, and only agent runs in a sandbox use it. A native function, a Wasm call or a remote call need no environment and don't pass through it.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25. The project owner accepted decisions 2 to 11 and 13 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 as recommended. The study ran no experiment; the measurements that decision 9 names are a condition of building, not of this decision.
