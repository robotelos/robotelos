---
id: QR-009
type: quality-requirement
title: "Exactly one reply per turn"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: must
testable: true
---

# Exactly one reply per turn

**Q42 dimensions.** Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A worker crashes or loses its lease while a turn runs.
- **Stimulus.** The turn is picked up again.
- **Environment.** Fault injection with killed and paused worker processes.
- **Response.** At most one reply event exists per turn key, and the turn is done once the reply is committed.
- **Measure.** 0 turns with two replies across the process fault tests (20 repeats).

Origin: robotelos fault-injection-strategy.md, exactly-once replies.

**Applies to.** [[FR-020-resume-accepted-work-after-a-process-restart]]
**Tensions.** None known.
