<!-- SPDX-FileCopyrightText: 2026 Robotelos contributors -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Security assessment and threat model of the whole system

> Status: PROPOSED | 2026-12-07 | Written from the documents and ADRs it links and from the repository settings read on 2026-12-07; code was read in places, not run. Not yet agreed by the owner. Review it before every release (section 6).

This is the whole-system security assessment of Robotelos: what is worth attacking, where the trust boundaries are, the
most likely and most harmful threats, the controls that exist today, and the gaps. It covers OpenSSF Baseline
OSPS-SA-03.01 (security assessment) and OSPS-SA-03.02 (threat model and attack surface analysis). Authorization has its
own, deeper threat model in [authorization/README.md](authorization/README.md), section 8 (threats T1 to T12); this document
links to it instead of repeating it.

## 1. Assets

| Asset | Why it matters |
|---|---|
| Tenant data: conversations, goals, tasks, runs, effects, agent definitions | Confidentiality and integrity across accounts; one account must never see or change another's data |
| Credentials held for tenants: model provider keys, MCP and connection credentials | Abuse costs money and reaches third-party systems in the tenant's name |
| The engine's ability to cause external effects | A wrong or repeated effect is the product's worst failure (ADR 0002) |
| Control plane desired state: agent versions, deployments, fleets | Whoever writes it decides what runs in every connected cluster |
| Signing identity and release artifacts | A forged release reaches every installation (ADR 0037) |
| Source repository and CI | The root of everything above |

## 2. Actors

- **Tenant users** of an account, authenticated by OIDC tokens (`protocol/server/auth`, ADR 0007).
- **Agents and models.** A model's output is untrusted input: it only proposes, the engine decides (authorization T5).
- **Third-party tools**: MCP servers and capability providers. Their results are untrusted.
- **Fleet agents and operators** in tenant or edge clusters (ADR 0034).
- **Contributors and maintainers** of the repository; **CI** with its tokens.
- **External attackers** on any network-reachable surface; **a malicious dependency** in the supply chain.

## 3. Attack surface and trust boundaries

| Surface | Boundary crossed | Main controls today |
|---|---|---|
| Control API (gRPC and HTTP gateway, `api/openapi/controlplane.swagger.json`), web console, CLI, MCP server | Internet to control plane | OIDC tokens; account taken from the token; scopes per tool (`api/scopes`); unknown instead of forbidden for other accounts |
| Conversation gateway (WebSocket, gRPC, SSE) | Internet to data plane | Token authentication per connection; account from the token; row level security |
| PostgreSQL (control and data databases, ADR 0013) | Service to storage | Row level security on conversation and execution tables with pgTAP tests ([rls-multitenancy.md](rls-multitenancy.md), `db/AGENTS.md`) |
| Engine calls to the Control API | Data plane to control plane | Delegated identity, limited to registered accounts and delegable methods ([ADR 0029](../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md)) |
| Fleet sync | Cluster to control plane (pull only) | The control plane never connects into a cluster and holds no cluster credentials (ADR 0015, ADR 0034); fleet role limited to releases |
| Model providers, MCP servers, capability providers | Platform to third party | Release capability list; approvals in `goal_task`; delegated MCP credentials still open ([ADR 0025](../adr/0025-delegated-credentials-for-mcp-servers.md)) |
| Voice (LiveKit) | Media to data plane | Grants with replay protection per process (authorization T7) |
| Secrets store (AWS, OpenBao) | Platform to secret backend | Envelope encryption; the control plane never holds a value ([design-secrets.md](design-secrets.md), ADR 0005, ADR 0016) |
| Repository, CI, release | Contributor to users | Branch protection with required checks and pull requests, CodeQL ruleset, pinned actions, least-privilege tokens, keyless signing, SBOMs and provenance, immutable `v*` tags ([SECURITY.md](../../SECURITY.md), MAINTAINERS.md) |

## 4. Threats ranked by likelihood and impact

| # | Threat | Likelihood | Impact | Controls today | Gap and next step |
|---|---|---|---|---|---|
| S1 | Cross-tenant access through a missing account filter or an RLS bypass role | Medium | High | RLS, account from token, pgTAP, unknown-not-forbidden | Roles with `BYPASSRLS` or `USING (true)` rely on code (authorization G9); add a test per new path |
| S2 | Prompt injection makes an agent call a tool with attacker-chosen arguments | High | High | Model output only proposes; release tool list; approvals in `goal_task` | Task grants and the four-way check are not built (authorization plan, slices 1 to 5) |
| S3 | Leak or misuse of a tenant credential (model key, MCP credential) | Medium | High | Envelope store slice 1; no credential in git; account-scoped storage | MCP credential is per account, broader than one user (ADR 0025 open) |
| S4 | Duplicate or unintended external effect after a crash or retry | Medium | High | Operation ledger, stable effect identities, explicit `UNKNOWN` outcome, fencing (ADR 0002) | Keep the fault-injection suite ([fault-injection-strategy.md](fault-injection-strategy.md)) in CI |
| S5 | Compromised fleet agent or engine key | Low | High | Pull-only fleet sync; fleet role limited; delegable methods only | Separate keys per fleet and rotation (ADR 0029 open) |
| S6 | Supply chain: malicious or vulnerable dependency or action | Medium | High | Pinned actions by SHA, Dependabot, govulncheck, dependency review, CodeQL, licence allow list | No check of build reproducibility |
| S7 | Forged or tampered release | Low | High | Keyless cosign signatures with a fixed workflow identity, provenance, SBOMs, immutable tags, approval on the `release` environment | Allowed-actions restriction not set yet (MAINTAINERS.md, R5.1) |
| S8 | Account takeover of a maintainer | Low | High | Organization requires 2FA; base permission Read | One maintainer; no second reviewer by design |
| S9 | Denial of service of the gateway or the decision path | Medium | Medium | Bounded timeouts; fail closed on the decision path (authorization T12) | Rate limits per account not documented |
| S10 | Information leak through errors, logs or metrics | Medium | Medium | Stable error codes; no tenant names in metrics ([observability.md](observability.md)) | Audit of what logs hold |

## 5. Most critical code paths

1. Authentication and account resolution: `protocol/server/auth`, the gateway's connection setup.
2. Row level security and the database roles: `db/*/migrations`, `db/tests`.
3. The engine's dispatch of external effects and the Operation ledger (ADR 0002, ADR 0026).
4. Delegated identity between engine and Control API (ADR 0029).
5. Secret storage and use: `runtime/internal/fleetsecrets` (ADR 0005, ADR 0016).
6. The release workflow and its scripts: `.github/workflows/release.yml`, `scripts/release-*.sh`.

A change to one of these paths needs a test that fails without the change, and the reviewer checks it against the threats
above.

## 6. When this assessment is reviewed

- Before every release.
- When a new network-facing surface, a new kind of credential or a new trust boundary is added.
- After a security report is accepted (SECURITY.md).

The date in the banner is the date of the last review.
