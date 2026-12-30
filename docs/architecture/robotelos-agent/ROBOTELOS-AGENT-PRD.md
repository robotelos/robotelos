# Robotelos Agent Product Requirements

> Status: TARGET | 2026-11-25 | Requirements of the agent platform and of the built-in Robotelos Agent. Built: partly; each requirement carries its state. "Implemented" was checked against the code of branch `feat/goal-agent-unified` (head `e286e104`) by reading, not by running tests.

**Scope.** Product requirements for the agent platform of Robotelos Go and for Robotelos Agent, the customer-facing assistant migrated onto it. The structure that meets them is [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md); what is built is [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md); the product invariants are [`docs/PRD.md`](../../PRD.md) section 3. Decisions are in the ADRs linked per requirement.

**States.**

| State | Meaning |
|---|---|
| Implemented | The behaviour exists in code at the path named. |
| Partly | A named part exists; the rest is target. |
| Target | Decided, not built. |
| Not re-verified | Stated by an earlier document; the code was not read for this revision. |

## 1. Product outcome

Robotelos Agent is the reference customer agent built from the same public APIs, agent definitions, runtime, execution services, policies and interaction protocol that every Robotelos customer has. It shows that a customer can configure and operate a useful conversational agent without a platform-only shortcut.

The platform offers two execution strategies, and an agent chooses one:

- **`goal_task`**: a Goal Manager, a Task Planner and a Behavior Tree over Semantic Capabilities. The built-in assistant uses it. Its identity is a Goal: a persistent responsibility that helps the account owner manage work. **Note (2026-11-27):** the first version of the built-in assistant is a `react` agent; a `goal_task` version follows later and the two are compared ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)).
- **`react`**: a bounded model loop with Skills and MCP tools, the pattern most developers know. A customer example demonstrates it.

The two are separate and are developed side by side so that they can be compared on the same tasks ([ADR 0020][adr20]). They share the connection to an MCP server (transport and credentials), never the catalog, the provider key or the policy check (owner decision O14). Whether the structured strategy narrows the gap between a small and a large model is a hypothesis the product measures; it is not a claim ([ADR 0028][adr28]).

## 2. Users and outcomes

| User | Desired outcome |
|---|---|
| Account owner using the assistant | Ask questions, state preferences and concerns, accept useful work, inspect progress, and resume later across text and voice. |
| Customer agent builder | Define an agent, choose its strategy, give it capabilities or tools and skills, publish a release, roll it out, and reach it through the public API or CLI. |
| Tenant administrator | Apply policy and approval requirements in the same way to built-in and customer-defined agents; decide which agents are reachable from outside. |
| Operator | Roll out, promote and roll back without restarting the gateway or the engine; inspect run state and uncertain effects, and reconcile from evidence without duplicating an effect. |

## 3. Product rules

| # | Rule | State |
|---|---|---|
| 1 | Goals, Tasks, runs, Operations, Effects, Conversations and user-visible results are distinct identities. The engine is their only authority; Robotelos Agent adds no competing Goal Manager, task store or ledger. | Implemented. Task and Effect are identities by key over the plan and the Operation ledger, without tables of their own ([ADR 0026][adr26]; [ADR 0030][adr30] decision 2). |
| 2 | A user message is not automatically a Goal. A request for information is answered directly; durable work becomes a run with a Goal. | Implemented (`runtime/dataplane/interaction`, `runtime/dataplane/goalagent`). |
| 3 | Preferences and continuing concerns are durable context with explicit provenance. Neither is silently promoted to a hard constraint or a finite Goal. | Target. No store for preferences or concerns exists; nothing carries over between goals. |
| 4 | Proposed work is not accepted work. An LLM cannot grant authority; trusted code admits a plan, and a capability its owner flags waits for the person's yes. | Partly. Admission by code and approval by the owner's flag are implemented (`runtime/dataplane/planning/taskplanner`, `runtime/dataplane/engine/approvals.go`). The policy allows every account every capability. |
| 5 | Changing a Goal preserves committed effects and results. A revision changes future work only. | Implemented (`runtime/dataplane/engine/replan.go`; [ADR 0030][adr30] decision 3). |
| 6 | Consequential effects use the shared authorization, approval, Operation ledger, idempotency, fencing and reconciliation path. No agent, built-in or customer, bypasses it. | Implemented for `goal_task`. Target for `react`. |
| 7 | A successful tool call is not proof of the intended outcome. Outcomes are reported from evidence and an ambiguous result stays `UNKNOWN`. | Implemented (`runtime/dataplane/engine/types.go`, `OutcomeProvider`). |
| 8 | The conversation protocol is the canonical conversation model. A2UI is a surface projection. WebRTC carries audio and is no second authority. | Not re-verified ([ADR-MA-006](ROBOTELOS-AGENT-ADRS.md), [`protocol-slices.md`](../protocol-slices.md)). |
| 9 | An agent has exactly one strategy. An omitted choice is `goal_task`, and the release pins the effective choice. A strategy the data plane cannot run is refused at admission with a named reason and reported `Blocked`; it never falls through to the other strategy. | Implemented: the typed field, the default, the pin, and the refusal of `react` ([ADR 0020][adr20]). |
| 10 | No natural-language text is hard-coded in code, in any language. Confirmations, progress and narration are written by a model from prompts. Fewer model calls per goal may be pursued only by means that are not text. | Target for both strategies (owner decisions O12 and O12-fix of 2026-11-25). Not met: two built violations, not to be extended: the fallback sentences in `runtime/dataplane/narrator/narrator.go` and the approval labels in `protocol/server/approvals.go`. Where no model can write, the server is to deliver a fact code that the client localises. The planner, derivation, tree and engine are keyed on contract data, not on words (ledger row P26). |
| 11 | A rollout never needs a redeployment of the gateway or the engine (R-DYN). | Target ([ADR 0023][adr23] decision 1). Not met today (architecture section 4.3). |

