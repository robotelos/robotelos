# ADR 0020: Two execution strategies, `goal_task` and `react`: separate and comparable

- **Status:** Accepted, 2026-11-25. Decision O2 of the project owner in the architecture consolidation, together with the owner's answers Q0 to Q13 to the ReAct plan of the same day. The strategy field itself was decided on 2026-11-22 (ADR-MA-003). **Amended in the fix round of 2026-11-25:** owner decision O14 (the connection layer is shared, catalog and policy are not; decision 9) and the architect's decision on the engine's seams (decision 10, review finding M12); open points 2 and 3 are answered.
- **Implemented:** partly. The strategy field, its default, its pin in the release and the refusal of `react` on the data plane are built. The `react` runtime is not built (ADR 0021, ADR 0024). The separation rules of decision 3 are TARGET for everything that does not exist yet. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Which execution strategies an agent can have, what each one may see and use, what they share, and how a release pins the choice. Not the mechanics of the `react` loop on the ledger (ADR 0021, ADR 0024), not the planner (ADR 0027), not the capability resource (ADR 0019).
- **Depends on:** ADR 0002 (the engine owns progression), ADR 0009 (Genkit for model access), ADR 0013 (the release is the configuration).
- **Supersedes:** ADR-MA-003 (carried, with the refusal rule reworded). In `REACT-STRATEGY-PLAN.md`: decision S-b ("keyed by its binding type, shared with the goal path"), the last sentence of section 3.10 ("one check for the binding type, shared with the goal path later") and the seam of track T2 for ReAct. In `EXECUTION-INFRASTRUCTURE-STUDY.md`: the last paragraph of section 10 ("share one provider and one policy check") and the part of ADR-X2 that keys one provider by binding type for both paths. In report D section 4: item 1 ("both meet at one policy check").
- **Evidence:** read on 2026-11-25, nothing executed: `api/proto/robotelos/controlplane/v1/platform.proto` (`AgentStrategy`, `strategy`, `max_steps`, `execution_type`), `db/control/migrations/20261121123000_agent_execution_strategy.sql`, `runtime/controlplane/agents/agents.go` (strategy validation and default), `runtime/controlplane/releases/compile.go` (`SchemaVersion = 4`, strategy in `settings`), `fleet/types.go` (`ReleaseStrategy`), `fleet/agent.go`, `runtime/dataplane/internal/split/router.go`, `runtime/dataplane/internal/configprovider/provider.go`. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** Robotelos had one execution path (goal, plan, behavior tree over capabilities). The owner wanted a second one that developers already know, a model loop with tools. Sharing machinery between the two would have made them impossible to compare.

**Options.**

- One universal loop
- Strategy inferred from name or prompt
- One shared provider and policy per binding type
- Two separate strategies chosen by one field

**Decision.** Agents choose `goal_task` or `react` with one field, and the immutable release pins it. The two strategies share the engine and ledger but no strategy-specific machinery, so they can be compared on the same tasks.

## Context

Robotelos has one built execution path: a Goal Manager, a Task Planner and a Behavior Tree over semantic capabilities (`goal_task`). The owner wants a second one that most developers already know: a model loop with Skills and MCP tools (`react`), ported from the TypeScript runtime of the earlier version.

The first plan for it shared machinery between the two: a tool Operation "keyed by its binding type (`mcp`), shared with the goal path", and one policy check per binding type for both. That sharing would have made an MCP tool of a ReAct agent and a capability of a goal agent the same catalog entry behind the same provider. The owner decided against it: the two strategies exist so that they can be **compared on the same tasks**, and a comparison needs two things that stay what they are.

