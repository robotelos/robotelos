---
id: QR-014
type: quality-requirement
title: "No secrets or payloads in telemetry"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [secure]
priority: must
testable: true
---

# No secrets or payloads in telemetry

**Q42 dimensions.** Secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A behaviour slice emits spans, metrics and logs.
- **Stimulus.** A planted secret and argument pass through the slice.
- **Environment.** Telemetry tests with runtime/internal/obs/obstest.
- **Response.** No payload, prompt, model text or credential appears; no unbounded attribute.
- **Measure.** 0 leaks of the planted values in every slice telemetry test.

Origin: robotelos observability.md; target architecture section 10.

**Applies to.** [[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]], [[FR-066-add-operational-dashboards-using-existing-telemetry-and-exec]]
**Tensions.** Diagnosis ([[FR-062-record-logical-llm-invocations-and-physical-attempts-for-aut]]) wants more detail than telemetry may carry; that detail goes to authorized stores, not to telemetry.
