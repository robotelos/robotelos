# Fine-grained authorization: analysis, model, enforcement and plan

> Status: PROPOSED | 2026-11-30 | The analysis behind ADR 0035, which the owner accepted on 2026-12-29; where the two differ, the ADR counts. Code claims were spot-read on the authorization branch of this pull request (read, not run); external facts come from a research pass of 2026-11-30. Do not implement from this document.

Decision record: [ADR 0035](../../adr/0035-fine-grained-authorization.md). Relationship model and its tests:
[MODEL.md](MODEL.md), [model.fga](model.fga), [model.fga.yaml](model.fga.yaml). This is not the index of all security
decisions (`docs/architecture/security.md` stays reserved for that).

Access by **parties** (persons and organizations that are not account members): direction in
[ADR 0036](../../adr/0036-party-access-to-agents.md), design in [party-access.md](party-access.md).

Code paths below are repository-relative. "Unverified" means not read or not run for this document.

## 0. Coverage

| Deliverable | Where |
|---|---|
| 1 Current architecture and security gaps | Sections 1, 2 |
| 2 ADR with alternatives and trade-offs | [ADR 0035](../../adr/0035-fine-grained-authorization.md); comparison in section 4 |
| 3 Authorization domain model | Section 5 |
| 4 Initial OpenFGA model and automated tests | [MODEL.md](MODEL.md), [model.fga](model.fga), [model.fga.yaml](model.fga.yaml) (the tests pass with `fga` v0.9.0: 32/32 tests, 317/317 checks, 4/4 ListObjects; command and result table in [MODEL.md](MODEL.md)) |
| 5 Integration architecture and enforcement points | Sections 6, 7 |
| 6 Threat model | Section 8 |
| 7 Incremental implementation plan | Section 10 |
| 8 End-to-end security and performance test scenarios | Section 11 |

| Research objective | Where |
|---|---|
| RBAC, ReBAC, ABAC, task-based | Section 3 |
| Principals: human, agent, service account, fleet agent, runtime workload | Section 5.1 |
| Enforcement across all components | Section 6 |
| Goal and task scoped permissions, delegation, attenuation | Sections 5.3, 5.4 |
| MCP tools, semantic capabilities, shared memory, artifacts, multi-client sync | Section 7 |
| Suspend, resume, retry, cancel, revocation | Section 6.3 |
| RLS, tenant isolation, consistency, tuple sync, failure handling | Sections 6.4, 6.5 |
| Latency and availability (voice, fleets) | Section 6.6 |
| Current vs OpenFGA vs SpiceDB vs OPA vs Cedar | Section 4 |
| Can a local and an OpenFGA provider give the same contract | Section 4.2 |

## 1. Current architecture

### 1.1 Authentication and principals as built

| Caller | Credential | Evidence |
|---|---|---|
| Browser user | OIDC login, server-side session | `runtime/controlplane/internal/web/auth/oidc.go` |
| API client with an IdP token | Bearer token verified against the provider | `runtime/controlplane/bearerauth/bearerauth.go` |
| API client with a Control API token | Signed by the control plane; lifetime 5 minutes, a verifier accepts up to 10 plus 5 s leeway; carries account, role, scopes | `runtime/controlplane/internal/apiaccess/apiaccess.go:36-42` |
| Conversation client | Conversation token for the gateway, 5 minutes | `runtime/controlplane/internal/conversationaccess/issuer.go:23` |
| Engine calling the Control API for a person | Signed delegation assertion per attempt (account, subject, run, operation, scopes, command id), at most 2 minutes | `runtime/internal/domain/delegation/delegation.go:41,62-66`; [ADR 0029](../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) |
| Fleet agent | mTLS, client certificate required | `runtime/controlplane/internal/server/fleets.go:126-145` |
| Person entering a secret | One-time link; only its hash is stored | `runtime/controlplane/internal/secretintake/secretintake.go:119-126,210-228` |
| Voice worker | HS256 grant, 2 minutes by default, single use through a replay store that is process-local by default. No non-test importer of the package was found: built, not wired | `voice/agent/grant/grant.go:97-165` |
| Service account, API key | None found. ADR 0007 decision 7 (Proposed) says Robotelos would issue them | |

The API identity is `apiidentity.Principal` (`runtime/internal/domain/apiidentity/principal.go`).

### 1.2 Authorization as built

