---
id: CC-007
type: crosscutting-concept
title: Verification gates and fault injection
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: development
applies-to: []
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]"]
decisions: ["[[DR-030-measurement-and-the-small-model-benchmark-protocol]]"]
state: current
superseded-by:
---

# Verification gates and fault injection

> follows [[arc42]] (section 8)

- `make check`: formatting, generated code, build, coverage floors (never lowered), vet and lint.
- PostgreSQL integration tests and pgTAP for row-level security.
- A fault-injection toolkit (`faultkit/`) for restart, lost-response and duplicate-delivery cases.
- A small-model benchmark protocol for measuring planning quality.
