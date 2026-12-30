---
id: QR-036
type: quality-requirement
title: "Safe promotion based on trustworthy evidence"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [safe, reliable, operable]
priority: must
testable: true
---

# Safe promotion based on trustworthy evidence

**Quality goal / stakeholder benefit.** A tenant administrator needs confidence that an automatic rollout cannot promote an agent merely because its pods are healthy or because nobody has used it yet.

**Q42 dimensions.** Safe, Reliable, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Rollout controller and evaluation provider.
- **Stimulus.** A candidate with a new binding receives 5% of eligible executions. Its goal completion rate or tool reliability drops, or the observation window ends with too few executions or a stale result.
- **Environment.** A gated canary, with candidate-specific evaluation policy, minimum samples or required synthetic evidence, and a previous stable revision that may itself be unhealthy.
- **Response.** The rollout advances only when the evidence and authorization required for that stage match the exact candidate, environment and policy. A policy-authorized canary may collect evidence before the final promotion gate. Missing, stale, insufficient or inconclusive evidence blocks automatic advancement. A verified regression triggers configured abort or rollback only to an admissible target; otherwise the rollout pauses or escalates. The administrator sees the reason.
- **Measure (acceptance targets).**
  - 0 manual or automatic transitions across a gate with missing, stale, insufficient, inconclusive or failing required evidence.
  - 0 admissions to a canary without its required authorization or readiness; 0 final promotions when required environment approval is absent.
  - 0 readiness or progression gates passed on observations from a superseded control epoch or fleet registration.
  - 0 new runs on a withdrawn candidate after local application, including from idle conversations pinned to that candidate.
  - 0 rollback admissions to unavailable, revoked or otherwise inadmissible targets in the deterministic fault tests.

**Applies to.** [[FR-120-roll-out-effective-agent-revisions]], [[FR-121-check-dependency-readiness-in-target-fleets]], [[FR-122-evaluate-candidates-and-remediate-regressions]], [[FR-125-inspect-and-control-dependency-updates]].
**Related quality scenarios.** [[QR-035-credential-revocation-overrides-pinned-revisions]], [[QR-005-executions-are-pinned-to-an-immutable-release]].
**Tensions.** Faster deployments trade off against time needed to obtain relevant evidence. Security revocation must not wait for analysis.

> [!note] Sample counts, soak times, agent quality, safety, latency and cost thresholds are policy-specific and still need validation. Zero traffic alone cannot prove success; approved synthetic verification can satisfy a policy only when that policy explicitly permits it. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
