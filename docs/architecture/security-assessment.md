<!-- SPDX-FileCopyrightText: 2026 Robotelos contributors -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Security assessment and threat model of the whole system

> Status: PROPOSED | 2026-12-07 | Read against the code of `main` (5081f57) and of this branch, the ADRs and documents it links, and the repository settings the GitHub API showed on 2026-12-07; nothing was run. Every control is marked Built, Built, not run, or Target (section 1). Not yet agreed by the owner. Review it before every release (section 8).

> [ADR 0060](../adr/0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: a new kind of credential, the provider token of a person, has its own threat model in [threat-model-personal-connections.md](threat-model-personal-connections.md). Nothing of it is built.

This is the whole-system security assessment of Robotelos: what is worth attacking, where the trust boundaries are, the
most likely and most harmful threats, the controls that exist today, and the gaps. It covers OpenSSF Baseline
OSPS-SA-03.01 (security assessment) and OSPS-SA-03.02 (threat model and attack surface analysis). Authorization has its
own, deeper threat model in [authorization/README.md](authorization/README.md), section 8 (threats T1 to T12); this document
links to it instead of repeating it.

## 1. Method, scales and scope

**Method.** Assets (section 2) and actors (section 3) first, then a data-flow view of the trust boundaries (section 4), then
the attack surface boundary by boundary (section 5), then threats (section 6). Every threat names its STRIDE categories:
**S**poofing, **T**ampering, **R**epudiation, **I**nformation disclosure, **D**enial of service, **E**levation of privilege.

**Likelihood.** High: needs no special access, or is a known weakness of the technique (prompt injection). Medium: needs
one mistake in code or configuration, or a foothold on one component. Low: needs a stolen key, a compromised maintainer
or several independent failures.

**Impact.** High: data of another account, a credential, a forged token or release, or a wrong external effect.
Medium: one account's service degraded, or metadata leaked. Low: no data and no effect.

**Status of a control.** *Built*: in the code on `main`, with tests. *Built, not run*: in the code but never exercised
for real (the release workflow before its first release). *Target*: decided or proposed in an ADR or design, not built.
Only Built controls lower a rating.

**In scope.** The control plane (`cmd/robotelos-control-plane`), the data plane and its conversation gateway
(`cmd/robotelos-data-plane`), the MCP server (`cmd/robotelos-mcp-server`), the CLI, the web console, the fleet agent and
the operator, PostgreSQL, the secret and key backends, voice, and the repository, CI and release.

**Out of scope for now.** Running customer code: the WebAssembly provider and sandboxes of ADR 0022 are not built. The
hosting a deployment chooses (network policy, TLS termination, the identity provider's own security).

## 2. Assets

| Asset | Why it matters |
|---|---|
| Tenant data: conversations, goals, tasks, runs, effects, agent definitions | Confidentiality and integrity across accounts; one account must never see or change another's data |
| Credentials held for tenants: model provider keys, MCP and connection credentials | Abuse costs money and reaches third-party systems in the tenant's name |
| **Platform signing keys**: the control plane's ES256 token key (conversation tokens for the gateway, API tokens for the Control API), the engine's Ed25519 delegation key, an HS256 protocol secret where one is configured | Whoever holds one can mint a token for any account and any user. This is the most valuable secret of a deployment |
| **Operator secrets**: database logins, the OIDC client secret, the Keycloak admin client, the OpenBao token, the key-encryption key of the secret store, fleet enrollment tokens and the fleet client CA | Each opens a whole component, usually across accounts |
| The engine's ability to cause external effects | A wrong or repeated effect is the product's worst failure (ADR 0002) |
| Control plane desired state: agent versions, deployments, fleets | Whoever writes it decides what runs in every connected cluster |
| The audit trail | Proof of who changed what; without it a change cannot be attributed |
| Signing identity and release artifacts | A forged release reaches every installation (ADR 0037) |
| Source repository and CI | The root of everything above |

## 3. Actors

- **Tenant users** of an account, signed in through an OIDC provider (ADR 0007), with a role per account.
- **Platform administrators**, the users listed in `ROBOTELOS_PLATFORM_ADMINS`. They see every account in the administration
  area and trust or block MCP clients; their check is in Go only (authorization G9).
- **Operators** of a deployment, who set the environment and hold the operator secrets.
- **Agents and models.** A model's output is untrusted input: it only proposes, the engine decides (authorization T5).
- **MCP clients** (Claude, Codex and others) that register themselves with the identity provider by Dynamic Client
  Registration.
- **Third-party tools**: MCP servers and capability providers whose address a tenant enters. Their results are untrusted.
- **Fleet agents and the operator** in tenant or edge clusters (ADR 0034).
- **Contributors and maintainers** of the repository; **CI** with its tokens.
- **External attackers** on any network-reachable surface; **a malicious dependency** in the supply chain.

## 4. Data flow and trust boundaries

```mermaid
flowchart LR
  subgraph internet[Internet]
    browser[Browser]
    cli[CLI]
    mcpc[MCP client]
    caller[End user or app]
  end
  subgraph cp[Control plane]
    web[Web console and Control API]
    mcps[MCP server]
    intake[Credential intake]
    signer[Token signer]
    fsync[Fleet sync]
  end
  subgraph dp[Data plane]
    gw[Conversation gateway]
    engine[Engine]
    voice[Voice worker]
  end
  subgraph store[Storage and keys]
    cdb[(Control DB)]
    ddb[(Engine and data DBs)]
    secrets[Secret store]
    keys[OpenBao or key file]
  end
  subgraph cluster[Tenant or edge cluster]
    fleet[Fleet agent and operator]
  end
  idp[OIDC provider]
  third[Model providers and MCP servers]

  browser -- session cookie --> web
  cli -- OIDC access token --> web
  mcpc -- OIDC access token --> mcps
  mcps --> web
  browser -- one-time link --> intake
  caller -- conversation token --> gw
  web --> idp
  web --> cdb
  intake --> secrets
  signer --> keys
  web -. issues .-> signer
  engine -- delegation --> web
  gw --> ddb
  engine --> ddb
  engine --> third
  web -- MCP checks --> third
  voice --> gw
  fleet -- pull, enrollment token, optional mTLS --> fsync
  fsync --> cdb
```

Every arrow that crosses a box is a trust boundary. The control plane never connects into a cluster (ADR 0015, ADR 0034).

## 5. Attack surface and trust boundaries

| Surface | Boundary crossed | Controls today | Status |
|---|---|---|---|
| Web console (browser session) | Internet to control plane | OIDC code flow with state, nonce and PKCE; server-side session; cookie `HttpOnly`, `SameSite=Lax`, `Secure` when configured; same-origin check on every non-GET request (`runtime/internal/web/auth/oidc.go`, `controlapi.go`) | Built |
| Control API (gRPC and HTTP gateway, `api/openapi/controlplane.swagger.json`) and CLI | Internet to control plane | OIDC access token verified by go-oidc (signature, issuer, audience, expiry; `runtime/internal/controlplane/bearerauth`); the token names a user, and the account comes from the request and a membership lookup. An API token (`runtime/internal/controlplane/apiaccess`) names account, role and scopes, lives 5 minutes, audience `robotelos-api`; a call needs the scope the registry names (`api/scopes`, nothing open by default). Other accounts get unknown, not forbidden. The CLI keeps only its refresh token, in the OS keychain (`cli/internal/cliauth`) | Built |
| MCP server (`mcpserver/mcpapi`) | Internet to control plane | Forwards the caller's own token to the Control API, which decides as for any client. A self-registered client gets `mcp:read` only; `mcp:write` needs a platform administrator to trust it (`runtime/internal/controlplane/keycloakadmin`) | Built |
| Credential intake and one-time links (`runtime/internal/controlplane/secretintake`) | Internet to control plane | Signed-in member with the manage permission of what the reference names; a one-time link is bound to one account and reference, lives minutes and is spent by the first value; the page sends no referrer, loads nothing from elsewhere and cannot be framed; a test checks the value appears in no log, audit, outbox or table. The value passes through the control plane process and is not stored there | Built |
| Conversation gateway (WebSocket, gRPC, SSE) | Internet to data plane | Token per connection: JWT with the algorithm fixed by the key, `exp` required, issuer and audience required; the gateway will not start without authentication; account from the token; WebSocket origin allow list; per-principal limits (20 connections, 100 subscriptions, 20 commands per second by default); refuses a database role that bypasses row level security unless `AllowUnsafeDatabaseRole` is set (`runtime/dataplane/gateway/config.go`, `protocol/server/auth`) | Built |
| Token signing (`runtime/internal/controlplane/signingkeys`) | Control plane to key backend | ES256; the key lives in an OpenBao Transit engine (private key never in Robotelos) or in a PEM file; JWKS with retired keys during rotation; tokens live 5 minutes. A gateway or fleet holds only public keys, unless the deployment uses the HS256 secret (`ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE`), which every verifier then also holds | Built |
| PostgreSQL (control, engine and data databases, ADR 0013) | Service to storage | Row level security, forced, on every table with an `account_id`, with a catalog test per chain (`db/tests/conversations-rls.test.sql`, `db/control/tests`); roles without a password in migrations ([rls-multitenancy.md](rls-multitenancy.md), `db/AGENTS.md`). Cross-account roles: `robotelos_worker` has `USING (true)` worker policies and no `BYPASSRLS` (migration `20261213121804`); `robotelos_engine`, `robotelos_retention` and `robotelos_control` have `USING (true)` policies; `robotelos_participation_sweeper` (2026-12-16, not used yet) reads a few columns across accounts and writes nothing; `robotelos_participation_operator` (2026-12-21, one login per person) reads the open activations across accounts and writes one off through a record that names its login; `SECURITY DEFINER` platform functions check the administrator in Go only (G9) | Built |
| Engine calls to the Control API | Data plane to control plane | Ed25519 assertion bound to a command id, limited to registered accounts and delegable methods ([ADR 0029](../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md)); the key is a PEM file with no rotation (ADR 0029, open item 1) | Built (key management Target) |
| Fleet sync | Cluster to control plane (pull only) | The control plane never connects into a cluster and holds no cluster credentials (ADR 0015, ADR 0034). Each fleet has its own enrollment token, stored as a SHA-256 hash and revocable; mutual TLS with a certificate that names the fleet (SPIFFE URI) is enforced only when `ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE` is set (`runtime/internal/controlplane/fleetsync/grpc.go`, `fleet/identity.go`). The operator's Kubernetes role is namespaced and cannot read secrets (`operator/config/rbac/role.yaml`) | Built |
| Calls to MCP servers and model providers whose address a tenant entered | Platform to third party | SSRF guard: https only and public addresses only by default, checked again on the resolved address at dial time, so DNS rebinding and redirects to private addresses are refused; opening ranges is an operator setting, never an account's (`runtime/internal/mcpclient`); release capability list; approvals in `goal_task`; delegated MCP credentials still open ([ADR 0025](../adr/0025-delegated-credentials-for-mcp-servers.md)) | Built (ADR 0025 Target) |
| Voice (LiveKit) | Media to data plane | Grants checked against a replay store, but the store is in one process's memory (`voice/agent/grant`); a shared store is required before several workers run (authorization T7) | Built for one process; shared store Target |
| Secret store for tenant credentials | Platform to secret backend | Envelope encryption with the account and reference as authenticated data. Only development stores exist: `secretstore.NewFile` refuses any environment but development and test, and the fleet store's file provider derives every account key from one master key. AWS and OpenBao backends are proposed ([design-secrets.md](design-secrets.md) slice 1, ADR 0005 and ADR 0016 Proposed) | Development only; production store Target |
| Repository, CI | Contributor to users | Pull request required on `main`; CodeQL ruleset (active); actions pinned to full SHAs; least-privilege `GITHUB_TOKEN`; Dependabot; govulncheck; licence allow list; dependency review on pull requests; secret scanning with push protection; organization requires 2FA ([SECURITY.md](../../SECURITY.md)) | Built |
| Release | Maintainer to users | Keyless cosign signatures with a fixed workflow identity, signed SBOMs, build provenance, the `release` environment with a required reviewer, immutable `v*` tags (ruleset active). The signing, SBOM, provenance, smoke and promote steps have never run (MAINTAINERS.md); the reviewer is the only maintainer and may approve their own run | Built, not run |

## 6. Threats ranked by likelihood and impact

| # | Threat | STRIDE | Likelihood | Impact | Controls today (Built unless marked) | Gap and next step |
|---|---|---|---|---|---|---|
| S1 | Cross-tenant access through a missing account filter, a cross-account role (`robotelos_worker` through `worker_*` policies, no `BYPASSRLS` since migration `20261213121804`; engine, retention and control `USING (true)`) or a `SECURITY DEFINER` platform function | I, T, E | Medium | High | Forced RLS with a catalog test per chain; account from the token or a membership lookup; unknown not forbidden; the gateway refuses an RLS-bypassing role | The cross-account roles and G9 rely on Go code; add a test per new path and a database-side admin check (authorization question 13) |
| S2 | Prompt injection makes an agent call a tool with attacker-chosen arguments | T, E | High | High | Model output only proposes; release tool list; approvals in `goal_task` | Task grants and the four-way check are Target (authorization plan, slices 1 to 5) |
| S3 | Theft of a platform signing key lets an attacker mint tokens for any account | S, E | Low | High | ES256 key in OpenBao Transit possible; 5-minute tokens; JWKS rotation with retired keys; verifiers hold public keys only | A PEM file is also accepted, and the HS256 option puts a forging secret on every verifier; the engine's delegation key is a PEM file without rotation (ADR 0029 open item 1). Require OpenBao or KMS outside development; drop or fence the HS256 option |
| S4 | Leak or misuse of a tenant credential (model key, MCP credential) | I, E | Medium | High | Intake never logs or stores the value in the control database; account and reference bound into the ciphertext; one-time links | No production secret store yet (Target); the MCP credential is per account, broader than one user (ADR 0025 open) |
| S5 | SSRF: a tenant enters an MCP or model address that points into the platform's network | I, E | Medium | High | Public https only by default, checked at dial time; no account can open a range | An operator who opens `ROBOTELOS_MCP_EGRESS_ALLOW` or plain http opens it for every account; document the risk next to the setting |
| S6 | Duplicate or unintended external effect after a crash or retry | T | Medium | High | Operation ledger, stable effect identities, explicit `UNKNOWN` outcome, fencing (ADR 0002) | The fault-injection suite is Target beyond phase 0 (`faultkit`, nightly `flake.yml`); phases 1 to 3 of [fault-injection-strategy.md](fault-injection-strategy.md) are open |
| S7 | Insecure configuration in production: the static tokens file, `AllowUnsafeDatabaseRole`, `DiagAllowRemote`, the inspect route, open MCP egress, cookies without `Secure` | S, I, E | Medium | High | Each is off by default; the gateway refuses to start open; the file secret store refuses production | The gateway accepts the static tokens file even when `ROBOTELOS_GATEWAY_ENVIRONMENT=prod`; refuse the development switches when the environment says prod |
| S8 | Compromised fleet agent or stolen enrollment token | S, T | Low | High | Pull-only sync; token per fleet, hashed and revocable; handlers act for the token's fleet only; operator role cannot read secrets | Mutual TLS is optional; make it required outside development |
| S9 | Compromised or careless platform administrator, or a forged admin claim | E, I | Low | High | Administrators are a fixed list in the operator's configuration; audit trail | The admin check is in Go only (G9); no second person approves a platform change |
| S10 | A malicious MCP client registers itself and acts for a user who consents | S, I | Medium | Medium | A self-registered client gets `mcp:read` only; a platform administrator trusts or blocks it; the Control API still decides per user | Reading is still all the user can read; consider a consent screen that names the client and an allow list of clients |
| S11 | Supply chain: malicious or vulnerable dependency or action | T, E | Medium | High | Actions pinned by SHA, Dependabot, govulncheck, dependency review, CodeQL, licence allow list, secret scanning with push protection | Allowed-actions restriction not set (MAINTAINERS.md, one-time settings); no check of build reproducibility |
| S12 | Forged or tampered release | S, T | Low | High | Built, not run: keyless cosign with a fixed workflow identity, provenance, signed SBOMs, `release` environment; Built: immutable tags | Run the first release and check each step; the only reviewer may approve their own run |
| S13 | Account takeover of a maintainer | S, E | Low | High | Organization requires 2FA; base permission Read; pull request required on `main` | One maintainer; no second reviewer by design |
| S14 | A change that nobody can attribute later | R | Low | Medium | Append-only audit trail written in the same transaction as the change (`runtime/internal/controlplane/audit`); a delegation assertion carries the user as its subject | No audit of reads, of platform administrator actions outside the account services, or of data-plane commands |
| S15 | Denial of service of the gateway, the Control API or the decision path | D | Medium | Medium | Gateway limits per principal (connections, subscriptions, command rate); bounded long-poll for fleets | No limits found on the Control API or the MCP server; fail closed and bounded timeouts on the decision path are Target (authorization T12) |
| S16 | Information leak through errors, logs or metrics, or a one-time link in a URL | I | Medium | Medium | Stable error codes; no tenant names in metric attributes, checked by `obstest` ([observability.md](observability.md)); intake values never logged; link pages send no referrer | Audit of what logs hold; links appear in proxy and browser history until spent |

## 7. Most critical code paths

1. Authentication and account resolution: `protocol/server/auth` and `runtime/dataplane/gateway` (gateway),
   `runtime/internal/controlplane/bearerauth`, `apiaccess` and `runtime/internal/web/auth` (control plane), `api/scopes`.
2. Token signing and verification: `runtime/internal/controlplane/signingkeys`, `conversationaccess`,
   `runtime/internal/domain/delegation`.
3. Row level security and the database roles: `db/migrations`, `db/control/migrations`, `db/data/migrations`, `db/tests`,
   `db/control/tests`.
4. The engine's dispatch of external effects and the Operation ledger (ADR 0002, ADR 0026).
5. Outbound calls to tenant-entered addresses: `runtime/internal/mcpclient`.
6. Credential intake and secret storage: `runtime/internal/controlplane/secretintake`, `secretstore`,
   `runtime/dataplane/fleetsecrets` (ADR 0005, ADR 0016).
7. Fleet authentication: `runtime/internal/controlplane/fleetsync`, `runtime/internal/controlplane/fleets`, `fleet/identity.go`.
8. The release workflow and its scripts: `.github/workflows/release.yml`, `scripts/release-*.sh`.

A change to one of these paths needs a test that fails without the change, and the reviewer checks it against the threats
above.

## 8. When this assessment is reviewed

- Before every release.
- When a new network-facing surface, a new kind of credential or key, or a new trust boundary is added.
- When a control in sections 5 and 6 moves from Target to Built, or from Built, not run to Built.
- After a security report is accepted (SECURITY.md).

The date in the banner is the date of the last review.
