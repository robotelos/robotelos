---
id: QR-019
type: quality-requirement
title: "A rollout needs no redeployment"
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [flexible, operable]
priority: should
testable: false
---

# A rollout needs no redeployment

**Q42 dimensions.** Flexible, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A tenant administrator promotes or rolls back a release.
- **Stimulus.** The change reaches the data plane.
- **Environment.** A running gateway and engine.
- **Response.** New conversations get the new release without a restart. Goals follow at their next safe point, also without a restart. A step already started and a short conversation of an ordinary agent keep their release. A personal assistant's direct conversation follows at its next turn. Not built yet for goals.
- **Measure.** 0 process restarts for a rollout, promotion or rollback in the rollout end-to-end test (target, R-DYN).

Origin: robotelos target architecture, section 4.3.

**Applies to.** [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]]
**Tensions.** None known.
