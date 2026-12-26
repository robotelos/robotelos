---
id: RDM-002
type: roadmap-entry
title: Outcome coverage in fact-change revisions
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
  - {to: "[[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]]"}
uses: []
---

# Outcome coverage in fact-change revisions

**Deliverable.** A revision caused by a changed fact keeps every promised outcome, or is refused. Issue: [robotelos#292](https://github.com/robotelos/robotelos/issues/292). Size M.

**Order.** Position 2. No hard dependencies. Runs in parallel with [[RDM-001-abandon-of-paused-goal-work]]. The planner prompt part waits for a baseline on the planner dataset.
