# ADR 0027: Typed ports, derivation and progressive disclosure

- **Status:** Accepted, 2026-11-25. The direction was agreed by the project owner on 2026-11-24 (`DESIGN-HTP-METHODS.md`); slices H1 to H4 are built. Slice H5 is not part of this ADR: its first half is ADR 0019 (release scope), its second half (planning to the next boundary) is deferred.
- **Implemented:** yes for decisions 1 to 5 (H1 to H4). The evidence limits of the last section are part of the decision. Checked against the code on 2026-11-25 (read, not run); the token line on 2026-12-14.
- **Date:** 2026-11-25
- **Scope:** How the `goal_task` strategy divides planning between the model and code: what a capability contract declares, what code derives from it, and how much of the catalog the model is shown. Not the `react` strategy, which uses none of this (ADR 0020).
- **Depends on:** ADR 0002, ADR 0019, ADR 0020.
- **Evidence:** code read on 2026-11-25, nothing executed: `runtime/dataplane/planning/taskplanner/plan.go` (`CapabilityDef`, `PortType`, `Pins`), `derive.go` (`ExpandAnswer`, `maxDerivationDepth`), `select.go` (`SelectionThreshold`, `MaxSelection`, `NeedsSelection`, `NarrowCatalog`, `RenderSelection`), `runtime/dataplane/engine/bindings.go` (`resolveBindings`), `runtime/dataplane/capabilities/platform/catalog.go`. Measurements: ledger rows E18 and E19 of `ROBOTELOS-AGENT-PROGRESS.md`. Research: the primary sources read for the consolidation (41 papers; the numbers were transcribed from extracted page text and must be checked against the PDFs before they are quoted outside this project). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The planner prompt carried every capability with every input, so it grew with the catalog, and a step could not use the output of an earlier step.

**Options.**

- Hand-written decompositions per task
- Let the model compose everything
- Types inferred from field names
- Typed inputs and outputs, with derivation and progressive disclosure

**Decision.** Capability inputs and outputs carry semantic types. An unfilled typed input becomes a precondition the planner must satisfy, a typed output is an effect, and steps are derived from these contracts. The model sees capabilities progressively instead of the whole catalog.

## Context

Before these slices the planner prompt carried every offered capability with every input line (11,188 characters with 3 capabilities, 17,665 with 31; ledger E15, E16), and the model composed the steps: which capabilities, in which order, with which inputs. A step that needs the output of another (a write fenced by the version that a read returns) could not be expressed, because a step's input was a fixed JSON value.

The owner's reason for changing it: a planner that hands every tool description to the model and lets it compose the steps is the ReAct pattern. The `goal_task` strategy is meant to derive in code what contracts can state, and to leave to the model what needs language. The normative source for that division is the owner's book *Building Reliable and Durable AI Agents: Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems* (not public; cited by title).

## Decision

1. **H1, typed ports.** An input or an output of a capability may carry a semantic type, a stable name for a kind of fact (`agent.version`), and the inputs that say which thing the value is about. A typed input the model did not fill is a **precondition**: the fact must exist before the step runs. A typed output is an **effect**. Types are declared data on the contract; they are never inferred from names.

2. **H1, derivation in code.** For each typed input without a value, `ExpandAnswer` looks for the producer of that type for the same thing: a step the model already planned, else the one capability of the catalog whose own required inputs are covered. Exactly one: its step is added before the consumer under a derived key, with a dependency and a binding. None: the precondition is unmet, and the plan asks the person or is unsupported with a capability gap. Several: the model chooses. The search is bounded (depth 3, no cycles). The model never writes a binding; one written by the model is refused.

3. **H1, bindings are in the plan, values are not.** A step holds `input name -> {step, output}`. The engine resolves a binding when it dispatches the step: it reads the output recorded for the producer's Operation, validates the completed input against the capability's schema and records the resolved input with the Operation. The plan's digest therefore does not change with the world, and a replay uses what was recorded.

