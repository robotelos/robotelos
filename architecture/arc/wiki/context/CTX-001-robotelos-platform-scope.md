---
# Import adaptation (2026-12-19): restored the missing `sources:` key so the pinned source references remain typed metadata.
id: CTX-001
type: context
title: Robotelos platform scope
status: draft
created: 2026-12-08
updated: 2026-12-17
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]","[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: []
tags: [context]
kind: business
diagram: generated
---

# Robotelos platform scope

**Diagram.** _Projected_ — generated from the external interfaces (`EIF.flows`) and the
user roles' `provides:`/`receives:` edges; not hand-maintained here.

**In scope.** A durable engine and control plane for versioned agent definitions: separate control plane and data plane processes; PostgreSQL persistence with row security; immutable agent releases, environments, deployments, staged rollout, pause, drain and rollback; admission and execution with leases and fencing; hierarchical goals and tasks with per-agent planning and bounded delegation; deterministic compilation of semantic plans into executable behavior; capability mediation, typed human approvals, effect idempotency, audit, budgets and reconciliation; an account-scoped interaction stream with replay; provider and transport adapters (candidates A2A, MCP, AG-UI/A2UI, voice); an execution-provider seam; full self-hosting.

**Strategic target.** The broader platform serves the complete agent lifecycle, including evaluation and improvement. It enables authorized event- and schedule-triggered work, ongoing concerns and goal reconciliation without an active conversation, and native multimodal interaction across text, voice, files/artifacts and generative UI. The execution-provider seam also supports a target non-Kubernetes managed deployment profile; Kubernetes remains the existing fleet integration. See [[GOAL-001-durable-recoverable-agents-that-people-talk-to]]. This is target scope, not an implementation claim.

**Planned extension.** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]] adds a standards-based AI IMS AS and native media adapter; no mandatory vendor AI platform or WebRTC for telephony. See [[SOL-014-standards-based-ims-assistant-with-external-media]]. No IMS external-interface page is claimed until the channel gateway exists, consistent with the earlier source.

**Carrier communications target.** Numberless browser/app access, native phone, authorized multimedia participation and external human handover. Separate transport, agent authority and external media/contact center. Audio first; optional video/data and operator profiles require qualification. External provider interface pages follow when concrete integrations are established.

**Out of scope.**
- Reimplementing a consensus system, Kubernetes, an agent SDK or a sandbox.
- A general workflow visual editor.
- Unrestricted autonomous purchasing.
- Atomic rollback across external vendors.
- A dedicated process or Kubernetes Pod per execution by default.
- Wire compatibility with another product's client/server contract.
- Replacing the operator's IMS core, general MMTel TAS or full MRF/SFU.
- Building a contact center, staff/queue routing, workforce management, human agent desktop or CRM.

**External interfaces.** [[EIF-001-model-provider]], [[EIF-002-mcp-servers]], [[EIF-003-ai-assistant-mcp-client]], [[EIF-004-identity-provider]], [[EIF-005-secret-and-key-backend]], [[EIF-006-capability-provider]], [[EIF-007-livekit]], [[EIF-008-speech-provider]], [[EIF-009-agent-substrate]], [[EIF-010-telemetry-backend]], [[EIF-011-kubernetes-api]], [[EIF-012-container-registry]]. PostgreSQL is not among them: Robotelos owns its databases ([[DN-004-control-database]], [[DN-005-data-database]]).

**User roles.**
- [[STK-002-customer-or-represented-party]] — Customer or represented party
- [[STK-003-agent-builder]] — Agent builder
- [[STK-004-tenant-administrator]] — Tenant administrator
- [[STK-005-operator]] — Operator
- [[STK-006-integrator]] — Integrator

**Explanation.** Robotelos owns the customer-facing work and authority model; Kubernetes, kagent, Agent Substrate and AX are infrastructure or design references (PRD section 1).

> [!note] Open points
> Channel gateways (WhatsApp, Teams, telephony) and the tenant backend for party identity ([[DR-040-party-access-to-agents]]) are not built and have no interface page yet.
