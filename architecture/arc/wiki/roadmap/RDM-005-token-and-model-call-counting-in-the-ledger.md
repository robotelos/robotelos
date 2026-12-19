---
id: RDM-005
type: roadmap-entry
title: Token and model call counting in the ledger
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [roadmap-entry]
kind: deliverable
release-key:
target-date:
responsible: "[[STK-001-core-maintainer]]"
targets:
  - {to: "[[BB-016-engine-role]]"}
uses: []
---

# Token and model call counting in the ledger

**Deliverable.** Tokens and model calls are counted in the ledger (card D0 and item PI-0 of the robotelos planning roadmap, adopted and not built).

**Order.** Position 5. Prerequisite of the budgets in [[RDM-006-decision-on-reacting-to-external-state-changes]] ([[QR-021-bounded-unattended-work]]). Not needed for [[RDM-001-abandon-of-paused-goal-work]] to [[RDM-004-revision-of-stopped-work-with-the-no-progress-check]].

> [!note] No functional requirement in this wiki covers PI-0. [[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]] is related and not the same (closing round Q8 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]).