4. **H2 and H3.** The platform capabilities carry types (reads produce versions and draft revisions, writes consume them), so a request that names a thing and not its version is planned as read, approval, write. An effect of a derived step becomes a criterion of the Goal. A precondition that nothing produces asks the person and never invents a value.

5. **H4, progressive disclosure in two calls.** When more than `SelectionThreshold` (20) capabilities are offered, the model first sees an index of one line per capability and names at most six; the planning call then holds the contracts of the chosen ones and of what their typed inputs need, and nothing else. The choice is an Operation of its own (`s1`), frozen with the catalog it was asked over. At or below the threshold the plan is made in one call as before. There is no fallback to the full catalog: a request the index does not cover is unsupported or a question.

6. **What the model decides and what code decides.** Model: which capabilities the request means, the values from the person's words with their provenance, whether to ask, the choice among several producers. Code: the steps a chosen capability needs before it, their order and bindings, approvals, fences, retry safety, the Goal's criteria, and which capabilities are offered at all.

## What was measured, and what was not

Measured in this repository (ledger E18, E19; one model, qwen3:8b, on the 31 capabilities of the product and platform catalogs):
- the index choice found what the request needs in 42 of 42 runs (14 requests, English and German, three runs each) and chose nothing beyond it;
- choice, plan and derivation of the read were right in 12 of 12 runs (rename an agent, archive a model, publish a draft, bring back an MCP server);
- prompt size: 4,363 characters for the choice plus 10,856 for the plan, 15,219 together, against 17,665 for one call with everything. That is 14 per cent less text for one more model call.

