---
id: SRC-020
type: source
title: "Several providers and their credentials: owner conversation 2026-12-30"
status: ingested
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
tags: [source]
source-type: interview
origin: conversation with the owner on 2026-12-30 (no file)
captured: 2026-12-30
sha256:
ingested-pages: ["[[FR-155-bring-a-provider-to-an-agent-by-a-deliberate-rollout]]","[[QR-058-every-call-to-a-capability-provider-is-visible-and-traceable]]","[[FR-153-use-several-booking-services-as-one]]","[[FR-154-find-each-restaurant-once-and-keep-every-follow-up-with-its]]","[[QR-055-a-follow-up-reaches-only-the-provider-that-holds-the-item]]","[[QR-056-an-adapter-never-holds-a-provider-credential]]","[[QR-057-a-new-provider-needs-no-new-engine]]","[[SOL-019-one-capability-many-providers]]","[[DR-071-several-providers-carry-out-one-capability]]","[[DR-072-an-adapter-never-holds-a-provider-credential]]"]
---

# Several providers and their credentials: owner conversation 2026-12-30

A conversation with the owner about booking through several services and about where a provider token may go, for [robotelos#1149](https://github.com/robotelos/robotelos/issues/1149). No file was captured; the decisions are proposed in ADR 0069 and ADR 0070 of robotelos.

## Closing round

1. Is a gateway that attaches the token to be designed now? → yes, as a proposal (ADR 0070).
2. Who sets the order of providers for a person's own accounts, the release owner or the person? → open.

## Decisions while grilling

- One data and capability model over several providers; mocks first (owner, 2026-12-30).
- A new partner should not need the engine to be restarted or rolled out (owner, 2026-12-30).
- No list full of duplicates; the person learns which service takes a booking, and changes and cancellations go back to it (owner, 2026-12-30).
- Adapters should not read tokens; a security gateway attaches them per provider and principal (owner's idea, 2026-12-30; proposed, not accepted).
- What is discussed and decided is recorded as decision records, and as goals, requirements and solution strategy where that fits (owner, 2026-12-30).
- Calls to adapters, and what providers support beyond that, are visible as metrics, logs and traces in Grafana (owner, 2026-12-30).
- New capabilities and providers are rolled out on purpose with the agent's release, never appear by themselves; adapters and the credentials of the installation as a client belong to deployment and rollout (owner, 2026-12-30).
