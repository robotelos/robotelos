---
id: DT-021
type: domain-term
title: Operation ledger
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["ledger"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Operation ledger

**Definition.** The engine's single durable record of every step a run takes: each model call, tool or capability call, wait and message is written as an Operation with a stable key before it is carried out, and its outcome is written after.

**In context.** Because intent is recorded before acting, a run that crashes can be resumed: the engine replays the ledger, finds which Operations finished, and never repeats one that already changed something outside. One ledger replaced the five progress records of the earlier system ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]). Task and Effect are derived from it ([[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]).

**Distinguish from.** [[DT-006-agentoperation]] is one entry in the ledger. The conversation journal ([[DT-005-conversation]]) records what participants see; the ledger records what the engine did.