Not measured: tokens (no token count existed when E18 and E19 were run; since 2026-12-13 a successful model call records the tokens its provider reports as `gen_ai.client.token.usage` and on the call's span (robotelos/robotelos#464), but nothing stores them per Operation or run: the column `robotelos_engine_operations.usage` exists and nothing writes it yet, ADR 0028); any catalog larger than 31; the miss rate of the choice as the catalog grows; the selector with conversation history; a comparison of derived against model-written bindings on the same cases; any model other than qwen3:8b on these slices.

## Evidence limits (from the research review of 2026-11-25)

What the literature supports:
- **Models pick tools better than they wire them.** On tool graphs, node selection is far ahead of dependency edges and argument values, and the gap is largest for 7B to 13B models (TaskBench, arXiv 2311.18760). This is the strongest support for deriving edges and bindings in code.
- **Deterministic search over a correct model beats model composition** in closed planning domains (LLM+P, arXiv 2304.11477; Guan et al., arXiv 2305.14909; BETR-XP-LLM, arXiv 2409.13356).
- **Small models lose most as the catalog grows**, and fewer tools in the prompt helps them (LongFuncEval, arXiv 2505.10570; Less-is-More, arXiv 2411.15399).
- **Code validators beat a model checking itself** (Stechly et al., arXiv 2402.08115; Valmeekam et al., arXiv 2305.15771).

What it does not support, and what this ADR therefore does not claim:
- **The threshold of about 20 has no source.** The quantified catalog sweeps start at 46 to 49 tools. One result shows selection hurting where a small tool set was enough (MCP-Zero, arXiv 2506.01056). The constant is a working value until it is measured here.
- **The two-call form (an index of one-liners, then contracts) has not been measured with any model in the literature.** The nearest results use trained retrievers or large-model agents with dozens of calls per query (ToolLLM, AnyTool).
- **The selection stage is a ceiling.** In one study a selector with recall 0.949 did worse than no selection at 16 tools (TinyAgent, arXiv 2409.00608). A wrong choice cannot be repaired by the planning call, because there is no fallback.
- **Typed-port producer matching at plan time over enterprise APIs is unmeasured anywhere.** The published precedent for deriving a producer from an unmet precondition is backchaining in behavior trees (Colledanchise, Almeida, Ögren, arXiv 1611.00230), which works at run time over world conditions, has no quantitative evaluation and assumes that a conflict-free order exists. The evidence is closed-world, and the search is only as good as the declarations: in one study GPT-4 made 53 errors in 22 action definitions.
- **No primary source shows an untuned 1 to 8B model reaching large-model reliability on multi-step tool use through architecture alone.** That this design helps small models is a hypothesis to be measured (ADR 0028), not a result to be cited.
- **The rules were not prescribed by the cited papers.** `DESIGN-HTP-METHODS.md` section 2 lists them under "what the sources prescribe"; they come from internal source documents that cite no paper. Neither EmboTeam (arXiv 2601.11063) nor the behavior-tree book contains progressive disclosure or the boundary rule. EmboTeam must be cited with its version: the text that the internal documents describe is v2, and v3 (5 November 2026) has a different title and method.

## Alternatives considered

- **Hand-written methods per task (the first draft, HTN-style decompositions).** Rejected in the design: they write down what the contracts already say, and a Skill would become a workflow language.
- **The model composes all steps from all contracts.** It was the state before H1. It cannot express a binding, and the prompt grows with the catalog (measured above).
- **Types inferred from field names.** Rejected: a wrong inference binds a version of one thing to a write on another. Types are declared, and the entity inputs must be inputs of both capabilities with the same name and schema.
- **Read-only discovery tools the model calls in a loop** (`capability.search`, `capability.describe`). Not chosen first: the same information in a fixed order with no loop. It can replace the first call later without touching the rest. Not measured against the two-call form.
- **A lexical or embedding ranker in code before the choice.** Rejected for now (report D, card D4): no measured miss to fix, and a lexical ranker would key behaviour on words, which the rule against natural-language text and language-specific logic in code forbids (owner decision O12; a TARGET rule with three known deviations, listed in ADR 0020).
- **Full PDDL or HTN modelling of each capability.** Rejected (`planner-design.md` section 3, option d): a world model per capability is a poor fit for open requests; typed ports are the light form of it.

## Consequences

- Typing is a new thing to get right. A wrong `of` is a defect in a contract, caught by the same-name rule and by integration tests with two things of a kind, not by the planner.
- The version fence that a derived read gives protects the seconds between the read and the write, not the time since the person looked at a screen. A refused fenced write is never repaired by reading again and sending again; a conflict needs a new approval (consolidation default on card D8).
- The limit of three plan steps is checked after derivation today, so two fenced writes with their two derived reads exceed it and the model is asked to repair steps it did not write. The limit is to count the model's steps only (card D1, adopted; not built).
- The plan pins contract versions, and nothing compares the pin with the catalog at dispatch. That check is adopted (card D6; not built).
- A plan revision does not select again and renders the whole allowed catalog; reusing the frozen choice is adopted (card D4a; not built).
- Open requests with no typed chain are still the model's to plan, within the capabilities it chose.

## Verification

- Unit: `runtime/dataplane/planning/taskplanner/derive_test.go` (golden derivations, `TestTheExpansionIsDeterministic`), `select_test.go`, `plan_test.go` (`TestCompileIsDeterministic...`).
- Engine on PostgreSQL: a read then a write with the bound version, one effect on a redelivered step and after a restart; `TestASmallCatalogIsPlannedInOneCallAsBefore`.
- Real model: `runtime/dataplane/models/live_selector_test.go` (the numbers above; needs a model host).
- Still to produce (ADR 0028): the catalog-size sweep at 50, 100 and 200 entries with the position of the right entry; the first-call recall with intervals; a one-call against two-call comparison below and above the threshold; derived against model-written edges on the same cases.

## Open points

1. The value of `SelectionThreshold` after the sweep. Until then it is 20 by convention, not by evidence.
2. Grouping the index by domain (the design says so; the code sorts by id) and passing recent messages to the selector: prototypes, judged by the measurements above.
3. Planning to the next domain boundary (H5, second half) and guard conditions over fact values: deferred until the planner dataset has cases of four to six steps and the fifteen right-order failures of the baseline are classified.
4. Chapter references to the owner's book for decisions 1, 2 and 6 are to be added by the owner of the target architecture; they were not looked up here.
