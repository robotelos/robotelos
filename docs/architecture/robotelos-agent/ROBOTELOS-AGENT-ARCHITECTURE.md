# Robotelos Agent Platform: Target Architecture

> Status: TARGET | 2026-11-25 | The one target architecture of the agent platform. Built: partly (the engine, the `goal_task` strategy, the Control Plane and fleet sync; see [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md)). Statements tagged VERIFIED were read in the code of branch `feat/goal-agent-unified` (head `e286e104`); nothing was executed for this document.

## 0. How to read this document

**Tags.** Every statement about the system carries one of four tags.

| Tag | Meaning |
|---|---|
| VERIFIED | Built. The code or the migration was read at the path named. It does not say that a test passed. |
| TARGET | Decided direction, not built or only partly built. The decision is in the ADR or the owner decision named. |
| PROPOSED | A proposal without a decision. Do not implement from it. |
| OPEN | A question nobody has settled. Section 12 collects them. |

**Authority.** This document describes the structure and links to the place where each decision, plan or number lives. It does not restate them.

| Kind of content | Authority |
|---|---|
| Decisions and their reasons | The numbered ADRs under [`docs/adr/`](../../adr/). The register [ROBOTELOS-AGENT-ADRS.md](ROBOTELOS-AGENT-ADRS.md) is the index of the older `ADR-MA-*` ids. |
| Product requirements | [ROBOTELOS-AGENT-PRD.md](ROBOTELOS-AGENT-PRD.md); product invariants in [`docs/PRD.md`](../../PRD.md) section 3 |
| What is built, with proofs | [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md) (ledger) and [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md) (summary by component) |
| Plans and slices | [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md), [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md), [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md), [ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md) |
| Planner design | [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) (supersedes [DESIGN-HTP-METHODS.md](DESIGN-HTP-METHODS.md)), [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md), [DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) |
| Authoring contract (API, manifest, CLI) | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) and the protos under `api/proto/robotelos/controlplane/v1/` |
| Metrics, benchmark protocol, baselines | [`measurement-design.md`](../measurement-design.md); instrument names in [`observability.md`](../observability.md) |
| Background study; glossary of the repository | [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md); [`docs/architecture/README.md`](../README.md) |

**Terms used here.** Four words have two meanings in the repository; this document uses them as follows.

| Term | Meaning in this document | The other meaning, avoided here |
|---|---|---|
| Engine | The data-plane role that owns goals, planning, the behavior tree, the strategies, progression and the Operation ledger (`runtime/dataplane/engine` and the packages it composes). It is the box the owner's picture called "Agent Harness" (study decision 14, [ADR 0022][adr22]). | |
| Harness | A runner of agent code outside the engine process that would speak the harness message set to the engine (`harness/`, `api/proto/robotelos/harness/v1`). | "Agent Harness" as a name for the engine |
| Strategy | The execution strategy of an agent: `goal_task` or `react`. | The rollout strategy of an `AgentRollout` (`immediate`, `canary`, `blueGreen`), always written "rollout strategy" here |
| Implementation type | How a Semantic Capability is run: `native`, `mcp`, `http`, `wasm`, `agent`. | "Binding" in the study. In this repository an MCP binding is the per-environment address and secret reference of an MCP server (`McpBinding`), and that meaning is kept. |
| Run | One accepted request the engine advances: a row of `robotelos_engine_runs`. | `robotelos_executions`, the table of the legacy dispatch scaffold |

## 1. Scope

This document covers the platform on which an agent runs: how an agent is defined and released, how a release reaches the data plane, how the engine advances work under one of two strategies, how a step is executed and by what, and how durability, security and observation hold across all of it. The built-in Robotelos Agent is one customer of this platform and gets no private path ([ADR 0030][adr30] decision 1).

Not covered: the conversation protocol itself ([`protocol-v1-proposal.md`](../protocol-v1-proposal.md), [`protocol-slices.md`](../protocol-slices.md)), voice transport ([`voice-livekit-integration.md`](../voice-livekit-integration.md)), the web application, and the Control Plane's own internals beyond the resources an agent needs ([`hybrid-control-plane-prd.md`](../hybrid-control-plane-prd.md)).

Product rules that every section depends on, copied because the code depends on them:

1. The model proposes; trusted code validates, admits, authorizes and executes. The model never writes behavior tree nodes and never grants a capability ([`docs/PRD.md`](../../PRD.md) invariant 5). VERIFIED for `goal_task`: the planner's answer is decoded strictly and admitted by code (`runtime/dataplane/planning/taskplanner`).
2. An intent is committed before anything is sent, an ambiguous outcome is `UNKNOWN`, and nothing claims exactly-once ([ADR 0002][adr02]). VERIFIED (`runtime/dataplane/engine/types.go`, package comment and `ErrRefused`).
3. No natural-language text is hard-coded in code, in any language. Confirmations, progress lines and narration are written by a model from prompts; where no model can write, the server delivers a fact code that the client localises (owner decisions O12 and O12-fix of 2026-11-25; rule P26 of the ledger). TARGET for both strategies. It is not met: two built violations exist and must not be extended (VERIFIED; a third, the ordinal word list in `runtime/dataplane/goalagent/bind.go`, was removed in robotelos/robotelos#930): the fixed sentences of `narrator.Fallback` and `narrator.StoppedFallback` in `runtime/dataplane/narrator/narrator.go`, used in production by `runtime/dataplane/goalagent/reporter.go` and inherited by `react` stop reports; and the labels of the approval surface in `protocol/server/approvals.go`. Their replacements are decided: an index chosen by the model from the offered options, a fact code such as `refused` or `uncertain`, and label codes with client-side localisation. Tasks: [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md).
4. A rollout never needs a redeployment of the gateway or the engine (requirement R-DYN, section 4.3). TARGET.

## 2. The layered picture

```mermaid
flowchart TB
  CL["Clients and channels<br/>text, voice, console, MCP clients"]

  subgraph CP["Control Plane"]
    RES["Resources<br/>Model, Prompt, Skill, MCP server and binding,<br/>Agent, AgentRelease, Capability (target)"]
    REL["Releases<br/>immutable, content-addressed"]
    ROL["AgentRollout, Promotion, Environment<br/>desired state per fleet"]
    RES --> REL --> ROL
  end

  subgraph FS["Fleet sync"]
    FA["Fleet agent"]
  end

  subgraph DP["Data plane"]
    GW["Gateway role<br/>conversation protocol, agent directory, admission"]
    RS[("Release store<br/>compiled, serving and pinned releases")]

    subgraph ENG["Engine role (trusted, holds credentials)"]
      subgraph GT["Strategy goal_task"]
        GM["Goal Manager"]
        TP["Task Planner<br/>select, plan, derive, validate"]
        BT["Behavior Tree<br/>lowered from the plan"]
        GM --> TP --> BT
      end
      subgraph RX["Strategy react"]
        SX["Step executor<br/>Model, Invoke, Emit, Yield"]
      end
      SCL["Semantic Capability Layer<br/>contracts, typed ports, release capability list, policy<br/>(goal_task only)"]
      BT --> SCL
    end

    subgraph EP["Execution providers (engine.Provider)"]
      PN["Native Go"]
      PW["Embedded Wasm<br/>worker role without credentials"]
      PS["Stateful sandbox via Substrate<br/>behind agent.run"]
      PR["Remote integration<br/>MCP, HTTP with receipts"]
    end
    OUT["Remote Wasm<br/>declared out: a Wasm service in a pod<br/>is a remote integration"]
  end

  SEC["Security, identity, credential mediation<br/>engine as Broker, delegation, secret resolver, egress policy, row-level security"]
  DUR[("Durable execution state and recovery<br/>runs, Operation ledger, waits, commands, goals, facts")]

  CL --> GW
  ROL --> FA --> RS
  GW --> RS
  GW --> ENG
  ENG --> RS
  SCL --> PN & PW & PS & PR
  SX -->|"pinned MCP tools"| PR
  PS -.->|"harness message set (later transport)"| SX
  OUT -.-> PR
  ENG --- DUR
  EP --- SEC
  ENG --- SEC
```

How the layers map to the repository:

| Layer | Packages today | State |
|---|---|---|
| Control Plane | `runtime/controlplane/...`, `api/proto/robotelos/controlplane/v1/*`, `db/control/migrations` | VERIFIED for agents, versions, releases, rollouts, promotions, models, prompts, skills, MCP servers and bindings. No capability resource, no binary artifacts, no per-account execution policy (TARGET, [ADR 0019][adr19]). |
| Fleet sync | `fleet/`, `fleetlink/`, `runtime/controlplane/fleetsync`, `operator/cmd/fleet-agent` | VERIFIED ([ADR 0015][adr15]). |
| Gateway role | `runtime/dataplane/gateway`, `protocol/server` | VERIFIED. It serves one agent chosen by process configuration (section 5.1). |
| Engine: Goal Manager | `runtime/dataplane/internal/goals`, `runtime/dataplane/engine` | VERIFIED: goal state, criteria, lifecycle; one goal per run. No coordination across goals. |
| Engine: Task Planner | `runtime/dataplane/planning/taskplanner` | VERIFIED: selection from an index, planning, derivation over typed ports, validation, revision. |
| Engine: Behavior Tree | `runtime/dataplane/internal/planning/behavior` | VERIFIED: `Sequence`, `Fallback`, `Await`, `AwaitInput`, `Capability`, `Observe` nodes, recomputed from the plan on every step. No condition or guard nodes. |
| Engine: strategy `react` | none | TARGET. `react` is refused at admission (section 3.3). |
| Semantic Capability Layer | `taskplanner.CapabilityDef`, `runtime/dataplane/capabilities`, `taskplanner.Policy` | VERIFIED as Go literals compiled into the engine, with the rules of the account as policy (`runtime/dataplane/capabilityrules`). TARGET: release capability list, then the resource ([ADR 0019][adr19]). |
| Execution providers | `engine.Provider`; `runtime/dataplane/capabilities/{reminders.go,reservation,platform,agentauthoring}` | VERIFIED: native Go and remote HTTP. MCP, Wasm and sandbox providers are TARGET (section 7). |
| Sandbox host | `runtime/dataplane/internal/execution/hosts` and its `substrate` adapter | VERIFIED as a contract and an adapter; its only production caller is the legacy `dispatch` role. |
| Security and credentials | `runtime/internal/domain/delegation`, `runtime/controlplane/internal/{secretstore,signingkeys}`, `runtime/internal/mcpclient` (egress policy), row-level security in the three migration chains | VERIFIED in parts (section 9). |
| Durable state | `db/migrations` (`robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`, `robotelos_engine_plan_revisions`, `robotelos_goals`, `robotelos_goal_events`, `robotelos_facts`, `robotelos_things`) | VERIFIED. |

The picture has four execution columns, not five. "Remote Wasm" (runwasi, SpinKube) is declared out: from the engine's side such a workload is a remote service reached over MCP or HTTP, and runwasi is not a Substrate backend. TARGET, decided ([ADR 0022][adr22]; evidence in [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md) section 3.3).

## 3. Two strategies, side by side

An agent has exactly one strategy. It is a scalar enum on the agent specification, `goal_task` or `react`; an omitted value resolves to `goal_task`, and the release pins the resolved value in `settings.strategy`. VERIFIED (`enum AgentStrategy` in `api/proto/robotelos/controlplane/v1/platform.proto`; `runtime/controlplane/agents/agents.go`; `runtime/controlplane/releases/compile.go`; `fleet/types.go`, `ReleaseStrategy`). Strategy parameters are existing specification fields (`max_steps`, named keys of `runtime_behavior`), not a configuration object (decided by default, B-Q2).

The two strategies are separate and must stay comparable (owner decision O2, [ADR 0020][adr20]). Separate means that neither sees the other's inputs and neither falls through to the other. Comparable means that both run the same task with the same model, the same engine protections and the same measurement. Earlier text that gave both strategies one provider registration and one policy check for binding type `mcp` (study section 10; revision 3 of the ReAct plan) is superseded by ADR 0020. What they do share is the connection layer to an MCP server (owner decision O14, section 3.4).

### 3.1 Comparison

| | `goal_task` | `react` |
|---|---|---|
| Pattern | Goal Manager, Task Planner, Behavior Tree: what contracts can say is derived by code, the model keeps what needs language | The loop most developers know: a model that calls tools until it answers |
| What the model sees | An index of the Semantic Capabilities the agent may use (one line each) when there are more than 20, then the contracts of the chosen ones; the request; never tool definitions of an MCP server | The instructions, a catalog of skill names and descriptions, the definitions of the MCP tools pinned in the release, the last 20 text messages and the results of its own tool calls; never Semantic Capabilities, typed ports or the capability list |
| Source of what it may use | The release capability list (TARGET, O8); today the catalog compiled into the engine (VERIFIED) | `tools[]` and `skills[]` of the pinned release (TARGET; the release already carries both, VERIFIED) |
| How an external MCP server is reached | Through a capability whose implementation points to an MCP tool (TARGET, [ADR 0019][adr19] stage 2). The capability catalog, its provider key and its policy check are the goal path's own. | Directly, by a tool of `tools[]`. The tool list, its provider key and its policy check are `react`'s own. |
| Shared below both (owner decision O14) | The connection layer: an MCP server is connected once, through the MCP server resource, its binding, the serving connection, the secret resolver, the client `mcpclient` and the runner that makes the call. Shared are transport and credentials, never the registration, the catalog or the answer to "which tools or capabilities may this agent use". | Same layer, same rows. Both strategies can therefore act on the same server and the same mock. |
| What the model decides | Which capabilities the request means; the values, with source and quote; whether to ask; the choice among several producers | Which tool to call next and with what arguments; which skill to fetch; when to answer |
| What code decides | Prerequisite steps, order and bindings (derivation over typed ports); approvals from the owner's flag; the Goal's criteria; validation and admission; scheduling by the tree; what is asked of the person | Whether a tool call is allowed (linked in the release, inside the active skills' permits, schema-valid); whether it needs approval (the tool's own flag); the step limit; when to stop |
| Unit of progress | A plan of steps, admitted once and revised by revision | One model step and the tool calls it requested |
| Durable mapping | Run with a Goal and a plan (`robotelos_engine_runs.plan`, `robotelos_goals`). Operations: `s1` selection, `m<n>` planning and `rhythm`, the question before a schedule of every day or week, and `refer/<step>`, the question which earlier thing a step is for (kind `model`, capability `planner`), `mr<rev>/<commandID>/<n>` revision, `c/<plan>/<step>` capability, `r/...` reports | Run without a Goal or plan. Operations: `m<k>` (kind `model`, capability `model.step`), `m<k>/t<i>` tool call, `r/approval/m<k>/t<i>`, `r/say/m<k>` |
| Waiting for a person | Wait rows for approval and for missing values; the answer is read by the interpreter model today; structured answers are TARGET | Wait row for approval; answered by obligation digest, no interpreter |
| Text to the person | Narrated by a model from recorded facts and checked against them | The model's answer verbatim; stop messages narrated |
| Retry of an `UNKNOWN` outcome | By provider evidence (`Lookup`); re-dispatch only if the capability is retry-safe; attempts bounded (TARGET, card D9) | Read-only tool: up to three attempts under the same key; writing tool: the run pauses and the person is told |
| What is measured | Calls and tokens per goal by stage, plan validity, invented values, selection recall, derivation coverage, goal success (pass^k) | Steps per run, tool-call validity by reason, stops by reason, run success (pass^k) |
| State | VERIFIED as built for a compiled-in catalog (H1 to H4, ledger rows E18 and E19) | TARGET; nothing is built ([REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) status line) |
| Authority | [ADR 0027][adr27], [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) | [ADR 0024][adr24], [ADR 0021][adr21], [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) |

Both key families start with `m`. A ledger query must filter on the `capability` column, never on the key prefix (section 12, item 10).

### 3.2 `goal_task`: Goal Manager, Task Planner, Behavior Tree

```
message --(model: interpret)--> act, values, disposition
        --(code, sometimes a model chooser)--> which open goal, or a new run
run     --(model, only above 20 capabilities: select from an index)--> chosen capabilities
        --(model: plan)--> semantic proposal: capabilities, values with source and quote
        --(code: derive, validate, admit, compile)--> Plan with bindings and criteria; Goal adopted
        --(code: lower)--> Behavior Tree, recomputed on every step
        --(code: dispatch one Operation at a time)--> provider
        --(code: facts from declared outputs, three-valued criteria)--> Goal achieved or not
        --(model: narrate from facts)--> message
```

VERIFIED for every line above (`runtime/dataplane/interaction`, `runtime/dataplane/goalagent`, `runtime/dataplane/planning/taskplanner`, `runtime/dataplane/internal/planning/behavior`, `runtime/dataplane/engine`, `runtime/dataplane/narrator`). The responsibility map with file and line evidence and the measured numbers per stage is in [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md).

- **Goal Manager.** A Goal is created only from an admitted plan, is one to one with a run, and its objective is the planner's sentence. VERIFIED. Several goals may be open in one conversation, at most five (`engine.MaxOpenGoals`), and a follow-up is associated with one of them by code or by a model chooser over a closed list. VERIFIED ([DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) layer 1). Relations between goals and facts shared across goals are TARGET without a plan (layers 2 and 3 of that document). A Goal Manager service with priorities across goals was rejected after review. *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decisions 1 and 6): a goal belongs to its owner, not to a conversation, and the limit of five goes. Until built, the code still keeps goals per conversation and has the limit.*
- **Task Planner.** The model answers with a semantic proposal under a schema-enforced format; code adds the steps the contracts require, binds outputs to inputs, checks grounding of every value in the request, and compiles a plan whose digest is recorded. A plan holds at most three model-written steps (`taskplanner.MaxPlanSteps`); the limit will count model-written steps only, with the compile bound `MaxSteps = 16` for all steps (TARGET, card D1). A repair is at most two more model calls with issue codes. VERIFIED.
- **Behavior Tree.** The tree is a pure function of the plan (`behavior.Lower`), has six node kinds (`SEQUENCE`, `FALLBACK`, `AWAIT`, `AWAIT_INPUT`, `CAPABILITY` and `OBSERVE`, a step that watches a source over time) and reads Operation outcomes only. It is a memory sequence with fallbacks for alternatives; it is not reactive. VERIFIED. Condition and guard nodes over facts are deferred until the first scenario needs them (card D5, decided by default; section 12, item 13).
- **Revisable stop** (issue #293 part B-i, 2026-12-10). VERIFIED in `runtime/dataplane/engine/stop.go` and migration `20261210162301`: each pause writes `robotelos_engine_runs.revisable` in the pause transaction. It is true only for a `goal_task` run with a plan and no stop of the person, stopped as REFUSED or UNMET (criteria not met after the plan finished; pause code `criteria_unsatisfied`, narrator reason `UNMET`), after its stop report SUCCEEDED, when every failed non-progress Operation is a `c/` step with `NOT_APPLIED` (REFUSED also needs at least one) and no `c/` step is UNKNOWN, DISPATCHING or AUTHORIZED after an attempt. Every other pause, and the dropped-outcome stop, writes false. A CHECK allows the mark only on `PAUSED`; the two exits from `PAUSED` clear it. A revisable run can be resumed (part B-ii, 2026-12-10, VERIFIED in `runtime/dataplane/engine/{engine,stop,replan,workitems}.go`). The starter's change is recorded (`RequestReplan`; the filter `WorkItem.Amendable` takes ACTIVE work, or PAUSED and revisable work, that has a plan; CHANGE stays ACTIVE-only). The claim takes a PAUSED revisable run with a pending REPLAN or FACT_CHANGED. This is the same condition as `step`, and `inspect` `runs_working` mirrors it. A pending ABANDON comes first. A REPLAN resumes the run in one fenced decision (RUNNING, revisable false), and the normal revision follows. A FACT_CHANGED is dismissed in silence, and the run stays paused and revisable. When code refuses the change (budget spent, `REPEATS_REFUSAL`, any `refuseReplan`), the person is told and `stop` pauses the run revisable again. No second stop report is sent while the plan revision has not advanced. A planner-model failure after the resume counts as a technical fault: `r/stop/internal`, not revisable, for an operator. Since B-ii a run with an open INPUT or APPROVAL wait is not revisable, because questions are opened when the plan is adopted. So every plan with a later INPUT step is not revisable after an earlier refusal. The stop report key is `r/stop/<why>` at plan revision 1 and `r/stop/<why>/<rev>` after; limit: a report in flight across a deploy for an already revised run gets a new key and could be sent twice, and a run caught mid-stop with `r/stop/internal` for unmet criteria reports once more under `r/stop/unmet`.
- **Work over time** (epic robotelos/robotelos#592). VERIFIED on 2026-12-22. No second controller was added: each part has one owner among the layers above, and all of them run through goals, plans and Operations.

  | Part | Rules and transitions | Carried out by | Decision |
  |---|---|---|---|
  | Standing goal: what repeats or is started by an event | Goal Manager: `internal/goals/standing.go` decides each slot, pause, resume and end | Engine: `SpawnDue`, `fireStanding`; the planner sets it up (STANDING answer) | [ADR 0052][adr52] decisions 7, 8 and 10 |
  | Observation from outside | Gateway checks signature, account and key; the engine takes it as a hint to look again, never as an instruction | Engine: `Receive`, `TakeObservations` | [ADR 0052][adr52] decisions 2 and 3 |
  | Watch: a step that reads until a condition holds | Behavior Tree: one `OBSERVE` leaf; the planner writes the condition | Engine: `observe.go` | [ADR 0052][adr52] |
  | Successor of a goal whose effect was undone | Goal Manager: the achieved goal stays final; the capability declares what lasts (`Lasting`) | Engine: `effects.go` starts a new run that asks before it acts | [ADR 0052][adr52] decisions 4 and 5 |
  | Allowance: a yes given in advance | Engine, at the approval of a step; a round uses only one that names its standing goal | Engine: `allowance.go`. No production caller writes one yet (slice 6) | [ADR 0052][adr52] decision 6 |
  | Handoff: a step the person does themselves | Capability declares it (`Handoff`); the Behavior Tree waits for the input | Engine: `handoff.go`. No product capability declares one yet | [plan 3.31](ROBOTELOS-AGENT-E2E-SCENARIOS.md) (no ADR) |
  | Widget and its buttons | Capability declares them (`Presents`); `widgets` renders without a model; the Task Planner writes the plan of a press | Engine: `widgets.go`, `press.go`; the protocol checks every surface | [ADR 0054][adr54] |
  | Notification of a person who is away | `notify`: gates, quiet hours, limits, read state | Engine role, where a channel is configured | [ADR 0053][adr53] |

- **Next steps** (DECIDED-BY-DEFAULT on 2026-11-25, the owner may reverse them; order and gates in [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md)). Adopted: count tokens and model calls first (D0); the step limit counts model steps (D1); the release capability list (D2); the pin check at dispatch (D6); bounded retries (D9); a revision reuses the frozen selection; structured answers to approvals and questions. Prototypes judged by measurement: context fill from history (D7), addressing a platform resource by its display name (D10, O11), and fewer calls per goal by non-text means (O12). Deferred: hierarchical planning (D3) and guards (D5). Rejected: status lines in place of model-written sentences (D12, by O12), and an automatic re-read and retry after a refused fenced write, because a conflict needs a new approval.

### 3.3 `react`: Skills and MCP tools

`react` is a model loop owned by the engine. Genkit performs one model step with returned tool requests and owns nothing else; there is no ADK and no framework loop ([ADR 0009][adr09], [ADR 0024][adr24]). TARGET.

- **Admission today.** A release that pins `react` is refused with a named reason and reported `Blocked`. VERIFIED in four files: `fleet/agent.go` (stable and candidate), `runtime/dataplane/internal/split/router.go`, and `provider.go` and `turn.go` of `runtime/dataplane/internal/configprovider`. The rule that survives the wiring of `react` is R-DYN (f): a strategy a process cannot run is refused at admission and never falls through to the other strategy.
- **The loop.** A pure function `react.Next(ledger view, spec)` returns the next request from committed state only; the step executor in the engine turns it into Operations. One step either asks the model, runs one requested tool, yields for an approval, emits the final answer or stops. Tool calls of one step run one after the other. A failed tool call is a tool result for the model, never a reason to stop. TARGET; the step rule, the closed set of reason codes and the budgets are in [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) sections 3.3 to 3.8.
- **Step limit.** `max_steps` defaults to 10 and is capped at 50; at the limit the model gets one last step without tools to answer. TARGET (decided by default, B-Q6). The proto comment and the column default still say 20 and no reader enforces either value (section 12, item 6).
- **Skills.** A skill is versioned instruction text that may narrow the tools of a run (owner decision O4). The prompt shows names and descriptions only; the model loads content with the built-in `fetch_skill`; while a skill with a non-empty permit list is active, only its permitted tools pass the gate. Skills come only from the pinned release. TARGET. The resource and its tool list exist (`api/proto/robotelos/controlplane/v1/skills.proto`; `skills[]` in the release, VERIFIED).
- **MCP tools.** Definitions are pinned in the release (`tools[]` with the server contract, VERIFIED in `compile.go`); there is no discovery at run time. Address and secret reference come from the MCP binding the rollout pinned, carried to the data plane (section 5.4). A `forwardUserToken` server fails closed in round one (section 9). TARGET.
- **Approvals.** A tool that is not read-only needs the person's yes. The engine commits a wait and an approval obligation with a surface; the person answers by the obligation's digest; the engine's wait TTL is the authority for expiry. Each run holds its own approval card; there is no queue across runs; within a run approvals are asked one at a time; a waiting run counts toward the limit of five open runs. TARGET ([ADR 0024][adr24]; [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) section 3.7). The owner answered all four design notes of the plan on 2026-11-25: D1 (directory), D2 (no approval queue) and D3 (the claim is given back after every external call) are accepted, and D4 is decided as one trace per run with attempt links (section 10).

### 3.4 What both strategies share, and what must not leak

Shared is everything below the strategy: one engine role, the claim with its fence and lease, the Operation ledger and its `UNKNOWN` rule, wait rows and commands, the approval obligation of the protocol, the release store and the conversation's pin, telemetry rules, the model adapter (`runtime/dataplane/models`), and the connection layer to MCP servers: server resource, MCP binding, serving connection, secret resolver, egress policy, the client `runtime/internal/mcpclient` and the runner that invokes a tool (owner decision O14 of the fix round). VERIFIED for the engine mechanics and for the Control Plane half of the connection layer; TARGET for the data-plane half and for everything `react` adds.

*Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md) decision 1, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): "the conversation's pin" does not hold for goals and standing goals of any agent, nor for a personal assistant's direct conversation. A run records its release when it is admitted, and its work moves to the eligible release at the start of a step; one step never mixes two releases, and an `UNKNOWN` Operation is looked up with the release that sent it. The split of goal runs is stable per owner. A short conversation of an ordinary agent may finish on its release. Built so far: only the chat of a personal assistant's direct conversation moves, at the next turn, with the split per person.*

Separate per strategy (O14, [ADR 0020][adr20] decision 3): the catalog (capabilities against tools), the provider key under which a call is registered, and the policy check that says which tools or capabilities an agent may use. The engine has one provider map and one policy interface today (`engine.Config.Providers`, `engine.Config.Policy`, VERIFIED). They stay one field each, as platform seams used with disjoint keys and separate policy questions (TARGET, [ADR 0020][adr20] decision 10): the `react` keys are a reserved, closed set (`model.step`, `mcp`, `skill.fetch`, `conversation.say`, `conversation.ask_approval`), goal-path keys are capability ids or keys of a goal-path namespace that is never the bare name of an implementation type, the registry refuses a capability whose id is a reserved key, and one policy answer never serves both strategies.

Must not leak, in either direction (TARGET, [ADR 0020][adr20]):

- No planner, derivation or tree in a `react` run. No tool loop as a fallback of a failed goal plan.
- The strategy of a run is read from the run's request, written by the submitter that admitted the conversation to its release. Nothing infers it from a capability name or an Operation key.
- `react` text is the model's answer verbatim; `goal_task` text is narrated from facts and checked. Neither rule moves to the other side.
- Skill content does not become planner guidance. `goal_task` does not read `skills[]` today (VERIFIED: `engine.Agent` carries instructions and personality only) and will not without a decision.
- Two validators stay two: the planner's restricted input-schema profile exists because of constrained decoding; `react` tools need full JSON Schema.
- A Semantic Capability of the goal path may be implemented by an MCP tool through the capability's own implementation type `mcp` (section 8.3). The call travels over the shared connection layer; the capability does not make the tool visible to `react`, and the tool does not become a capability.

### 3.5 The Robotelos Assistant

TARGET ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)). Not built.

