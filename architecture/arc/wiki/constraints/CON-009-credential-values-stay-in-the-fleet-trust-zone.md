---
id: CON-009
type: constraint
title: "Credential values stay in the fleet trust zone"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [constraint]
category: technical
---

# Credential values stay in the fleet trust zone

**Constraint.** Tenant secret values remain fleet-local and within the authorized fleet secret intake, encrypted store and engine trust zone only. Runtime plaintext resolution is restricted to the engine. Control plane, fleet synchronization, candidate locks and logs carry references, version IDs and status, never values.

**Rationale / origin.** Preserve the accepted fleet-local trust boundary and revocation path described in [[raw/sources/SRC-013-dependency-aware-agent-delivery]].

**Impact.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-121-check-dependency-readiness-in-target-fleets]], [[FR-123-revoke-credentials-without-a-rollout]], [[QR-040-confidential-deployment-metadata]].
