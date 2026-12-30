---
id: CON-004
type: constraint
title: Projections never become command authority
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [constraint]
category: technical
---

# Projections never become command authority

**Constraint.** Commands express intent, committed events record facts, projections serve reads. A projection is never used to authorize a command.

**Rationale / origin.** PRD invariant 2.

**Impact.** Rules out deciding admission or authorization from read models.
