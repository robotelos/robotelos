---
id: BB-003
type: building-block
title: Harness
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: ["[[DT-015-harness]]"]
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]"]
decisions: ["[[DR-001-runtime-harness-execution-hosts-and-durability]]", "[[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]]"]
uses: []
location: "harness/"
state: current
superseded-by:
---

# Harness

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Runs agent steps for the engine behind the runtime-to-harness contract (prototype with Start and Inspect).

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

None.
