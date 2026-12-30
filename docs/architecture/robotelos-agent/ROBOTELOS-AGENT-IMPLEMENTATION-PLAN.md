# Robotelos-agent implementation plan: roadmap index

> Status: PLAN | 2026-11-25 | Executed in part. Every "built" and "not built" below was checked against the code or the proof ledger on 2026-11-25 (read, not run); the place is named in the row.

This file is the roadmap of the robotelos-agent work: which lines of work exist, in which order they depend on each other, how far each is, and where its plan and its task list are. It holds **no task list and no design**. Tasks are in the task lists it links; designs are in the target architecture and the ADRs; proofs are in the ledger.

| You need | Read |
|---|---|
| The target architecture | [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md), [ROBOTELOS-AGENT-PRD.md](ROBOTELOS-AGENT-PRD.md) |
| What the code does today | [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md) |
| What was proven, with the command | [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md) (the ledger) |
| The decisions | `docs/adr/`; index in [ROBOTELOS-AGENT-ADRS.md](ROBOTELOS-AGENT-ADRS.md) |
| Words and status classes | [`../README.md`](../README.md) |

Notation: `ri/` stands for `runtime/internal/`. Ledger ids (P03, I14, E15) are rows of the ledger's proof table.

## 1. Lines of work

Two execution strategies are built side by side and must stay comparable ([ADR 0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md)): `goal_task` (Goal Manager, Task Planner, Behavior Tree, semantic capabilities) and `react` (Skills and MCP tools only). They share the engine, the measurement and, for MCP, the connection layer (owner decision O14), not a provider registration, a catalog or a policy check.

