---
id: CON-011
type: constraint
title: "Logical agent delivery is Kubernetes independent"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [constraint]
category: technical
---

# Logical agent delivery is Kubernetes independent

**Constraint.** Logical release compilation, dependency resolution, rollout, admission and rollback must work without Kubernetes or an external GitOps controller.

**Rationale / origin.** Existing self-hosting and shared-pool constraints [[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]] and [[DR-014-shared-runtime-pools-no-workload-per-agent]].

**Impact.** [[FR-119-generate-candidates-after-dependency-changes]], [[FR-120-roll-out-effective-agent-revisions]].
