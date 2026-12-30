---
id: STK-005
type: stakeholder
title: Operator
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [stakeholder]
aliases: []
translations: {}
role: "Operator"
influence: medium
interest: high
provides: []
receives: []
nature: person
context-role:
---

# Operator

**Snapshot.** A user role named in the PRD, section 2. Not yet described as a persona.

**Goals.**
- Inspect leases, workflow progress, effect certainty, retries, costs, placement and audit history; recover without duplicating external effects.

**Concerns / pains.**
- Diagnosing a run without database access; pods that hang or drop work on shutdown; lock waits with no bound; provider outages. (derived from the open issues, [[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]].)

**Interactions.** Runs the platform for [[STK-004-tenant-administrator]]; escalates defects to [[STK-001-core-maintainer]].
