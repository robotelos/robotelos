---
id: CON-006
type: constraint
title: Go control plane and data plane with separate PostgreSQL databases
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [constraint]
category: technical
---

# Go control plane and data plane with separate PostgreSQL databases

**Constraint.** Robotelos runs as a Go control plane and a Go data plane, persisted directly in PostgreSQL with SQL migrations. The two planes use separate databases (robotelos ADR 0013, accepted 2026-11-25).

**Rationale / origin.** PRD sections 1 and 4; ADR 0013. PRD section 1 still says the planes "share PostgreSQL"; the closing round settled on ADR 0013 (SRC-001, Q2).

**Impact.** Rules out other primary stores and a shared control/data plane schema.