| # | Line of work | State on 2026-11-25 (verified where) | Plan | Tasks | Decision |
|---|---|---|---|---|---|
| R1 | **`goal_task` planning: fewer model calls, deterministic derivation** | The strategy runs (ledger sections 2, 4b; rows E18, E19 for typed ports and progressive disclosure). No improvement of this roadmap is built; tokens are counted per model call since 2026-12-13 (#464), not stored per Operation or run | [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md); design [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) | [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) | [ADR 0027](../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md) |
| R2 | **`react` strategy** | Not built. None of `ri/steps`, `ri/react`, `ri/toolschema`, `ri/mcpconn`, `ri/mcptools`, `ri/reactagent` exists; `react` is refused at admission (`fleet/agent.go:371, 420`; `ri/dataplane/split/router.go:122`; `ri/dataplane/configprovider/provider.go:84, 94`, `turn.go:41`). Built parts: the strategy enum in the Control API and the release (ledger P03, P05, I01) and one model step that returns tool requests (`(*Models).RequestTools`, `ri/models/tools.go:65`; no production caller) | [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) (phases A to I, slices 1 to 40, with 12a, 12b, 16a, 34a, 34b) | ADR 0020, [0021](../../adr/0021-in-process-step-executor-and-the-harness-message-set.md), [0024](../../adr/0024-react-on-the-operation-ledger.md) |
| R3 | **Agent directory, visibility, tenant isolation** | Not built. `agents.visibility` is a column nothing reads (`db/control/migrations/20261117100001_control_plane_resources.sql:229`; no Go or proto use); the gateway serves a fixed agent (`ri/gateway/agents.go`). Built: `AllowedPrincipal` for personal agents (`fleet/types.go:87-89`) | part of the ReAct plan (section 4, D1) | ReAct tasks 16a, 17, 18, 19 | [ADR 0023](../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md) |
| R4 | **Capabilities for `goal_task`: release list, then control-plane resource** | Not built. The catalog is Go code (`ri/capabilities/registry.go`; 28 platform capabilities in `ri/capabilities/platform/catalog.go`, ledger E15, E16); the release has no capability list (`ri/controlplane/releases/compile.go`); the authoring capability is offered per deployment, not per release (ledger section 2) | stage 1 (list of ids): item PI-2 of the planning roadmap; stage 2 (resource, first type `mcp`): next after stage 1 (O14) | stage 1: planning tasks 14, 15, 15a to 15d; stage 2: tasks S2-1 to S2-7 of the planning task list | [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) |
| R5 | **Measurement and the comparison of the two strategies** | The load tool of the delivery path is built up to its slice M3 (`protocol/loadtest`; the banner of the measurement design). Nothing of the metric catalog for model dependence is built (the token instrument `gen_ai.client.token.usage` exists since 2026-12-13, #464). `react` cannot be measured before R2 runs | [`../measurement-design.md`](../measurement-design.md) | in that document; counting first is PI-0 (planning tasks 1 to 6); the ReAct side is phase I of the ReAct task list | [ADR 0028](../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md) |
| R6 | **Task and Effect persistence** | Decided: no tables of their own; gaps closed on the existing tables. Not built | ADR 0026 | the block "ADR 0026" of the planning task list | [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md) |
| R7 | **Built-in assistant on the platform (the migration of the earlier version assistant)** | In part. Scenario B (create a draft, ask for the model, same Goal across the question) passes in the deterministic lane (ledger I14, E14; `ri/controlplane/e2e/authoring_scenario_test.go`); 21 reads and 7 writes of the platform are capabilities (E15, E16), one write with approval is proven (E17). Open: the other scenarios of the catalog (ledger section 3), a real model on Scenario B. **Note (2026-11-27):** the assistant starts as a `react` agent, after R2 ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md); MA-ASSIST-01 to 06; MA-ASSIST-01 is built (files and import test), the others are not). The state described before this note is the `goal_task` work, base of a later iteration | section 3 below (the milestone list of 2026-11-21 with today's state) | [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md); scenarios in [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md) | [ADR 0030](../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md), [0029](../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md) |
| R8 | **Delegated credentials for MCP servers** | Not built; round one fails closed (ReAct slice 31) | none | none | [ADR 0025](../../adr/0025-delegated-credentials-for-mcp-servers.md) (Proposed, open) |
| R9 | **Execution providers, sandboxes, WebAssembly, remote harness** | Not scheduled. Substrate host and a conformance-only Wasm host exist (`ri/execution/hosts/substrate`, `harness/wasmhost`); the harness contract is unary (`api/proto/robotelos/harness/v1/harness.proto`) | none; evidence in [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md) (a study, section 8.1 for its phases) | none | [ADR 0022](../../adr/0022-execution-providers-sandboxes-and-webassembly.md), ADR 0021 |
| R10 | **Authoring parity: strategy and visibility through CLI and MCP; declarative resource files (added 2026-11-26)** | Not built for the strategy: the CLI manifest and the MCP agent tool have no `strategy` key (`runtime/cmd/robotelos/platformcmds.go`, `ri/mcpapi/agents.go`; ledger section 2 "Open: only the proto and API carry it"). Visibility comes with ReAct task 16a. Declarative files (`apply` kinds for model, prompt, skill, MCP server and binding; `diff`, `delete`, `init`), immutable names with free titles, where-used, refusal of archived references, clone, version purge (ADR 0031) and connection rollout (ADR 0032, design open), the same on CLI, MCP and web UI: not built, TARGET in section 5.5 of the contract; the review gate applies | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) | MA-PARITY-01 and MA-DECL-01 to 36 in [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md) | ADR 0020, [0018](../../adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md) (amendment of 2026-11-26), [0031](../../adr/0031-version-retention-and-purge.md), [0032](../../adr/0032-connection-rollout-and-versioned-credentials.md) |
| R11 | **Test and eval platform** (owned by another session) | In progress there; not tracked here | [PROPOSAL-EVAL-PLATFORM.md](PROPOSAL-EVAL-PLATFORM.md) | in that document | in that document |

## 2. Order and dependencies

What can start now, in parallel, without waiting for anything in this table:

1. **Count first** (R5, PI-0): tokens and model calls, the call-budget gate. It precedes every change that claims to need fewer model calls ([ADR 0028](../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md) decision 3). No model host needed.
2. **ReAct phase A** (R2): slices 1, 2, 3, then 4. Also the independent slices 11, 13 and 26.
3. **Visibility** (R3): ReAct task 16a. It changes who can reach existing agents (rule O3), so its migration test comes before anything is rolled out.
4. **Strategy parity on CLI and MCP** (R10).
5. **Removing the natural-language text from code** (planning tasks 27 to 29).

What waits:

| Work | Waits for |
|---|---|
| ReAct slices 21, 25, 34b | owner gates OI7, OI8 (only if spike SP3 fails), ADR24-OP4 (ReAct task list, "Owner gates") |
| The Robotelos Assistant as a `react` agent (MA-ASSIST-02) | R2 with skills, approvals and all admission gates; a decision on tool calls with the person's authority (ADR 0025, ADR 0029) |
| The comparison of the two strategies (suite COMP of the measurement design; ReAct slice 38) | R2 through slice 19, PI-0, and ADR 0019 stage 2 (tasks S2-1 to S2-6) |
| Structured approval answers on the goal path (PI-6) | ReAct slices 20 to 23 |
| Release capability list, data-plane and authoring side (R4 stage 1) | ADR 0019 open point 1 (the release format) |
| `Capability` as a resource (R4 stage 2) | stage 1, the connection layer (ReAct slices 2, 10, 13, 14) and ADR 0019 open point 4 |
| Any Wasm provider (R9) | R4 stage 2 and the benchmarks B0 to B3 (ADR 0022 decision 9) |
| Remote harness, `agent.run`, Substrate behind it (R9) | the step executor of R2 (ADR 0021) and a lease heartbeat |
| Broker for `forwardUserToken` servers (R8) | ADR 0025 leaving Proposed |

