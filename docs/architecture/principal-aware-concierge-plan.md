<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Plan: principal-aware shared concierge definitions

> Status: PROPOSED | 2026-12-16 | Owner direction in robotelos/robotelos#640. Source reviewed at main `9de3301792a8c4dd0c524aa3509fcc6a8567b2ba` (read, not run). This is a target proposal and implementation handoff, not an accepted replacement for existing ADRs.

[Delivery epic](https://github.com/robotelos/robotelos/issues/640) · [ARC requirements PR](https://github.com/robotelos/robotelos-arc/pull/17)

## 1. Outcome and non-goals

One versioned Agent Definition can serve many authenticated principals. Alice's concierge can be named Luna and speak German, while Bob's is named Max and speaks English. They share a released definition, not personal memory, resources or authority. Across web, mobile, scheduled work and qualified IMS, Alice resolves the same authorized logical assistant. Adding principals or changing a personal name must not create per-user definitions, deployment revisions or dedicated idle workers.

Preserve owner-only authored agents, public/team agent access and session, collaborative and task/A2A interactions. Do not introduce a second engine, identity provider, secret store, separate runtime per user or parallel agent rollout. Shared infrastructure is not itself a security boundary.

## 2. Source inspection and gaps

| Existing authority or code | Finding at reviewed commit | Consequence |
|---|---|---|
| [Account identity](account-identity.md), `runtime/internal/domain/apiidentity/principal.go` | OIDC issuer/subject links to local user; verified API principal exists | Reuse identity, never match email/telephone number alone |
| [ADR 0023](../adr/0023-agent-visibility-addressing-and-tenant-isolation.md), `runtime/dataplane/internal/configprovider/provider.go` | Owner-only subject rule, conversation release pin, parsed config cached by digest | Introduce opt-in shared-definition instance mode without weakening existing owner-only mode; do not personalize a shared cached object |
| `runtime/dataplane/internal/configprovider/engine.go`, `config.go`, `runtime/dataplane/engine/types.go` | Admission passes Origin.Principal to release routing; instructions/personality parsed from release; engine capability call carries Principal | Extend existing admission and execution context rather than invent a parallel runtime |
| [#521](https://github.com/robotelos/robotelos/issues/521), [#410](https://github.com/robotelos/robotelos/issues/410) | Known shared-gateway subject propagation and cross-principal isolation gaps | Verified end-user identity and negative tests are release prerequisites |
| `runtime/internal/mcpconn/runner.go`, `lookup.go`, [ADR 0049](../adr/0049-effective-revision-of-a-release-and-its-connections.md) | MCP connection key names environment and effective revision, not principal; inspected lookup refuses credential-bearing connections | Explicit principal-bound slot and approved delegated credential source needed; no unverified fallback |
| [ADR 0029](../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md), [ADR 0025](../adr/0025-delegated-credentials-for-mcp-servers.md) | Durable Control API delegation exists; third-party user credential broker remains open | Reuse delegation principles, preserve no stored login/refresh token constraint and fail-closed behavior |
| [#593](https://github.com/robotelos/robotelos/issues/593), [#450](https://github.com/robotelos/robotelos/issues/450) | Stable assistant address and revision policy pending; immutable effective delivery revision required | Coordinate decisions before changing address, pinning or dependency semantics |

This is a scoped inspection, not proof that every runtime path has the same gap or that existing tests pass.

## 3. Proposed contract and boundaries

| Identity/state | Meaning |
|---|---|
| Agent Definition and compiled Release | Shared authored behavior and immutable artifact |
| Effective revision | Exact deployable configuration, locked deployment dependencies and declared personalization rules |
| Represented principal | Verified person on whose behalf work is performed; scoped to account and authorized environment |
| Actor and workload identity | Actual authenticated initiator/delegate/system trigger and service performing work; not interchangeable with represented principal |
| Logical instance | Stable personal address for an eligible principal and definition; use existing binding if sufficient. Decide environment continuity and migration in #593/#642 |
| Personal profile | Typed versioned preferences, governed memory references, permitted personal resources; never authority by itself |
| Execution context | Selected revision, instance, represented principal, actor, channel/audience, relevant resolved preferences and authority reference |
| Run / Operation | Existing durable engine identity, pin and effect ledger; not a logical assistant |

At admission authenticate the actual actor and represented principal, resolve eligibility and stable instance, select a release through existing rollout policy, then resolve validated personalization and permitted declared behavior. A trusted deterministic evaluator binds parameters; avoid executable user templates and unrestricted prompt substitution. Capabilities in goal_task and tools in react retain their distinct strategy contracts. A model cannot grant access. Recheck current policy at dispatch and disclosure.

Illustrative contract only: a shared definition declares assistant display name (default Concierge), language (default en), approved voice/personality choices, and allowed skill/capability or tool exposure conditions derived from verified entitlement. A user can change their own supported values, not the rule or authority. Snapshot relevant resolved values at the approved interaction/run boundary; persist references/provenance needed for recovery, not raw login tokens or secrets. Explicit erasure and revocation override replay. Preserve current conversation release pin until a reviewed ADR changes selection. Never mutate a digest-keyed shared configuration or reuse principal-specific provider/model sessions across people.

## 4. Deployment dependencies versus personal runtime resources

The owner requires one shared release for many personal contexts. #450 and ADR 0049 retain exact deployable dependency identity, canary and rollback. Changes to shared template, rule, slot schema, model/provider implementation, deployment connection or shared credential follow AgentRollout. A preference or personal authorization change is not a shared deployment change. The proposed principal-bound slot resolves a nonsecret resource binding and current grant at dispatch; retries retain the authorized resource/operation identity, subject to revocation. No blind credential fallback, cross-user cache, or silent account switch. A provider with missing qualified delegated credential support fails closed as ADR 0025 currently requires.

This is a deliberate proposed refinement of the #450 contract, not an exception already implemented. #642/#645 must obtain an ADR decision on slot declaration, binding version/retry semantics and a broker source before enabling personal credential paths. Prefer an existing qualified broker or short-lived exchange/delegation; do not store the original login or refresh token. Keep external effects and the engine's ledger semantics unchanged.

## 5. IMS and other channels

[#647](https://github.com/robotelos/robotelos/issues/647) maps a verified operator subscriber reference to the existing principal through audited linking and revocation, then verifies authoritative call membership/generation. The same instance resolver selects the eligible shared concierge; the data plane issues an audience-, consent- and call-scoped grant binding principal, actor, instance, definition/revision, activation and expiry. #532 validates the grant; #601 owns lifecycle; #611 qualifies operator trust. Caller ID, client-supplied call ID and mixed speech are not proof. Refuse ambiguous calls or unavailable trust data. The stateless ISC AS is independent of identity/profile DB, model and media; ordinary calls do not wait for concierge resolution. Shared speech is a restricted audience, not authority to disclose private data.

## 6. Implementation and acceptance plan

| Slice | Issue | Exit evidence |
|---|---|---|
| 0: contract and ADR | [#642](https://github.com/robotelos/robotelos/issues/642) | Review existing binding and owner-only mode, agree schema, environment/instance key, snapshot and release pin, rollout exception and credential boundary. Coordinate #593, #521 and #450. |
| 1: personalization | [#643](https://github.com/robotelos/robotelos/issues/643) | Same shared release, two distinct valid profiles; invalid values refused; race-safe immutable cache; no release on preference change. |
| 2: identity propagation | [#644](https://github.com/robotelos/robotelos/issues/644) | Direct and verified gateway identities, durable restart, delegation and offline trigger preserve actual actor/represented subject; current authority checked. Coordinate #521/#410/#389. |
| 3: resource resolution | [#645](https://github.com/robotelos/robotelos/issues/645) | Qualified principal-scoped provider calls; wrong/revoked binding zero calls; unknown effects reconciled; no raw credential disclosure. Broker decision gates implementation. |
| 4: preferences | [#646](https://github.com/robotelos/robotelos/issues/646) | Public API/SDK and applicable CLI/MCP/UI parity; validation, conflict, reset, upgrade, multi-device continuity. Reuse #596/#598. |
| 5: IMS channel | [#647](https://github.com/robotelos/robotelos/issues/647) | Synthetic IdP and authoritative lab call context; originating and terminating user select correct assistant; forged/wrong/stale/ambiguous grant denied. Operator evidence separate. |
| 6: qualification | [#648](https://github.com/robotelos/robotelos/issues/648) | Existing E2E/eval SDK and #410/#622 test catalog; same-account A1/A2 and account B1; concurrency, restart, retry, revocation, rollout/rollback, cross-channel, cache reuse, actual provider and audio audience observations. |

Start with slice 0; gateway identity, isolation and stable-address work can proceed in existing issues. After review, slices 1–3 can proceed in parallel where contracts permit, then 4–5. Add negative tests with each slice, not only at final qualification. Preserve all ordinary session/group/A2A and owner-only regression cases. No implementation or tests were run for this plan.

Measure zero unauthorized disclosure/effects, wrong personal resource resolution, duplicate effects and unintended changes to accepted context. Adding eligible principals and preference-only changes creates zero extra definitions, deployable revisions or dedicated idle workers. Record admission p50/p95/p99, throughput, memory/CPU, shared cache entries and active/idle overhead against baseline. Agree capacity/latency budgets from measurements; do not claim million-user readiness. Use existing pinned toolchain and relevant unit/race/integration and E2E checks; `make check` is the CI gate.

## 7. Requirements traceability and open decisions

[ARC PR #17](https://github.com/robotelos/robotelos-arc/pull/17) defines GOAL-022, FR-137–141, QR-046–047 and SOL-017 and aligns the existing persistent-assistant, rollout and IMS requirements. These are drafts. Resolve exact instance identity and environment continuity, allowed parameter schema/refresh boundaries, credential broker and personal binding semantics, and actual operator identity/lifecycle evidence in #642 and #645/#647. No existing ADR is silently superseded.
