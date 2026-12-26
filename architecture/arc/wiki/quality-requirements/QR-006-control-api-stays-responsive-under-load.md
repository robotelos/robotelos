---
id: QR-006
type: quality-requirement
title: "Control API stays responsive under load"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [efficient]
priority: should
testable: true
---

# Control API stays responsive under load

**Q42 dimensions.** Efficient.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** 24 concurrent workers on the platform API; 8 s of web-slice operations with stale edits.
- **Stimulus.** A burst of list, create, publish and deploy calls.
- **Environment.** Load test against a running control plane (TestLoadPlatformAPIEndpoints, TestLoadWebSlices).
- **Response.** Every call ends with a business outcome; every acknowledged change is stored once.
- **Measure.** p95 at most 3 s for web-slice operations; p95 ceilings of 1 to 6 s per platform API operation; no failure that is not a business outcome.

Origin: robotelos stress-test-plan.md, load tests table.

**Applies to.** [[FR-001-manage-agents-and-releases-declaratively]]
**Tensions.** None known.
