# Robotelos Agent platform: current state

> Status: IMPLEMENTED | 2026-11-25 | Verified: every row of sections 2, 3 and 5 was read in the code or the migrations of branch `feat/goal-agent-unified` at commit `e286e104`, at the path the row names. Nothing was executed: "built" means the code exists, not that its tests passed on that day. Proofs with commands and results are the ledger rows named.

## 1. What this document is

It lists what is built of the agent platform, by component, with the path where it can be read, and the known gaps against the target. It holds no plan and no design.

- The target is [ROBOTELOS-AGENT-ARCHITECTURE.md](ROBOTELOS-AGENT-ARCHITECTURE.md).
- The status authority with proofs, commands and measured numbers is the ledger, [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md). Where this summary and the ledger differ, the ledger and the code win.
- The worktree held uncommitted changes of other sessions when this was written (`runtime/dataplane/goalagent/agent.go` and three scenario tests); they are not described here.

Two statements of the earlier version of this document were wrong and are withdrawn: there is **no ReAct runtime**, and there is **no capability resource, capability API or capability graph in PostgreSQL** (sections 3 and 4).

## 2. Built

### 2.1 Engine and the `goal_task` strategy

| Component | What is built | Where |
|---|---|---|
| Engine core | Claim with a fence epoch and a lease (75 s default, set at the claim only); decisions that commit only on unchanged epoch, progress version and fact sequence; Operations committed `AUTHORIZED` before dispatch; a re-claimed `DISPATCHING` Operation becomes `UNKNOWN` and is resolved by provider evidence | `runtime/dataplane/engine` (`types.go`, `engine.go`); [ADR 0002](../../adr/0002-engine-owned-progression-and-operation-ledger.md) |
| Durable state | Runs, Operations (kinds `model` and `capability`; states `AUTHORIZED`, `DISPATCHING`, `SUCCEEDED`, `FAILED`, `UNKNOWN`), waits, commands, plan revisions, goals, goal events, facts | `db/migrations/20261113130000_goals_and_engine.sql`, `20261118120000_engine_waits.sql`, `20261118130000_engine_commands.sql`, `20261119120000_engine_replan.sql`, `20261125100000_waits_per_run.sql` |
| Provider seam | `engine.Provider` (`Invoke`, `Lookup`), the typed `engine.OutcomeProvider` (`APPLIED`, `NOT_APPLIED`, `UNKNOWN`), `ErrRefused` for a refusal before any effect; providers registered in a map by capability id | `runtime/dataplane/engine/types.go`, `provider_outcome.go` |
| Goal Manager | Goal state, criteria evaluated three-valued, lifecycle with suspend and abandon; a Goal is created from an admitted plan and is one to one with a run; at most five open runs per conversation (`MaxOpenGoals`); a follow-up is matched to an open goal by code or by a model chooser | `runtime/dataplane/internal/goals`, `runtime/dataplane/engine/{planning,suspend,abandon,submit}.go`, `runtime/dataplane/goalagent`; [DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) layer 1 *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decisions 1 and 6): a goal belongs to its owner, not to a conversation, and the limit of five goes. Until built, the code still has both.* |
| Paused work | A run that stopped by itself (refusal, unknown outcome, failed report) is `PAUSED` and takes one wish only: the stop of the person who started it (robotelos/robotelos#291). A change, a fact change, a wait or a go-on records nothing for it; the interpreter sees it as `<open_work status="PAUSED">`. The engine claims a paused run only for a pending `ABANDON` (never after one was applied, and after a pause when a try failed), abandons the goal, keeps an `UNKNOWN` Operation `UNKNOWN`, reports once (the report lists it as `uncertain`) and ends the run `CANCELLED`. A paused run whose goal is `ACHIEVED` is not open work. The exception is a run paused revisable (#293 part B-ii). The starter's change of the plan resumes it, the interpreter sees it as plain `<open_work>`, and it is an AMEND candidate. Nothing else resumes, retries or revises paused work. Where a stop finds that a booking which was being sent went through, and a capability that ends it is served, the person is asked whether to cancel it, and it is cancelled only after their yes (robotelos/robotelos#1007, `engine/leftover.go`; only the test catalog can cancel, robotelos/robotelos#300). | `runtime/dataplane/engine/{workitems,abandon,engine}.go`, `runtime/dataplane/goalagent/agent.go`, `runtime/internal/suites/scenarios/abandon_paused_test.go` |
| Task Planner | Schema-enforced semantic proposal; validation of structure, dates, slots and grounding of values in the request; compile to a plan with a digest; at most 3 planned steps (`MaxPlanSteps`) and 16 compiled steps (`MaxSteps`); repair by up to two more model calls; revision of a running plan | `runtime/dataplane/planning/taskplanner`, `runtime/dataplane/engine/{planning,replan}.go` |
| Typed ports and derivation (H1 to H3) | `PortType` on inputs and outputs; `ExpandAnswer` adds the producing step, the dependency and the binding; the engine resolves a binding at dispatch and records the resolved input; a precondition nothing produces becomes a question or a capability gap | `taskplanner/{plan,derive}.go`, `runtime/dataplane/engine/bindings.go`; ledger row E18 |
| Progressive disclosure (H4) | Above 20 offered capabilities (`SelectionThreshold`) the model chooses at most 6 (`MaxSelection`) from a one-line index; the planning call holds the contracts of the choice and of what its typed inputs need | `taskplanner/select.go`; ledger row E19 |
| Behavior Tree | Node kinds `SEQUENCE`, `FALLBACK`, `AWAIT`, `AWAIT_INPUT`, `CAPABILITY`, `OBSERVE`; lowered from the plan on every step (lowering version 1); reads Operation outcomes only; one intent at a time | `runtime/dataplane/internal/planning/behavior/behavior.go` |
| Missing values and approvals | Input obligations and answers; approval waits bound to a fingerprint with a 30 minute default expiry; the need for approval is the capability owner's flag | `runtime/dataplane/engine/{openinputs,obligation,answers,approvals,waits}.go`; [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) steps A to E |
| Work over time (epic robotelos/robotelos#592, read on 2026-12-22) | Standing goals by period, calendar or event, with pause, resume and end in words; watches; signed observations; successors of undone effects; allowances (the engine side only: nothing outside tests writes one); handoffs (no product capability declares one). Owners per part: section 3.2 of the architecture document | `runtime/dataplane/internal/goals/standing.go`, `runtime/dataplane/engine/{standing,standingslot,standingevent,standingmanage,observe,observation,inbox,effects,allowance,handoff}.go`; [ADR 0052](../../adr/0052-unattended-work-observations-standing-goals-and-successors.md) |
| Widgets | A capability's result as a list or a table beside the report, with buttons that run as goals | `runtime/dataplane/widgets`, `runtime/dataplane/engine/{widgets,press}.go`; [ADR 0054](../../adr/0054-widgets-generated-from-capability-results.md) |
| Notifications | Read state per person, delivery rules, suppression of what was read or is no longer asked; only a simulated channel | `runtime/dataplane/notify`; [ADR 0053](../../adr/0053-read-state-and-stale-notifications.md) |
| Turn handling | Routing, interpretation with one correction attempt, decision by code, narration from recorded facts with a check of assertions | `runtime/dataplane/interaction`, `runtime/dataplane/goalagent`, `runtime/dataplane/narrator` |
| Model access | Genkit behind an adapter; roles interpreter, chooser, narrator and planner (kinds select and plan); providers Ollama and Azure; one provider and one key per process | `runtime/dataplane/models` |

### 2.2 Capabilities and providers

| Component | What is built | Where |
|---|---|---|
| Capability contract | `taskplanner.CapabilityDef`: id, version, description, input schema, outputs, outcome, kind, `RetrySafe`, `Approval`, `Serves`, typed ports, declared in the groups `Input`, `Result`, `Rules`, `Effect` and `Repetition` | `runtime/dataplane/planning/taskplanner/plan.go` |
| Catalog | Go literals compiled into the engine: `reminder.create`, `restaurant.reserve`, `taxi.book`, `schedule.list`, `schedule.pause`, `schedule.resume`, `schedule.end`, and the reads `web.search`, `offers.compare` (robotelos/robotelos#779) and `restaurant.search` (robotelos/robotelos#781) when a source is configured; test capabilities behind a flag. A capability without a provider is left out. One catalog per engine process. | `runtime/dataplane/capabilities/registry.go`, `runtime/dataplane/engine_role.go` (`catalogAndProviders`) |
| Platform capabilities | 21 reads and 7 fenced writes of the Control API as capabilities, and `agent.create_draft`, offered when the engine has a Control API address and a delegation key; they act for the person of the run | `runtime/dataplane/capabilities/platform`, `runtime/dataplane/capabilities/agentauthoring`; ledger rows E15 to E17 |
| Native provider | Reminders in the engine's database | `runtime/dataplane/capabilities/reminders.go` |
| Remote HTTP provider with receipts | Honours the idempotency key and answers a lookup; used for the restaurant and taxi capabilities | `runtime/dataplane/capabilities/reservation` |
| Development sandbox world | A local restaurant and taxi service whose bookings can be read back as effects; for development and tests only | `runtime/dataplane/capabilities/sandbox` |
| Policy | The seam `taskplanner.Policy`; the engine role uses a policy that allows every account every capability | `engine_role.go` (`allowAll`) |

### 2.3 Control Plane

| Component | What is built | Where |
|---|---|---|
| Control API | Services `Accounts`, `Agents`, `Deployments`, `AgentRollouts`, `Promotions`, `Fleets`, `AccountFleets`, `FleetEvents`, `Models`, `Prompts`, `Skills`, `McpServers`, `Channels`, `Personas`, `MockUsers`, `VoiceCatalog`, `Permissions`, `Audit`, `PlatformAdmin` | `api/proto/robotelos/controlplane/v1/*.proto`, `runtime/internal/controlplane/*` |
| Agents and versions | Agent record with a working draft, immutable versions, pins of model, prompt, personality, skills, MCP servers with tool names, and sub-agent versions | `runtime/controlplane/agents`; [`agents-slice.md`](../agents-slice.md) |
| Strategy field | `AgentStrategy` (`goal_task`, `react`) in the proto and the service; an omitted value is stored as `goal_task`; a database check | `platform.proto`; `agents.go`; `db/control/migrations/20261121123000_agent_execution_strategy.sql` |
| Create receipt | `CreateAgent` with an optional command id: atomic receipt, replay after re-authorization, conflict on a changed payload | `runtime/controlplane/agents`; ledger row I01 |
| Release compiler | Pure and content-addressed, schema 4: `agent`, `model`, `instructions`, `skills`, `tools`, `subAgents`, `settings` with the pinned strategy | `runtime/controlplane/releases/compile.go` |
| Rollouts and promotions | `AgentRollout` per agent and environment with rollout strategies `immediate`, `canary`, `blueGreen`; promotions on gated environments; evaluations | `runtime/controlplane/deploy runtime/controlplane/internal/reconcile`; [ADR 0018](../../adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md) |
| MCP servers and bindings | Versioned server contract with tool catalog; versioned binding per environment with address and secret reference; the rollout pins the binding version | `runtime/controlplane/internal/mcpservers`; [`mcp-servers-slice.md`](../mcp-servers-slice.md) |
| Skills | Versioned instruction text; a version may allow tools | `api/proto/robotelos/controlplane/v1/skills.proto`; [`skills-slice.md`](../skills-slice.md) |
| Delegation | Short-lived signed assertion with which the engine acts for a person at the Control API; method allow-list; current membership evaluated by the Control API | `runtime/internal/domain/delegation`; [ADR 0029][adr29] |
| CLI | `robotelos apply -f` for kinds `Agent`, `AgentRelease`, `AgentRollout`, `Evaluation`, `Environment`; verb commands for the other resources | `cmd/robotelos` |
| MCP adapter | An authenticated MCP server over selected Control API services, forwarding the caller's bearer token | `mcpserver/mcpapi`, `cmd/robotelos-mcp-server`; [`mcp-clients.md`](../mcp-clients.md) |
| MCP client | One session per call, connect and call limits, egress policy; used by the Control Plane and by the `react` tool provider. A `react` tool call carries a stable idempotency key in `_meta["io.robotelos/idempotency-key"]` (SHA-256 of the account and the ledger key, the same on every attempt); no server honours it yet, so it proves nothing about a server's effect (issue #296) | `runtime/internal/mcpclient`, `runtime/dataplane/mcptools` |

### 2.4 Fleet sync and data plane

| Component | What is built | Where |
|---|---|---|
| Fleet sync | Desired state per fleet with items (release, optional candidate with share and match, connections, `AllowedPrincipal`) and pools; digest verification | `fleet/`, `fleetlink/`, `runtime/controlplane/fleetsync`; [ADR 0015](../../adr/0015-fleet-sync-watch-manifest-and-observation-streams.md) |
| Fleet agent | Applies a snapshot and writes the release store | `cmd/robotelos-fleet-agent`, `releasestore/` |
| Release store | `compiled_releases`, `serving_releases`, `conversation_releases` in the data database | `db/data/migrations` (seven files) |
| Runtime pools | `AgentRuntimePool` custom resource and the pool in the desired state | `operator/api/v1alpha1/types.go`, `fleet/types.go`; [ADR 0014](../../adr/0014-shared-runtime-pools-no-workload-per-agent.md) |
| Data-plane roles | One binary with roles `gateway`, `engine` and the legacy `dispatch` (the default when no role is named) | `runtime/dataplane/roles.go` |
| Gateway | Serves the conversation protocol; one agent chosen by `ROBOTELOS_GATEWAY_AGENT`: the goal agent under the id `concierge`, or a mock | `runtime/dataplane/gateway` (`agents.go`, `config.go`), `protocol/server` |
| Refusal of `react` | A release that pins `react` is refused and reported `Blocked`. Since #470 slice 1 the router and the provider admit a clean one when built with `WithReact` (off by default; not set by `engine_role` or the gateway yet; the fleet gate stays closed) | `fleet/agent.go`, `runtime/dataplane/internal/split/router.go`, `runtime/dataplane/internal/configprovider/{provider,turn}.go` |

### 2.5 Hosts, harness, observation, tests

| Component | What is built | Where |
|---|---|---|
| Sandbox host contract | `hosts.ExecutionHost` (`Ensure`, `Resume`, `Suspend`, `Inspect`, `Endpoint`) with a Substrate adapter. Production callers are the legacy dispatch paths. `Suspend` has no production caller. | `runtime/dataplane/internal/execution/hosts`, `runtime/dataplane/internal/dispatch.go`, `runtime/dataplane/internal/dispatch` |
| Harness contract | Unary `Start` and `Inspect`; a prototype runtime; a conformance suite; a wazero host used by the conformance tests only | `api/proto/robotelos/harness/v1/harness.proto`, `harness/` |
| Telemetry | OpenTelemetry API in core packages with a closed list of metric attribute keys; spans per claim and per Operation; metrics for runs, Operations, waits, replans, model calls and duration | `runtime/internal/obs`, `otelsetup/`, `runtime/dataplane/engine/telemetry.go`, `runtime/dataplane/models/telemetry.go`; [`observability.md`](../observability.md) |
| Deterministic acceptance | Scenario and end-to-end suites with a scripted model on real PostgreSQL | `runtime/internal/suites/scenarios`, `evalkit/e2e` |
| Live lane and evaluation | Component evaluations with datasets and baselines for qwen3:8b; live end-to-end runs | `evalkit`, `evalkit/evals`; ledger rows E07, E12, E19, E23, E24, L02 to L09 |

- **A set of alternatives goes on only after a refusal with evidence** (issue #46, 2026-12-10): the provider's `NOT_APPLIED` or the person's no. A plain `FAILED`, an `UNKNOWN`, a lapsed approval and a result reported done that cannot be read do not hand over; the last stops the run as uncertain and the stop report lists it under `uncertain`. Evidence kept in `robotelos_engine_operations.outcome_code` (migration `20261210120000`). See `design-planner-fallback-ordering.md` section 4.
- **A revision that only repeats a refused step is rejected by code** (issue #293 part A, 2026-12-10): the steps refused with `NOT_APPLIED` are frozen as `refused` into the first planning call of a revision (not rendered into the prompt); a revision whose added unbound action steps all repeat one is repaired with `REPEATS_REFUSAL`, after the `DROPPED_OUTCOME` check; if the planner repeats it, the change is refused, nothing is sent and the person is told. Planning keys of a revision are `mr<rev>/<commandID>/<n>`, so a change after a rejected one is planned afresh. Each rejected change costs up to 3 planner calls. Real-model repair is unproven until part B (planner.md does not explain the check). A run paused revisable is revised by the starter's change (part B-ii).
- **A paused run is marked revisable or for an operator** (issue #293 part B-i, 2026-12-10): `robotelos_engine_runs.revisable` (migration `20261210162301`, CHECK: only on `PAUSED`) is true only after a business stop (a refusal with `NOT_APPLIED` evidence, or criteria unmet, new reason `UNMET`, narrator.md version 18 and a fixed fallback sentence) that was reported and leaves no effect in doubt; every other pause writes false. Counter `robotelos.engine.pauses` by `robotelos.pause.class` (revisable, operator). Part B-ii (2026-12-10): the starter's change resumes a revisable run. The claim takes it for a pending REPLAN, a pending ABANDON comes first, and a pending FACT_CHANGED is dismissed in silence. A change refused by code pauses the run revisable again, and no second stop report is sent while the revision has not advanced. A planner-model failure after the resume is expected to go to an operator (`r/stop/internal`; read from the code, not covered by a test). "Try again" on revisable work, shown as plain open work, finds no resume candidate in the goal agent (untested); no scenario resumes a `stopUnmet` run. A run with an open INPUT or APPROVAL wait is not revisable.
- **A search that finds nothing did not reach the goal** (issue robotelos/robotelos#1053, `engine/nothingfound.go`): `web.search`, `offers.compare` and `restaurant.search` promise at least one hit (outcome operator `at_least`). Without one the run stops as `NOTHING_FOUND`, revisable; the report carries the outputs, so the person hears why nothing fits, and what they change next goes on with the same goal: the empty search is planned again with everything said and answered so far. Such a run takes no room among the open work and is over once the person asked for something else. A round of a standing goal and a watch still end by having looked, and a list or a calendar that is empty is still an answer.
- **Private entries of a result are hidden by the engine** (issue robotelos/robotelos#993, `engine/private.go`): a capability declares which lists can hold an entry that is told only to the person themselves, and the member that marks one (`taskplanner.Private`). The provider returns every entry. Where others read along, in a round of a schedule, or when nobody knows who reads, the engine takes the marked ones out before it records the result, and counts them. `documents.dates` and `schedule.list` declare it.
- **A question stays open as long as its answer is of use** (issue robotelos/robotelos#1052, `engine/asklife.go`): the question about a missing value and the question for a yes stay open until the time the step is about (`Lasting.Until`), or until the next round of a schedule, at most 24 hours (`MaxQuestionLife`), or the limit that the agent sets (issue robotelos/robotelos#1067: `runtimeBehavior.questions.maxOpenSeconds` of the agent version, 60 to 2592000, read from the release as `engine.Agent.QuestionLimit`; the engine role is assembled without an admitter, section 3, so until that is wired every goal has the default). Where neither is known, and for a question asked before there is a plan, 30 minutes stay. A lifetime configured for the installation (`ROBOTELOS_ENGINE_INPUT_TTL`) replaces the rule for missing values, within the limit of the agent. A question that stays open for three hours or more is asked once more one hour before it lapses.
- **The search for the next run does not slow down with runs that ended** (issue robotelos/robotelos#1057, `engine/engine.go` claim, migration `20270119100000`): it looks only at running runs and at those with a command that is not decided on, both from an index that holds nothing else. When a run is due is decided as before. Beside 100,000 ended runs a search without a hit took 0.4 ms instead of 490 ms (PostgreSQL 16 on a development machine, `claimscale_integration_test.go`).
- **A plan says which format an engine must know to run it** (issue robotelos/robotelos#1056, `taskplanner/planformat.go`, `engine/planformat.go`): `Plan.Needs`, absent in every plan of the first format, so stored plans and their digests are unchanged. The claim leaves a run with a higher number to an engine that knows it, as after a rollback; engines from before this change do not look at the number. A plan gets a higher number only when it uses something new, and a test fails when the fields of a plan change without that decision. A plan whose digest is wrong pauses its run once, with the reason in `pause_reason`, for an operator; the person is not told, and a stop they ask for waits until the plan is put right. Scenarios: section 3.68 of the test plan.
- **A new step takes from the earlier thing it is for what nobody has to say again** (issue robotelos/robotelos#1055, `taskplanner/take.go`, `engine/taken.go`): "and a taxi there" after a reserved table is a taxi on the day of the table to its restaurant, and the time of the table is offered as a question. Which thing is meant is settled as before (`engine/refer.go`); the capability declares which of its inputs mean the same as a value of the thing (`Reference.Takes`), and code copies them, never the model. What the person said is not replaced. A step with such a value waits for a yes, and the question shows it. Only with `Config.KeepThings` (outside `local` and `dev` with a retention period, ADR 0066). Scenarios: section 3.67 of the test plan.
- **A slow provider holds up its own goal only** (issue robotelos/robotelos#1054, `engine/workers.go`): one engine works on several runs side by side (`Config.Workers`, `ROBOTELOS_ENGINE_WORKERS`; 4 by default, 1 with Ollama). A run is held by one worker: across processes by its lease, and within the process also when a pass outlives the lease. Rounds of schedules and incoming observations have a loop of their own, so they are on time while every worker is busy. Only one idle worker looks for work at a time, so the claim query runs as often as before. The steps of one plan still run one after the other.
- **A reached goal is always told, and an unclear outcome is told while it lasts** (issues #1050 and #1051, 2026-12-28): `engine/unclear.go`. The five tries of a report that is not a question are spread over about two minutes; the last one posts `narrator.ReachedFallback` when no model can write that a goal was reached, and a round told that way keeps its news as untold. A call that may be repeated is repeated after a pause that doubles from one second to five minutes (the second send comes at once). A failed lookup is tried again after half the time the outcome has been unknown, between one second and five minutes. After three minutes the person is told once that it is not confirmed yet (`work.requested`, under `r/requested/<operation>`). Nothing is stored for this but the times and attempts of the Operation.

## 3. Built, but not wired into a running role

These exist as code with tests and are used by no production path. They matter because the target depends on them.

| Component | State | Evidence |
|---|---|---|
| Admission of a conversation to a release, with canary split and the per-conversation pin | `split.Router` and `configprovider.Provider`, including `ForEngine`, which implements `engine.AgentAdmitter` | No non-test file outside `configprovider` imports either package. The engine role is assembled without an admitter (`engine_role.go`, `assemble`). |
| Agent, model and instructions from the pinned release | `engine.Agent` and `ModelRequest.Agent` | Filled only when an admitter is set; none is set in the engine role. |
| One model step with returned tool requests | `(*Models).RequestTools` and the `ReAct` model spec | No production caller (`runtime/dataplane/models/tools.go`). |
| Connections of a release | `fleet.Item.Connections` reaches the fleet agent | The release-store writer does not store them; no data migration has a table for them. |
| Agent visibility | Column `agents.visibility` (`public`, `internal`, default `internal`) and an unused `agent_versions.visibility` | Only the migration mentions them (`db/control/migrations/20261117100001_control_plane_resources.sql`); no Go, proto or fleet code reads them. |

Consequence: a rollout reaches the release store and does not change what a running gateway or engine does. The gateway serves its configured agent, and the engine plans with its compiled-in catalog and its process models.

## 4. Known gaps

Implementation gaps against the target. Architectural deficiencies and open decisions are in section 12 of the architecture document.

| # | Gap | Evidence | Planned in |
|---|---|---|---|
| 1 | The gateway and the engine do not read the release store (requirement R-DYN) | Section 3 | [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) phases C and D; serving `goal_task` releases (slice 19) is required ([ADR 0023][adr23] decision 3) |
| 2 | No `react` runtime. None of the packages `steps`, `react`, `toolschema`, `mcpconn`, `mcptools`, `reactagent` exists; there is no step executor | Directory listing of `runtime/internal` | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) |
| 3 | No capability resource, store, API, CLI kind or MCP tool; no capability list in the release; the catalog and its providers are compiled in | `runtime/dataplane/capabilities/registry.go`; `compile.go`; no capability table in `db/control/migrations` | [ADR 0019][adr19]; [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md) |
| 4 | No per-account execution policy | `engine_role.go` (`allowAll`) | [ADR 0019][adr19] |
| 5 | Tokens are not stored per Operation or run (counted since 2026-12-13 as the metric `gen_ai.client.token.usage`, #464); interpreter, chooser and narrator calls are not Operations | `runtime/dataplane/models/telemetry.go`; `runtime/dataplane/engine/planning.go` | [`measurement-design.md`](../measurement-design.md); roadmap card D0 |
| 6 | The strategy cannot be authored through the CLI manifest or the MCP tool | `cli/platformcmds.go`, `mcpserver/mcpapi/agents.go` (no strategy key) | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) |
| 7 | Visibility is not carried to the data plane; no agent directory | Section 3 | [ADR 0023][adr23]; ReAct plan slices 16a to 18 |
| 8 | No connection table and no secret resolver in the data plane | Section 3 | [ADR 0024][adr24]; ReAct plan slices 13 and 14 |
| 9 | The harness contract is unary; the message set `Model`, `Invoke`, `Emit`, `Yield` exists in documents only | `harness.proto` | [ADR 0021][adr21] |
| 10 | No lease heartbeat and no asynchronous Operation state | `engine.go` | [ADR 0024][adr24] (round one: one external call per claim) |
| 11 | The contract version a plan pins is not compared with the catalog at dispatch | Planning review of 2026-11-25, card D6 | Roadmap card D6 |
| 12 | Retries of an `UNKNOWN` outcome of a retry-safe capability are unbounded except for two system capabilities | Planning review, card D9 | Roadmap card D9 |
| 13 | The step limit of 3 is checked after derived steps were added, so two fenced writes in one request exceed it | Planning review, card D1 (inferred from the code; a red test is to confirm it) | Roadmap card D1 |
| 14 | The tree has no condition or guard node and does not read facts | `behavior.go` | Deferred (card D5) |
| 15 | Only version fences are typed; domain capabilities carry no port types; entity ids are untyped | `capabilities/registry.go`, `capabilities/platform/catalog.go` | Roadmap (prototype D10) |
| 16 | Facts are written and read with scope `goal` only; no provenance class, no validity; preferences and memory have no store | `engine.go`; the facts table allows six scope kinds | Roadmap (prototype D7) |
| 17 | The planner and the selector receive no conversation history | `taskplanner/render.go` (`PlanningInput.History` is never set) | Roadmap |
| 18 | The retention purge does not cover the engine tables | [ADR 0026][adr26] decision 5 | Not planned now: OPEN, owner gate ([ADR 0026][adr26] task T1; [ADR 0004][adr04] is Proposed) |
| 19 | No embedded Wasm provider, no worker role, no artifact store; no `agent.run`; the engine never suspends an actor | wazero is imported under `harness/` only | [ADR 0022][adr22] |
| 20 | Delegation: provisioning and rotation of the engine's signing key; the `forwardUserToken` path | [ADR 0029][adr29] open points | [ADR 0025][adr25] (`forwardUserToken`) |
| 21 | The target rule "no natural-language text in code" (owner decisions O12 and O12-fix) is not met: two built violations, not to be extended | the sentences of `Fallback` and `StoppedFallback` in `runtime/dataplane/narrator/narrator.go`, used by `runtime/dataplane/goalagent/reporter.go`; the labels of the approval surface in `protocol/server/approvals.go` | [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) |

## 5. Doc-only and legacy packages

| Path | What it is |
|---|---|
| `agent-sdk/` | Not a supported surface; nothing imports it. |
| `robotelos_executions`, `robotelos_execution_events`, `robotelos_dispatch_outbox` and the `dispatch` role | The scaffold that preceded the engine of ADR 0002. Do not extend. |

The doc-only packages (among them those for tasks, effects, durability and execution providers and runs), `execution-sdk` and the legacy `harness/internal/behavior` directory were removed on 2026-11-27 ([cleanup record](CLEANUP-MARKED-FOR-DELETION.md), D1 to D11). The Behavior Tree of the engine is `runtime/dataplane/internal/planning/behavior`. Task and Effect are derived from the plan and the ledger ([ADR 0026][adr26]).

## 6. Not covered here

- The migration surface of the earlier version application (223 MCP tool keys at earlier version commit `60cbe6829`) and its mapping to Go APIs: [MCP-CAPABILITY-INVENTORY.md](MCP-CAPABILITY-INVENTORY.md). That count was not re-verified for this document.
- The conversation protocol, A2UI surfaces, voice and the web application: [`protocol-slices.md`](../protocol-slices.md), [`voice-livekit-integration.md`](../voice-livekit-integration.md), [`web-ui-status.md`](../web-ui-status.md).
- Measured numbers: the ledger and [`measurement-design.md`](../measurement-design.md).

[adr04]: ../../adr/0004-retention-erasure-and-gdpr.md
[adr19]: ../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md
[adr21]: ../../adr/0021-in-process-step-executor-and-the-harness-message-set.md
[adr22]: ../../adr/0022-execution-providers-sandboxes-and-webassembly.md
[adr23]: ../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md
[adr24]: ../../adr/0024-react-on-the-operation-ledger.md
[adr25]: ../../adr/0025-delegated-credentials-for-mcp-servers.md
[adr26]: ../../adr/0026-persistence-of-task-and-effect.md
[adr29]: ../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md
