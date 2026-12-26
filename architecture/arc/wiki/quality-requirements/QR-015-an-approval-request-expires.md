---
id: QR-015
type: quality-requirement
title: "An approval request expires"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [safe]
priority: must
testable: false
---

# An approval request expires

**Q42 dimensions.** Safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A person does not answer an approval.
- **Stimulus.** The approval wait reaches its expiry.
- **Environment.** Any channel.
- **Response.** The wait expires and the effect is not carried out.
- **Measure.** Approval TTL of 30 minutes by default (engine.DefaultApprovalTTL, set per engine); no test yet proves that a lapsed approval never runs its step, filed as [robotelos#275](https://github.com/robotelos/robotelos/issues/275).

Origin: robotelos observability.md, approval.time_to_answer.

**Applies to.** [[FR-019-approve-the-exact-effect-before-it-happens]]
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]]: an expired approval ends a step that was already accepted.
