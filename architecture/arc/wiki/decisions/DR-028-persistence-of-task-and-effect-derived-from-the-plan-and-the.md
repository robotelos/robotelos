---
id: DR-028
type: decision-record
title: "Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0026]
aliases: ["ADR 0026"]
kind: architecture
decided: 2026-11-25
decision-makers: []
consulted: []
informed: []
drivers: ["[[QR-002-no-duplicated-or-guessed-external-effects]]"]
amends: []
superseded-by: []
---

# Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own

> follows [[MADR]]. Mirrors robotelos [ADR 0026](https://github.com/robotelos/robotelos/blob/main/docs/adr/0026-persistence-of-task-and-effect.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The PRD names Task and Effect as identities with their own lifecycles, while [[DR-002-engine-owned-progression-and-a-single-operation-ledger]] says one Operation ledger replaces all effect records. The two were never mapped onto each other.

Details: [ADR 0026](https://github.com/robotelos/robotelos/blob/main/docs/adr/0026-persistence-of-task-and-effect.md), section "Context".

## Considered Options

- Own tables for tasks and effects
- Derive both from the plan and the ledger

The reasons for and against each are in [ADR 0026](https://github.com/robotelos/robotelos/blob/main/docs/adr/0026-persistence-of-task-and-effect.md).

## Decision Outcome

Task and Effect get no tables. A task is a step of an admitted plan, with its state derived from the plan and the run's Operations. An effect is a capability Operation and its outcome. The identities stay distinct by key, not by table.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-25. The project owner delegated the decision to the architect (consolidation decision O6: "the architect decides", on evidence). The owner may reverse it; the conditions under which it must be revisited are listed in the decision.
