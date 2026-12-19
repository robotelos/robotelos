---
id: ISS-002
type: issue
title: "Confirm effective revision and quality targets"
status: open
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [issue]
severity: major
kind: question
category: architecture
raised-by:
owner:
resolved: null
---

# Confirm effective revision and quality targets

**What's unresolved.** Exact persistence/API terminology (definition vs compiled artifact vs effective revision), update policy defaults, eligible cohort scope (execution vs conversation), stage-specific approval/evidence and required-fleet readiness semantics, separate candidate fan-out and serving latency budgets, connected revocation propagation and offline authorization bounds, agent-specific evidence thresholds, retention limits, treatment of externally invalidated dependencies and destination-specific evaluation evidence need validation.

**Affects.** [[GOAL-008-organizations-own-the-entire-agent-lifecycle]], [[SOL-015-dependency-aware-agent-progressive-delivery]], [[FR-117-version-and-lock-agent-dependencies]], [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-119-generate-candidates-after-dependency-changes]], [[FR-120-roll-out-effective-agent-revisions]], [[FR-121-check-dependency-readiness-in-target-fleets]], [[FR-122-evaluate-candidates-and-remediate-regressions]], [[FR-123-revoke-credentials-without-a-rollout]], [[FR-124-retire-dependencies-with-reference-awareness]], [[FR-125-inspect-and-control-dependency-updates]], [[QR-037-dependency-updates-do-not-slow-execution-admission]], [[QR-039-scalable-dependency-updates]], [[QR-035-credential-revocation-overrides-pinned-revisions]], [[QR-036-rollout-evidence-is-current-and-sufficient]].

**Context / evidence.** [[raw/sources/SRC-013-dependency-aware-agent-delivery]]; [implementation issue 450](https://github.com/robotelos/robotelos/issues/450). The [implementation plan](https://github.com/robotelos/robotelos/blob/8a2e832ae41dc6bee5f94ee9d8574819fe608c37/docs/architecture/dependency-aware-agent-delivery-plan.md) documents existing generation-based binding pins, artifact-only observations and the migration constraints. The prior retention rule may conflict with durable execution pins.

**Options.** [Proposed ADR 0046](https://github.com/robotelos/robotelos/blob/8a2e832ae41dc6bee5f94ee9d8574819fe608c37/docs/adr/0046-effective-revisions-for-agent-delivery.md) recommends a dedicated effective revision, preserving conversation-based cohorts and immutable selections, and checking current eligibility for each new run after abort or rollback. The owner still needs to confirm explicit recovery behavior for a blocked conversation. Prepare eligible candidates automatically. Require the exact destination configuration to pass its specific gate. Retain versions while authorized references remain live, subject to revocation and erasure. Benchmark fan-out and local admission separately before setting thresholds. Use 1,000 affected agent/environment pairs as an initial proposed fixture and evaluate the proposed <5% additional p95 admission and first-audio latency against existing baselines. Confirm a convergence time/resource budget and explicit revocation bounds. No target is an approved SLO yet. Require destination-specific readiness and evidence; distinguish pre-canary authorization from final promotion, and document which evidence may be reused across environments. Must-priority evidence enforcement and deletion guards are recommended for the first applicable slices; richer continuous automation and housekeeping may follow. Confirm these priority refinements and the permitted scope of explicit recovery of blocked running executions.

**Resolution.** Open. The safe-change objective is now part of the existing agent lifecycle goal. The proposed zero-untracked-configuration-change check belongs to QR-023, not a second GOAL-008. The delivery horizon remains proposed. Capture the ADR, admission/recovery policy, production gate policy and credential offline policy before enabling the applicable serving slice. Baseline tests and fixture work can begin while those decisions are reviewed. Proposed quality measures are not observed performance or approved SLOs.
