---
id: QR-013
type: quality-requirement
title: "One noisy principal does not starve others"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient, secure]
priority: should
testable: true
---

# One noisy principal does not starve others

**Q42 dimensions.** Efficient, Secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A principal sends far above its rate and limits.
- **Stimulus.** Flood traffic next to a quiet principal.
- **Environment.** Load test flood-vs-quiet.
- **Response.** The flooding principal is refused beyond its limits; the quiet one is served normally.
- **Measure.** the quiet principal is never refused while the flooder gets rate_limited with a retry hint (unit test TestOneFloodingPrincipalDoesNotStarveAnother in protocol/server/limits_test.go); the p99 of the quiet principal under load (flood-vs-quiet) has no value yet.

Origin: robotelos stress-test-plan.md, row B2.

**Applies to.** [[FR-002-converse-with-agents-from-any-client]], [[FR-058-harden-robocop-realtime-delivery-recovery-and-backpressure-c]]
**Tensions.** None known.
