---
id: QR-023
type: quality-requirement
title: "Reproducible agent configurations"
status: draft
created: 2026-12-12
updated: 2026-12-29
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
- **Response.** Each step uses one identifiable, immutable effective configuration. The tested candidate is the one promoted. A step already started keeps its configuration across restart and resume. A goal moves to the eligible configuration at its next safe point, with the capability versions of its plan fixed. A changed capability version stops the run and the goal is planned again, with a new yes where needed. Rollback restores the exact previous configuration for new work and, at the next safe point, for goals if its dependencies remain available and authorized. A short conversation of an ordinary agent may finish on its configuration ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8). Not built yet for goals.
- **Measure (acceptance targets).**
  - 0 admissions with a mixture of stable and candidate dependency versions.
  - 0 unintended changes to the recorded configuration of a step across rollout, restart and rollback, and 0 steps that mix two configurations.
  - Repeated compilation of identical canonical dependency locks and artifact for the same agent/environment produces the same effective digest in every test. The candidate tested and promoted has the same effective identity.

**Applies to.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-120-roll-out-effective-agent-revisions]].
**Related quality scenarios.** [[QR-005-executions-are-pinned-to-an-immutable-release]].
**Tensions.** No direct conflict. Retaining old configurations consumes storage and does not override revocation.

> [!note] Configuration reproducibility does not mean identical model answers or identical behavior of an external service. Security revocation can block use of a pinned dependency, see [[QR-035-credential-revocation-overrides-pinned-revisions]]. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