- The built-in assistant starts as a `react` agent: the system prompt, the skills and the platform MCP tools of the "Robotelos Assistant" of the earlier version. The legacy hand-coded service of that repository is not ported.
- First version: the skills `discovery`, `models-and-prompts`, `agent-builder`, `skill-studio`, `platform-ops`. Flow designer, automation and testing lab follow later.
- It is a platform customer with the person's authority and no privileged path ([ADR 0030][adr30]). It uses Skills and MCP tools, never capabilities ([ADR 0020][adr20] decision 3).
- It needs the `react` runtime with skills and approvals, the lifted admission gates, and a way to call the platform MCP tools with the person's authority. The last is OPEN ([ADR 0025][adr25], [ADR 0029][adr29]).
- A `goal_task` version is a later iteration, built on the assistant work that exists; then the two are compared ([ADR 0028][adr28]).
- Until provided agents exist (section 4.4), the assistant lives in one account.

## 4. Control Plane: resources, releases, rollouts, fleets

### 4.1 Resources

The Control Plane is the declarative management surface. API, CLI, UI and MCP are adapters over the same application operations and the same authorization ([ADR 0012][adr12], [`multi-surface-operations.md`](../multi-surface-operations.md)). VERIFIED as a rule enforced by parity tests; exceptions are listed in [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md).

