---
id: SOL-009
type: solution-strategy
title: Privacy by design
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-003-tenant-isolation]]"]
decisions: ["[[DR-004-retention-erasure-and-gdpr]]", "[[DR-021-self-service-delete-personal-account]]", "[[DR-044-test-call-audio-is-recorded-only-at-the-simulated-caller-and]]", "[[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]"]
state: planned
superseded-by:
---

# Privacy by design

> follows [[arc42]] (section 4)

**In short.** Personal data is planned for from the start: conversations expire and can be erased, users can delete their accounts, telemetry carries no message content, and the product stores no audio.

## Strategy

- Retention classes and erasure designed into the schema; GDPR handling as a first-class concern ([[DR-004-retention-erasure-and-gdpr]], proposed, partly built).
- People can delete their own account ([[DR-021-self-service-delete-personal-account]]).
- Test-call audio is recorded only at the simulated caller and never stored in the product ([[DR-044-test-call-audio-is-recorded-only-at-the-simulated-caller-and]]).
- Telemetry carries no payloads, prompts, model text or credentials ([[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]).