A ReAct run and a goal run never wait for each other's features: under ADR 0020 neither strategy reads the other's vocabulary. The cross-dependencies are the shared engine (every change to `Engine.step` and `approvals.go` must keep the goal scenarios green), the shared measurement, and the MCP connection layer that stage 2 reuses.

## 3. Historical: the milestone list of 2026-11-21, with its state today

**Status when written (2026-11-21): "proposed. This plan sequences the migration from verified existing entry points. It is not authorization to begin production work before the architecture, API, scenario and task documents receive staged review."** That review gate was never closed on paper while work went on (the ledger says so in its section 1). DECIDED-BY-DEFAULT in the consolidation of 2026-11-25: the gate is closed when the owner accepts the rewritten `ROBOTELOS-AGENT-ARCHITECTURE.md`, `ROBOTELOS-AGENT-PRD.md` and `ROBOTELOS-AGENT-SDK-DESIGN.md`.

**Review gate: open: no production work from these stories.** Owner's acceptance date: (not entered).

The table is the original one with a state column added. The phases are no longer the order of work (section 2 is); they are kept because other documents and the ledger cite them, and for the reasoning.

| Phase (2026-11-21) | Working capability as planned | Scenarios | State on 2026-11-25 |
|---|---|---|---|
| 0. Staged planning review | Review the scenario catalog, API/effect contract, release model, task dependencies and risk register | all | **Not held as planned.** Replaced by the consolidation of 2026-11-25 (see above) |
| 1. Acceptance harness extension | JSON fields for durable barriers, resource/API checks and pins; helpers in `evals`/`e2e` | existing; A/B skeleton | **In part.** Built: required branches and the `obligation_open` criterion (`ri/evals/spec.go`; ledger P07), draft read-back for name and model-version pin (P07, fake API). Not a criterion of the runner: the recorded operation and receipt (asserted in a Go test through SQL, I14). The runner has since moved on under the eval platform (ledger E11a to E19a, E19b to E19d) |
| 2. Built-in assistant create-draft slice | Interpreter, Goal Manager, Task Planner, Behavior Tree, capability execution through a real Control API command; ask for the model, wait, resume, create the draft once | B, C (input variant) | **Built in the deterministic lane** (I14: five tests over the real stack; E14: the same Goal across question and answer). Not run with a real model. **Note (2026-11-27):** this belongs to the later `goal_task` version of the assistant (ADR 0033) |
| 3. Read/query and release-scoped capability resolution | Capabilities of the assistant against an immutable release; "the versioned PostgreSQL semantic graph" | A, X setup | **In part, and the target changed.** Built: platform reads as capabilities (E15). Not built: release scope (R4). The "semantic graph in PostgreSQL" was never specified and is withdrawn: the target is ADR 0019 (a list of capability ids in the release, later a `Capability` resource). Scenario A (a status question without a Goal) is open (ledger section 3) |
| 4. Shared effect authority and concurrency | Agent-authoring writes through shared effect contracts with stable identity, receipt, authorization, reconciliation | B, D, H, I, J, M | **In part.** Built: the atomic create receipt (I01; `db/control/migrations/20261122101500_agent_create_command_receipts.sql`), the idempotent `agent.create_draft` provider with `UNKNOWN` on a lost response (P08, I02), a platform write that waits for approval (E16, E17). Scenarios D, H, I, J, M are open |
| 5. Agent release lifecycle and ReAct customer reference | Release-owned model, skill and tool configuration for a ReAct example; "a bounded comparison against Google ADK" | X, A | **Not built**, and two statements are withdrawn (below). The plan is R2 |
| 6. Revision, conflict and multiple work | Plan revision and goal routing where scenarios require | E, F, G, H | **In part, at engine level.** Built: replanning and fact changes (`ri/scenarios/replan_test.go`), suspend and resume, several goals in one conversation (ledger E20 to E24, live 3 of 3 on four specs). The assistant scenarios E to H are open |
| 7. A2UI, approval and multi-client continuation | Typed obligations through A2UI, versioned actions through public commands | D, L, M, P, Q | **In part.** Built: approvals as obligation plus surface in the protocol server (`protocol/server/approvals.go`) and engine approvals per run (E21). The scenarios are open |
| 8. Recovery and delegation | Recovery and delegation contract, pinned child responsibility | I, J, N, O | **In part.** Built: delegated identity for engine calls to the Control API (ADR 0029; ledger P10 to P14, I04, I09). Specialist delegation and the scenarios are open |
| 9. Real provider and voice evaluation | Deterministic suite plus real Azure/Ollama lane and local speech lane | selected A to R, X | **In part.** Measured with local models (qwen3:8b; gemma4:12b and qwen3.8:27b for some) over text and real speech (ledger rows L01 to L09, E02 to E06, E24, E25, and the corrected row of ledger section 4). Never run: Azure; Scenario B with a real model |