## 4. Functional requirements

### FR-1 Conversation and routing

| Requirement | State |
|---|---|
| Text and voice sessions share one conversation identity and one durable history. | Not re-verified ([`voice-livekit-integration.md`](../voice-livekit-integration.md)). |
| Distinguish information, a request for clarification, an answer to an open question, an approval and proposed durable work. | Implemented (`runtime/dataplane/interaction`). |
| Associate a follow-up with an existing Goal when the evidence supports it; otherwise ask or start separate work. Several goals may be open in one conversation. | Implemented, up to five open ([DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) layer 1). *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decisions 1 and 6): goals belong to an owner, and the limit of five goes. Until built, the code has the limit.* |
| Report progress and render interactive surfaces through the protocol and its A2UI projection. | Partly: the ephemeral kind `progress` is built; other surfaces not re-verified. |
| Reconnect and resume without replaying the last message as a new command. | Not re-verified ([`protocol-slices.md`](../protocol-slices.md)). |
| Capture a preference or a concern as durable context. | Target (rule 3). |

### FR-2 Agent definition, strategy and release

| Requirement | State |
|---|---|
| Define a versioned agent whose published version is immutable and compiles to a content-addressed release. | Implemented (`runtime/controlplane/agents`, `runtime/controlplane/releases`; release schema 4). |
| Choose one strategy, `goal_task` or `react`, as a typed field. The two stay distinct choices and are never mixed in one loop. | Implemented in the Control API and the release. Target in the CLI manifest and the MCP authoring tool, which have no strategy key. |
| A release pins the agent's content: model, prompt, personality, skills, MCP tools with their server contract, sub-agents, settings and the strategy. It is the same artifact in every environment. | Implemented. |
| The environment-specific parts, the address and the secret reference of each MCP server, are pinned by the rollout, not by the release. | Implemented up to the fleet item (`fleet.Item.Connections`). Target in the data plane. |
| A `goal_task` release names the capabilities the agent may use; the engine plans and runs only those. No hard-coded capability list for Robotelos Agent. | Target ([ADR 0019][adr19]): first a list of capability ids, later the Capability resource. Today the catalog is compiled into the engine and every agent sees all of it. |
| Each strategy checks for itself which capabilities or tools an agent may use; one policy answer never serves both. An MCP server is connected once and both strategies use that connection ([ADR 0020][adr20] decisions 9 and 10). | Target. A `goal_task` capability implemented by an MCP tool is [ADR 0019][adr19] stage 2, planned next after the capability list. |
| A `react` release carries its Skills and MCP tools; the loop uses only those. | Partly: the release carries both; the runtime is target ([ADR 0024][adr24]). |
| Provide a customer `react` example on the same agent definition, API and safeguards as the built-in assistant. | Target. |

### FR-3 Work and execution under `goal_task`