| Resource | Versioned | Pinned by | State |
|---|---|---|---|
| Model | yes | agent version | VERIFIED (`models.proto`) |
| Prompt, Personality | yes | agent version | VERIFIED (`prompts.proto`) |
| Skill | yes; a version allows tools | agent version | VERIFIED (`skills.proto`) |
| MCP server: contract and tool catalog | yes | agent version (one server version per server, tool names) | VERIFIED (`mcp_servers.proto`) |
| MCP binding: address and secret reference per environment | yes | the rollout generation, not the agent | VERIFIED (`mcp_servers.proto`; `fleet.Item.Connections`) |
| Agent: record and working draft | lock `version`, draft lock `revision` | | VERIFIED (`platform.proto`, service `Agents`) |
| Agent version | immutable; `published`, `preview`, `retired` | rollout | VERIFIED |
| Release | immutable, content-addressed, schema 4 | rollout generation; a conversation pins it | VERIFIED (`runtime/controlplane/releases/compile.go`, `SchemaVersion = 4`) *(2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md): for goals the pin is the record of the start; see the note in 3.4.)* |
| Environment, AgentRollout, Promotion, Evaluation | generation or lock | | VERIFIED (services `Deployments`, `AgentRollouts`, `Promotions`) |
| Capability: contract and implementation | yes | agent version | TARGET, [ADR 0019][adr19]. Not built: no proto message, no table, no CLI kind. |
| Capability list of an agent (ids) | part of the agent version | release, `goal_task` only | TARGET, the first step of ADR 0019 (owner decision O8) |
| Visibility of an agent: `public` or `internal` | property of the agent and of the deployment item | not the release | TARGET, [ADR 0023][adr23]. The column `agents.visibility` exists and no code reads it (VERIFIED: `db/control/migrations/20261117100001_control_plane_resources.sql`). |

The full resource model, the manifest keys and the user path (`robotelos apply -f` with kinds `Agent`, `AgentRelease`, `AgentRollout`, `Evaluation`, `Environment`) are the subject of [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md).

### 4.2 What a release pins, and what it does not

A release is the canonical text `releases.Compile` produces: `apiVersion`, `kind: AgentRelease`, `schemaVersion`, `agent`, `model`, `instructions` (prompt and personality), `skills`, `tools`, `subAgents`, `settings` (with `strategy`). VERIFIED (`compile.go`). It is the same artifact in every environment.

It does **not** pin the environment, a policy or a catalog revision. Environment-specific parts (the MCP binding version with its address and secret reference) are pinned by the rollout generation and travel as `fleet.Item.Connections`. VERIFIED (`fleet/types.go`). Who may reach the agent (`AllowedPrincipal`, and visibility as TARGET) is a property of the deployment item, so changing it needs no new release.

TARGET additions, each with its own decision: the capability id list for `goal_task` ([ADR 0019][adr19] stage 1; where the list lives in the release, and what an agent that names no capability gets, are OPEN there); later `capabilities[]` with contract and implementation, and artifact digests for Wasm modules ([ADR 0022][adr22]). Skill name and description are written into the existing `metadata` map at compile time, without a schema change ([ADR 0024][adr24]).

### 4.3 The path of a release, and requirement R-DYN

```
draft --publish--> AgentRelease --compile--> compiled artifact (digest)
      --AgentRollout (environment, rollout strategy; Promotion on gated environments)--> desired state of a fleet
      --fleet sync (watch, manifest, observation)--> fleet agent --> release store of the data plane
      --admission of a conversation--> pin (stable or candidate) --> every run of that conversation
```

VERIFIED up to the release store: rollouts with `immediate`, `canary` and `blueGreen` and derived promotions ([ADR 0018][adr18]); fleet sync with digest verification ([ADR 0015][adr15]); the fleet agent writes the release store (`operator/cmd/fleet-agent/main.go`, `releasestore.NewWriter`); shared runtime pools as infrastructure intent, never a workload per agent ([ADR 0014][adr14]). ADRs 0013, 0014, 0015 and 0018 are Accepted with their implementation state per owner decision O7. *Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): for goals and standing goals the release is recorded at admission and the work moves to the eligible release at the start of a step; see the note in 3.4.*

**R-DYN (owner, 2026-11-25, binding; [ADR 0023][adr23] decision 1): a rollout never needs a redeployment of the gateway or the engine.** Everything that varies per agent or per release is read at run time from the data plane's release store, never from process configuration, a start-up registration or a compiled-in table. TARGET. Its consequences:

1. The agent directory resolves per request; it caches only with invalidation on a pointer change and a bounded staleness. No agent list is built at start.
2. Tools, skills, settings, step limit, tool deadline, model name and parameters, connections, the strategy and the capability list come from the pinned release and its deployment item.
3. The secret resolver reads on every call, so a rotated secret or a new binding needs no restart.
4. A new agent, a new release, a changed canary share or match, a promotion and a rollback take effect for new conversations without a restart. Conversations already pinned keep their release. *Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md)): goals and standing goals, and a personal assistant's direct conversation, move to the eligible release at the next safe point instead. Not built yet for goals. Today only the chat of a personal assistant's direct conversation moves, at the next turn.*
5. Process configuration holds only platform-wide limits and endpoints.
6. What a process cannot do without new code (an unknown implementation type, a model provider that is not compiled in or configured, a release schema it does not know, a strategy it cannot run) is refused at admission with a named reason and reported as `Blocked` through fleet sync. It is never discovered mid-run.

R-DYN is not met today, and the gap is larger than one missing provider. VERIFIED: the packages that read the release store at run time (`runtime/dataplane/internal/configprovider`, `runtime/dataplane/internal/split`) have no production importer; the engine role is assembled without an `AgentAdmitter` (`runtime/dataplane/engine_role.go`, `assemble`); the gateway serves a fixed agent id. A rollout therefore reaches the release store and changes nothing a running gateway or engine does. The slices that close this are phases C and D of [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) (slices 13 to 19). Slice 19, serving `goal_task` releases through the directory, is required, not optional (owner decision of the fix round, [ADR 0023][adr23]): the capability list exists for `goal_task` only, so R-DYN is not met without it; only its place in the sequence is open. The release tables are in the database the application roles of the gateway and the engine connect to; the roles read them when `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_ENGINE_ENVIRONMENT` are set (decided, TARGET).

### 4.4 Provided agents (deferred)

TARGET as a direction only, deferred; the design is OPEN ([ADR 0034](../../adr/0034-provided-agents.md)). Nothing is built. Robotelos will be able to offer one account's agent to every account. The ADR lists proposed properties (proposals, not decisions) and the open questions. Until a design is accepted, an agent is usable in its own account only.

## 5. Data plane

One binary runs the roles named in `ROBOTELOS_DATAPLANE_ROLES`: `gateway`, `engine`, and the legacy `dispatch` worker, which is also the default when the variable is empty. VERIFIED (`runtime/dataplane/roles.go`; [ADR 0011][adr11]).

### 5.1 Gateway

The gateway serves the conversation protocol to clients and channels, authenticates the principal, queues agent turns and delivers events. VERIFIED (`runtime/dataplane/gateway`, `protocol/server`). It serves one agent selected by `ROBOTELOS_GATEWAY_AGENT`: the goal agent under the fixed id `concierge`, or a mock. VERIFIED (`runtime/dataplane/gateway/agents.go`).

TARGET ([ADR 0023][adr23]): an agent directory in `protocol/server` that accepts an agent id that is not in the process configuration. It resolves agents only from the release store, for the principal's account, and routes a turn by the pinned strategy (`react` to the ReAct turn agent, `goal_task` to the goal agent). The directory changes a public type of `protocol/server`; its shape is design note D1 of the ReAct plan.

### 5.2 Engine

The engine claims a run with a fence epoch and a lease, computes one decision from committed state, commits it only if epoch, progress version and fact sequence are unchanged, and dispatches Operations through providers. VERIFIED (`runtime/dataplane/engine`). It connects to PostgreSQL as its own role (`robotelos_engine`). The catalog, the providers, the policy and the models of the engine role come from process configuration and code today. VERIFIED (`engine_role.go`: `catalogAndProviders`, `capabilityrules.New`).

