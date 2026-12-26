---
id: QR-045
type: quality-requirement
title: "Assistant upgrades preserve accepted work"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]","[[QR-023-effective-revision-reproducibility]]"]
tags: [quality-requirement]
dimensions: ["reliable","flexible"]
priority: must
testable: false
---

# Assistant upgrades preserve accepted work

**Quality goal / stakeholder benefit.** Assistant improvements do not invalidate ongoing work.

**Q42 dimensions.** reliable, flexible.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** User, authorized operator or fault/adversarial test harness.
- **Stimulus.** Deploy candidate then promote or roll back while old goal waits, and new work is requested.
- **Environment.** Stable logical address, current and withdrawn effective revisions; clients reconnect.
- **Response.** Address stays stable; accepted work keeps exact authorized pin, new work follows approved eligibility; revoked dependencies never regain authority.
- **Measure (proposed).** Zero unintended pin changes or wrong revision admissions and zero identity loss in upgrade/fault suite. The ADR must settle selection and recovery before tests are finalized.

**Applies to.** [[FR-127-discover-and-resume-the-primary-assistant-conversation]], [[FR-134-upgrade-an-assistant-without-losing-identity-or-work]].
**Related quality scenarios.** [[QR-005-executions-are-pinned-to-an-immutable-release]], [[QR-023-effective-revision-reproducibility]].
**Tensions.** Reliability and personalization must respect authorization, resource limits and retention.

> [!note] Draft quality scenario; proposed criteria are not measured results or approved SLOs. Reference fixtures and performance budgets require review.
