---
id: BB-017
type: building-block
title: Execution providers
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-002-data-plane]]"
drivers: ["[[QR-002-no-duplicated-or-guessed-external-effects]]"]
decisions: ["[[DR-024-execution-providers-sandboxes-and-webassembly]]"]
uses: ["[[BB-003-harness]]"]
location: "runtime/dataplane/capabilities"
state: current
superseded-by:
---

# Execution providers

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Carry out Operations: native Go and remote HTTP today; MCP, embedded Wasm and Substrate sandboxes are TARGET.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