| Requirement | State |
|---|---|
| The model proposes a semantic plan; code derives the steps the contracts require, validates, admits and compiles it. The model never writes tree nodes. | Implemented (`runtime/dataplane/planning/taskplanner`; [ADR 0027][adr27]). |
| Above 20 offered capabilities the model first chooses from an index, and the planning call holds only the chosen contracts. | Implemented. |
| Ask the person for a value nobody gave instead of inventing it. | Implemented (ledger rows L03, L05, P26). |
| Pause, resume, cancel and revise work. | Implemented for suspend, resume, abandon and replan (`runtime/dataplane/engine/{suspend,abandon,replan}.go`). Priorities across goals are not planned. |
| Replan only future work when inputs or the Goal change; keep completed effects. | Implemented. |
| Reuse a value the person already gave in the conversation instead of asking again. | Target, as a prototype judged by questions per request and wrong fills caught ([PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md)). |
| Address a platform resource by its display name, with a choice question when the name is ambiguous. | Target, as a prototype (same roadmap). |

### FR-4 Work and execution under `react`

All of FR-4 is Target; the authority is [ADR 0024][adr24] and [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md).

- The engine owns the loop. The model library performs one model step and returns tool requests; no framework loop, session or callback owns progression.
- Every tool call is an Operation committed before it is sent. A failed call is a result for the model, not the end of the run.
- A Skill is versioned instruction text that may narrow the tools of a run. The model sees skill names and descriptions and loads content on demand; while a skill with a permit list is active, only its permitted tools may be called. Skills come only from the pinned release; no directory is scanned.
- MCP tool definitions are pinned in the release; nothing is discovered at run time.
- The step limit defaults to 10 and is capped at 50. At the limit the model gets one last step without tools to answer.
- A tool that is not read-only waits for the person's approval. The approval is a protocol obligation with a surface, answered by its digest; it expires when the engine's wait expires. A new message while an approval is open does not cancel it.
- A read-only call with an ambiguous outcome is retried a bounded number of times; a writing call with an ambiguous outcome pauses the run and the person is told.

### FR-5 Addressing, visibility and tenant isolation

All of FR-5 is Target ([ADR 0023][adr23]) unless stated.

- A client names the agent it talks to. The gateway resolves it from the deployed releases of the caller's account; an agent of another account is unknown, never forbidden.
- An agent is `public` (reachable by clients) or `internal` (usable only as a sub-agent). New agents are `internal`. When the field reaches the data plane, every existing agent with an active rollout becomes `public`, team agents and personal agents alike, so that no deployed agent becomes unreachable; a personal agent keeps its owner rule. The field is explicit in the Control API and in the manifest.
- A personal agent is reachable only by its owner. Implemented up to the release store (`AllowedPrincipal`).
- Agents of both strategies are served from the deployed releases. Serving `goal_task` releases this way is required, not optional (rule 11).
- A conversation is pinned to one release at its first admission and keeps it however the rollout moves. Implemented as code and tests (`runtime/dataplane/internal/split`); wired into the gateway for released agents; not into the engine role. *Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): for goals and standing goals the first pin is the record of the start; their work moves to the eligible release at the next safe point. Not built yet for goals. Today only the chat of a personal assistant's direct conversation moves, at the next turn.*

### FR-6 Credentials and delegated authority

| Requirement | State |
|---|---|
| A durable run acts for the person who started it only with a short-lived grant the public API revalidates at use; an execution identity alone grants nothing. A revoked membership blocks the next effect. | Implemented for agent authoring through the Control API (`runtime/internal/domain/delegation`; [ADR 0029][adr29]). |
| No user credential is stored. No credential reaches a model, a log or a trace. | Implemented as a rule. |
| An MCP server with its own credential is called with a secret resolved in the engine on every call. | Target ([ADR 0024][adr24]). |
| An MCP server that needs the user's token fails closed with a named reason in the first round. | Target. |
| Delegated credentials for such servers across a durable run. | Proposed, open ([ADR 0025][adr25]). |

### FR-7 Management surfaces

| Requirement | State |
|---|---|
| The same application operations through API, CLI, UI and MCP; the surfaces are adapters, not authorities. | Implemented as a rule with parity tests; exceptions in [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md). |
| Creating an agent with a command id is idempotent: the same id and payload return the original receipt after authorization is rechecked; a changed payload is a conflict; a replay never discloses stored data after read permission was revoked. | Implemented (ledger row I01). The MCP authoring tool does not send a command id yet. |
| Missing configuration and model errors are actionable and safe. No silent fallback to another provider or strategy. | Implemented for the strategy; not re-verified for model errors. |
| Inspect draft, release, rollout and run state with tenant-scoped authorization; desired and observed state are reported separately and readiness is never inferred from delivery. | Implemented (`Deployments.GetDeploymentStatus`, `AgentRollouts.GetAgentRollout`, `runtime/dataplane/inspect`). |

