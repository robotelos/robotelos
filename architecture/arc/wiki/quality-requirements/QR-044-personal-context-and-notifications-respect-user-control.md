---
id: QR-044
type: quality-requirement
title: "Personal context and notifications respect user control"
status: draft
created: 2026-12-16
updated: 2026-12-19
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]","[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]"]
related: ["[[QR-003-tenant-isolation]]","[[QR-021-bounded-unattended-work]]","[[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]]","[[CON-013-personal-assistant-communicates-only-with-its-owner]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
tags: [quality-requirement]
dimensions: ["secure","safe"]
priority: must
testable: false
---

# Personal context and notifications respect user control

**Quality goal / stakeholder benefit.** People control private context and proactive contact.

**Q42 dimensions.** secure, safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** User, authorized operator or fault/adversarial test harness.
- **Stimulus.** Foreign principal queries memory; user corrects/deletes it, revokes a channel, pauses a concern and sets quiet hours; duplicate trigger arrives.
- **Environment.** Shared account/runtime, clients, retrieval index, notification and scheduling adapters.
- **Response.** No foreign disclosure, stale memory reuse after defined erasure boundary, unauthorized activation or delivery; expected no-action cases enforced.
- **Measure (proposed).** Zero violations in defined adversarial suite; measure relevant recall and false-positive notification rate separately; exact retention and frequency policy open.

**Applies to.** [[FR-130-receive-and-manage-authorized-offline-notifications]], [[FR-131-manage-ongoing-responsibilities-and-scheduled-work]], [[FR-132-inspect-and-control-persistent-assistant-memory]], [[FR-133-control-assistant-autonomy-and-lifecycle]], [[FR-135-continue-personal-work-across-modalities-and-channels]].
**Related quality scenarios.** [[QR-003-tenant-isolation]], [[QR-021-bounded-unattended-work]], [[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]].
**Tensions.** Reliability and personalization must respect authorization, resource limits and retention.

> [!note] Draft quality scenario; proposed criteria are not measured results or approved SLOs. Reference fixtures and performance budgets require review.

The concurrent principal personalization and resource-resolution scenario is specified in [[QR-046-personalization-is-isolated-and-reproducible]].

**Personal profile scope.** Under [[CON-013-personal-assistant-communicates-only-with-its-owner]], include zero outbound third-party communications in the adversarial suite. Owner-approved structured actions and owner-directed notifications are distinct and independently authorized.
