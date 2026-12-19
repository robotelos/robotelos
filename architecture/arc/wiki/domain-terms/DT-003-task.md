---
id: DT-003
type: domain-term
title: Task
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: ["[[DT-001-run]]", "[[DT-002-effect]]"]
tags: [domain-term]
aliases: []
translations: {}
bounded-context: Planning
agreed: false
stereotype:
---

# Task

**Definition.** One unit of work inside a goal: the use of one capability with
its input.

**In context.** As built, a Task is a step of the run's admitted plan
(`runtime/dataplane/planning/taskplanner`) and has no table (glossary, https://github.com/robotelos/robotelos/blob/main/docs/architecture/README.md).

**Distinguish from.** The Goal it belongs to, the [[DT-001-run]]
that carries it out, and the [[DT-002-effect]] it may cause.

> [!warning] Contested
> Same pattern as [[DT-002-effect]]: a PRD identity without its own
> persistence.
