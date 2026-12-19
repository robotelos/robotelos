# Agent platform: entry point for coding agents

> Status: IMPLEMENTED | 2026-11-25 | Verified: every statement under "What exists" was read in the code at the path it names on 2026-11-25 (nothing was run). Statements under "Target" are decisions; their authority is the document or ADR named beside them.

This folder holds the documents of the agent platform: how an agent is defined, released and run, with two execution strategies.
Read this page first. It tells you which document answers which question, what is built, and how to find your next task.
Words used here (Goal, Task, Run, Operation, Capability, Skill, Tool, Engine, Harness, Execution Provider) are defined in the
glossary of [../README.md](../README.md), section 2. The status classes in the tables are defined in its section 3.

## 1. Reading order

1. [`AGENTS.md`](../../../AGENTS.md) at the repository root: commands, rules, the review workflow.
2. [`docs/PRD.md`](../../PRD.md) section 3: the product invariants. They win over everything in this folder.
3. [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md): **the** target architecture. One document; start with its section 3, "Two strategies, side by side".
4. [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md): what is implemented, with paths.
5. The ADRs your task touches ([`docs/adr/`](../../adr/), table in section 4 below).
6. The plan and the task list of your line of work (section 5 below).
7. [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md): the ledger. Read the rows of your area before you start, and write your proof row when you finish.

Do not start from a `DESIGN-*` note, a study or a session note. They are inputs to the documents above; the table in section 6 says which of them still hold.