The interpreter runs in the gateway and is shown the ids of the capabilities for orientation. The engine publishes what it offers when it starts (`engine.PublishOffer`, table `robotelos_engine_offer`), and the goal agent reads it on every turn (`engine.Offered`); the list grants nothing. While no engine has published one, or when it cannot be read, the gateway shows the list compiled into it. VERIFIED (robotelos/robotelos#886). The release capability list (section 8.2) replaces this when it is built.

Order of the claim (robotelos/robotelos#772): a run carries a class from its submission (`Request.Class`: interactive, the default, when a person's message started it; `background` when a schedule or an observation did). Among due runs the claim takes interactive runs first, then by due time; a background run that has been due longer than `Config.BackgroundWait` (default 30 s) is claimed by its due time like any other, so it cannot starve. A run woken only by a command (no due time) keeps its place. VERIFIED (`engine/claimclass.go`, `engine.go` RunOnce; `claimclass_integration_test.go`). Background work is a run of class `background` (the slots and notices of a standing goal, `SpawnDue`) and a run whose plan watches a source (a person started it, but nobody waits for its readings); a run with a pending command of a person is never background work. The unattended triggers of #294 and #597 submit their runs as `background` too.

TARGET: the engine admits every run to the release its conversation is pinned to (`engine.AgentAdmitter`, already an interface and implemented by `configprovider.ForEngine`, VERIFIED) and takes instructions, model, strategy, capability list, tools, skills and limits from it. *Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): for goals and standing goals the release is recorded at admission and the work moves to the eligible release at the start of a step; see the note in 3.4.*

### 5.3 Release store and the conversation's pin

The data database holds `compiled_releases` (artifact by digest), `serving_releases` (the pointer to the stable release and an optional candidate per account, agent and environment) and `conversation_releases` (the pin). VERIFIED (`db/data/migrations`). The first admission of a conversation chooses stable or candidate by the rollout's share and match over what the server knows about the conversation (channel, caller class, verified token labels, subject) and pins it; every later admission returns the same release however the rollout moves. VERIFIED as code and tests (`split.Router`, `configprovider.Provider`), not wired into a role (section 4.3). *Note (2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8): for goals and standing goals the release is recorded at admission and the work moves to the eligible release at the start of a step; see the note in 3.4.*

### 5.4 Connections and secrets in the data plane

TARGET ([ADR 0024][adr24]): a table `serving_connections` in the data chain, one row per account, agent, environment, release and MCP server, written by the release-store writer from `fleet.Item.Connections`; rows of a release stay while the release may be pinned. The credential is resolved in the engine only, from the secret reference, on every call. Today connections stop at the fleet item: the writer does not store them and the data plane has no secret resolver. VERIFIED (seven data migrations, none for connections).

### 5.5 Addressing, visibility and tenant isolation

TARGET ([ADR 0023][adr23]; owner decision O3 and the binding answer to design note D1):

1. **Tenant isolation by the caller's token.** The directory is asked for the principal's account; the store is read under a database role bound to one account by row-level security. An agent of another account is unknown, never forbidden.
2. **A client names the agent it talks to, and not every principal may reach every agent.** A personal agent is reachable only by its owner (`fleet.Item.AllowedPrincipal`, VERIFIED as a field carried to the release store by `db/data/migrations/20261119180000_serving_allowed_subject.sql`); a team agent by the members the rollout's selector admits.
3. **Visibility.** `public` agents are reachable by clients; `internal` agents are usable only as sub-agents and are never addressable by a client. The value is carried from the Control API through desired state and the fleet item to the serving row and the admission.
4. **Migration and defaults.** The migration that introduces the field in the data plane sets every existing agent with an active rollout to `public`, team agents and personal agents alike; for a personal agent the owner rule (`AllowedPrincipal`) stays as it is, so it remains reachable by its owner only. No deployed agent becomes unreachable (owner decisions O3 and O3-fix; [ADR 0023][adr23] decision 8). New agents default to `internal`. The field is explicit in the Control API and in the manifest. The unused column `agent_versions.visibility` (default `private`, no check constraint, VERIFIED) is dropped or documented as unused.

Sub-agent calls (`call_agent`) are out of scope of the first `react` round; they will read the same release store without the visibility filter. Whether a pinned sub-agent must itself be deployed in the environment is OPEN (section 12, item 9).

## 6. Durability and the Operation ledger

The Operation ledger is the only authority for progress ([ADR 0002][adr02]). No framework state, agent-local checkpoint or transcript is a source of truth. VERIFIED.

| Element | Table | Rule |
|---|---|---|
| Run | `robotelos_engine_runs` | Status `RUNNING`, `COMPLETED`, `PAUSED`; holds the request, the plan (for `goal_task`), epoch, owner, lease, progress version, fact sequence, wake time |
| Operation | `robotelos_engine_operations` | Key `(run_id, op_key)`; kind `model` or `capability`; states `AUTHORIZED`, `DISPATCHING`, `SUCCEEDED`, `FAILED`, `UNKNOWN`; `requested_digest` is the replay match; `idempotency_key` is sent on every attempt |
| Wait | `robotelos_engine_waits` | Approval and input waits, per run and node key, with an expiry |
| Command | `robotelos_engine_commands` | Durable commands from the application role (answer, approve, reject, replan, suspend, abandon) that the engine decides on |
| Plan revision | `robotelos_engine_plan_revisions` | Older plans of a run |
| Goal, goal event, fact | `robotelos_goals`, `robotelos_goal_events`, `robotelos_facts` | Goal lifecycle; facts written from declared outputs, scope `goal`; the values of a kept thing have the scope `resource` (section 8.5) |

All VERIFIED in `db/migrations`. The rules the code keeps:

1. **Intent before dispatch.** An Operation is committed `AUTHORIZED` before anything is sent.
2. **Fenced decisions.** A decision commits only on the epoch, progress version and fact sequence it was computed from. A fact (an Operation's result) is recorded whatever the epoch and bumps the fact sequence.
3. **`UNKNOWN` is honest.** A new epoch never sends again an Operation that was already `DISPATCHING`; its outcome becomes `UNKNOWN` and is resolved by provider evidence (`Lookup`, or the typed `OutcomeProvider` with `APPLIED`, `NOT_APPLIED`, `UNKNOWN`). Re-dispatch happens only for a retry-safe capability with no provider record. A refusal before any effect is `ErrRefused` and makes the Operation `FAILED`.
4. **Lease.** 75 seconds by default, set at the claim only; there is no heartbeat. VERIFIED (`engine.go`). Consequence: only short calls may sit behind `Provider.Invoke` (section 12, item 4).

How each strategy maps onto the ledger is in the comparison table of section 3.1 and, for `react`, in [ADR 0024][adr24]. `react` adds no engine table; it adds `serving_connections` to the release store.

**Identities.** The product invariant names Goal, Task, AgentExecution, AgentOperation, Effect, Conversation and TaskResult as distinct identities ([`docs/PRD.md`](../../PRD.md) section 3, item 1). [ADR 0026][adr26] maps them (owner decision O6, decided by the architect): a Goal is a row of `robotelos_goals`; the execution identity is the run; a Task is a step of the admitted plan, `(run_id, step key)`, with its state derived from the run's Operations; an Effect is a capability Operation, `(run_id, op_key)`, with its outcome; a TaskResult is that Operation's recorded result. Task and Effect get no tables of their own, and reads are projections over the ledger. VERIFIED as the state of the code; the doc-only packages `runtime/internal/tasks` and `runtime/internal/effects` were removed on 2026-11-27. The ADR lists four gaps to close on the existing tables and the conditions under which the decision is revisited (section 12, item 14).

**Recovery by provider.** Native: the provider honours the key and answers `Lookup`. HTTP with receipts: lookup by key. MCP: no lookup exists, so read-only calls retry and writing calls pause the run. Pure Wasm: no effect exists, so re-dispatch under the same key is safe. Sandbox agent: rebuilt from the ledger; a Substrate snapshot is a cache, never the truth. VERIFIED for the first two; TARGET for the others ([ADR 0022][adr22]).

## 7. Execution providers and sandboxes

### 7.1 Two abstractions and no third

| Abstraction | Interface | Role | State |
|---|---|---|---|
| Execution provider | `engine.Provider` (`Invoke`, `Lookup`) and the typed `engine.OutcomeProvider`; `runtime/dataplane/engine/types.go` | Runs one Operation | VERIFIED. `engine.Config.Providers` is a map by capability id. |
| Sandbox provider | `hosts.ExecutionHost` (`Ensure`, `Resume`, `Suspend`, `Inspect`, `Endpoint`); `runtime/dataplane/internal/execution/hosts/contracts.go` | Provisions and isolates a physical environment | VERIFIED as a contract with a Substrate adapter. Its production callers are the legacy dispatch paths only; `Suspend` has no production caller. |

They are not peer layers: the sandbox provider sits behind exactly one provider family, agent runs in a sandbox. No provider-selection layer is added; the two empty packages `runtime/internal/execution/providers` and `runtime/internal/execution/runs` (a doc comment each, VERIFIED) were removed on 2026-11-27. TARGET, decided ([ADR 0022][adr22]). `execution-sdk` was removed on 2026-11-27 and `agent-sdk` is not a supported surface (owner decision O5; [`sdk-strategy.md`](../sdk-strategy.md)).

### 7.2 Providers: built versus target

| Provider | What it runs | State |
|---|---|---|
| Native Go | Code in the engine build: `reminder.create` (`capabilities/reminders.go`), the platform reads and writes over the Control API (`capabilities/platform`), `agent.create_draft` (`capabilities/agentauthoring`), test capabilities | VERIFIED |
| Remote integration, HTTP with receipts | A remote service that honours the idempotency key and answers a lookup: `capabilities/reservation` for `restaurant.reserve` and `taxi.book` | VERIFIED |
| Remote integration, MCP, for `react` | The MCP tools pinned in the release, through a provider over `mcpclient` (one session per call, connect 5 s, call 60 s, egress policy) | TARGET ([ADR 0024][adr24]). `mcpclient` is built and used by the Control Plane only (VERIFIED). |
| Remote integration, MCP or HTTP, for a Semantic Capability | A capability whose implementation type is `mcp` or `http` | TARGET ([ADR 0019][adr19]) |
| Embedded Wasm | Pure functions: wazero directly, `wasip1`, JSON over stdio, no host functions; customer modules in a worker role without credentials, database or egress; hostile code inside a Substrate actor | TARGET, decided and deferred ([ADR 0022][adr22]): not before the capability resource exists and benchmarks B0 to B3 are measured. wazero is in the repository only under `harness/` for conformance (VERIFIED). |
| Stateful sandbox via Substrate | An agent run in an actor: `agent.run` as a child run with a durable wait, never a blocking `Invoke`; the engine suspends the actor when the run yields | TARGET ([ADR 0022][adr22]); needs the harness stream and a heartbeat or an asynchronous Operation state first |
| Remote Wasm | | Declared out ([ADR 0022][adr22]) |

Not adopted: runwasi, SpinKube, Extism, the Component Model and WIT. JSON Schema plus port types remain the only type system. The reasons and the triggers to revisit are in [EXECUTION-INFRASTRUCTURE-STUDY.md](EXECUTION-INFRASTRUCTURE-STUDY.md) sections 3 and 9. Every latency statement in that study is an upstream claim or an inference; nothing was measured.

One logical execution may land on several technologies: the run and its Operations are the execution, and no provider holds the run. VERIFIED as the mechanism; TARGET for the technologies beyond native and HTTP.

### 7.3 The harness message set and the step executor

A producer of agent behaviour speaks four messages to the engine: `Model` (ask the model), `Invoke` (run a tool or capability), `Emit` (say something), `Yield` (wait for a person). The engine turns each into Operations and waits. [ADR 0002][adr02] defines the set for a harness stream; [ADR 0021][adr21] decides that it is built first as an in-process step executor.

- TARGET: the message set as Go values in a small package (`runtime/dataplane/steps`), the executor as files of `runtime/dataplane/engine`, and `react` as the first producer. No Go interface named "strategy" is added: there is one producer, and an interface is added only at a real seam.
- TARGET, later: the remote harness is another transport of the same executor (a stream per claimed run and epoch to an actor). It needs a heartbeat or asynchronous Operation state, suspend on `Yield` and a stream contract.
- VERIFIED today: the Harness contract `api/proto/robotelos/harness/v1/harness.proto` is unary (`Start`, `Inspect`); the harness runtime is a prototype; none of the packages `steps`, `react`, `mcpconn`, `mcptools`, `reactagent`, `toolschema` exists; `(*Models).RequestTools` (`runtime/dataplane/models/tools.go`) has no production caller.

`goal_task` does not go through the step executor: its progression is the engine's existing step function over plan and tree. The executor is entered only for a run whose request says `react`.

## 8. Semantic Capability Layer and typed ports

The layer exists for `goal_task` only (O2). It answers three questions with data: what a capability promises (contract), which capabilities an agent may plan with (scope), and how one is run (implementation).

### 8.1 What exists: the contract and H1 to H4

`taskplanner.CapabilityDef` is the contract: id, version, description, input schema in a restricted profile, outputs, the outcome that makes a step count as done, kind (`QUERY` or `ACTION`), `RetrySafe`, `Approval` (when a step waits for the person's yes; an `ACTION` must declare it), `Serves`, and typed inputs and outputs. VERIFIED (`runtime/dataplane/planning/taskplanner/plan.go`). A declaration puts its settings in groups: `Input`, `Result`, `Rules`, `Effect` (the things it makes or ends) and `Repetition`, beside `Presents` for the widget. When a declaration is wrong, the start fails and names the capability and the group. In a stored catalog the settings stand beside each other without the groups. Nothing in it names a technology.

| Slice | Content | State |
|---|---|---|
| H1 | Typed ports (`PortType{Type, Of, FromPerson}`); the derivation `ExpandAnswer`; bindings in proposal, plan and step; the engine resolves a binding at dispatch and records the resolved input | VERIFIED (ledger row E18) |
| H2 | Types on the platform capabilities: reads produce version facts, writes consume them | VERIFIED (`capabilities/platform/catalog.go`) |
| H3 | Effects as Goal criteria for derived steps; a precondition nothing produces becomes a question or a capability gap | VERIFIED |
| H4 | Progressive disclosure: above 20 offered capabilities (`SelectionThreshold`) the model chooses at most 6 (`MaxSelection`) from a one-line index, and the planning call holds only the contracts of the choice and of what its typed inputs need | VERIFIED (ledger row E19: 42 of 42 choices on 31 capabilities with qwen3:8b) |
| H5 | The index by release and policy; planning to the next domain boundary | Not built. The first half is TARGET now (section 8.2); the second is deferred (card D3). |

H1 to H4 are accepted with the evidence caveats of [ADR 0027][adr27]: the threshold of 20 has no source (the quantified sweeps in the literature start at 46 to 49 tools, and one result shows selection hurting when a small set was enough), a selection stage with imperfect recall becomes the ceiling of everything after it, and typed-port derivation over enterprise APIs is unmeasured in the literature.

The catalog is code today: ten domain capabilities as Go literals (`runtime/dataplane/capabilities/registry.go`: a reminder, a table, a taxi, web search, offers, venues and the four that manage schedules), each offered only where it has a provider, the platform capabilities and `agent.create_draft` added when the engine has a Control API address and a delegation key, and test capabilities behind a flag. One catalog per engine process; the policy allows every account every capability. VERIFIED (`engine_role.go`). There is no capability table in any migration chain and no capability graph in PostgreSQL. Only version fences are typed; the domain capabilities carry no port types, and entity ids are untyped inputs the model must write.

### 8.2 Target, step one: the release capability list

TARGET (owner decision O8, [ADR 0019][adr19]): an agent version names the ids of the capabilities it may use; the release carries the list for `goal_task`; the engine intersects its catalog with the list before selection and planning and freezes the result with the planning Operation, as it freezes the catalog today. An agent without a capability never sees it in an index and never runs it. A narrow agent stays under the selection threshold and plans in one call. The contracts and the providers stay compiled in at this step. Proof to build: "an agent without the group never sees or runs its capabilities".

### 8.3 Target, step two: the Capability resource

TARGET ([ADR 0019][adr19]; planned next after step one and before any Wasm work, a priority given by owner decision O14). The first implementation type of this step is `mcp`, a capability implemented by an MCP tool over the shared connection layer of section 3.4 (decision 3a there, tasks S2-1 to S2-6). The step adds a `Capability` control-plane resource, versioned like every other dependency, with the contract of 8.1 and a typed implementation part (`native`, `mcp`, `http`, later `wasm` and `agent`). The compiler derives or checks structural facts from the implementation type so that an author cannot claim what the technology cannot keep (a pure Wasm function is `QUERY` and retry-safe; an MCP tool is retry-safe only when read-only). Resolution happens at release compile, not at run time: the release carries the capabilities with contract and implementation, a run pins the release and therefore its catalog. Providers for release-bound capabilities are keyed by implementation type, with the implementation handed to the provider in the call. A per-account execution policy says which implementation types and limits an account may use.

Decided in that ADR: an agent version pins capability version ids in step two, and there is no stored graph; the catalog is a list of contracts, and adjacency over typed ports is derived when a plan is made. OPEN there and blocking step two only: the mapping from an MCP tool to a contract, which needs an owner-declared outcome and outputs because an MCP tool declares neither (section 12, item 5), which must be answered before the `mcp` increment is built, and the per-account policy.

### 8.4 Rules

- Semantic types are declared data on the contract, never inferred from names. VERIFIED.
- Every deterministic mechanism is keyed on declared contract data (`Outcome`, `InputTypes`, `OutputTypes`, `Approval`, `RetrySafe`, `Serves`), never on words of a language (rule P26, O12). VERIFIED for the planner, the derivation, the tree and the engine. TARGET for the platform as a whole: three places outside them hold words of a language today (section 1, rule 3).
- There is no fallback to the full catalog: a request no offered capability covers is unsupported or a question. VERIFIED.
- A capability description is prompt text. It is trusted today because the owner of the code writes it (`plan.go`); with customer-published capabilities it becomes tenant-authored and must stay scoped to that tenant's releases and never enter a shared catalog. TARGET.

### 8.5 Target: the thing graph

TARGET, slices 1 to 3 built ([ADR 0059][adr59], accepted 2026-12-25): things and their identity (`engine/things.go`) the relation `for` to an earlier thing (`engine/refer.go`), what can be done with a thing by its type (`engine/resolve.go`) and what a change concerns (`engine/affected.go`), off by default. What a capability returns is kept as a thing with an identity, so that a later goal can refer to it and a change to it reaches what rests on it. It exists for `goal_task` only.

| | Capability graph | Thing graph |
|---|---|---|
| Holds | which kinds of capability fit together | concrete things: this booking, this ride |
| Comes from | the contracts of the catalog | results of capabilities, by the declaration of their owner; never extracted by a model |
| Lives in | memory, derived for each plan (section 8.3) | PostgreSQL: things and their relations; kept values in `robotelos_facts`, scope `resource` |

- The type joins the two: which capabilities accept a thing is derived from its type, and code fills its identifier.
- There are three relations, `for`, `part_of` and `read_from`. For a relation between goals the model picks from a short list that code offers, and never writes an identifier.
- A change leads to a question, never to an action without a yes.
- Little is copied. The source stays the authority, and a value that may have changed is read again before use, where a capability can read it.
- At first a thing is visible only to its owner and the agent that made it.
- Limits: nothing read from mail, documents or the web before robotelos/robotelos#773 is decided, and things are kept outside `local` and `dev` only with a retention period (ADR 0066). The Operation ledger stays the authority for what happened (section 6).

The slices, their tests and the rule for when to stop are in the ADR.

## 9. Security and credentials

The engine is the Broker: it holds model keys and capability credentials, and every effect Robotelos accounts for goes through an Operation ([ADR 0002][adr02] decision 5). No credential is placed in a model context, a prompt, a log, a trace or a harness.

| Concern | Mechanism | State |
|---|---|---|
| Tenant isolation in storage | Explicit `account_id` on every tenant row; row-level security in all three migration chains; separate database roles for the application and the engine | VERIFIED ([`rls-multitenancy.md`](../rls-multitenancy.md), `db/AGENTS.md`) |
| Who the engine acts for | `engine.Call.Principal` carries the principal that sent the message; a personal agent admits only its owner | VERIFIED |
| Acting for a person at the Control API | A short-lived delegation assertion signed by the engine per attempt, with account, subject, run, operation key and a method allow-list. The Control API evaluates the subject's current permissions in its own transaction, so a revoked membership blocks the next attempt. | VERIFIED (`runtime/internal/domain/delegation`; [ADR 0029][adr29], approved 2026-11-22 as ADR-MA-009). Open there: provisioning and rotation of the engine's key; an alternative for customers who forbid a second signer. |
| Credentials of MCP servers with their own credential | Secret reference in the MCP binding; resolved in the engine through a `SecretResolver`, first implementation a file per reference under a mounted directory, read on every call | TARGET ([ADR 0024][adr24]; [ADR 0005][adr05] and [ADR 0016][adr16] for the backends) |
| MCP servers that need the user's token (`forwardUserToken`) | Round one: the call is settled as failed with reason `needs_live_session` and the server is never called. A user token is never stored. | TARGET ([ADR 0024][adr24]) |
| Delegated credentials for such servers across a durable run | A broker with a declared credential source per binding | PROPOSED and OPEN: [ADR 0025][adr25]. It must also settle the difference to ADR-MA-009 proposal point 2, which wanted a durable obligation instead of a failed tool result (section 12, item 8). |
| Egress | `mcpclient.Policy` (allow and deny rules, limits), validated at start | VERIFIED in the Control Plane; TARGET for the engine role |
| Approvals | Bound to a fingerprint of release, tool or capability version and canonical arguments; the model cannot set the need for approval; expiry by the engine's wait | VERIFIED for `goal_task`; TARGET for `react` |
| Authorization of use | `taskplanner.Policy.Authorize` with account, person, capability, class and tool, before planning and before every dispatch | VERIFIED: rules per account in the data database (`runtime/dataplane/capabilityrules`, [ADR 0035](../../adr/0035-fine-grained-authorization.md)); their delivery from the control plane is TARGET |
| Embedded Wasm | Not a VM boundary: customer modules never run in the engine process (section 7.2) | TARGET ([ADR 0022][adr22]) |
| Sandboxes | The engine is the only identity allowed to reach an actor; an actor holds no credentials because a snapshot contains its memory; direct egress only to hosts a policy names, recorded as not accounted for by the ledger | TARGET ([ADR 0022][adr22]). Substrate behaviour is an assumption until verified on a live cluster. |
| Artifact integrity | Digest in the release, verified at publish, at fleet delivery and at load | VERIFIED for release text (`fleet.VerifyDigest`); TARGET for Wasm bytes |
| Tenant-authored text reaching a model | Tool descriptions and skill content are scoped to the tenant's own release and never logged | TARGET |

A single index of all security decisions across the repository is proposed for `docs/architecture/security.md`; it does not exist yet.

## 10. Observability

The rules are [ADR 0006][adr06] and [`observability.md`](../observability.md), which is also the authority for instrument names and attributes: the OpenTelemetry API only in core packages, a closed list of allowed metric attribute keys (`runtime/internal/obs`), low-cardinality values, no payloads, prompts, model text or credentials in spans, metrics or logs. VERIFIED. The SDK is installed by `otelsetup` for every data-plane role.

- **Traces today.** Each claim of a run is a root span `robotelos.run.process` linked to the request trace through the run row's `traceparent`; each Operation is a child `robotelos.operation <capability>`. No span context is stored per attempt. VERIFIED (`runtime/dataplane/engine/telemetry.go`).
- **Traces, target** (owner decision D4-fix of 2026-11-25, recorded with [ADR 0024][adr24]): one trace per run with attempt links, for both strategies. A run gets a run-level trace context when it is submitted; each claim's span is a child of it; each Operation attempt records its span context, so a retry links to the attempt before it. This needs one additive, nullable column for the span context on `robotelos_engine_operations`. The run row's `traceparent` stays the link to the request trace. TARGET.
- **Metrics today.** Engine runs and Operations by capability and state, `UNKNOWN` Operations, waits, replans, model calls and duration by role and provider. VERIFIED (`runtime/dataplane/engine/telemetry.go`, `runtime/dataplane/models/telemetry.go`).
- **Partly built, and first to complete (card D0).** Since 2026-12-13 each successful model call records the tokens its provider reports as `gen_ai.client.token.usage` (robotelos/robotelos#464); the column `usage` exists, but nothing writes it, so tokens are not stored per Operation. TARGET: the histogram `gen_ai.client.token.usage` with the one new allowed key `gen_ai.token.type`, and the usage of every model Operation in a nullable column `usage` of `robotelos_engine_operations`, so that tokens per goal is one ledger query for both strategies (decided by default, E-Q2). The usage is never a member of `result`: the planner's result is the model's raw answer, handed on and decoded strictly, so an extra member would break planning (VERIFIED: `runtime/dataplane/engine/planning.go`, `runtime/dataplane/planning/taskplanner/answer.go`). `NULL` means the provider reported no usage; absent is not zero. Field names are fixed in [`measurement-design.md`](../measurement-design.md).
- **`react` instruments.** Steps per run, tool calls by `robotelos.tool.kind` and outcome, stops by reason, skill fetches, unavailable MCP servers; the duration of a tool call is read from the engine's Operation duration instrument, not from an instrument of its own. TARGET ([REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) section 3.13).
- **Never a metric attribute:** a tool, server, capability or account name of a tenant, or a model name (model names come from tenants' releases). The model matrix lives in result files.
- **Proof.** Every behaviour slice ships a telemetry test with `runtime/internal/testsupport/obstest` that asserts the value, no unbounded attribute and no leak of a planted argument or secret.

## 11. Evaluation

The single authority for metrics, the benchmark protocol, baselines and the measurement ledger is [`measurement-design.md`](../measurement-design.md); the decision record is [ADR 0028][adr28]. The test layers are in [`test-pyramid.md`](../test-pyramid.md), the scenarios in [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md).

### 11.1 Two lanes that are never merged

Deterministic acceptance uses a scripted model at the model boundary with real PostgreSQL, the real engine and real providers or their stubs; it proves behaviour. The live lane uses real models; it measures quality and latency and proves nothing about determinism. VERIFIED as two lanes (`runtime/internal/suites/scenarios`, `evalkit/e2e`, `evalkit`). A result of one lane is never reported as a result of the other.

### 11.2 Comparing the strategies

TARGET ([ADR 0020][adr20], [ADR 0028][adr28]): `goal_task` and `react` are measured on the same tasks, with the same model, the same authorization, approval rules, ledger, budgets and fault suite. Protection is never relaxed to make one side look better. Success is reported as pass^k with intervals (k = 5 for a gate, k = 3 for the model matrix, decided by default), cost as model calls and tokens per task, and outcome correctness separately from cost. The hypothesis under test is that the gap between a small and a large model is smaller under `goal_task` than under `react`. The literature gives no clear prediction for it (hypothesis T9 of the research review), so it is a measurement to make, not a property to claim.

Preconditions that do not hold yet: `react` is not built; tokens are counted as the metric `gen_ai.client.token.usage`, on the call's span and per conversation turn (`robotelos.turn.model.tokens`, only calls made in the process that runs the turn), but not per Operation or run (the column `usage` exists, nothing writes it); and the two strategies do not record the same share of their model calls in the ledger (section 12, item 3).

### 11.3 Small and edge models

The measurements run on the owner's development machine with qwen3:8b as the reference model (owner decision O9). OPEN: the tags of the small-model matrix (about 1B, 2B, 4B) and the edge device are still to be named by the owner.

What the evidence supports, and where it stops (research review of 2026-11-25; the caveats are recorded in [ADR 0027][adr27]):

- Supported: state and progression held by code; code validators rather than model self-checks; showing a small model fewer tools; constrained output for syntax; deriving dependency edges in code, because models wire dependencies far worse than they pick tools.
- Not supported by any primary source: that an untuned 1 to 8B model reaches large-model reliability on multi-step tool use through architecture alone. The design goal is a hypothesis to be measured. What closed the gap in the literature was, first of all, fine-tuning on the tool set, which is not planned here.
- Unsourced in the design: the selection threshold of about 20, the rule "plan only to the next boundary", and the two-call form of index then contracts.
- Measured in this repository (ledger rows E07 and E19): the planner on 78 cases with qwen3:8b needed one call in 149 of 156 runs; the selector chose right in 42 of 42 cases on 31 capabilities. These are single-machine results without a seed and without an A/A noise measurement.

### 11.4 Sources

The normative source for the Goal Manager, Task Planner and Behavior Tree design is the owner's book *Building Reliable and Durable AI Agents* (subtitle: *Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems: Lessons from robotics and game AI*). It is not public, so a citation gives title and chapter only (owner decision O10). The rules the code depends on are copied into sections 1, 3.2, 6 and 8.4. OPEN: the chapter numbers, because the local manuscript is being renumbered; this document cites topics.

Earlier documents attributed rules to research papers that the papers do not contain; [ADR 0027][adr27] records the corrections. In short: a citation of H-AIM/EmboTeam (arXiv 2601.11063) must pin the version, because the method changed between v2 and v3; backward search for a producing capability, progressive disclosure and the boundary rule come from an internal source input that cites no paper; and the reactivity results of the behavior tree literature do not apply inside Robotelos's memory sequences, which exist because external effects cannot be repeated.

## 12. Deficiencies and open decisions

These are deficiencies of the architecture or decisions it still lacks. They are separate from implementation gaps (section 13), where the target is sound and the code lags.

| # | Deficiency or open decision | Evidence | Recommendation | Where it is decided |
|---|---|---|---|---|
| 1 | **The two strategies share the engine's provider map and policy interface; their separation rests on keys.** Decided (architect, review finding M12): disjoint keys and separate policy questions, no second field (section 3.4). Not built: nothing yet refuses a capability id equal to a reserved `react` key, and the interface is declared as `taskplanner.Policy`, which names a platform seam after one strategy. | `runtime/dataplane/engine/types.go` (`Config.Policy`, `Config.Providers`); [ADR 0020][adr20] decision 10; [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) 3.10 | Build the registry refusal and the policy tests of ADR 0020 before the goal path gets an `mcp` implementation. Open: the spelling of the goal-path namespace (ADR 0019 task S2-5). | [ADR 0020][adr20] decision 10, [ADR 0019][adr19] stage 2 |
| 2 | **Comparability needs both strategies served the same way.** Decided in the fix round: serving `goal_task` releases through the directory (slice 19) is required. Until it is built, a comparison would run `react` from a release and `goal_task` from process configuration: different model source, different admission. | Section 4.3; `engine_role.go` | Record no strategy comparison before slice 19 and the engine admitter in the engine role are built. | [ADR 0023][adr23], [ADR 0028][adr28] |
| 3 | **The ledger does not see the same share of model calls in both strategies.** In `goal_task` only planner and selector calls are Operations; interpreter, chooser and narrator calls are visible only as aggregate metrics. In `react` every model step is an Operation. "Model calls per task" read from the ledger would undercount `goal_task`. | `runtime/dataplane/engine/planning.go` (`Kind: "model", Capability: "planner"`); measurement review finding 3 | Define the comparison metric on telemetry per turn and per run, or record the conversational calls; decide before the first comparison baseline. | [ADR 0028][adr28] |
| 4 | **A 75 second lease without a heartbeat bounds every provider call.** A run that outlives its lease is claimed again and an in-flight writing call becomes `UNKNOWN`. Round one is decided: the engine gives the claim back after every external call and there is no heartbeat (design note D3, accepted by the owner on 2026-11-25). Still open: the remote harness and any long tool need a heartbeat or an asynchronous Operation state, which changes the goal path too. | `engine.go` (lease set at the claim only); plan 3.6; study F3 | Decide heartbeat versus asynchronous Operation state before the remote harness. | [ADR 0024][adr24] decision 5; later an amendment of [ADR 0002][adr02] |
| 5 | **One MCP tool, two descriptions.** A release tool definition has a name, a schema and a read-only flag; a capability contract needs an outcome and outputs, and the registry refuses a capability without them. A goal-path capability implemented by an MCP tool therefore needs an owner-declared outcome, and read-only status and approval need would have two sources of truth. | `taskplanner/registry.go`; planning review section 4 | One mapping function from the tool definition (read-only to kind and retry safety, approval flag to `RequiresApproval`) plus the declared outcome; the capability is the only source for the goal path. | [ADR 0019][adr19] open point 4 |
| 6 | **`max_steps` has two defaults and neither is enforced.** The proto comment and the column default say 20; the decision of 2026-11-25 says 10 (cap 50); the service stores null and no reader applies a default. | `platform.proto` (comment on `max_steps`); `compile.go` | Apply 10 in one place (admission) and change the comment and the column default to match. | [ADR 0020][adr20] decision 7 |
| 7 | **Per-request model provider versus one provider per process.** Genkit is opened once per process with one provider and one key. A release that names another provider cannot run without a configuration change, which contradicts R-DYN; such a release is `Blocked` until spike SP3 decides how far per-request selection can go. | Plan 1a, known gap; `runtime/dataplane/models/models.go` | Run SP3 before the model-from-release slices; record the accepted limit in the ADR. | [ADR 0024][adr24] |
| 8 | **Two rules for a `forwardUserToken` server after the live session.** Proposal point 2 of the former ADR-MA-009 opens a durable obligation asking the person to continue from a live session; the ReAct plan settles the call as failed and lets the model continue. | [ROBOTELOS-AGENT-ADRS.md](ROBOTELOS-AGENT-ADRS.md) section 4, ADR-MA-009 proposal 2; plan Q7, 3.10 | Record the plan's rule as round one and the obligation as the target of the broker track. | [ADR 0025][adr25] |
| 9 | **Sub-agents and visibility.** An agent release pins sub-agent releases and the release carries them by digest, while `call_agent` is out of scope. Whether a pinned sub-agent must itself be deployed in the environment, and how an `internal` agent is admitted for a sub-agent call, is not stated. | `platform.proto` (`sub_agent_version_ids`); `compile.go` (`subAgents`); plan D1 answer | Decide before the remote harness track; not urgent. | [ADR 0023][adr23] |
| 10 | **The key `m<k>` means two things.** A planning call in `goal_task` (capability `planner`) and a model step in `react` (capability `model.step`). | Section 3.1 | Keep the keys; state the rule that queries filter on `capability`; add it to the measurement queries. | [ADR 0024][adr24], [ADR 0028][adr28] |
| 11 | **Runs that count as open work until the person drops them.** A run of either strategy (`goal_task` or `react`) that stopped by itself, after a refusal or an outcome that is not known, stays `PAUSED`, and its goal stays `ACTIVE`; every run waiting for an approval counts toward the limit of five until it expires. The second part is accepted (design note D2). For the first, the person who started the run can now drop it ([robotelos/robotelos#291](https://github.com/robotelos/robotelos/issues/291)): the stop (`ABANDON`) is the only wish a paused run takes unless it is revisable, the engine claims the paused run only to apply it, abandons the goal and ends the run as `CANCELLED` after one report. An Operation left `UNKNOWN` stays `UNKNOWN` in the cancelled run and the report says it may have happened (consistent with [ADR 0002][adr02] decision 7). A run that stopped by itself goes on only if it is revisable, through its starter's change of the plan (#293); nothing else resumes, retries or revises it. Still open: whether a run without a goal ends by itself after its stop report. | `engine/submit.go` (`MaxOpenGoals = 5`); `engine/abandon.go`; [ADR 0024][adr24] decision 9 | Keep the stop as the way out; decide later whether a goal-less run ends as cancelled after its stop report. | [ADR 0024][adr24] *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): the limit of five goes; until built, waiting runs still count toward it.* |
| 12 | **Untyped execution parameters.** A tool deadline the engine enforces is read from the free-form `runtime_behavior`; `execution_type: state_machine` is a carried-over setting with no Go runtime meaning (decided by default, B-Q8) that overlaps `strategy`. | `platform.proto` (`runtime_behavior`, `execution_type`) | Validate at publish the keys of `runtime_behavior` the runtime reads; refuse `state_machine` for new agents once no draft uses it. | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) |
| 13 | **The product text promises reactive behaviour that the tree does not have.** [`docs/PRD.md`](../../PRD.md) 5.2 and 5.3 speak of reactive re-evaluation on relevant facts and of conditions over facts. The tree reads Operation outcomes only and has no condition node. The research review found the pay-off of reactivity supported only in robotics and games, where a condition check is cheap; here it is a remote call. | `planning/behavior/behavior.go`; research review section 2 | Keep the deferral. Build a guard with the first scenario that needs one (an external state change), and measure the extra reads. Do not describe the tree as reactive until then. | [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) |
| 14 | **Four gaps of the ledger as the only store of tasks and effects.** (a) The retention purge does not cover the engine tables. (b) The application role cannot read a redacted summary of an effect. (c) The provider's evidence reference is required and then dropped. (d) An Operation row holds its latest state, not its transitions. | [ADR 0026][adr26] decision 5 | Close (b), (c) and (d) on the existing tables. **Gap (a) is OPEN and an owner gate: it is not to be built now.** The purge is asked for only by [ADR 0004][adr04], which is Proposed, and the owner's standing rule is that schema changes are additive and forward-only and data is not deleted (`db/AGENTS.md`). | The owner, for (a); [ADR 0026][adr26] for the rest |
| 15 | **Provenance of a value is lost at admission.** The planner's answer carries source, quote and confidence; the admitted step has no provenance field, and facts have no provenance class or validity. Context fill and audit of "who said this" depend on it. | `taskplanner/plan.go` (`Step`); planning review 2.1 | Carry provenance on the step (it is in the digest) when the context-fill prototype starts. | [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md) |
| 16 | **The planner and the selector see no conversation history.** `PlanningInput.History` exists and is never set; a short follow-up such as "the second one" has nothing to refer to. | `taskplanner/render.go`; `engine/planning.go` | Prototype history for the selector first; measure. | [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md) |

## 13. Implementation gaps

The target is sound and the code lags. The list with evidence and the plan for each gap is [ROBOTELOS-AGENT-CURRENT-STATE.md](ROBOTELOS-AGENT-CURRENT-STATE.md) section 4. The three that block most of the target are: the data-plane roles do not read the release store (R-DYN, section 4.3); the `react` runtime does not exist; and tokens are not stored per Operation or run, and not every model call is an Operation in the ledger, so no change and no comparison can be judged on cost per task.

## 14. Not in the target now

Goal relations and shared facts across goals, beyond the thing graph of section 8.5 ([ADR 0059][adr59]); hierarchical planning; guards and the repair ladder; parallel dispatch of independent steps; a judge model or self-critique of plans; a difficulty router or model cascade; sub-agent calls; guardrail processors; argument edits in approvals; token streaming; an MCP session cache (benchmark B3 decides); OAuth for MCP; workspace agents with checkpoints (an ADR before that phase); the Component Model; runwasi. Each is either deferred with a named trigger or rejected, in [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) section 10 or [ADR 0022][adr22].

[adr02]: ../../adr/0002-engine-owned-progression-and-operation-ledger.md
[adr04]: ../../adr/0004-retention-erasure-and-gdpr.md
[adr05]: ../../adr/0005-aws-secrets-and-credential-encryption.md
[adr06]: ../../adr/0006-opentelemetry-api-in-core-packages.md
[adr09]: ../../adr/0009-genkit-for-model-access-tools-and-skills.md
[adr11]: ../../adr/0011-two-servers-control-and-data-plane.md
[adr12]: ../../adr/0012-react-web-and-go-backend.md
[adr14]: ../../adr/0014-shared-runtime-pools-no-workload-per-agent.md
[adr15]: ../../adr/0015-fleet-sync-watch-manifest-and-observation-streams.md
[adr16]: ../../adr/0016-openbao-as-portable-secrets-backend.md
[adr18]: ../../adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md
[adr19]: ../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md
[adr20]: ../../adr/0020-two-execution-strategies-goal-task-and-react.md
[adr21]: ../../adr/0021-in-process-step-executor-and-the-harness-message-set.md
[adr22]: ../../adr/0022-execution-providers-sandboxes-and-webassembly.md
[adr23]: ../../adr/0023-agent-visibility-addressing-and-tenant-isolation.md
[adr24]: ../../adr/0024-react-on-the-operation-ledger.md
[adr25]: ../../adr/0025-delegated-credentials-for-mcp-servers.md
[adr26]: ../../adr/0026-persistence-of-task-and-effect.md
[adr27]: ../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md
[adr28]: ../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md
[adr29]: ../../adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md
[adr30]: ../../adr/0030-built-in-agent-as-platform-customer-and-one-goal-authority.md
[adr52]: ../../adr/0052-unattended-work-observations-standing-goals-and-successors.md
[adr53]: ../../adr/0053-read-state-and-stale-notifications.md
[adr54]: ../../adr/0054-widgets-generated-from-capability-results.md
[adr59]: ../../adr/0059-a-graph-of-the-things-capabilities-return.md
