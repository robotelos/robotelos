---
id: DT-030
type: domain-term
title: UNKNOWN outcome
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["UNKNOWN"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# UNKNOWN outcome

**Definition.** The recorded result of an external call when Robotelos cannot tell whether it took effect, for example because the worker crashed after sending it.

**In context.** An ambiguous outcome is recorded as UNKNOWN, never guessed as success or failure, and the call is not repeated automatically. A person or a reconciliation step decides what happens next ([[QR-002-no-duplicated-or-guessed-external-effects]], [[DR-002-engine-owned-progression-and-a-single-operation-ledger]]).

**Distinguish from.** The other outcomes of an [[DT-002-effect]] are APPLIED and NOT_APPLIED.
