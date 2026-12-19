---
id: DR-029
type: decision-record
title: "Typed ports, derivation and progressive disclosure"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0027]
aliases: ["ADR 0027"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Typed ports, derivation and progressive disclosure

> follows [[MADR]]. Mirrors robotelos [ADR 0027](https://github.com/robotelos/robotelos/blob/main/docs/adr/0027-typed-ports-derivation-and-progressive-disclosure.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The planner prompt carried every capability with every input, so it grew with the catalog, and a step could not use the output of an earlier step.

Details: [ADR 0027](https://github.com/robotelos/robotelos/blob/main/docs/adr/0027-typed-ports-derivation-and-progressive-disclosure.md), section "Context".

## Considered Options

- Hand-written decompositions per task
- Let the model compose everything
- Types inferred from field names
- Typed inputs and outputs, with derivation and progressive disclosure

The reasons for and against each are in [ADR 0027](https://github.com/robotelos/robotelos/blob/main/docs/adr/0027-typed-ports-derivation-and-progressive-disclosure.md).

## Decision Outcome

Capability inputs and outputs carry semantic types. An unfilled typed input becomes a precondition the planner must satisfy, a typed output is an effect, and steps are derived from these contracts. The model sees capabilities progressively instead of the whole catalog.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-25. The direction was agreed by the project owner on 2026-11-24 (`DESIGN-HTP-METHODS.md`); slices H1 to H4 are built. Slice H5 is not part of this ADR: its first half is ADR 0019 (release scope), its second half (planning to the next boundary) is deferred.
