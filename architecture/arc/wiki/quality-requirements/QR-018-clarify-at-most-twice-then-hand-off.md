---
id: QR-018
type: quality-requirement
title: "Clarify at most twice, then hand off"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [usable]
priority: could
testable: false
---

# Clarify at most twice, then hand off

**Q42 dimensions.** Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A person's message cannot be mapped to a capability.
- **Stimulus.** The classifier asks for clarification.
- **Environment.** Any text or voice channel.
- **Response.** After at most two clarifications, or when the person says agent or human, the conversation hands off.
- **Measure.** At most 2 clarifications before HANDOFF in the interaction corpus.

Origin: robotelos interaction-reliability.md (PROPOSED), section 3.

**Applies to.** [[FR-003-have-goals-pursued-through-planned-tasks]]
**Tensions.** [[QR-012-speech-is-understood-correctly]]: fewer clarifying questions means more risk of acting on a misunderstanding.
