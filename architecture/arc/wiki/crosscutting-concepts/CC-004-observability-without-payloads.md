---
id: CC-004
type: crosscutting-concept
title: Observability without payloads
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: operations
applies-to: []
drivers: []
decisions: ["[[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]"]
state: current
superseded-by:
---

# Observability without payloads

> follows [[arc42]] (section 8)

- Only the OpenTelemetry API in core packages; the SDK is installed per process.
- A closed list of metric attribute keys, low cardinality, never a tenant's tool, capability, account or model name.
- No payloads, prompts, model text or credentials in spans, metrics or logs.
- Every behaviour slice ships a telemetry test that checks for leaks.
