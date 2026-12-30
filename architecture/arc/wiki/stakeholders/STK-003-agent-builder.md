---
id: STK-003
type: stakeholder
title: Agent builder
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [stakeholder]
aliases: []
translations: {}
role: "Agent builder"
influence: medium
interest: high
provides: []
receives: []
nature: person
context-role:
---

# Agent builder

**Snapshot.** A user role named in the PRD, section 2. Not yet described as a persona.

**Goals.**
- Discover and use only version-pinned, authorized capabilities; decompose goals into tasks; delegate within an attenuated authority grant.

**Concerns / pains.**
- Unclear errors on version conflicts; forms that show raw keys; no way to test exactly what is deployed; agent definitions that don't round-trip through files. (derived from the open issues, [[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]].)

**Interactions.** Builds agents for [[STK-002-customer-or-represented-party]]; hands releases to [[STK-004-tenant-administrator]] to roll out.