## 5. Nonfunctional requirements

| Requirement | State |
|---|---|
| Tenant and principal scope comes from authenticated context and is enforced in application authorization and PostgreSQL row-level security. | Implemented ([`rls-multitenancy.md`](../rls-multitenancy.md)). |
| Recovery and replay never repeat a committed effect. A stale epoch cannot commit a decision. | Implemented ([ADR 0002][adr02]). |
| Logs, traces and metrics correlate run, Operation and conversation without payloads, prompts, secrets or tenant names as metric attributes. | Implemented ([`observability.md`](../observability.md)). |
| Tokens and model calls per goal are recorded. | Partly: tokens are counted per model call (2026-12-13, #464), not stored per goal. |
| Provider and framework imports stay behind adapters; public types expose no provider SDK models. | Implemented. |
| Reliability with small models is reported from measurement: success as pass^k with intervals, on a named model, machine and prompt version. | Partly: baselines for qwen3:8b exist in the ledger; the protocol and the model matrix are target ([`measurement-design.md`](../measurement-design.md)). |
| Retention and erasure cover the engine's runs, Operations, goals and facts of a purged conversation. | OPEN, owner gate: not to be built now. A gap today ([ADR 0026][adr26] decision 5). The purge is asked for only by [ADR 0004][adr04], which is Proposed, and the standing rule is that data is not deleted. |

## 6. Acceptance

### B1: verified draft and public request boundary

Implemented (ledger row I01): `Agents.CreateAgent` creates the agent and its working draft with the typed strategy; an invalid reference leaves no partial rows; a lost response is recovered by repeating the same command id and payload; receipt and mutation are atomic; tests exercise the real API, store and PostgreSQL transaction, including concurrent duplicates and cross-scope denial.

### A: deployed status

Implemented as an API (`Deployments.GetDeploymentStatus`, and the resource view `AgentRollouts.GetAgentRollout` behind `robotelos get rollout`): desired and observed state are distinct, and a read implies no change.

### End-to-end acceptance

| Criterion | State |
|---|---|
| The assistant accepts a Goal, creates typed work, uses an authorized capability through the ledger and presents an evidence-backed result. | Implemented for text with a scripted model and with qwen3:8b on a development stack (ledger rows L03, L05, E24). Voice not re-verified. |
| The `react` example handles a bounded request through the same public path. | Target. |
| A Goal revised after one effect keeps that effect and does not send it again. | Implemented. |
| Lost responses, stale fencing tokens, provider timeouts with `UNKNOWN`, and cross-account access are injected and the outcome is visible. | Partly; see [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md). |
| An agent deployed while the gateway runs is reachable without a restart; a changed canary share applies to new conversations and not to pinned ones; a rollback applies without a restart. | Target (R-DYN). |
| Both strategies run the same task set with one model, and the result is recorded with the protocol of [ADR 0028][adr28]. | Target. |

## 7. Out of scope

A second Goal Manager, a general autonomous planner beside the Task Planner, a new Behavior Tree engine, a deployment per agent, a bespoke effect ledger and any assistant-only privilege are excluded. Not required now: coordination of several agents, sub-agent calls, automatic compensation across vendors, hierarchical planning, guards, parallel dispatch, embedded Wasm and sandboxed agent runs. The last two are decided directions with their own order ([ADR 0022][adr22]).

[adr02]: ../../adr/0002-engine-owned-progression-and-operation-ledger.md
[adr04]: ../../adr/0004-retention-erasure-and-gdpr.md
[adr19]: ../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md
[adr20]: ../../adr/0020-two-execution-strategies-goal-task-and-react.md
[adr22]: ../../adr/0022-execution-providers-sandboxes-and-webassembly.md
[adr23]: ../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md
[adr24]: ../../adr/0024-react-on-the-operation-ledger.md
[adr25]: ../../adr/0025-delegated-credentials-for-mcp-servers.md
[adr26]: ../../adr/0026-persistence-of-task-and-effect.md
[adr27]: ../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md
[adr28]: ../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md
[adr29]: ../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md
[adr30]: ../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md