**Statements of the plan of 2026-11-21 that no longer hold** (kept here so that a reader of an older copy can see what changed):

| Statement | What replaced it |
|---|---|
| Phase 5: "Run a bounded comparison against Google ADK on matched tasks"; risk list: "ADK is a comparison" | Withdrawn. The owner's answer of 2026-11-25: the engine owns the loop; no ADK, no Genkit loop (ADR 0021). What is compared now is `react` against `goal_task` (ADR 0020, ADR 0028) |
| Phase 5: "**The ReAct runtime adds no data-plane table (decision of 2026-11-22)**: it records its turns, tool dispatch intent and results in the deployed data-plane tables (`robotelos_executions`, `robotelos_dispatch_outbox`, `robotelos_engine_operations`, `robotelos_pending_approvals`, `robotelos_agent_turns`, `robotelos_conversation_events`)" | Replaced by the answers of 2026-11-25 (DECIDED-BY-DEFAULT that they replace the decision of 2026-11-22; ADR 0024). The rule is: **no new engine table**; the ReAct run uses the Operation ledger (`robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`). One table **is** added, in the release store of the data chain: `serving_connections` (ReAct slice 13). `robotelos_executions` and `robotelos_dispatch_outbox` are the legacy scaffold and are not used |
| Phase 3: "the versioned PostgreSQL semantic graph" | ADR 0019 |
| Worktree progress: "Explicit `react` ... admission refuses it until the runtime has a ReAct execution path" | Still true today (R2). The rule that outlives it is ADR 0020 decision 6: a strategy the data plane cannot run is refused at admission with a named reason |
| Worktree progress: "CLI/MCP parity remain pending" | Still true (R10) |
| "Review gate: before phase 1 implementation, reviewers should check ..." | See the note on the gate above |

**Kept from the plan of 2026-11-21 because they still bind the work:**

- Keep the existing `evals.Spec` corpus and the one runner; extend optional fields in place; use durable barriers (receipt, revision, operation, effect, API state), not fixed message counts, to decide completion.
- Model fixtures stop at the model boundary. PostgreSQL, the public Control API, the built-in Goal Manager, Task Planner and Behavior Tree, the protocol and the effect authority stay real in the deterministic lane.
- One vertical slice at a time, failing test first, observed evidence, the ledger updated in the same change.
- Effect authority stays shared by built-in and customer agents; no assistant-only path and no direct repository write by the agent.
- Real-model and voice runs are evaluation lanes, not substitutes for deterministic gates; media recovery and durable recovery are separate claims with separate evidence.

**Verification notes recorded on 2026-11-21 (evidence, not rerun since):** focused tests passed for `ri/controlplane/agents`, `ri/controlplane/releases`, `ri/dataplane/configprovider`, the strategy cases of `ri/controlplane/platformapi`, `ri/gateway` migration-version coverage, `ri/models`, `ri/evals` and `ri/e2e`; after the release format was simplified, `go test ./runtime/controlplane/releases ./runtime/dataplane/...` passed; `go test ./fleet` failed in its file-cache test on Windows with `Access is denied` (the ledger's "Known failures" records that it passed later). The overall repository gate had not passed then; the ledger records later runs.

## 4. Keeping this file current

- A line of work changes its state here in the change that changes it in the ledger; the row names the proof.
- A new line of work gets a row, a plan and a task list; it does not get tasks in this file.
- When the owner accepts the rewritten architecture, PRD and authoring contract, the coordinator enters the acceptance date in section 3. Until then the gate is open.
