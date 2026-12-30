---
id: SOL-019
type: solution-strategy
title: "One capability, many providers"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-058-every-call-to-a-capability-provider-is-visible-and-traceable]]", "[[QR-055-a-follow-up-reaches-only-the-provider-that-holds-the-item]]", "[[QR-056-an-adapter-never-holds-a-provider-credential]]", "[[QR-057-a-new-provider-needs-no-new-engine]]"]
decisions: ["[[DR-071-several-providers-carry-out-one-capability]]", "[[DR-072-an-adapter-never-holds-a-provider-credential]]"]
state: target
superseded-by:
---

# One capability, many providers

> follows [[arc42]] (section 4)

**In short.** The agent works with one neutral capability per task. Which provider carries it out is configuration, not agent logic, and credentials stay outside the code that translates.

## Strategy

- One data model per domain, taken from what real providers share; the agent never sees a provider's tools ([[DR-064-a-capability-of-the-product-catalog-carried-out-by-an-mcp-to]]).
- Translate with a mapping in the release pin, and with an adapter as an MCP server of its own where that is not enough, so that the engine stays unchanged ([[QR-057-a-new-provider-needs-no-new-engine]]).
- One pin per provider: reads ask all, what follows goes back to the origin, a write goes to one provider named before the yes ([[DR-071-several-providers-carry-out-one-capability]], [[QR-055-a-follow-up-reaches-only-the-provider-that-holds-the-item]]).
- Proposed: adapters hold no credential; a gateway attaches it per operation ([[DR-072-an-adapter-never-holds-a-provider-credential]], [[QR-056-an-adapter-never-holds-a-provider-credential]]).
- One trace per operation and metrics per provider from the engine, later from the gateway ([[QR-058-every-call-to-a-capability-provider-is-visible-and-traceable]]).
- A provider arrives by deployment, catalog entry and release pin; credentials of the installation and of the person are attached outside the adapter ([[FR-155-bring-a-provider-to-an-agent-by-a-deliberate-rollout]]).

Nothing of the strategy for several providers is built.
