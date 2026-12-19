---
id: QR-038
type: quality-requirement
title: "Transparent deployment decisions and history"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [operable, usable]
priority: must
testable: true
---

# Transparent deployment decisions and history

**Quality goal / stakeholder benefit.** An authorized administrator can investigate a regression, explain an automated rollout decision and identify which agent configurations are affected without reverse-engineering the database.

**Q42 dimensions.** Operable, Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Authorized tenant administrator.
- **Stimulus.** An agent starts failing after its MCP endpoint or credential changes; an administrator inspects the rollout, update proposal or rollback history.
- **Environment.** Shared dependencies, several environments and stable/candidate revisions. Access through the Control API, CLI, web UI or MCP.
- **Response.** Show the affected agent/environment, old and new version identifiers, exact candidate identity, initiating actor or automation, causal change, evaluation evidence and the reason for progressing, pausing, failing or rolling back. Show whether a previous revision is still usable. Explain blocked updates without exposing restricted data.
- **Measure (acceptance targets).**
  - Every candidate in the acceptance scenarios has an identifiable causal change and prior/new configuration diff.
  - Every tested blocked, paused, promoted or rolled-back transition exposes its recorded reason and relevant evidence or the explicit absence of required evidence.
  - For an authorized caller, the Control API exposes these records, and supported CLI, UI and MCP operations expose consistent revision IDs and decision reasons for the same rollout. Full adapter coverage remains a staged delivery item.

**Applies to.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-122-evaluate-candidates-and-remediate-regressions]], [[FR-125-inspect-and-control-dependency-updates]].
**Related quality scenarios.** [[QR-003-tenant-isolation]], [[QR-014-no-secrets-or-payloads-in-telemetry]].
**Tensions.** Detailed history needs access controls, retention limits and redaction.

> [!note] The confidentiality of this history is a separate must-priority quality goal, [[QR-040-confidential-deployment-metadata]]. Audit evidence is not a promise that an externally invalidated old key can be restored. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
