---
id: QR-042
type: quality-requirement
title: "Reliable offline updates and correct activity attribution"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]"]
related: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]","[[QR-002-no-duplicated-or-guessed-external-effects]]"]
tags: [quality-requirement]
dimensions: ["reliable","operable"]
priority: must
testable: false
---

# Reliable offline updates and correct activity attribution

**Quality goal / stakeholder benefit.** Important messages and decisions remain available despite disconnects.

**Q42 dimensions.** reliable, operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** User, authorized operator or fault/adversarial test harness.
- **Stimulus.** All clients disconnect; two goals progress, one completes, worker crashes and events redeliver.
- **Environment.** Durable journal, live delivery, notification adapter and reconnect.
- **Response.** Exactly one logical durable message per intended update; correct activity relation, unread state, no lost important obligation; transient lines may be lost.
- **Measure (proposed).** Zero lost or duplicate logical durable messages and zero cross-activity attribution errors in fault suite; external delivery uncertainty observable, not an exactly-once claim.

**Applies to.** [[FR-128-manage-independent-activities-while-conversing]], [[FR-129-receive-durable-agent-initiated-messages]], [[FR-130-receive-and-manage-authorized-offline-notifications]].
**Related quality scenarios.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]], [[QR-002-no-duplicated-or-guessed-external-effects]].
**Tensions.** Reliability and personalization must respect authorization, resource limits and retention.

> [!note] Draft quality scenario; proposed criteria are not measured results or approved SLOs. Reference fixtures and performance budgets require review.
