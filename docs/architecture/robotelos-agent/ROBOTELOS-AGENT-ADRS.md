# Robotelos Agent Architectural Decision Records

> Status: HISTORICAL (superseded by docs/adr/0019 to 0030) | 2026-11-25 | Index of the agent-platform ADRs and history of the register ADR-MA-001 to ADR-MA-009. The table of section 1 was checked against the files in `docs/adr/` on 2026-11-25; the history text of section 4 is the original wording.

This file was the draft register of the Robotelos Agent decisions. Since 2026-11-25 the accepted decisions are numbered project ADRs under [`docs/adr/`](../../adr/) (consolidation default B-Q7), because they bind the platform and not only the built-in assistant. This file is now two things:

- an **index** of the agent-platform ADRs (sections 1 to 3);
- the **history** of the register (section 4). The ids `ADR-MA-001` to `ADR-MA-009` stay valid as aliases: an applied migration (`db/control/migrations/20261122180000_claimed_role.sql`), a pgTAP test and about twenty Go files cite them. Do not renumber them and do not remove section 4.

Read the numbered ADR for the decision in force. Where this file and a numbered ADR differ, the numbered ADR is right.

## 1. The agent-platform ADRs

| ADR | Title | Status | Implemented |
|---|---|---|---|
| [0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) | Capabilities as control-plane resources and the release capability list (`goal_task` only) | Accepted | no |
| [0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md) | Two execution strategies, `goal_task` and `react`: separate and comparable | Accepted | partly |
| [0021](../../adr/0021-in-process-step-executor-and-the-harness-message-set.md) | The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`) | Accepted | no |
| [0022](../../adr/0022-execution-providers-sandboxes-and-webassembly.md) | Execution providers, sandboxes and WebAssembly | Accepted | partly |
| [0023](../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md) | Agent visibility, addressing and tenant isolation on the data plane (with requirement R-DYN) | Accepted | partly |
| [0024](../../adr/0024-react-on-the-operation-ledger.md) | ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling | Accepted (decisions 5 and 9 since the fix round of 2026-11-25; decision 10 added) | no |
| [0025](../../adr/0025-delegated-credentials-for-mcp-servers.md) | Delegated credentials for MCP servers (broker) | Proposed | no |
| [0026](../../adr/0026-persistence-of-task-and-effect.md) | Persistence of Task and Effect: derived from the plan and the Operation ledger, no tables of their own | Accepted | yes for the decision (the read model and four gaps are open; the purge gap is an owner gate) |
| [0027](../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md) | Typed ports, derivation and progressive disclosure (H1 to H4) | Accepted | yes |
| [0028](../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md) | Measurement and the small-model benchmark protocol | Accepted | partly |
| [0029](../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) | Delegated identity for engine calls to the Control API, and claim-based Control API tokens | Accepted | partly |
| [0030](../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md) | The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects | Accepted | yes, partly for decision 1 |
| [0031](../../adr/0031-version-retention-and-purge.md) | Version retention: unused old versions are purged by a housekeeping job | Accepted as direction (2026-11-26); one open detail | no |
| [0032](../../adr/0032-connection-rollout-and-versioned-credentials.md) | MCP connection changes roll out on the connection, with versioned credentials | Accepted as direction (2026-11-26); design open | no |
| [0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md) | The Robotelos Assistant starts as a `react` agent | Accepted (2026-11-27) | no |
| [0034](../../adr/0034-provided-agents.md) | Provided agents: one account's agent offered to every account | Accepted as direction (2026-11-27); deferred; design open | no |

Related project ADRs that the agent platform rests on: 0001 (Runtime, Harness, host), 0002 (engine-owned progression, Operation ledger), 0004 (retention), 0009 (Genkit for model access), 0013 (control and data databases, compiled release), 0014 (shared pools), 0015 (fleet sync), 0018 (rollouts and promotions).

## 2. What became of each ADR-MA id

| Id | Title when written | Status when written | What became of it | Decision in force |
|---|---|---|---|---|
| ADR-MA-001 | Robotelos Agent is a platform customer | Accepted direction | Carried unchanged | ADR 0030, decision 1 |
| ADR-MA-002 | Existing Goal engine remains the only Goal authority | Accepted direction | Carried unchanged; applied to Task and Effect | ADR 0030, decision 2; ADR 0026 |
| ADR-MA-003 | Agent strategy is a typed AgentSpec choice with a Goal/Task default | Recommended; owner confirmation required | Accepted and superseded. The strategies are now also declared separate and comparable (owner decision O2) | ADR 0020 |
| ADR-MA-004 | Release-scoped typed capability catalog in PostgreSQL | Recommended; owner confirmation required | Accepted in direction (study decision 1) and superseded. No stored graph; a list of ids first; `goal_task` only | ADR 0019 |
| ADR-MA-005 | Genkit manual tool requests; compare ADK before framework adoption | Genkit accepted by ADR 0009; manual requests recommended | The model-call decision is carried. The storage decision of 2026-11-22 is replaced by the answers of 2026-11-25. The ADK comparison is closed: no ADK | ADR 0021 (loop and model step); ADR 0024 (storage) |
| ADR-MA-006 | RoboCoP is canonical, A2UI is a projection, WebRTC is audio transport | Recommended direction; owner confirmation required | Unchanged and still unconfirmed. No numbered ADR | OPEN (owner); the text in section 4 |
| ADR-MA-007 | B1 request receipt precedes lightweight deployment status | Accepted work ordering | Executed; a record, not a standing decision. No numbered ADR | The progress ledger |
| ADR-MA-008 | Goal revisions preserve prior effects | Accepted product invariant | Carried unchanged | ADR 0030, decision 3 |
| ADR-MA-009 | Delegated Broker identity after reconnect or revocation | Approved 2026-11-22 (design first) | Carried. The `forwardUserToken` path for customer MCP servers is split off and still open; its round-one behaviour (`needs_live_session`) differs from proposal point 2 of the original and is recorded there | ADR 0029 (decided and built); ADR 0025 (Proposed) |

## 3. Where the decisions of the two source documents went

`EXECUTION-INFRASTRUCTURE-STUDY.md`, section 9 (proposed ADRs) and section 12 (decisions 1 to 14, all accepted by the owner on 2026-11-25):

| Study | Subject | Numbered ADR |
|---|---|---|
| ADR-X1; decision 2 | Two abstractions, no third; remove the empty packages | 0022, decision 1 |
| ADR-X2; decision 1 | Capability contracts are control-plane resources, resolved into the release | 0019 (the provider shared with ReAct is superseded by 0020) |
| ADR-X3; decisions 4, 5 | wazero directly, `wasip1`, JSON over stdio, pure functions | 0022, decision 2 |
| ADR-X4; decision 6 | No customer Wasm in the engine process | 0022, decision 3 |
| ADR-X5; decision 3 | No runwasi, no SpinKube, no "Remote Wasm" | 0022, decision 4 |
| ADR-X6; decision 7 | Component Model and WIT deferred | 0022, decision 5 |
| ADR-X7; decisions 9, 10 | Substrate behind `agent.run`; snapshots are a cache; workspace checkpoint | 0022, decisions 7, 8 |
| ADR-X8; decision 8 | Wasm artifacts by digest in PostgreSQL | 0022, decision 6 |
| decision 11 | Account-to-atespace mapping | 0022, decision 10 |
| decision 12 | In-process step executor before any remote harness | 0021 |
| decision 13 | Benchmarks B0 to B3 before the Wasm path | 0022, decision 9 |
| decision 14 | The "Agent Harness" box is called "Engine" | 0021, decision 7 |

`REACT-STRATEGY-PLAN.md`, section 1 (owner's answers of 2026-11-25), 1a and 4:

| Plan | Subject | Numbered ADR |
|---|---|---|
| Q1 | The engine owns the loop; no ADK, no Genkit loop | 0021 |
| Q2 | The Operation ledger, no new engine table; step executor with the message set | 0021, 0024 |
| Q3, Q4 | Skill name and description in the release metadata; strict tool scope of an active skill | No ADR: design of the `react` strategy in the target architecture |
| Q5 | Bindings reused; a data-plane table; a secret resolver | 0024, decisions 6, 7 |
| Q6 | Step limit: default 10, cap 50, one final step without tools | 0020, decision 7 |
| Q7 | `forwardUserToken` fails closed; a broker is a separate track | 0025 |
| Q8 | No MCP session cache in round one | 0024, decision 8 |
| Q9, D3 | Lease: startup check only; one external call per claim | 0024, decision 5 (accepted 2026-11-25) |
| Q10, D1 and the owner's binding answer | The agent is chosen from the release store; directory; tenant isolation; visibility | 0023 |
| Q10b, Q12, Q13, D2 | Approvals: obligation plus surface; the engine's TTL; no queue across runs | 0024, decision 9 (accepted 2026-11-25) |
| Q11 | The model comes from the release | 0023, decisions 1, 2; 0024, open point 2 |
| S-a | The remote harness is a later transport of the same executor | 0021, decision 5 |
| S-b | A tool Operation keyed by binding type, shared with the goal path | **Superseded** by 0020 (owner decision O2). The connection layer below the providers is shared (owner decision O14, 0020 decision 9) |
| S-c | Capabilities as control-plane resources before any Wasm | 0019 |
| S-d | No runwasi, SpinKube, Extism or Component Model; embedded Wasm later | 0022 |
| S-e | "Agent Harness" is "Engine" | 0021, decision 7 |
| Obs | Every behaviour slice ships its telemetry with a test | No new ADR: ADR 0006 and `docs/architecture/observability.md`; ADR 0028 for the instruments that are measurements |
| R-DYN | A rollout never needs a redeployment of the gateway or the engine | 0023, decisions 1, 2 |
| D4 | Trace shape | 0024, decision 10: the owner decided one trace per run with links between attempts (D4-fix), not linked traces per claim |

Owner decisions of 2026-11-22 that were recorded only in the session note `CLAUDE-HANDOFF.md` (removed 2026-11-27) and are kept here:

| Decision | Where it is in force |
|---|---|
| Releases of schemas 1 to 3 keep running as `goal_task`; their artifacts and digests are not rewritten | ADR 0020, decision 1 |
| `state_machine` is out of scope and not executed by the Go runtime | ADR 0020, decision 8 |
| The ReAct runtime uses the existing deployed tables | Superseded by ADR 0024 |
| "Do not delete data or add destructive cleanup/migration behavior. Existing data remains in place; schema changes are additive and forward-only." | In force. Its authoritative home is `db/AGENTS.md` (owner ruling of the fix round); this row is history. Task T1 of ADR 0026 (purging engine rows of an expired conversation, as the Proposed ADR 0004 would require) is therefore not done now and stays an owner gate. Narrowed by the owner on 2026-11-26: one limited exception, the purge of unused old versions of authored resources (ADR 0031, TARGET); the engine purge (A26-OP4) stays "not now" |
| The built-in Robotelos Agent follows the Goal Manager, Task Planner and Behavior Tree; a customer ReAct agent is a distinct supported mode and does not become the assistant's progression path | ADR 0020, decision 3; ADR 0030. **Note (2026-11-27):** changed by [ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md): the assistant starts as a `react` agent; a `goal_task` version follows later |

## 4. History: the register as written (2026-11-21 to 2026-11-23)

The decision text below is the original wording. For ADR-MA-001 to 005 and 008 the status line and the decision are kept and the alternatives, rationale and consequences were moved into the numbered ADR named under each. ADR-MA-006, 007 and 009 are kept in full. "Status when written" is history, not status.

### ADR-MA-001: Robotelos Agent is a platform customer

- **Status when written:** Accepted direction (mission constraint; consistent with PRD and ADR 0002).
- **Decision:** Build the built-in assistant with the same public AgentSpec, APIs, runtime, authorization, approvals, Broker, ledger, and protocol used by customer agents. Explicit policy may grant it capabilities, but there is no privileged execution path.
- **Carried by:** [ADR 0030](../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md), decision 1.

### ADR-MA-002: Existing Goal engine remains the only Goal authority

- **Status when written:** Accepted direction (aligned with product invariants and ADR 0002).
- **Decision:** Robotelos Agent proposes and presents work through the existing Goal engine and its durable execution model. It does not add a parallel Goal Manager, task store, effect ledger, or lifecycle.
- **Carried by:** [ADR 0030](../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md), decision 2; applied to Task and Effect by [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md).

### ADR-MA-003: Agent strategy is a typed AgentSpec choice with a Goal/Task default

- **Status when written:** Recommended; owner confirmation required.
- **Decision:** Add a typed choice for native strategies, initially structured Goal/Task and bounded ReAct. For new authoring, omission resolves to Goal/Task and the immutable release pins that effective choice. Explicit ReAct remains distinct and is refused at admission until its runtime is wired. Releases of schemas 1 to 3 pinned no strategy; they keep running unchanged as Goal/Task, and their artifacts and digests are never rewritten (decision of 2026-11-22). A `state_machine` agent that chooses no strategy keeps compiling and runs as Goal/Task; an explicit strategy next to `state_machine` is invalid.
- **Superseded by:** [ADR 0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md). The decision is carried unchanged except for one sentence: "refused at admission until its runtime is wired" is now "refused at admission with a named reason and reported as `Blocked`" (ADR 0020 decision 6).

### ADR-MA-004: Release-scoped typed capability catalog in PostgreSQL

- **Status when written:** Recommended; owner confirmation required.
- **Decision:** Resolve a release's available capabilities into an immutable, versioned catalog and typed graph stored under PostgreSQL authority. Executions pin that snapshot; runtime observations do not silently alter it.
- **Superseded by:** [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md). Changed: no "typed graph stored under PostgreSQL authority" (the port graph is derived per planning call, ADR 0027); the release scope starts as a list of capability ids (owner decision O8); capabilities belong to `goal_task` only (owner decision O2).

### ADR-MA-005: Genkit manual tool requests; compare ADK before framework adoption

- **Status when written:** Genkit model access accepted by project ADR 0009; manual-request pattern recommended; comparison completed for this design.
- **Decision:** Select Genkit Go for model access and use manual tool requests (`WithReturnToolRequests(true)`). If a model requests a tool, return the request to the Robotelos engine. Robotelos authorizes, obtains approval, records intent, dispatches via Broker, records evidence, and resumes with the recorded result. Skills are explicit and pinned. ADK Go was compared and is not selected for this adapter because its Runner/session and agent-tree abstraction exceeds the needed model-call boundary.
- **Storage (decision of 2026-11-22):** the ReAct runtime uses the data-plane tables that are already deployed (`robotelos_executions`, `robotelos_dispatch_outbox`, `robotelos_engine_operations`, `robotelos_pending_approvals`, `robotelos_agent_turns`, `robotelos_conversation_events`) and adds no ReAct-specific table. Which of them carries which step is still to be designed and agreed before the runtime is built; a gap is raised first.
- **Carried by:** [ADR 0021](../../adr/0021-in-process-step-executor-and-the-harness-message-set.md) for the decision (one model step with returned tool requests, no framework loop, no ADK).
- **Storage paragraph superseded by:** [ADR 0024](../../adr/0024-react-on-the-operation-ledger.md), which lists what changed (the answers of 2026-11-25 replace the decision of 2026-11-22; consolidation default A-Q6).

### ADR-MA-006: RoboCoP is canonical, A2UI is a projection, WebRTC is audio transport

- **Status when written:** Recommended direction based on approved plan correction; owner confirmation required if not already covered elsewhere.
- **Decision:** Use RoboCoP for canonical conversation commands, events, receipts, ordering, and resume. Project committed surfaces to A2UI. Use WebRTC for audio transport while routing accepted content and actions through the same conversation authority.
- **Alternatives:** AG-UI as canonical state; independent voice conversation store; UI widget state as business state.
- **Rationale:** One durable interaction model enables text/voice convergence and reliable replay. A2UI describes UI surfaces, not execution authority.
- **Consequences:** Adapters must preserve identity, authorization, and uncertainty; audio transport cannot grant approval.
- **What became of it:** no numbered ADR. It is still a recommendation that waits for the owner's confirmation (OPEN). Approvals as an obligation plus a surface (ADR 0024 decision 9) are consistent with it.

### ADR-MA-007: B1 request receipt precedes lightweight deployment status

- **Status when written:** Accepted work ordering from the approved plan.
- **Decision:** First extend or wrap the existing `Agents.CreateAgent` operation, which creates the Agent and working Draft, to cover missing-model validation, resume after lost response, atomic request receipt, and scoped reconciliation. Next use existing `Deployments.GetDeploymentStatus(account_id, agent_id, environment)` as a lightweight read with desired and observed status separated.
- **Alternatives:** Begin with a full conversational planner or deployment lifecycle.
- **Rationale:** B1 proves a durable public API boundary and recoverable commands with a small vertical slice. A then exposes useful operation state without enlarging authority.
- **Consequences:** Do not add parallel create-draft or deployment-id endpoints. Receipt replay revalidates current read authorization before returning sensitive Draft/Agent data. Do not expand either slice into planning, strategy execution, or deployment mutation. Test the true application and PostgreSQL boundaries.
- **What became of it:** a work ordering, executed. The receipt table exists (`db/control/migrations/20261122101500_agent_create_command_receipts.sql`) and `Deployments.GetDeploymentStatus` exists in `api/proto/robotelos/controlplane/v1/platform.proto` (read 2026-11-25). No numbered ADR; the progress ledger is the record of what was built.

### ADR-MA-008: Goal revisions preserve prior effects

- **Status when written:** Accepted product invariant (consistent with PRD and execution ledger rules).
- **Decision:** A Goal revision changes future planning and does not erase or reinterpret already committed effects, results, or evidence. Cancellation and compensation are explicit operations under shared policy.
- **Carried by:** [ADR 0030](../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md), decision 3.

### ADR-MA-009: Delegated Broker identity after reconnect or revocation

- **Status when written:** Approved 2026-11-22 by the project owner (design first). Open points (a) to (c) in the proposal below remain; the first implementation uses a configured key and the test-token mapping for (b). The proposal and the earlier version evidence are below the test gate.
- **Decision constraint:** A durable execution may not treat a prior user session or authorization decision as a permanent Broker grant. Dispatch must be scoped to the durable actor/account and a grant that the public authorization boundary can revalidate at use.
- **Choice to make:** Whether the Broker receives a per-execution attenuated service subject, a refreshed user delegation, or another platform-issued grant after reconnect. Specify expiry, revocation propagation, and the behavior of already-dispatched or `UNKNOWN` effects.
- **Alternatives:** Reuse the reconnecting client token; persist the original user token or a refresh token (rejected: Robotelos stores no credentials, ADR 0007); issue an unbounded execution identity; use the IdP's impersonation (needs a preview feature and ties every effect to IdP availability); fall back to a privileged service client (what the earlier version does, see below).
- **Test gate:** Before production dispatch, prove with real authorization and Broker boundaries that a same-user reconnect resumes only authorized work; revoked membership/grants block every new effect and receipt-data disclosure; cross-account access remains denied; in-flight effects stay reconcilable as `APPLIED`/`NOT_APPLIED`/`PENDING`/`UNKNOWN` from evidence. Cover reconnect and delegation paths in scenarios L and O, plus lost/ambiguous outcomes in J.
- **Carried by:** [ADR 0029](../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) for everything decided and built. The `forwardUserToken` path for customer MCP servers is [ADR 0025](../../adr/0025-delegated-credentials-for-mcp-servers.md) (Proposed). The text below is kept in full and unchanged, because code and an applied migration cite it by id and because it holds the evidence and the dated implementation notes.

#### ADR-MA-009 evidence: how the earlier version forwards identity (pinned commit `60cbe6829`)

- **Interactive turn.** The client sends its Supabase JWT and `x-account-id` to the agent runtime. The arc42 page for the older `robotelos-agent` app says a middleware keeps them in `AsyncLocalStorage` and the MCP client's `fetch` override reads that store on every call. **I found no `AsyncLocalStorage` in the pinned source of `apps/*/src`;** the current `agent-runtime` instead builds an MCP client per turn with the caller's token in its headers (`mcp-client-factory.ts` merges it only for `forwardUserToken` servers), because, as a code comment in `dynamic-agent-tool-builder.ts` says, "nothing carries the caller's token to the point where the header is written" per call. The token goes on to `mcp-server`. `mcp-server` (`src/auth.ts`) validates the JWT and builds `AuthContext {userId, accountId}`, and each tool builds a user-scoped Supabase client, so Postgres row-level security sees the caller.
- **Opt-in per MCP server.** The token reaches a server only when that server has `forwardUserToken` (`mcp-client-factory.ts`); any other server uses its own `authType`/`authConfig`. A client that forwards a token is never cached and is closed when the turn ends (`dynamic-agent-tool-builder.ts`, `mcp-client-cache.ts`, issue #1131: a long-lived stream had reconnected with an expired token).
- **The token is never stored.** For work that outlives the request (compensation and replay in DBOS workflows) a short-lived request JWT is explicitly invalid. A `forwardUserToken` tool is non-compensatable unless its binding declares a durable replay credential source: `static_server`, `oauth_refresh`, `credential_ref` or `broker_ref` (`credential-replay.ts`, plans `00` and `05`). So the earlier version answer is a separate declared credential per binding, not the user's token.
- **Weak spot.** A service JWT or an MCP OAuth token cannot build a user-scoped client, so `mcp-server` falls back to the privileged service-role client (`clientCarriesCallerIdentity = false`). Scoping then happens in code, not in Postgres, and three platform-global tables were readable that way before a guard was added.
- **Customer tokens.** A workspace's customer calls with a token from the Robotelos authorization server by token exchange (ADR-0070); the runtime verifies it against the issuer's JWK set and takes the workspace from the signed claims, never from the request.

#### ADR-MA-009 proposal (for approval)

1. **No stored user credential.** Keep the earlier version rule: a user token is per request and never persisted. Robotelos stores no password or refresh token.
2. **Interactive MCP calls (ReAct, customer servers).** Where a server's pin has `forwardUserToken`, forward the live caller token per call, never cache the client, and close it with the turn, exactly as the earlier version does. When the turn is over and work continues durably, a `forwardUserToken` server needs a declared durable credential (`credential_ref` or `broker_ref`); without one the step does not run, it opens a durable obligation asking the user to continue from a live session (`PENDING`, never a silent failure).
3. **Calls to the Robotelos Control API from the engine (agent authoring).** The engine signs a short-lived (about 60 s) delegation assertion per attempt with its own key: account, subject, run, operation key, allowed RPC (here only `Agents.CreateAgent` and `Agents.GetAgentDraft`), `jti`, expiry. The Control API verifies it against the engine's public key, authenticates the request as that subject, and enforces the RPC allow-list. The subject's current permissions are evaluated by the same row-level security as a direct call, so a revoked membership blocks the next attempt immediately and the engine never has more than the subject has. This avoids the earlier version service-role fallback: the database always sees the caller. Audit records the actor (engine) and the subject.
4. **Revocation and reconnect.** A same-user reconnect needs nothing: nothing depends on the session. A revoked subject makes the next attempt `PermissionDenied`, which the provider reports as NOT_APPLIED and the run pauses with a visible reason. An attempt already dispatched or `UNKNOWN` stays reconcilable only through evidence the subject may still read; if the read is refused it stays `UNKNOWN` and nothing is disclosed.
5. **Open points for review.** (a) How the engine's signing key is provisioned and rotated. (b) How a conversation participant id (`Origin.Subject`, for example `par_dp`) maps to a control-plane user id; today they are different identifiers. (c) Whether Keycloak impersonation is an acceptable alternative to a Robotelos-signed assertion for customers who forbid a second signer.
6. **Gate.** The test gate above applies unchanged, plus: an assertion for another RPC, another account or an expired `jti` is refused; a replayed `jti` does nothing beyond the idempotent command.

#### ADR-MA-009 implementation status (2026-11-22)

Implemented and tested: `runtime/internal/domain/delegation` (Ed25519 assertion, about 60 s, 2 minute maximum, method allow-list, account binding, no fallback to another credential), `apiserver.Delegated`, the optional `ROBOTELOS_API_DELEGATION_PUBLIC_KEY` on the native API, and the provider's `WithCallOptions` hook. Not implemented: the engine does not yet put the subject on its call or send the assertion; key provisioning and rotation; the mapping from a participant id to a control-plane user id; the interactive `forwardUserToken` path for customer MCP servers and the durable-credential obligation. Evidence: proofs P10, P11, I04, I05 in `ROBOTELOS-AGENT-PROGRESS.md`.

ADR-MA-009 point (b), decided 2026-11-22: the control-plane user id travels in the conversation token. The control plane already issues it as the participant id `par_` + user id (`conversationaccess.Issue`), the sender recorded on each message, so `engine.Call.Subject` carries it and `agentauthoring.UserIDOf` reads it; there is no mapping table and no protocol change. A subject of another form (another issuer, a party) names no user and is refused as NOT_APPLIED, never guessed at. The party id is ignored for now. Implemented with proofs P12, I06 and I07. Points (a) and (c), the interactive `forwardUserToken` path and the engine-role composition remain open.

#### ADR-MA-009 decisions on account membership (2026-11-22, proposed by the assistant, accepted by the project owner)

1. **Membership comes from a signed claim.** A token is for one account and carries that account's roles; to switch account the client gets a new token. The gateway and the Control API verify it offline and read the account and roles from it. Effective authority is the token's scopes intersected with the permissions of the claimed roles; scopes only narrow.
2. **The control plane is the source of truth** and writes the claim when it signs the token (login and refresh, not every request). The claim names are configurable so a customer can later let Keycloak Organizations supply them; Keycloak's organization claim was reported inconsistent in several bug reports, so it is not the default.
3. **Interactive requests trust the claim.** The lag after a revocation is at most the token lifetime.
4. **Delegated effects of a durable run are checked live.** The claim carries a membership version; the Control API compares it with the current version of that user and account inside its own database transaction, and revoking a membership bumps the version. The next delegated effect then fails, as the test gate requires. The engine is never the authority on a user's roles.
5. **Not built yet.** Nothing of this item is implemented; the delegation built so far still reads membership from the database.

#### ADR-MA-009 implementation notes (2026-11-22, second pass)

- **Correction to the membership decision.** The membership version I proposed is not needed for delegated effects: the Control API already evaluates the subject's current membership and permissions in its own database transaction, so a removed or demoted member stops the next attempt (proof I08). A version or epoch would matter only if the Control API trusted token claims for interactive calls, which is not built. It is deferred until then, not dropped.
- **Built:** ES256 signing and a published JWKS in the control plane (`signingkeys`), the `role` claim next to `account`, and `scope` claims with a scope registry for delegation (`delegation.RegisteredScopes`): only `agents:create` and `agents:read` are delegable; everything else is closed by default.
- **Retry semantics:** a refusal on an attempt after the first is UNKNOWN, because an earlier attempt may have committed and the refusal says nothing about it.
- **Still open:** the engine role's own signing key and its composition; the Control API reading membership from claims for interactive calls; scopes on conversation tokens and one scope per RPC for the whole API; a shared verifier library for the gateway and Control API; sender-constrained tokens (`cnf`); the interactive `forwardUserToken` path.

#### ADR-MA-009 engine role (2026-11-22, implemented)

The engine role reads `ROBOTELOS_ENGINE_CONTROLAPI_ADDR` and `ROBOTELOS_ENGINE_DELEGATION_KEY_FILE` (both or neither). With both, `agent.create_draft` joins its catalog and `agentauthoring.Connect` dials the Control API and signs a delegation for the participant of each run. The operator generates the key with `openssl genpkey -algorithm ed25519 -out engine-delegation.pem` and gives the Control API its public half (`delegation.PublicKeyBase64`) in `ROBOTELOS_API_DELEGATION_PUBLIC_KEY`. The capability is offered per deployment, not yet per release (MA-CAP-01). Proofs P14, I09, I10.

#### ADR-MA-009 proposal: the Control API reads account and role from a verified token (for approval)

Today an interactive Control API call is authorized in PostgreSQL by looking up the caller's membership (`robotelos_has_permission` over `accounts_memberships` and `role_permissions`). Making membership a claim there changes a shared security path, so the decisions are written down first.

1. **Which token.** A new token type for the Control API, `aud` = `robotelos-api`, signed by the control plane's ES256 key (same JWKS), carrying `sub` (user id), `account`, `role`, `scope`, short lifetime. The conversation token is not accepted (confused deputy: it is for the gateway). Keycloak access tokens keep working on the existing database lookup path until a customer chooses to map the claims.
2. **How the database consumes it.** The Control API sets two transaction settings from the verified token, `robotelos.account_id` (already set) and `robotelos.claimed_role`; `robotelos_has_permission(account, permission)` uses the claimed role when the setting is present and the account matches, otherwise the membership lookup. The settings are written only by the server after verification, never from a request field. pgTAP proves that a request cannot set them, that a claimed role of another account is ignored, and that a role without the permission is denied.
3. **Scopes.** `scope` is the intersection rule: a call needs the scope the registry names for its RPC and the permission of the claimed role. The registry starts as the delegation registry (default deny) and grows one RPC at a time.
4. **Lag.** A role change shows after the token lifetime (about 5 minutes) for interactive calls; delegated calls keep the live check.
5. **Not in this step.** Issuing endpoint and CLI/MCP use of the new token are separate; the first step is the verifier, the database function and their tests.

#### ADR-MA-009 key backends (2026-11-22)

Production keys come from AWS (ADR 0005): KMS for signing and Secrets Manager for key material. The code depends only on `signingkeys.Provider` (KeyID, Sign, JWKS, Handler), so a backend is configuration. Built: a PEM file (local development, tests, and a Secrets Manager secret delivered as a file by External Secrets Operator, ADR 0016 decision 6) and OpenBao Transit (open source, the key never leaves it, plain HTTP and no client library because of the MPL-2.0 licence, ADR 0016 decision 4). Proofs P15 and I11, the latter against a real OpenBao container. Not built: the AWS KMS provider, and KMS or OpenBao for the engine's delegation key (still a PEM file, Ed25519). The two backends were checked: OpenBao Transit signs both ecdsa-p256 and ed25519 (probed on OpenBao 2.7.3), and AWS KMS signs ECC_NIST_P256 and, since November 2025, ECC_NIST_EDWARDS25519. ES256 is the portable choice for tokens the gateway verifies, because the gateway's verifier reads RS256 and ES256 only.

#### ADR-MA-009 Control API claims (2026-11-22, approved by the project owner, implemented)

Built as proposed, with these precisions. **Tokens:** `apiaccess` issues and verifies the `robotelos-api` token with the control plane's own key; the Control API refuses the conversation token and the gateway refuses the API token, because the audience differs (proofs P16, I12). **Database:** migration `20261122180000_claimed_role.sql` adds `robotelos_claimed_role` and makes `robotelos_has_permission`, `robotelos_has_any_permission` and `robotelos_can_manage_models` use the claimed role for the claimed account, otherwise the membership lookup as before; `core.Require`, `core.Held` and the promotion approver check follow (proof I13, pgTAP). **Trust model:** the two settings are written only by `core.InTx` from `Actor.ClaimedRole`, which `actorFrom` sets only from a verified token; the database cannot itself tell a forged setting from a real one, exactly as for `robotelos.user_id` today, so the proof that a request cannot set it is the absence of any path from a request field to the actor, not a database property. **Scopes:** the registry is shared with delegation and holds only `agents:create` and `agents:read`; every other method is closed to claim-based callers by default, and the claim-based caller keeps using an identity provider's token for them. **Order:** request validation runs before the scope check, so a claim-based caller can learn a field rule of a method it may not call; the handler never runs. **Lag:** an interactive claim is the authority until the token expires (5 minutes), pinned by a test; delegated calls keep the live check. **`Principal.Scope`** is a space-delimited string so a `Principal` stays comparable. **Not built:** an endpoint that issues the token and its use by the CLI and MCP; one scope per RPC; mapping the same claims from Keycloak.

#### ADR-MA-009 token endpoint, scopes, CLI and MCP (2026-11-22)

`Accounts.IssueApiToken` issues the `robotelos-api` token. Only an identity provider's token may ask; a claimed token cannot issue another, so a stolen token cannot renew itself or raise its scopes. The role is read from the database at issue time. The scope registry (`controlplane/scopes`, 22 scopes) is shared by the API token and delegation; delegation may sign only `agents:create` and `agents:draft:read`, and a delegation for `CreateAgent` is bound to the command id it was signed for, so the ADR gate "a replayed assertion does nothing beyond the idempotent command" now holds. The CLI and the MCP server use a token of the narrowest scope for each call (`apiclient`); a failure to get one fails the call, except against a server that offers none. The independent security review's findings and their disposition are in the progress ledger; M1 (a key per engine or fleet) and M2 (input and approval only from the subject of a run) need a decision before an engine is run by another party or a conversation has several people.

#### ADR-MA-009 review follow-up (2026-11-22)

**Engine keys per engine and account (review M1).** The Control API can register several engine keys, each by id with the accounts it may act in; a delegation must name a registered key, be signed by it and be for one of its accounts. The single key remains for one operator. **Run ownership (review M2).** A run acts with the authority of the person who started it, so only that person's yes, change or stop is taken; another participant's words are their own request. An answer to a question is not such a command: it starts a new run whose subject is the answerer. **Key trust (review L3).** OpenBao versions below a configured minimum are neither published nor accepted. These close the review's findings; the claims in the earlier ADR text about tenant isolation across engines now hold per key and account, not only per subject.
