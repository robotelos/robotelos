---
id: QR-007
type: quality-requirement
title: "Control API recovers from database and restart faults"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: should
testable: true
---

# Control API recovers from database and restart faults

**Q42 dimensions.** Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** The database terminates sessions and the API server restarts.
- **Stimulus.** A soak run of the operation mix.
- **Environment.** Soak test (TestStabilityPlatformAPISoak), 40 s by default.
- **Response.** The API recovers and no request fails outside the fault window.
- **Measure.** Recovery within 10 s; no failure outside a fault window; no goroutine or connection drift.

Origin: robotelos stress-test-plan.md, soak test row.

**Applies to.** [[FR-001-manage-agents-and-releases-declaratively]], [[FR-010-script-the-platform-from-the-cli]]
**Tensions.** None known.
