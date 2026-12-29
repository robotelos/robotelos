---
id: QR-023
type: quality-requirement
title: "Reproducible agent configurations"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, operable]
priority: must
testable: true
---

# Reproducible agent configurations

**Quality goal / stakeholder benefit.** An agent builder or tenant administrator wants to know that the configuration tested is the configuration served, and that rollback restores the previous usable configuration.

**Q42 dimensions.** Reliable, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Tenant administrator / agent builder.
- **Stimulus.** An administrator changes an MCP endpoint and credential, tests the candidate and then promotes or rolls it back.
- **Environment.** Production and staging fleets; stable and candidate share the same compiled agent artifact. A conversation has work in progress.
- **Response.** Each accepted execution uses one identifiable, immutable effective configuration. The tested candidate is the one promoted. Existing work keeps its original configuration across restart and resume. Rollback restores the exact previous configuration for new work if its dependencies remain available and authorized.
- **Measure (acceptance targets).**
  - 0 admissions with a mixture of stable and candidate dependency versions.
  - 0 unintended changes to in-flight execution pins across rollout, restart and rollback.
  - Repeated compilation of identical canonical dependency locks and artifact for the same agent/environment produces the same effective digest in every test. The candidate tested and promoted has the same effective identity.

**Applies to.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-120-roll-out-effective-agent-revisions]].
**Related quality scenarios.** [[QR-005-executions-are-pinned-to-an-immutable-release]].
**Tensions.** No direct conflict. Retaining old configurations consumes storage and does not override revocation.

> [!note] Configuration reproducibility does not mean identical model answers or identical behavior of an external service. Security revocation can block use of a pinned dependency, see [[QR-035-credential-revocation-overrides-pinned-revisions]]. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
