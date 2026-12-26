---
id: QR-011
type: quality-requirement
title: "Barge-in stops the agent at once"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [usable]
priority: should
testable: false
---

# Barge-in stops the agent at once

**Q42 dimensions.** Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** The caller interrupts the agent.
- **Stimulus.** The caller starts speaking while agent audio plays.
- **Environment.** Voice chain test.
- **Response.** The agent audio stops and the journal holds what was actually played.
- **Measure.** Audio stops within 500 ms (first guess, to be measured); more than 90% of interruptions recovered.

Origin: robotelos voice-quality-test-plan.md, gates table.

**Applies to.** [[FR-007-talk-to-agents-by-voice]]
**Tensions.** [[QR-012-speech-is-understood-correctly]]: stopping at the first sound also stops on noise and backchannels ("mhm").
