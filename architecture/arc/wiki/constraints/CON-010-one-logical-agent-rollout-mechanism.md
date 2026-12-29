---
id: CON-010
type: constraint
title: "One logical agent rollout mechanism"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [constraint]
category: technical
---

# One logical agent rollout mechanism

**Constraint.** AgentRollout is the sole progressive delivery resource for logical agent workloads. Connection and credential versions are dependencies, not separate rollout resources. Physical runtime pool rollouts are outside this rule.

**Rationale / origin.** Owner direction in [[raw/sources/SRC-013-dependency-aware-agent-delivery]]. A single candidate lock avoids independently changing dependency combinations.

**Impact.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-120-roll-out-effective-agent-revisions]], [[FR-123-revoke-credentials-without-a-rollout]].