For shared principal-scoped concierge definitions and dynamic personalization, see the [proposed plan](../principal-aware-concierge-plan.md) (robotelos/robotelos#640). It reuses the existing engine, identity and release mechanisms; the contract and incompatible changes require ADR review.

## 2. What exists and what is target

| Part | What exists (verified 2026-11-25) | Target | Authority |
|---|---|---|---|
| Strategy field | The agent spec and the release carry `strategy`; the Control API and the release compiler accept `goal_task` and `react` (`runtime/controlplane/agents/agents.go`, `releases/compile.go`). The fleet agent refuses to serve any strategy but `goal_task` (`fleet/agent.go`: "not wired for execution"). | Both strategies run, each from its own pinned release. | ADR 0020 |
| Engine and Operation ledger | `runtime/dataplane/engine`; tables `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`; outcome `UNKNOWN` (`engine/types.go`). | Unchanged; `react` maps onto the same ledger without a new engine table. | ADR 0002, ADR 0024 |
| `goal_task` path | Goal Manager (`runtime/dataplane/internal/goals`, `goalagent`), Task Planner (`runtime/dataplane/planning/taskplanner`), Behavior Tree (`runtime/dataplane/internal/planning/behavior`), interaction and narrator (`runtime/dataplane/interaction`, `narrator`), composed by `runtime/dataplane/compose`. The gateway serves the goal agent by default (`ROBOTELOS_GATEWAY_AGENT=goal`, `runtime/dataplane/gateway/config.go`). | Deterministic planning with typed ports and progressive disclosure, measured before each change. | ADR 0027, [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) |
| Capabilities | Go literals compiled into the engine: `runtime/dataplane/capabilities` (`registry.go`, `platform`, `reservation`, `sandbox`, `agentauthoring`). No capability resource exists in the Control API (no proto under `api/proto/robotelos/controlplane/v1` defines one). | First a list of capability ids in the release (`goal_task` only), later the Capability control-plane resource. | ADR 0019 |
| `react` path | Nothing that runs. The resources it will use exist on the control plane: skills, MCP servers and their tools, and their pins in the release (`skills-slice.md`, `mcp-servers-slice.md` in the parent folder); an MCP client exists (`runtime/internal/mcpclient`). No step executor package exists. | A model loop with Skills and MCP tools on the Operation ledger, run by an in-process step executor. | ADR 0020, 0021, 0024, [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) |
| Execution and sandbox providers | `engine.Provider` (`Invoke`, `Lookup`) and `hosts.ExecutionHost` with the Agent Substrate adapter (`runtime/dataplane/internal/execution/hosts`). `harness/` is a prototype runner with `Start` and `Inspect`. | These two abstractions and no third; WebAssembly through wazero for pure functions, later. | ADR 0022 |
| Release and rollout | Compiled release, schema version 4 (`releases.SchemaVersion`), `releasestore`, service `AgentRollouts`. | The release pins everything a run may use, for either strategy. | ADR 0013, ADR 0018 |
| Visibility and addressing | Not checked for this page; see the `Implemented` line of ADR 0023. | `public` and `internal` agents carried to the data plane; tenant isolation by token. | ADR 0023 |
| Persistence of Task and Effect | No task table and no effect table; a task is a plan step, an effect outcome is recorded with its Operation. | See ADR 0026. | ADR 0026 |
| Measurement | Datasets, baselines and the E2E runner listed in Part A of [`../measurement-design.md`](../measurement-design.md). | One benchmark protocol for small and edge models; counts of calls and tokens come first. | [`../measurement-design.md`](../measurement-design.md), ADR 0028 |

## 3. The two strategies

There are two execution strategies. They are **separate** and are built **side by side** so that they can be compared on the same
tasks (ADR 0020). The full comparison is section 3 of [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md); this table is only the map.

| | `goal_task` | `react` |
|---|---|---|
| What it is | Goal Manager, Task Planner and Behavior Tree over Semantic Capabilities with typed ports | The loop most developers know: a model that calls tools until it answers |
| What the model may use | Capabilities from the capability catalog of the release | Skills and MCP tools pinned in the release |
| What it never sees | MCP tool definitions | Semantic Capabilities and the capability graph |
| State | Built for a compiled-in catalog | Not built |
| Design authority | ADR 0027, [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) | ADR 0021, ADR 0024, [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) |
| Plan and tasks | [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md), [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) | [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md), [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) |

Rules that follow from the separation:

- No shared provider, policy or "binding type" between the two paths. Earlier plan text that shares one is superseded by ADR 0020.
- A capability of `goal_task` may be implemented by an MCP tool through the goal path's own binding. That does not make the tool visible to the planner, and it does not make the capability visible to `react`.
- What both share is below the strategies: the engine, the Operation ledger, the release, approvals, the conversation protocol, observability.
- A change to one strategy must not change the measured behaviour of the other. The comparison runs both on the same scenarios ([`../measurement-design.md`](../measurement-design.md)).

## 4. Decisions

Decisions are numbered ADRs in [`docs/adr/`](../../adr/). [ROBOTELOS-AGENT-ADRS.md](ROBOTELOS-AGENT-ADRS.md) is the index of the older ids `ADR-MA-001` to `ADR-MA-009`; the ids stay because code and an applied migration cite them.

| ADR | Decides |
|---|---|
| 0002 | The engine owns progression; one Operation ledger |
| 0009 | Genkit for model access |
| 0013, 0018 | Compiled release; rollouts and promotions |
| 0019 | Capabilities as control-plane resources and the release capability list (`goal_task` only) |
| 0020 | Two execution strategies, `goal_task` and `react`, separate and comparable |
| 0021 | The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`) |
| 0022 | Execution providers, sandboxes and WebAssembly |
| 0023 | Agent visibility, addressing and tenant isolation |
| 0024 | ReAct on the Operation ledger: mapping, serving connections, secret resolver, leases, trace shape (Accepted; decisions 5 and 9 accepted and 10 added in the fix round of 2026-11-25; not implemented) |
| 0025 | Delegated credentials for MCP servers (Proposed, open) |
| 0026 | Persistence of Task and Effect |
| 0027 | Typed ports, derivation and progressive disclosure |
| 0028 | Measurement and the small-model benchmark protocol |
| 0029 | Delegated identity for engine calls to the Control API; claim-based Control API tokens |
| 0030 | The built-in agent is a platform customer; the engine is the only Goal authority; a revision preserves effects |

Read the `Status` and `Implemented` lines of an ADR before relying on it.

## 5. Plans, task lists and how to pick the next task

The lines of work, their state, their dependencies and their order are in the platform roadmap,
[ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md) (sections 1 and 2). This table only says where the plan and the tasks of each line are.

| # | Line of work | Plan | Task list |
|---|---|---|---|
| R1 | `goal_task` planning: fewer model calls, deterministic derivation | [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md) | [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) |
| R2 | `react` strategy | [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) |
| R3 | Agent directory, visibility, tenant isolation | part of the `react` plan (section 4, D1) | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md): tasks 16a, 17, 18, 19 |
| R4 | Capabilities for `goal_task`: release list, then control-plane resource | stage 1: item PI-2 of the planning roadmap; stage 2: see row R4 of the platform roadmap | stage 1: [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) |
| R5 | Measurement and the comparison of the two strategies | [`../measurement-design.md`](../measurement-design.md) | in that document; counting first: PI-0 of the planning tasks; `react` side: phase I of the `react` tasks |
| R6 | Task and Effect persistence | ADR 0026 | the block "ADR 0026" of the planning tasks (T1 is a closed owner gate) |
| R7 | Built-in assistant on the platform | platform roadmap, section 3 | [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md) |
| R8 | Delegated credentials for MCP servers | none (ADR 0025 is Proposed) | none |
| R9 | Execution providers, sandboxes, WebAssembly, remote harness | none; evidence in [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md) | none; not scheduled |
| R10 | Authoring parity: strategy and visibility through CLI and MCP; declarative resource files (TARGET, 2026-11-26) | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) | MA-PARITY-01 and MA-DECL-01 to 36 in [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md) |
| R11 | Test and eval platform (owned by another session) | [PROPOSAL-EVAL-PLATFORM.md](PROPOSAL-EVAL-PLATFORM.md) | in that document |

Acceptance scenarios: [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md).

Check the review gate first: while the platform roadmap says that the owner's acceptance of the rewritten documents is open,
there is no production work from these stories.

How to pick the next task:

1. Start at "What can start now" in [section 2 of the platform roadmap](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md#2-order-and-dependencies), and read the table "What waits" under it. It is the place that orders the lines of work against each other. For the order inside `goal_task` planning, read sections 2 and 3 of [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md).
2. Take the task list of that line of work. Work top to bottom: the next task is the first open one whose prerequisites are done.
3. Check its **owner gates**. A task that names an unanswered owner question is blocked; do not decide the question yourself. Report it.
4. Check the ledger ([ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md)): if a row says the item is Done with a proof id, the task list is behind; correct the list, do not rebuild.
5. Check that the design of the task is agreed. If the task needs a design choice that no ADR or `TARGET` document makes, write the choice down (what, why, how, what changes) and get the owner's agreement before code.
6. Measurement comes before optimisation: a task that claims fewer calls, fewer tokens or a better pass rate needs its baseline first ([`../measurement-design.md`](../measurement-design.md)).
7. One task, one small vertical slice, one change.

Scenario ids come from three schemes: S1 to S50 (the scenario catalog, `runtime/internal/evalkit/catalog`, defined in section 7 of [`../goal-planner-behavior-plan.md`](../goal-planner-behavior-plan.md)), A to R and X (part 1 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md)) and `DET-…` (part 2 of the same file). Name the scheme when you cite a scenario.

## 6. All documents of this folder

| Document | Class | What it is for |
|---|---|---|
| [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md) | TARGET | The one target architecture |
| [ROBOTELOS-AGENT-PRD.md](ROBOTELOS-AGENT-PRD.md) | TARGET | Requirements of the agent platform |
| [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md) | IMPLEMENTED | Implemented state only |
| [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md) | IMPLEMENTED | The ledger: status rows and the proof table |
| [ROBOTELOS-AGENT-ADRS.md](ROBOTELOS-AGENT-ADRS.md) | HISTORICAL | `ADR-MA-*` ids and the numbered ADR each one became |
| [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) | TARGET | Authoring contract: AgentSpec, manifest, Control API, CLI |
| [MCP-CAPABILITY-INVENTORY.md](MCP-CAPABILITY-INVENTORY.md) | PROPOSED | The 223 MCP tools of the earlier version and what exists for each in Go |
| [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) | TARGET | Planning design of `goal_task` |
| [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md), [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) | PLAN | Order of the planning improvements and their tasks |
| [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md), [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) | PLAN | The `react` strategy: plan and checklist |
| [ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md), [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md) | PLAN | Roadmap and stories of the platform |
| [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md) | TARGET | Acceptance scenarios A to X |
| [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) | TARGET | Task contract and input obligations; steps A to E built |
| [DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) | TARGET | Several goals in one conversation; layer 1 built |
| [DESIGN-ONE-SCENARIO-SUITE.md](DESIGN-ONE-SCENARIO-SUITE.md) | TARGET | One capability set and one scenario suite for text and voice; steps 1 and 2 built |
| [DESIGN-REACTIVE-USER.md](DESIGN-REACTIVE-USER.md) | PROPOSED | A scripted user that reacts, for long conversations; not agreed |
| [PROPOSAL-EVAL-PLATFORM.md](PROPOSAL-EVAL-PLATFORM.md) | see its own status line | Test and eval platform: proposal, owner decisions and build record. Edited by another session; not changed by the consolidation |
| [DESIGN-LANGUAGE-FREE-DAYS.md](DESIGN-LANGUAGE-FREE-DAYS.md) | TARGET | The day of a request without language words in code; the core is built in a changed form |
| [DESIGN-FACT-CHANGE-ENDPOINT.md](DESIGN-FACT-CHANGE-ENDPOINT.md) | PROPOSED | Parked: a trusted fact-change endpoint |
| [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md) | HISTORICAL (record) | The study behind ADR 0022; its accepted decisions are in the ADRs |
| [STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md](STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md) | HISTORICAL (record) | Research note on dialogue robustness and benchmarks |
| [DESIGN-HTP-METHODS.md](DESIGN-HTP-METHODS.md) | HISTORICAL | Superseded by [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) |
| [CLEANUP-MARKED-FOR-DELETION.md](CLEANUP-MARKED-FOR-DELETION.md) | PLAN | Documents and packages marked for deletion, with reasons; D1 to D11 were deleted on 2026-11-27 |
| [consolidation-2026-11-25/](consolidation-2026-11-25/README.md): [A-doc-audit.md](consolidation-2026-11-25/A-doc-audit.md), [B-sdk-and-core-docs.md](consolidation-2026-11-25/B-sdk-and-core-docs.md), [C-research-evidence.md](consolidation-2026-11-25/C-research-evidence.md), [D-deterministic-planning.md](consolidation-2026-11-25/D-deterministic-planning.md), [E-measurement.md](consolidation-2026-11-25/E-measurement.md), [FINAL-REVIEW.md](consolidation-2026-11-25/FINAL-REVIEW.md) | HISTORICAL (record) | Working reports of the consolidation that the ADRs cite; records, not authorities. Research numbers need spot checks |

The class in this table repeats the banner of each document. If they differ, the banner is right and this table is corrected.

## 7. Standing rules

These hold for every task in this area. They add to `AGENTS.md`; they do not replace it.

1. **Test first.** Write the failing test, run it and see it fail, then write the code, then see it pass. Report both runs. A change of behaviour without a test that was red first is not done.
2. **No natural-language text in code, in any language.** Code holds no sentence, word list or phrase that a person reads or that is matched against what a person says. Confirmations, progress and narration are written by a model from recorded facts; only prompts may carry examples (ledger decision of 2026-11-23, row P26; owner decision of 2026-11-25). Fewer model calls may be reached only by means that are not text, for example structured answers. This is a TARGET rule: the code still breaks it in three places (the ordinal word list in `runtime/dataplane/goalagent/bind.go`, the fixed sentences of `Fallback` and `StoppedFallback` in `runtime/dataplane/narrator/narrator.go`, the approval labels in `protocol/server/approvals.go`); their removal is decided ([ADR 0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md), consequences), and nobody extends them.
3. **Tenant isolation.** Every row belongs to an account and is protected by row level security; every read and write runs with the account of the verified token. A new table follows [`db/AGENTS.md`](../../../db/AGENTS.md). An agent of one account is never reachable from another (ADR 0023). A test must show the refusal, not only the success.
4. **Evidence.** A status is Done only with a proof id in the ledger whose command can be rerun. Do not report a check that was not run. A measured number names the model, the prompt version, the dataset and k. An ambiguous external outcome is `UNKNOWN`, never guessed.
5. **Intent before effect.** The Operation is written before anything external happens; identities of dispatch and effect stay stable across retries (`AGENTS.md`, ADR 0002).
6. **The strategies stay separate** (section 3).
7. **Documents follow the code in the same change.** Update the ledger row, the banner of a document that became untrue, and the task list. The rules are in [../README.md](../README.md), sections 3 to 5.
8. **Do not edit what another session owns.** Run `git status` first and keep changes you did not make.
