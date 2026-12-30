---
id: DT-006
type: domain-term
title: AgentOperation
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [domain-term]
aliases: [Operation]
translations: {}
bounded-context: Data plane engine
agreed: false
stereotype: 
---

# AgentOperation

**Definition.** One recorded step of a run in the Operation ledger: intent is written before anything external happens, the result after.

**In context.** PRD invariant 1 names it; the code calls it Operation (`robotelos_engine_operations`).

**Distinguish from.** [[DT-002-effect]], which is the outcome of a capability Operation, and [[DT-001-run]], which contains it.
