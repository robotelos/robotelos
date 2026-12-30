---
id: QR-012
type: quality-requirement
title: "Speech is understood correctly"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [suitable, usable]
priority: should
testable: false
---

# Speech is understood correctly

**Q42 dimensions.** Suitable, Usable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A caller says names, numbers and dates.
- **Stimulus.** Speech is transcribed and bound to the conversation.
- **Environment.** Voice tiers T3 (verbatim) and T5 (real speech).
- **Response.** Entities arrive right; spoken agent text equals shown text.
- **Measure.** T3 entity accuracy 100%; word error rate alert above 10% (under 5% is the enterprise mark); agent speech WER under 5%.

Origin: robotelos voice-quality-test-plan.md, gates table.

**Applies to.** [[FR-007-talk-to-agents-by-voice]]
**Tensions.** [[QR-010-voice-turns-answer-quickly]] and [[QR-011-barge-in-stops-the-agent-at-once]]: waiting longer improves recognition but slows replies and barge-in.
