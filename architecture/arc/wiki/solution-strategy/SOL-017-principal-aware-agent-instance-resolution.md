---
id: SOL-017
type: solution-strategy
title: "Principal-aware agent instance resolution"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[SOL-006-defense-in-depth-for-tenants-identity-and-credentials]]","[[SOL-014-standards-based-ims-assistant-with-external-media]]","[[SOL-015-dependency-aware-agent-progressive-delivery]]","[[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]]"]
tags: [solution-strategy]
drivers: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]","[[FR-138-resolve-typed-personalization-and-conditional-capabilities]]","[[FR-139-preserve-represented-principal-through-execution]]","[[FR-140-resolve-principal-bound-resources-with-current-authority]]","[[FR-141-manage-personal-assistant-preferences]]","[[QR-046-personalization-is-isolated-and-reproducible]]","[[QR-047-personalization-does-not-multiply-deployments]]","[[QR-032-call-audio-and-private-agent-data-remain-authorized]]","[[QR-045-assistant-upgrades-preserve-accepted-work]]"]
decisions: []
state: target
superseded-by:
---

# Principal-aware agent instance resolution

> follows [[arc42]] (section 4). Proposed target, no new accepted ADR. Tracker: [#640](https://github.com/robotelos/robotelos/issues/640).

## Strategy

One shared Agent Definition and immutable effective revision describe the concierge product. The authorized principal and stable logical instance select personal state; an execution resolves typed context without modifying the definition. Reuse shared trusted runtime pools.

| Responsibility | Proposed realization |
|---|---|
| Identity | Verify existing account/IdP or trusted gateway identity. Distinguish actor, represented principal, workload and audience. Never use caller ID or prompt as authority. |
| Instance | Reuse [#593](https://github.com/robotelos/robotelos/issues/593) stable address and revision policy; opt-in shared-definition mode distinct from owner-only authored agents. |
| Admission | Extend configuration provider: immutable cached release plus validated profile, declared conditional aspects, current entitlements and channel. Deterministic bounded resolution, no executable user templates. |
| Execution | Propagate verified identity and relevant versioned snapshot through durable engine, delegation, retries and recovery; recheck current authority before effects and disclosure. |
| Resources | Declare principal-bound slots in the shared release. Resolve approved binding and scoped credential at dispatch. Never persist login/refresh tokens or fall back to privileged service access. Missing broker support fails closed. |
| Rollout | Shared template, policy and deployment dependency changes use [[SOL-015-dependency-aware-agent-progressive-delivery]]. Personal values/grants do not create deployable revisions. Record required nonsecret references, with revocation taking precedence. |
| IMS | Trusted operator binding and call membership resolve the same principal/instance as other channels. Issue call/audience-scoped grant; keep the ISC AS stateless. |

## Delivery and open decisions

[#642](https://github.com/robotelos/robotelos/issues/642) aligns ADRs 0018, 0023, 0025, 0029, 0049 with [#450](https://github.com/robotelos/robotelos/issues/450) before incompatible changes. [#521](https://github.com/robotelos/robotelos/issues/521) and [#410](https://github.com/robotelos/robotelos/issues/410) are prerequisites, not duplicate implementations. [#643](https://github.com/robotelos/robotelos/issues/643)–[#648](https://github.com/robotelos/robotelos/issues/648) deliver and verify the capabilities.

The instance key, the environment and the opt-in migration are decided in [ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md). Snapshot boundaries, credential broker and capability-rule schema remain review decisions.