What is built (VERIFIED): the Control API accepts `goal_task` or `react`; an omitted strategy is stored as `goal_task`; the compiler writes the effective strategy into the release settings; `fleet.ReleaseStrategy` reads it and treats releases of earlier schemas as `goal_task`. Four places refuse a `react` release today as "not wired for execution": the fleet agent reports it `Blocked` (stable and candidate), the split router refuses it (stable, candidate and pinned), `configprovider` refuses it at admission, and `RunTurn` refuses it. Publish-time admission of `react` releases is built in the control plane. The data plane has its run-time refusal rules behind those closed gates: `split.CheckRunnable` (used by the router and by `configprovider.Admit`) reads a `react` release with `releaseadmit.Read` and `CheckReact` and refuses it, with an error that also matches `split.ErrReactRefused` and `fleet.ErrUnsupportedStrategy`, when it carries skills, a model `secretRef`, a server that forwards the user token or a model server address, when a field cannot be read, or when `CheckReact` refuses it. A refused release is therefore never pinned and a refused candidate falls back to the stable release. A clean `react` release is still refused as not wired. The gates are lifted, and the refusal "the release model is not the process model" is added at run start (cached per digest, as the check reads the whole artifact), in a later slice (#470). The same slice refuses an MCP server that carries a credential: iteration 1 allows only `authType` none without a secret reference, and `CheckReact` does not refuse that yet.

## Decision

1. **Two strategies, one scalar field.** `strategy` is `goal_task` or `react`. There is no strategy object and no per-strategy contract version; parameters live in the existing spec fields (`max_steps`, named keys of `runtime_behavior`). An omitted strategy resolves to `goal_task` when the draft is stored, and the immutable release pins the effective choice. Releases of schemas 1 to 3 pinned none; they keep running as `goal_task`, and their artifacts and digests are never rewritten.

2. **What each strategy is.**

   | | `goal_task` | `react` |
   |---|---|---|
   | Who decides the next step | Code: the plan, lowered to a Behavior Tree, evaluated over committed Operations | The model, one step at a time, inside a bounded loop the engine owns |
   | What the model is shown | An index of semantic capabilities, then the contracts of the chosen ones (ADR 0027) | The Skills and the MCP tools of the pinned release |
   | Vocabulary | Semantic capabilities with typed ports; Goals, Tasks | Skills (instruction text that may narrow the tools of a run) and tools |
   | Comes from | The capability catalog, limited by the release list (ADR 0019) | `skills[]` and `tools[]` of the release |
   | Text to the person | Narrated from facts and checked | The model's answer verbatim; stop messages narrated |

3. **They are separate.** A `react` run never sees semantic capabilities, the capability catalog, typed ports or the port graph. A `goal_task` run never sees the release's `tools[]` as tools and runs no tool loop. Neither falls through into the other: a goal plan that cannot be made does not become a tool loop, and a ReAct run gets no planner, derivation or tree. No provider registration, policy decision or catalog entry is shared between them. A capability of the goal path may be implemented by an MCP tool through its own implementation entry (ADR 0019 decision 3a); that does not make the tool a `react` tool. What may be shared below the strategies is listed in decision 9.

4. **They are comparable.** Both run on the same engine and the same Operation ledger, under the same fencing, `UNKNOWN` rule, approval obligations, release pinning, tenant isolation and telemetry rules. Both can be given the same task, the same model and the same sandbox effects, and are measured by the same protocol (ADR 0028). What is shared is the platform under the strategy, not the strategy's vocabulary.

5. **The strategy of a run is data on the run.** It is read from the admitted release and written on the run's request by the submitter; nothing infers it from a capability name, an agent name or a prompt.

6. **A strategy the data plane cannot run is refused at admission**, with a named reason, and the release is reported `Blocked` through fleet sync. It is never discovered in the middle of a run. `react` is refused in this way until its runtime exists; the refusal is lifted gate by gate as the runtime is built. A gate is lifted only when the process behind it can run a `react` release end to end; the fleet agent's gate, which makes a rollout report as active, is the last.

7. **`max_steps`: default 10, cap 50** (owner's answer Q6 and consolidation default B-Q6), applied in one place at admission. At the limit the model gets one last step without tools.

8. **`execution_type: state_machine` is a setting carried over from the TypeScript product with no meaning in the Go runtime.** Such an agent chooses no strategy and runs as `goal_task`; an explicit strategy next to `state_machine` is invalid (built).

9. **The connection layer is shared (owner decision O14).** An MCP server is connected once. Shared by both strategies: the MCP server resource and its deployment binding in the control plane; the serving connection row and the secret reference on the data plane (ADR 0024 decision 6); the secret resolver (ADR 0024 decision 7); the transport library `runtime/internal/mcpclient` with its egress policy and limits (in the shared layer `runtime/internal`, because both planes use it; moved there from the control plane for #470); and the runner that performs one call for a given server pin, tool, arguments and deadline. `react` addresses a tool directly (`tools[]`); `goal_task` addresses a capability whose implementation points to the same tool (ADR 0019 decision 3a). Each strategy keeps its own catalog, its own provider key and its own policy check ("which tools may this agent use", "which capabilities may this agent use"). What is shared is transport and credentials, not the registration.

10. **The engine's provider map and policy interface are platform seams, used with disjoint keys and separate questions (architect's decision, review finding M12).** `engine.Config.Providers` (one map from an Operation's capability value to a provider) and `engine.Config.Policy` (one interface, `Authorize(account, key)`) belong to the engine, the platform under the strategies, not to the goal path, although the interface is declared in `taskplanner` today. No second field is added for the executor. **Amended 2026-12-29 ([ADR 0035](0035-fine-grained-authorization.md) decision 10):** the question of the one interface also names the person the run acts for and the class of the capability (read or write), and a rule may read the arguments that are about to be sent. It stays one interface with disjoint keys; the `react` question carries the person only, because class and arguments have no meaning for the key `mcp`. The separation of decision 3 is kept by the keys:
    - *`react` keys are a reserved, closed set:* `model.step`, `mcp`, `skill.fetch`, `conversation.say`, `conversation.ask_approval` (ADR 0024 decision 2). The `react` policy question is asked with the key `mcp` and means "may this account call MCP tools in a `react` run".
    - *Goal-path keys are capability ids,* and for a capability that is not compiled in (ADR 0019 stage 2) a key in a namespace reserved for the goal path that is never the bare name of an implementation type. The registry refuses a capability whose id is a reserved `react` key. The goal path's policy questions are asked with capability ids and with keys of that namespace.
    - *One answer never serves both.* A policy implementation answers the `react` key and the goal-path keys independently (ADR 0019 decision 8). A provider registered under a `react` key is never looked up for a goal-path Operation, and the reverse.

## Alternatives considered

- **One universal loop.** Rejected in ADR-MA-003: the two behaviours could not be reviewed or compared, and progression would be the model's on every path.
- **Strategy inferred from the agent name or the prompt, or named after a framework.** Rejected in ADR-MA-003: the choice must be explicit and typed to be reviewable.
- **One provider and one policy check per binding type, shared by both strategies** (ReAct plan S-b, study section 10). Rejected by the owner (O2). Its merit was one implementation of the MCP call path; its cost is that the two strategies stop being independent, so a difference measured between them could come from the shared layer. Owner decision O14 keeps that merit below the providers (decision 9) and the independence above them.
- **A second policy field and a second provider map on the engine for the step executor.** Not chosen (decision 10): it would add two fields with one user each, and the separation that matters, that no key and no answer is shared, is a property of the keys and is tested there. Its merit would have been a separation the type system shows.
- **A tagged union with a configuration object per strategy and independently versioned strategy contracts** (`ROBOTELOS-AGENT-SDK-DESIGN.md` section 5). Not chosen (B-Q2): the enum and the existing fields are built, and no second version of a strategy exists that a version would distinguish.
- **A Go interface `Strategy`.** Not added: there is one producer of step requests today (ADR 0021).

## Consequences

- Two catalogs, two gates, two validators stay two: the planner's restricted input-schema profile for capabilities, the full JSON Schema of a react tool, checked at release admission and offered to the model as published. The engine checks the arguments of a call only structurally (one JSON object within size and depth bounds); the MCP server judges them against the schema (owner decision 2026-12-17). The same MCP tool may be described twice, once per strategy.
- Mechanisms that are useful to both are built as platform rules and applied on each side: a bounded retry of `UNKNOWN` read-only calls, structured answers to approvals, the pin check at dispatch.
- The rule that no natural-language text is hard-coded in code (owner decision O12) is a TARGET rule for both strategies with two known deviations in the code (a third, the ordinal word list in `runtime/dataplane/goalagent/bind.go`, was replaced by a small question to the model in robotelos/robotelos#930): the fixed sentences of `Fallback` and `StoppedFallback` in `runtime/dataplane/narrator/narrator.go` (the stop reports of a `react` run go through the same reporter), and the labels in `protocol/server/approvals.go`. The owner decided their removal (O12-fix): a structured answer of the model (an index among the offered options) in place of the word list; a fact code delivered by the server and localised by the client when the narrator model cannot write; codes with client-side localisation for the approval labels. Until that is built, "narrated" in the table of decision 2 includes those fixed sentences; do not extend them.
- The word Skill has one meaning: versioned instruction text that may narrow a run's tools (owner decision O4). It is a `react` concept. Skill content does not become planner guidance without a decision.
- Whether the gap between a small and a large model is smaller under `goal_task` than under `react` is a hypothesis to be measured (report C, hypothesis T9), not a result. The literature gives no clear prediction.
- Existing documents that describe the shared provider are corrected by their owners; the plan's slices that build the seam for the goal path are dropped.

## Verification

- Built: `TestAdmissionRefusesReActUntilItsRuntimeIsWired` and `TestRunTurnStillRefusesReact` (`runtime/dataplane/internal/configprovider/provider_test.go`), the run-time rules in `runtime/dataplane/internal/split/runnable_test.go`; `fleet/release_strategy_test.go`.
- To add with the `react` runtime: a test that the request of a `react` model step contains no capability id and no contract text; a test that a `goal_task` planning prompt contains no tool of the release's `tools[]`; an architecture test (`internal/architecture`) that the `react` packages do not import `planning/taskplanner` or `capabilities`, and that `taskplanner` does not import them; the shared connection layer of decision 9 sits in packages that import neither side. For decision 10: a test that the registry refuses a capability id equal to a reserved `react` key, and a test with a policy that refuses the `react` key and allows a capability (and the reverse).
- Comparison: the same task set on both strategies with one model and the statistics of ADR 0028.

## Update 2026-12-22 (#470, slice 1): admission by the engine, behind a process option

The engine side of decision 6 is built, off by default. `split.NewRouter`, `split.NewRouterWithPins` and `configprovider.New` take the option `WithReact(split.ReactProcess{Provider, Model, Temperature})`. With it, a `react` release that passes the run-time rules is admitted (stable, candidate and pinned alike) and `engineAdmitter` fills `engine.Agent.Strategy` and `engine.Agent.React`. Without it nothing changes: a `react` release is refused as not wired for execution. The gate of the fleet (`fleet.ReleaseStrategy`) stays closed, the gateway never sets the option, and `engine_role` does not set it yet (slice 2): no running process admits a `react` release through this path today.

The process runs one model (ADR 0020 note on `models.ReAct`), so a `react` release is refused for good when its model provider or name differ, when `model.parameters.temperature` or `settings.temperature` differ from the process temperature (0 today), or when `settings.maxOutputTokens` is set. An absent value is fine. `model.maxOutputTokens` is not read and is ignored. A release without `settings.temperature` is allowed; the default of 0.7 that the MCP tools state does not apply to `react`. Azure omits a temperature of 0, so "same value" is proven for Ollama only (the only provider that can be published). Refusals are `engine.ErrRefused`, so a run stops once; a lookup error or a timeout is retried; the admission of a ReAct step is bounded by 5 s. Verdicts are cached by digest. Non-UUID agent ids (`concierge`) still fail in the router as before (known gap).

## Open points

1. `max_steps` has a third value in the code: the proto comment and the column default say 20 (`platform.proto`, `db/control/migrations/20261117100001_control_plane_resources.sql`). Decision 7 stands; changing the comment and the default is an implementation task.
2. ~~Whether both strategies may use the same transport library for MCP calls.~~ Answered by owner decision O14 (decision 9): yes, and not only the library. Shared: the MCP server resource and binding, the serving connection rows, the secret resolver, `runtime/internal/mcpclient`, and the invoking runner. Not shared: catalog, provider key, policy check.
3. ~~The provider key of a goal-path capability with an `mcp` implementation.~~ Answered by decision 10: a key in a goal-path namespace, never the bare type name and never a reserved `react` key. The exact spelling of that namespace is fixed with ADR 0019 task S2-5.
4. Refusing `state_machine` for new agents once no draft uses it (B-Q8) is not decided.
5. Where the policy interface is declared. It is `taskplanner.Policy` today, which names a platform seam after one strategy. Moving the declaration to the engine is a code change with no behaviour; not scheduled.

Open in this update: the refusal of an MCP server with credentials that ADR 0020 promises for #470 is not part of the admission built here; the engine still checks it per call (`mcpconn/lookup.go`). The goal path refuses a react agent that the admission returns (`admitForPlanner`), so a react release is never planned. `ErrSubjectNotAllowed` is still a plain error: a react run on a release that allows one other subject retries instead of stopping (existing behaviour, to decide in slice 2).
