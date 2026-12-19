---
id: DT-016
type: domain-term
title: Harness message set
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What runs an agent
agreed: false
stereotype:
---

# Harness message set

**Definition.** The four messages `Model`, `Invoke`, `Emit`, `Yield` of ADR 0002, spoken by the in-process step executor (ADR 0021).

**In context.** It is a message set, not the `harness/` runner. As built: Target. Not built.

**Distinguish from.** MCoP messages ([[DT-020-mcp-and-mcop]]) travel between clients and conversations; the harness message set travels between the engine and the step executor.
