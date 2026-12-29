---
id: RDM-001
type: roadmap-entry
title: Abandon of paused goal work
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
  - {to: "[[FR-100-cancel-work-that-stopped]]"}
uses: []
---

# Abandon of paused goal work

**Deliverable.** A person can cancel work that stopped. The existing abandon path closes it, and stopped work no longer locks a conversation. Issue: [robotelos#291](https://github.com/robotelos/robotelos/issues/291). Size S.

**Order.** Position 1. No dependencies. Runs in parallel with [[RDM-002-outcome-coverage-in-fact-change-revisions]]. Prerequisite of [[RDM-004-revision-of-stopped-work-with-the-no-progress-check]].

Order of the goal reliability work: [[RDM-001-abandon-of-paused-goal-work]] and [[RDM-002-outcome-coverage-in-fact-change-revisions]] in parallel, then [[RDM-003-refusal-with-evidence-told-apart-from-other-failures]], [[RDM-004-revision-of-stopped-work-with-the-no-progress-check]], [[RDM-005-token-and-model-call-counting-in-the-ledger]], [[RDM-006-decision-on-reacting-to-external-state-changes]].
