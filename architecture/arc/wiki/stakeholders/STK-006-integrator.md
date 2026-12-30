---
id: STK-006
type: stakeholder
title: Integrator
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [stakeholder]
aliases: []
translations: {}
role: "Integrator"
influence: low
interest: medium
provides: []
receives: []
nature: person
context-role:
---

# Integrator

**Snapshot.** A user role named in the PRD, section 2. Not yet described as a persona.

**Goals.**
- Add a protocol, execution provider, model provider or capability adapter without changing domain semantics.

**Concerns / pains.**
- Adapters that need changes to domain code; unclear extension points. (derived from the open issues, [[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]].)

**Interactions.** Extends the platform under the rules of [[STK-001-core-maintainer]]; serves [[STK-003-agent-builder]] with new providers and capabilities.
