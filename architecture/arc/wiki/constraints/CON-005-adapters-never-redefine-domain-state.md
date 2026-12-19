---
id: CON-005
type: constraint
title: Adapters never redefine domain state
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [constraint]
category: technical
---

# Adapters never redefine domain state

**Constraint.** Protocols, UI representations, Kubernetes resources and substrate actors are adapters or infrastructure; they do not redefine Robotelos domain state.

**Rationale / origin.** PRD invariant 10.

**Impact.** Provider types stay inside adapters; Kubernetes is not the domain store.
