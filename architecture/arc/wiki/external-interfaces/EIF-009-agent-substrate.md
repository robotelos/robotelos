---
id: EIF-009
type: external-interface
title: Agent Substrate
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-003-harness]]", "[[DT-018-sandbox-provider]]", "[[DR-024-execution-providers-sandboxes-and-webassembly]]", "[[DR-001-runtime-harness-execution-hosts-and-durability]]"]
tags: [external-interface]
partner: "Agent Substrate execution host (sandboxed actors)"
tier: support
short-title: "Agent Substrate"
flows:
  - { data: "Ensure, resume, suspend a sandbox; dispatch a bounded harness step", direction: "outbound", format: "gRPC with a token", trigger: "Engine, when a run needs a sandbox", label: "steps" }
  - { data: "Step results and sandbox state", direction: "inbound", format: "gRPC", trigger: "Reply to each request", label: "results" }
---

# Agent Substrate

**Purpose.** Gives agent code an isolated place to run, so Robotelos doesn't build a sandbox itself.

**Flows.** The engine reaches it through the sandbox provider seam ([[DT-018-sandbox-provider]]). It hosts the [[DT-015-harness]], which runs one bounded step and keeps no authoritative state; progress stays in the engine ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