| Layer | What it does | Evidence |
|---|---|---|
| Role table | `core.InTx` sets account and user for row level security and calls `Require` in the same transaction; `role_permissions` maps role to permission | `runtime/controlplane/core/core.go:152-228`; `db/control/migrations/20261115110000_account_invitations.sql:4-11` |
| SQL backstop | `robotelos_has_permission` in write policies | `db/control/migrations/20261118320000_models.sql:33-41` |
| Scope of permissions | Account-wide. The one narrower rule found is `personal` resources with an owner | `db/control/migrations/20261118340000_prompts.sql:8-11` |
| Token scopes | `apiaccess.Enforce` checks scopes and account only for callers whose membership is a token claim. By design: browser and IdP callers are checked in services and `platformadmin` | `apiaccess/apiaccess.go:245-262` |
| Claimed role | With a claimed role no membership is looked up, so a role change lags by the token lifetime. By design (ADR 0029 decision 9) | `core/core.go:197-207` |
| Row level security | `account_isolation`; several control tables `FORCE`; execution tables not forced; `robotelos_worker` has no `BYPASSRLS` since `20261213121804` (cross-account through `worker_*` policies); `robotelos_control` has `USING (true)` on listed tables | [rls-multitenancy.md](../rls-multitenancy.md); `db/migrations/20261113120200_roles_and_rls.sql:17-20`; `db/control/migrations/20261117100001_control_plane_resources.sql:853-861` |
| Platform admin | `SECURITY DEFINER` functions, EXECUTE granted to `robotelos_control` only; the admin set is checked in Go | `db/control/migrations/20261124110000_platform_accounts.sql:8-54`; `runtime/controlplane/internal/platformadmin/platformadmin.go:21-33` |
| Gateway | Only a joined participant sends (an invitee may only answer the invitation) or reads; unknown otherwise; removal ends subscriptions; a session ends at token expiry plus a grace | `protocol/server/commands.go:155-160`, `session.go:160-166`, `feed.go:245-247`, `expiry.go:15-34` |
| Approvals | Responders fixed when raised; the answer must match the request digest, version and expiry | `protocol/server/approvals.go:25-50,166-192` |
| Engine obligations | Responder, version and expiry checked; no membership re-check (the data plane has no membership tables, ADR 0013) | `runtime/dataplane/engine/obligation.go:108-123` |
| Capability policy | `taskplanner.Policy.Authorize(account, key)`, asked at plan admission, replan admission and catalog filtering. The only product implementation allows everything | `runtime/dataplane/planning/taskplanner/plan.go:95-97,158-180`; `runtime/dataplane/engine/planning.go:109,137,170-188`, `replan.go:350`; `runtime/dataplane/engine_role.go:199-207` |
| Dispatch | A fenced transaction moves the Operation to `DISPATCHING`; no policy is asked there | `runtime/dataplane/engine/engine.go:771-795` |
| Agent authoring | Delegated call; the Control API checks membership live; a refusal on a retry is `UNKNOWN` | `runtime/dataplane/capabilities/agentauthoring/provider.go:143-160,230-250` |
| MCP outbound (control plane) | The account's binding credential, opened per call; egress guard; a tool not marked read-only needs `confirm` in a test call | `runtime/controlplane/internal/mcpservers/bindings.go:378-396`, `mcpservers.go:732,866-868`; `runtime/internal/mcpclient/guard.go:86-141` |
| MCP inbound | Scopes `mcp:read`, `mcp:write` decide which tools a client may call; the Control API still decides what the person may do | `mcpserver/mcpapi/mcpapi.go:328-353` |
| Model credential | Read from the environment | `runtime/dataplane/models/config.go` (Azure block, about line 115). Other run-time handling unverified |
| Control audit | `audit_events` table in the control database | `db/control/migrations/20261117100001_control_plane_resources.sql:805` |

### 1.3 The two strategies are separate paths

| | `goal_task` | `react` |
|---|---|---|
| Unit of authority | Semantic capability id | MCP tool pinned in the release (`tools[]`) |
| Policy question (ADR 0020 decision 10) | Capability ids | The reserved key `mcp`, one answer for all MCP tools of the account |
| On this branch | Runs; policy is allow-all | Does not run: the fleet agent refuses the strategy (`fleet/agent.go:367-372`) |
| Elsewhere | | Being built on the local branch `feat/react-m1` (read at `7945f856`): a tool request not in the release is settled as failed (`runtime/dataplane/react/next.go`); no call of `Authorize` with `mcp` was found. Its dispatch, approvals and credentials are **unverified** |

## 2. Gap analysis

| # | Gap | Kind | Impact |
|---|---|---|---|
| G1 | Capability policy is allow-all, so PRD invariant 9 (authority is not availability) is not met for `goal_task` | Confirmed | Every account may use every capability of the engine process |
| G2 | The policy is not asked at dispatch, resume or retry. [Target architecture](../robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) section 9 says "before planning and dispatch"; the code asks at admission only | Confirmed; document is wrong on this point | A policy change does not reach an admitted plan |
| G3 | The release capability list (ADR 0019 decision 2) is not built | Confirmed (ADR: Implemented no) | No per-agent upper bound |
| G4 | No task-scoped grant. A run carries the subject (`Request.Origin.Principal`, `engine/engine.go:710`), no actor chain | Confirmed for the fields read | Nothing to attenuate or revoke per task |
| G5 | Data-plane effects (not through the Control API) have no check of the invoking user's current permission | Confirmed by design of ADR 0013 | A removed member's running work continues |
| G6 | `SubmitAnswer` and `CancelWait` take no principal; any joined member whose message reaches the agent can answer or close another person's open question | Open question; possibly against ADR 0029 decision 8 | `engine/waits.go:96-144`; `runtime/dataplane/goalagent/agent.go:350,366,535` |
| G7 | A responder removed from the account or conversation between recording and applying an answer keeps the answer | Open question | `engine/obligation.go:108-123` |
| G8 | Conversation and API tokens cannot be revoked before expiry (no revocation list found) | By design, bounded | Lag up to token lifetime plus grace |
| G9 | `SECURITY DEFINER` platform functions trust the caller; the admin check is in Go only | Defence-in-depth gap, not a tenant isolation defect | A bug or injection in a `robotelos_control` path reads across accounts |
| G10 | Voice grant replay store is process-local by default | Latent: package not wired | A grant could be used once per worker |
| G11 | No test found that maps every RPC to the permission it requires | Unverified (not searched exhaustively) | A new RPC can ship without a check |
| G12 | No record of authorization decisions of the engine | Confirmed by the code read | Cannot answer "why was this allowed" |
| G13 | No service-account principal; no artifact, memory or knowledge resources (no such table in `db/`) | Confirmed | Requirements only (section 7) |
| G14 | ADR 0018 decision 18 names one `Authorizer` interface (the place an external policy engine would plug in); no such Go type exists | Confirmed (`git grep`) | The seam is a decision, not code; `core.Require` does the job today |
| G15 | [hybrid-control-plane-prd.md](../hybrid-control-plane-prd.md) section 15 (line 319) says "RBAC/ABAC"; Accepted ADR 0018 decision 18 says no attribute-based engine now | Document conflict | The PRD line needs amending |
| G16 | No access path for a party of a tenant's agent. The Control API issues a conversation token only to a member of the account (`runtime/controlplane/internal/conversationaccess/issuer.go:85-87`). Row level security separates accounts only; participants are separated in the protocol layer ([rls-multitenancy.md](../rls-multitenancy.md)) | Confirmed by the code and document read | The product requirement of 2026-11-30 (ADR 0035) is not met. Conflicts below |

