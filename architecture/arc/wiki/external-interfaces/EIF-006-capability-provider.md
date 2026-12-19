---
id: EIF-006
type: external-interface
title: Capability provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[BB-017-execution-providers]]", "[[DT-002-effect]]", "[[DT-030-unknown-outcome]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[FR-021-reconcile-an-ambiguous-effect-instead-of-retrying-it]]"]
tags: [external-interface]
partner: "An external service an agent acts on, such as a booking system"
tier: supply
short-title: "Capability provider"
flows:
  - { data: "Effect request with an idempotency key (for example a table or taxi booking)", direction: "outbound", format: "HTTPS (provider-specific)", trigger: "Engine, when an admitted task runs a capability", label: "effects" }
  - { data: "Outcome: applied, not applied, or evidence for reconciliation", direction: "inbound", format: "HTTPS", trigger: "Reply, or a lookup after an UNKNOWN outcome", label: "outcomes" }
---

# Capability provider

**Purpose.** The service in which an agent changes something in the real world. Every such change is an [[DT-002-effect]] and must happen at most once.

**Flows.** The engine sends each effect with an idempotency key through an execution provider. If the answer is lost, the outcome is [[DT-030-unknown-outcome]] and is reconciled by lookup, never retried blindly. Today the wired providers are demo restaurant and taxi services, pointed at a sandbox in the local stack.

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
