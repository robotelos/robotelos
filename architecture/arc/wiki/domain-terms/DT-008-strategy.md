---
id: DT-008
type: domain-term
title: Strategy
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What an agent is made of
agreed: false
stereotype:
---

# Strategy

**Definition.** How a run decides its next step.

**In context.** A scalar value of the agent spec and the release: `goal_task` or `react`. The two are separate and stay comparable on the same tasks (ADR 0020). As built: The Control API and the release compiler accept both values (`runtime/controlplane/agents/agents.go`, `releases/compile.go`). Only `goal_task` runs: the fleet agent refuses any other strategy as "not wired for execution" (`fleet/agent.go`).

**Distinguish from.** A [[DT-009-capability]] or [[DT-011-tool]] is something a run uses; the strategy is how the run decides which one to use next.
