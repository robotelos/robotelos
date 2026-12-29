---
id: QR-010
type: quality-requirement
title: "Voice turns answer quickly"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient, usable]
priority: should
testable: false
---

# Voice turns answer quickly

**Q42 dimensions.** Efficient, Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A caller finishes speaking.
- **Stimulus.** The agent answers by voice.
- **Environment.** Voice chain test tier T5 with a real speech stack.
- **Response.** The agent starts speaking.
- **Measure.** First audio P95 not more than 20% above the main baseline; turn latency P95 above 1,500 ms counts as critical.

Origin: robotelos voice-quality-test-plan.md, gates table.

**Applies to.** [[FR-007-talk-to-agents-by-voice]]
**Tensions.** [[QR-012-speech-is-understood-correctly]]: answering faster leaves less time to be sure what was said.
