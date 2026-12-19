---
id: DT-015
type: domain-term
title: Harness
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: ["[[BB-003-harness]]"]
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What runs an agent
agreed: false
stereotype:
---

# Harness

**Definition.** The repository's sandboxed runner for one bounded step of agent code.

**In context.** It holds no authoritative state. This is the only thing "Harness" names in new text. As built: Directory `harness/`; contract `api/proto/robotelos/harness/v1/harness.proto` with `Start` and `Inspect` only. The bidirectional stream of ADR 0002 is not built. Rule (not a code check): the Goal Manager, the Task Planner and the Behavior Tree are Runtime code and never run in a sandbox (engine-and-harness.md, section 2).

**Distinguish from.** The [[DT-014-engine]] owns progression and the ledger; the harness only executes a step it is given. Pictures from before 2026-11-25 used "Agent Harness" for the engine; that name is retired.
