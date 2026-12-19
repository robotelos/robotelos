---
id: CC-002
type: crosscutting-concept
title: The engine is the credential broker
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: safety-security
applies-to: ["[[BB-016-engine-role]]", "[[BB-003-harness]]", "[[BB-017-execution-providers]]"]
drivers: ["[[QR-004-the-model-cannot-grant-authority]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]]", "[[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]"]
state: current
superseded-by:
---

# The engine is the credential broker

> follows [[arc42]] (section 8)

- The engine holds model keys and capability credentials; every accounted effect goes through an Operation.
- No credential reaches a model context, prompt, log, trace or harness.
- Calls to the Control API on a person's behalf carry a short-lived delegation assertion per attempt.
- Secret references resolve on every call, so rotation needs no restart (TARGET for MCP bindings).
