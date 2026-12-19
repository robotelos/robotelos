---
id: BB-022
type: building-block
title: ReAct step executor
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [building-block]
parent: "[[BB-016-engine-role]]"
drivers: ["[[QR-004-the-model-cannot-grant-authority]]"]
decisions: ["[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]]", "[[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]"]
uses: ["[[BB-017-execution-providers]]"]
location: ""
state: target
superseded-by:
---

# ReAct step executor

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

The react strategy: Model, Invoke, Emit and Yield steps on the Operation ledger, with pinned MCP tools.

## Interfaces

Covered by `uses:` and the decision records.

## Open issues

Not built yet (TARGET in the robotelos target architecture).
