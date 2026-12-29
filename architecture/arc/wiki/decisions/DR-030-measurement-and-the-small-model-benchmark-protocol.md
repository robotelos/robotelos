---
id: DR-030
type: decision-record
title: "Measurement and the small-model benchmark protocol"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0028]
aliases: ["ADR 0028"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Measurement and the small-model benchmark protocol

> follows [[MADR]]. Mirrors robotelos [ADR 0028](https://github.com/robotelos/robotelos/blob/main/docs/adr/0028-measurement-and-the-small-model-benchmark-protocol.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The product's key claims (small models do reliable work with `goal_task`; how it compares with `react`) had no agreed way to be tested, and three documents described measurement differently.

Details: [ADR 0028](https://github.com/robotelos/robotelos/blob/main/docs/adr/0028-measurement-and-the-small-model-benchmark-protocol.md), section "Context".

## Considered Options

- A new measurement document beside the others
- A custom token counter
- One measurement design as the single authority

The reasons for and against each are in [ADR 0028](https://github.com/robotelos/robotelos/blob/main/docs/adr/0028-measurement-and-the-small-model-benchmark-protocol.md).

## Decision Outcome

`docs/architecture/measurement-design.md` is the single authority for metrics, the benchmark protocol, statistics, gates and results. Benchmarks run on the owner's development machine against the reference model `qwen3:8b`, with five runs per case for a gate.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted, 2026-11-25. Owner decision O9 of the architecture consolidation and the defaults E-Q1, E-Q2, E-Q4, E-Q5 and E-Q6, taken from the measurement review because the owner did not object (DECIDED-BY-DEFAULT; the owner may reverse them). **Amended in the fix round of 2026-11-25:** owner decision O14 replaces the default E-Q8 and the first wording of decision 8; decision 3 names the usage column.