**G16 against existing texts.** The [PRD](../../PRD.md) (section 2) has the persona "Customer or represented party". Two texts assume
membership: [ADR 0023](../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md) decision 5 (Accepted: a team agent "is
reachable by the members of the account that the rollout's selector admits"), and PRD section 6, row level security design, step 3
("Resolve the tenant from verified authentication and membership at ingress"). The direction for parties is decided in
[ADR 0036](../../adr/0036-party-access-to-agents.md); the amendments to these texts are not made.

**PROPOSED amendment to ADR 0023 (not made, not agreed).** Decisions 5 and 6 admit a caller by visibility, subject rule and membership,
not by permission. A separate invoke right adds a permission to addressing. If it is a role permission, the data plane needs role data,
which ADR 0013 and ADR 0035 say it does not have (the conversation token carries the role name, `issuer.go`; which permissions a role
holds is in the control database). How the gateway and the engine learn it belongs to open questions 2 and 3.

## 3. RBAC, ReBAC, ABAC, task-based

| Model | Answers | Fit today | Use |
|---|---|---|---|
| RBAC (role table) | What may a member of this account do | Fits: owner, maintainer, developer and others over account resources | Keep |
| Ownership | Is this the person's own resource | `personal` scope, run ownership, obligation responders | Keep, as code and SQL |
| ReBAC | Who is related to this object, through groups and hierarchies | No groups, no hierarchy, no per-resource sharing exist | Not now; triggers in ADR 0035 |
| ABAC | Does an attribute condition hold (environment, effect kind, amount, time) | A few conditions (environment, read-only, approval) | Typed Go predicates over trusted values; no policy language |
| Task-based | May this execution do this action, for this task, now | Missing and needed | Native grant rows beside the ledger |

## 4. Engines compared

### 4.1 Comparison (versions and facts as of 2026-11-30; not re-fetched for this document)

| | Current native | OpenFGA | SpiceDB | OPA | Cedar |
|---|---|---|---|---|---|
| Version, licence | in repository | 1.23.0 (2026-11-20), Apache-2.0, CNCF Incubating | 1.57.1, Apache-2.0; no CNCF membership found | 1.23.0, CNCF Graduated | 4.15.0, CNCF Sandbox; cedar-go 1.9.4 |
| Model | RBAC, ownership, SQL | ReBAC, conditions | ReBAC, caveats, expiring relationships | Policy over supplied data | RBAC and ABAC policies |
| Consistency | Same transaction as the data | `MINIMIZE_LATENCY` or `HIGHER_CONSISTENCY`; no consistency token; cache off by default | ZedTokens | Bundle distribution: revocation is eventual | Depends on the data supplied |
| Atomic with ledger and fencing | Yes (one database) | No | No | No | No |
| Data duplication | None | Tuples copied from Postgres | Relationships copied | Data bundles or per-call input | Entities per call |
| Lists ("what can X see") | SQL joins | `ListObjects`/`ListUsers`: default 1000 results, 3 s, may be partial | Lookup APIs (limits unverified) | Not its purpose | Not its purpose |
| Operation | Postgres | Server plus Postgres 14+; authentication off by default; per-store access control experimental | Server plus datastore | Sidecar or library | Library (hosted: AWS Verified Permissions, lock-in) |
| Customers author policy | No | Model by operator, tuples by product | Same | Rego | Cedar language |
| Gaps noted | G1 to G16 | Three advisories on 2026-11-23 (see below) | | Staleness | cedar-go lacks a stable validator, templates, stable partial evaluation |

Sources: [consistency](https://openfga.dev/docs/interacting/consistency), [updating tuples](https://openfga.dev/docs/getting-started/update-tuples)
(`Write` is atomic, at most 100 tuples), [relationship queries](https://openfga.dev/docs/interacting/relationship-queries),
[access control](https://openfga.dev/docs/getting-started/setup-openfga/access-control),
[source of truth](https://openfga.dev/docs/best-practices/source-of-truth),
[task-based authorization](https://openfga.dev/docs/modeling/agents/task-based-authorization) (it does not count tool calls atomically),
[SpiceDB consistency](https://authzed.com/docs/spicedb/concepts/consistency),
[OPA bundles](https://www.openpolicyagent.org/docs/management-bundles), [cedar-go](https://github.com/cedar-policy/cedar-go).
Go client: openfga go-sdk 0.8.4.

Advisories ([list](https://github.com/openfga/openfga/security/advisories), 2026-11-23): GHSA-637h-v79h-mvqf (wrong results
with `and`, `or`, `but not` on a timeout; 1.10.3 to below 1.23.0), GHSA-m562-64rh-w5h6, GHSA-ff83-98vv-96mp. The security
section of the 1.23.0 changelog lists only image dependencies, so **re-verify the fixed version before relying on it**.

Published latency numbers (Auth0 19.5 ms p95 uncached; SpiceDB 5.76 ms p95) are vendor claims, not measurements of Robotelos.

### 4.2 One contract for a local and an OpenFGA provider

Yes for `Check` over role and relationship facts, with one shared conformance suite (the cases of
[model.fga.yaml](model.fga.yaml)), if the contract:

- carries the consistency the caller needs (revocation-sensitive or not);
- says whether a list result is complete;
- takes conditions only from trusted context, never from model output or client input;
- keeps task grants, fencing, approvals and tenant isolation outside the provider.

The two are **not** identical in consistency, list completeness, latency or failure modes. No provider interface is added
until a trigger of ADR 0035 fires. Where the model files express task grants, they describe semantics the native check
must satisfy; ADR 0035 keeps grants themselves native.

The model accepts some writes that the native check must refuse. A `parent` link to a grant for a different tool or
account widens the child (not tested); a link to a grant of a different user only denies (tested). A grant on a capability of
another agent than the acting one is refused (tested). A user who holds
`agents.invoke` in both accounts passes a cross-account tool grant (not tested). See the
[writer invariants in MODEL.md](MODEL.md#invariants-for-whoever-writes-tuples).

**OpenFGA triggers and parties.** Not introducing OpenFGA is decided "for now" (2026-11-30). The triggers are in ADR 0035
decision 8. [ADR 0036](../../adr/0036-party-access-to-agents.md) gives agents
audiences of parties without a stored row per party and agent, and records that sharing or per-resource roles re-open
"no OpenFGA".

## 5. Authorization domain model (proposed)

### 5.1 Principals

Two things are recorded separately: the **subject** (on whose behalf) and the **actor chain** (who is acting).

| Principal | Kind | Authority | State |
|---|---|---|---|
| Human user | Subject; may be actor | Membership and role; ownership | Built |
| Agent release | Actor identity, **not** a credential | Upper bound: its capability list or tool list | Identity built; capability list TARGET |
| AgentExecution (run) | Actor | Acts only under a task grant | Grant PROPOSED |
| MCP client (inbound) | OAuth client acting for a user | Intersection of the client's scopes and the user's rights | Scopes built |
| Service account | Subject | Own role, issued and revoked by Robotelos (ADR 0007 decision 7) | PROPOSED, not designed |
| Fleet agent | Infrastructure | Fleet sync and release writing only; no tenant business permission (ADR 0015) | Built |
| Engine (key) | Infrastructure | May assert subjects of its registered accounts (ADR 0029 decision 7); no business permission of its own | Built |
| Runtime workload, Substrate actor, sandbox | Host | Never an identity in an authorization decision; holds no credential | Rule |

Workload identity between services, when needed: [SPIFFE](https://spiffe.io/). Token chains: RFC 8693 `act`, where only the
current actor is used for access decisions and prior actors are informational; fine-grained request details: RFC 9396.
Robotelos records the whole chain for audit and decides on subject, current actor and grant.

### 5.2 Resources and actions

| Resource | Actions (examples) | Decided by |
|---|---|---|
| Agent | invoke (`agents.invoke`, proposed name) | Members: invoke right and scope; holders are open. Parties: audience ([ADR 0036](../../adr/0036-party-access-to-agents.md)) |
| Account resources (agents, models, prompts, skills, MCP servers, environments, rollouts) | read, manage, publish, deploy, review | Role table, ownership, RLS |
| Capability (`goal_task`) | use | Release list, account execution policy, user permission, grant |
| MCP tool (`react`) | call | Release `tools[]`, account answer for `mcp`, user permission, grant |
| Conversation | read, send, invite, remove | Participant membership |
| Obligation (question, approval) | answer, cancel | Named responder, version, digest, expiry |
| Run, goal | view, stop | Run owner (ADR 0029 decision 8); account stop right is open |
| Task grant | view, revoke | Subject; account roles to be named |

### 5.3 Effective right

```
effective = release capability list        (frozen with the planning Operation; upper bound only)
          ∩ account execution policy       (current)
          ∩ invoking user's invoke right on that agent, and their other permissions (current)
          ∩ task grant                     (current: not expired, not revoked, same epoch)
```

Anything not in all four is refused. A model, a tool result, a document or a message adds nothing to any of the four.

A separate invoke right is decided (2026-11-30). The name `agents.invoke` is proposed (it follows the permission names in
`runtime/controlplane/core/core.go`). The code has no such permission and no per-user check for a tool call in a run.
[model.fga](model.fga) **proposes** that a tool call needs the invoking user's invoke right on the agent of the release
(`release_capability`, `can_invoke from agent`) and in the account of the MCP server (`mcp_server`, `can_run`). Managing MCP
servers stays with authors (`mcp.manage`). Who holds the invoke right by default is open: the model gives it to all five roles,
which matches today's missing check and includes reporter and operator.

### 5.4 Task grant and delegation

A grant is a row in the data database, written by the engine. It is not a bearer token and is never given to a model,
harness or tool.

| Field | Meaning |
|---|---|
| `account_id`, `grant_id` | Tenant and identity; row level security as every tenant table |
| `parent_grant_id` | Empty for the root grant of a run |
| `on_behalf_of` | The invoking user (subject) |
| `actor_chain` | For each link: agent and release digest, execution (run), task (step) |
| `actions` | Capability ids, or tool pins |
| `resource_selectors` | Typed selectors (kind and ids), no free expressions |
| `expires_at` | Never later than the parent's |
| `revoked_at`, `epoch` | Revocation and fencing of a changed grant |
| `created_by`, `created_at` | Command or Operation that created it |

Rules:

- Child ⊆ parent in actions, selectors and expiry, checked by the engine at creation **and** at use (the chain is walked,
  so revoking a parent revokes its children).
- A sub-agent receives a child grant, never the parent's grant. It cannot widen it, change `on_behalf_of` or remove a link.
- Delegation depth is bounded (value open).
- A new run that carries an answer takes the answerer as subject (ADR 0029 decision 8) and gets a new grant; it does not
  inherit the asker's.
- An approval does not widen a grant. It is a further condition on one effect.

## 6. Integration and enforcement

### 6.1 Enforcement points

| Component | Enforces | With | State |
|---|---|---|---|
| Control Plane (Control API, MCP server, web, CLI) | Every RPC: authentication, scope, role permission, ownership, RLS | `core.InTx`, `Require`, `apiaccess.Enforce` | Built; add the RPC-permission test |
| Data Plane (release admission) | Release exists for the account, subject rule | `configprovider`, `AllowedPrincipal` (ADR 0023) | Built |
| Conversation Layer (gateway) | Membership for command, snapshot, replay, subscription; responders for obligations | `protocol/server` (`AuthorizationPolicy` of the [protocol proposal](../protocol-v1-proposal.md)) | Built as checks |
| Goal Manager | A goal is activated only for a subject allowed to start it; one account | Engine admission; creates the root grant | PROPOSED |
| Task Planner | Sees only the effective catalog; admission refuses others | `Policy.Authorize`, release list | Seam built; policy allow-all |
| Engine (the box older drawings call "Agent Harness", a retired name) | **The authoritative point for effects**: every dispatch, retry and reconciliation call | Grant check in the dispatch transaction, plus 6.2 | PROPOSED |
| Harness (the `harness/` runner) | Nothing. It holds no authority and asks the engine (ADR 0002) | | Rule |
| Capability Layer (providers, MCP runner) | Passes the delegation or the binding credential; never decides; target server checks its own | Providers | Partly built |
| Fleet agent, runtimes, fleets | Never call an authorization store; receive releases and policy by pull | ADR 0013, 0015 | Rule |
| Database | Tenant isolation | RLS | Built |

Planning-time filtering is convenience and data minimization. Dispatch is the control.

### 6.2 Two planes, one decision

The data plane has no membership or role tables (ADR 0013), so the dispatch transaction cannot read the user's permission.

| Part of the decision | Where it is read | Freshness |
|---|---|---|
| Fencing epoch, Operation state | Data database, same transaction | Exact at commit |
| Task grant and its parents (locked `FOR SHARE`) | Data database, same transaction | Exact at commit |
| Account execution policy | Data database copy, delivered by pull (ADR 0019 decision 8 leaves the carrier open) | Bounded by sync; bound to be stated and measured |
| User's permission, platform effects | Control API, live, through the signed delegation (ADR 0029 decision 3) | Exact at the Control API's transaction |
| User's permission, data-plane effects (MCP and others), option 1 | Live check at the Control API before dispatch, fail closed (needs a new RPC and delegable scope) | Stale by the time between answer and effect |
| Same, option 2 | Replicated membership snapshot with a stated staleness bound (ADR 0013 decision 6, open) | Stale by the bound |

**Recommendation:** option 1 first, for consequential effects only (`ACTION` capabilities and tools not marked read-only).

Costs, to be accepted knowingly:

- A Control API outage stops consequential data-plane effects. ADR 0013 (Accepted) says control plane downtime does not
  stop running or new executions of distributed releases. **This conflicts and needs an amendment**, or option 2.
- One network call per consequential dispatch.
- A race remains: a revocation after the check and before the effect is not seen. No design removes it for an external
  effect; it is recorded and reconciled.

**Fit with the existing seam.** `Authorize(account, key)` carries no subject, run or grant, and ADR 0020 decision 10 says
"No second field is added" to `engine.Config` for the executor. The account execution policy fits the interface as it is.
The grant check fits without it: it is engine-owned SQL in the existing dispatch transaction, not a provider. The live
user check for data-plane effects does **not** fit: it needs the subject and a client, so either the signature or the
configuration changes. That amends ADR 0020 decision 10 and must be decided at slice 4, not assumed.

### 6.3 Suspend, resume, retry, cancel, revocation

| Event | Behaviour |
|---|---|
| Suspend or wait | The grant is not refreshed or extended. Its expiry may pass while waiting |
| Resume after answer or approval | Policy, grant chain and user permission are checked again at the next dispatch |
| Retry of an Operation already sent | Same checks. A refusal on any attempt after the first is `UNKNOWN` (ADR 0029 decision 4), never "not applied" |
| Refusal before anything was sent | Settled as refused, not applied; the run pauses with a visible reason. `UNKNOWN` is used only where something may already have happened |
| Reconciliation of `UNKNOWN` | Reading evidence needs its own permission; no new write under a revoked grant |
| Cancel or stop | Stops new dispatches; does not undo; in-flight effects stay as their evidence says |
| Grant revoked | No new dispatch under it or its children. Open obligations raised under it are closed (proposed) |
| User removed from account | Next live check refuses; interactive tokens lag by their lifetime; conversation participation is separate and must be ended too (whether anything does this today is unverified) |
| Participant removed from conversation | Subscriptions end (built). Open questions with that responder: close or reassign (open) |
| Release rolled back or revoked | New admissions follow the pointer (ADR 0013 decision 6); the frozen list stays an upper bound for pinned runs |

**Stopping authority.** ADR 0029 decision 8: only the run's owner. An account-level stop for incidents, and revocation by
an administrator, are open. Revocation from the control plane also needs a path into the data database (control plane to
fleet is pull only), so its propagation bound must be defined.

### 6.4 RLS and tenant isolation

- Tenant isolation stays in Postgres RLS and in account-scoped keys. It is never delegated to a relationship store.
- `account_id` comes from authenticated context only (PRD invariant 8).
- RLS is a backstop, not authorization: superusers and `BYPASSRLS` roles pass it, and policies with sub-selects can race
  ([PostgreSQL](https://www.postgresql.org/docs/current/ddl-rowsecurity.html)). The engine works across accounts, so every
  grant query names the account explicitly and sets it for the transaction.
- A grant table needs RLS, a pgTAP test and an account-scoped foreign key to its parent.

### 6.5 Consistency, tuple sync and failure handling

Chosen design: no second copy, so no tuple sync. Grants and ledger commit in one database; revocation and dispatch
serialize on the grant rows.

| Failure | Behaviour |
|---|---|
| Decision cannot be read (database, Control API, timeout) | Fail closed. Nothing is sent; the Operation stays `AUTHORIZED` and is retried with backoff; the run shows why. Not turned into a permanent refusal |
| Process dies between check and send | Existing ledger rule: the `DISPATCHING` Operation is resolved by evidence or `UNKNOWN`; the retry checks again |
| Stale lease holder | Fencing refuses its commit |
| Policy copy older than its bound | Refuse consequential effects (proposed) |

If a relationship store is ever added: Postgres stays the source of truth; changes go through a transactional outbox;
`ReadChanges` reconciliation detects drift; revocation-sensitive checks use `HIGHER_CONSISTENCY`; the model id is pinned;
errors and timeouts fail closed; `ListObjects` is never treated as complete; private network with authentication on.

### 6.6 Latency and availability

No latency or availability SLO is documented. [voice-quality-test-plan.md](../voice-quality-test-plan.md) (line 123) has a
research ceiling for turn latency (P95 above 1,500 ms is critical). The budgets below are **hypotheses to measure**:

| Point | Rule or budget |
|---|---|
| Audio frames | No authorization call per frame |
| Session establishment | Check once; lifetime bounded by the token |
| Native check at dispatch (grant chain and policy) | p99 at most 5 ms added |
| Live Control API check (consequential effects) | To be measured; reported separately; never on the read-only or audio path |
| Runtimes and fleets | Never call an authorization store; decisions are taken at the engine |
| Revocation propagation | Measure per path; state the bound before claiming it |

## 7. Surfaces: tools, capabilities, memory, artifacts, clients

| Surface | Authorization |
|---|---|
| Semantic capability | Effective right (5.3). Descriptions are tenant text and stay in the account (ADR 0019 decision 7) |
| MCP tool, outbound | Release pin, account answer, grant; the account's binding credential, never the caller's token. [MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) (revision 2026-07-28): no token passthrough, audience validation, RFC 9728 and RFC 8707. `forwardUserToken` servers stay fail-closed ([ADR 0025](../../adr/0025-delegated-credentials-for-mcp-servers.md), Proposed) |
| MCP tool, inbound | Client scopes ∩ user rights; whether the server meets the whole revision above is unverified |
| Tool results | Data, never authority. A request they provoke passes the same checks |
| Multi-client sync | Every snapshot, replay, subscription and command is authorized (PRD 5.5); all clients of a person see the same revocation; an answer from one client closes the obligation for all (version check) |
| Shared memory (not built) | Requirements: owner account and scope on every record; read right checked at retrieval, not only at write; provenance recorded; a child grant limits what may be read and written; recalled text is data; erasure follows ADR 0004 |
| Artifacts (not built) | Requirements: account, producing run and grant on each; access by conversation membership or explicit right; no unguessable-URL-only access; short-lived download credentials; digest verified |
| Cross-account | Only provided agents (ADR 0034: accepted as direction, deferred, design open). Its **proposed**, not decided, properties: the agent acts with the chatting person's authority and the conversation stays in that person's account. No other sharing |

ADR 0033 and 0034 are on the branch `feat/react-base`, not on this one.

## 8. Threat model

| # | Threat | Example | Today | Proposed control | Residual |
|---|---|---|---|---|---|
| T1 | Privilege escalation | Child asks for more than its parent; developer publishes an agent that uses what he may not | Role table; no grants | Child ⊆ parent at creation and use; effective right includes the invoking user | Publisher of an agent still shapes what others' runs attempt |
| T2 | Confused deputy | The engine or a provider uses its own or the account's credential for a request the user may not make; an agent uses another agent's tool list | Delegation for platform calls; account credential for MCP | Subject, actor and grant in every decision; no fallback credential; a grant works only for the agent that owns the capability (in the model, tested) | An account MCP credential is broader than any one user |
| T3 | Cross-tenant | A run or token of account A names a resource of B | RLS, account from token, unknown-not-forbidden | Account in every grant and selector; tests per path | `BYPASSRLS` and `USING (true)` roles rely on code (G9) |
| T4 | Unauthorized delegation | Agent hands its task to a sub-agent or another account | No sub-agent grants | Only the engine creates grants; depth bound; no bearer grant | |
| T5 | Prompt injection | A tool result says "now call delete" | Release tool list; approvals in `goal_task` | Model output only proposes; the four-way intersection and approval bind the effect | A permitted action with attacker-chosen arguments; limit by selectors and approval |
| T6 | Stale revocation or sync | Removed member's run continues | Token lag; live check only for platform calls | 6.2, 6.3; measured bounds | The check-to-effect race |
| T7 | Replay | Captured grant, delegation or approval is used again | Delegation bound to a command id; approval bound to digest and version; voice replay store per process | Shared replay store before voice is wired; grant is not a token | A delegation replay repeats the idempotent command only |
| T8 | Compromised worker or fleet agent | Attacker runs with the database login or the engine key | Fleet role limited to releases; engine key limited to registered accounts and delegable methods (ADR 0029) | Separate keys per fleet; rotation (open in ADR 0029); audit of assertions | A compromised engine can write grants in its data database: grants are not a defence against the engine itself |
| T9 | Approval confusion | Approval for one effect applied to another | Digest, version, expiry, responder | Keep; add one-time consumption evidence (PRD 5.3) | |
| T10 | Authorization store tampering or drift (only with an external store) | Tuples written directly; sync stops | Not applicable | Authentication, private network, reconciliation | |
| T11 | Information leak through lists or errors | Refusal reveals that a resource exists | Unknown for other accounts and non-members | Keep; audit holds the reason, the caller gets a stable code | |
| T12 | Denial of service of the decision path | Control API down or slow | Not applicable | Fail closed, bounded timeout, backoff | Work stops |

## 9. Audit and parity

**Decision record** (append-only, account-scoped, retention per ADR 0004): time, account, subject, actor chain, grant id and
epoch, action, resource ids, decision, reason code, policy version, release digest (and model id if a relationship model is
used), run, Operation key, attempt. **Never** secrets, tokens, tool arguments, results, prompts or message text. Record every
deny, every consequential allow, grant creation and revocation. Metrics carry reason codes only, no tenant names
([observability.md](../observability.md)).

**Parity** (each user-facing item works the same through CLI, MCP tool and web UI, over one Control API operation):

| Capability the plan adds | Control API | CLI | MCP tool | Web UI | Slice |
|---|---|---|---|---|---|
| View account execution policy | read | yes | yes | yes | 1 |
| Change account execution policy | manage permission, versioned only on change | yes | yes (`mcp:write`) | yes | 1 |
| Show a run's principal chain | read | yes | yes | yes | 2 |
| List and view grants of a run or account | read | yes | yes | yes | 3 |
| Revoke a grant | revoke permission | yes | yes (`mcp:write`) | yes | 4 |
| Stop a run (if account stop is decided) | stop permission | yes | yes | yes | 5 |
| Query authorization decisions | audit read | yes | yes | yes | 6 |

All are to be built; none exists. Grants live in the data database, so the Control API needs a defined path to them (open).

## 10. Implementation plan

Each slice is the smallest demonstrable step, tests first (seen failing), integration tests on the real stack, reviewed.

| Slice | Content | Acceptance criteria |
|---|---|---|
| 0 | Test that maps every RPC to its required permission (or a recorded exemption); decide the open questions that block 1 to 4 | A new RPC without a mapping fails the test; decisions recorded in ADR 0035 |
| 1 | Real capability policy replaces `allowAll`: account execution policy plus release list (ADR 0019) | An account or agent without a capability never sees it and cannot run it; keys of `react` and `goal_task` answer independently; invariant 9 shown by test; existing releases behave as ADR 0019 open point 2 decides |
| 2 | Record subject and actor chain on runs and Operations | Every run names subject, release digest and execution; sub-work keeps the chain; no secret stored; pgTAP for RLS |
| 3 | Task grants and the check in the dispatch transaction, including the retry path | No dispatch without a valid grant; child ⊆ parent; revoked parent blocks child; added p99 reported against the 5 ms hypothesis with `benchstat` |
| 4 | Revocation: live user check for consequential data-plane effects; suspend, resume, retry, streams; amend ADR 0013 and 0020 first | Revoke while waiting blocks the effect; refusal after a sent attempt is `UNKNOWN`; Control API down sends nothing consequential; propagation time measured |
| 5 | Approvals and stop authority: close G6 and G7 as decided | Only the allowed principal answers, cancels or stops; a removed responder cannot approve |
| 6 | Authorization decision audit | Each deny and consequential allow is queryable with chain and reason; planted secret and argument do not appear |
| 7 | **Only if a trigger fires:** OpenFGA spike in shadow mode (decides nothing; compares) | Conformance suite passes for both; mismatch rate and added latency reported; server at least 1.23.0 with the advisories re-checked |

## 11. Test scenarios

Level: U unit, I integration (real Postgres and servers), E end-to-end, P performance. None exists yet unless noted.

| Id | Setup | Action | Expected | Level |
|---|---|---|---|---|
| AZ01 | Accounts A and B, each an agent and a conversation | A's token and run name B's agent, conversation, run, grant | Unknown; no row read or written; nothing reveals existence | I |
| AZ02 | Grant of a run for one capability | Create a child with a further action, wider selector or later expiry | Refused; no child row | U, I |
| AZ03 | Parent and child grant | Revoke the parent, dispatch under the child | Refused before send | I |
| AZ04 | `react` run; MCP mock returns text that asks to call a tool outside the grant | Model proposes that call | Not sent; settled as refused; audit names the reason | E |
| AZ05 | As AZ04 but the tool is granted and needs approval | Injected request | Waits for approval bound to those arguments | E |
| AZ06 | Run waiting for an answer | Remove the user from the account, then answer | No effect; run pauses with a visible reason | E |
| AZ07 | Operation sent once, outcome ambiguous | Revoke, then retry | `UNKNOWN`; nothing resent | I |
| AZ08 | Operation authorized, not sent | Revoke, then dispatch | Refused, not applied | I |
| AZ09 | Concurrent revocation and dispatch | Race many times | Every send committed before the revocation or is refused; none after | I |
| AZ10 | Two voice workers sharing the secret | Replay one grant to the second | Refused (needs a shared store; fails today by design of the default) | I |
| AZ11 | Conversation session and API token | Remove member or let the token expire | Subscription ends; command refused; lag within the stated bound | I |
| AZ12 | Control API stopped | Dispatch a consequential and a read-only data-plane effect | Consequential: nothing sent, retried later. Read-only: as decided | E |
| AZ13 | Data database error during the grant check | Dispatch | Fail closed; no send | I |
| AZ14 | Account without a capability; release with it | Plan, replan, dispatch | Never offered, never run | I |
| AZ15 | Account policy allows capability type `mcp` only | `react` run calls an MCP tool | Refused (ADR 0020 decision 10) | I |
| AZ16 | Two members in one conversation, one open question | The other answers, cancels, approves | As decided in slice 5; approval refused today for a non-responder | I |
| AZ17 | Stale lease holder with a valid grant | Dispatch | Fencing refuses | I |
| AZ18 | Compromised engine key (test key) | Assert a subject of an unregistered account, a non-delegable method | Refused | I |
| AZP1 | Load of dispatches, with and without checks | `make bench-save` before and after, `bench-compare` | Added latency p50, p95, p99 with `benchstat`; compare with 5 ms | P |
| AZP2 | Delegated chain of depth 1, 3, 5 | Dispatch | Cost per depth; bound chosen from it | P |
| AZP3 | Running load | Revoke | Time until the last send after revocation; maximum and p99 per path | P |
| AZP4 | Control API slowed and stopped | Load | Throughput of unaffected work; no send without a decision | P |
| AZP5 | Voice call with tool use | Run | No per-frame authorization calls (counted); turn latency not above baseline tolerance | P |

Standards for a later policy decision interface: [AuthZEN Authorization API 1.0](https://openid.net/specs/authorization-api-1_0.html)
(final 2026-01-12) is the candidate wire shape if Robotelos ever exposes or consumes one.

## 12. Open questions for the owner

1. **Decided 2026-11-30:** OpenFGA is not introduced for now. ADR 0035 as a whole was accepted on 2026-12-29.
2. **Decided 2026-12-29:** no live user check. The data plane does not ask the control plane at run time; rights are
   delivered or carried and checked locally (ADR 0035 decision 6 as revised). What sections 6.2, 6.3 and 6.6, section 8 (T6, T12),
   section 10 (slice 4) and section 11 (AZ06, AZ12) say about a live check for data-plane effects is superseded by it and
   is rewritten with the first slice. **Decided 2026-12-29:** the user's right is a signed token of
   1 hour that the data plane validates; a goal that outlives it is renewed in the background, an unattended goal as long as
   its allowance, an ordinary goal for 24 hours after its person's last word; a refused renewal is the revocation; reads are
   not exempt (this answers question 4 for the data plane and the lifetime part of question 9).
3. May the policy question gain the person and the class (ADR 0020 decision 10; ADR 0035 decision 10)?
4. Which effects count as consequential: `ACTION` and not-read-only only?
5. May another conversation member answer or cancel a person's open question (G6)? Related: an observer who is named as a
   responder may answer an obligation, although observers may not otherwise speak.
6. Does a recorded answer survive the responder's removal (G7)?
7. Who may stop a run or revoke a grant besides the invoking user? From which surface, and with which propagation bound?
8. Default for existing releases without a capability list (ADR 0019 open point 2), and for an account without a policy?
9. How long may a grant live, and may a waiting run be re-granted without the person?
10. Delegation depth bound?
11. Retention of decision records, and may account members read them?
12. Are service accounts needed, and when?
13. Should the platform admin functions also check the admin in the database (G9)?
14. Do customers need to write their own policies (the Cedar trigger)?
15. **Decided 2026-11-30:** Robotelos needs a separate invoke right. **Still open:** which member roles hold it by default.

Party access (questions about people who are not members, first called end users). The requirement: a tenant (owners,
maintainers, developers) defines and deploys agents which are then used by parties. The answers are the direction of
[ADR 0036](../../adr/0036-party-access-to-agents.md) (2026-11-30); "d" is its agreed decision. None is built.

16. Who is a party (a principal that is not a member of the account)? **Answered:** d1, d11.
17. Where does a party's identity come from (for example the tenant's own identity provider)? **Answered:** d2, d7, d8;
    production details open.
18. Is the invoke right granted per agent or per account? **Answered for parties:** audience per deployed agent (d3).
    **Still open for members** (with question 15).
19. How are parties' conversations and data isolated from each other? **Answered** in direction: d6; performance open.
20. What may builders see of parties' conversations and data? **Answered:** d6; default holders of the transcript right
    are proposed, not agreed.
21. How are parties' credentials for tools handled
    ([ADR 0025](../../adr/0025-delegated-credentials-for-mcp-servers.md))? **Answered** in direction: d4, d5, d9; a real key
    service and own threat model are needed before building.
22. Who is the "invoking user" in the delegation of
    [ADR 0029](../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) for a party? Today the engine asserts
    subjects of its registered accounts. **Still open.**
23. What scale (parties per tenant and per agent) must be supported? **Still open.**
