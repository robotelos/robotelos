---
id: QR-017
type: quality-requirement
title: "Delivery performance does not regress"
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

# Delivery performance does not regress

**Q42 dimensions.** Efficient.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A change touches the conversation delivery path.
- **Stimulus.** Benchmarks before and after.
- **Environment.** make bench-compare with benchstat, 10 runs.
- **Response.** A claimed speed-up is shown and no regression slips in.
- **Measure.** No statistically significant slowdown in DeliveryReads and EphemeralFanout (baseline: 670 µs for 100 connections).

Origin: robotelos benchmarks.md.

**Applies to.** [[FR-058-harden-robocop-realtime-delivery-recovery-and-backpressure-c]]
**Tensions.** None known.
