---
id: EIF-001
type: external-interface
title: Model provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-016-engine-role]]", "[[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]]", "[[QR-014-no-secrets-or-payloads-in-telemetry]]"]
tags: [external-interface]
partner: "Ollama or Azure OpenAI"
tier: supply
short-title: "Model provider"
flows:
  - { data: "Model request: prompt, tool definitions, model name", direction: "outbound", format: "HTTPS, OpenAI-compatible API through Genkit Go", trigger: "Engine, one model step at a time", label: "prompts" }
  - { data: "Model response: text, structured answer or tool requests", direction: "inbound", format: "HTTPS", trigger: "Reply to each request", label: "answers" }
---

# Model provider

**Purpose.** Gives agents their language understanding: the interpreter, narrator, planner and `react` steps each call a model. Robotelos writes no provider client of its own ([[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]]).

**Flows.** The engine sends one request per model step and records it as an Operation in the [[DT-021-operation-ledger]], so a replay does not call the model again. Two providers are wired today: Ollama, a model server the operator runs (the default), and Azure OpenAI. The API key comes from the environment only and is never printed. A model only proposes; the engine decides what runs ([[SOL-005-trusted-code-decides-the-model-only-proposes]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
