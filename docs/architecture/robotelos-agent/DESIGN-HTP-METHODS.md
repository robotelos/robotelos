# Design: derived planning, typed capability contracts, progressive disclosure

> Status: HISTORICAL (superseded by docs/architecture/robotelos-agent/DESIGN-DETERMINISTIC-PLANNING.md) | 2026-11-25 | H1 to H4 are built (code read on that day: `taskplanner/derive.go`, `select.go`, `plan.go`, `engine/bindings.go`; not rerun) and are decided in ADR 0027; H5 is not built. Its account of the research sources is corrected in the section "Research attributions, corrected" below. Path pinned by code.

**Read this file as the record of how the design was reached and what was measured, not as the design.** The design is [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md); the accepted decision for H1 to H4 is [ADR 0027](../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md). Added on 2026-11-25 and marked in place: (1) a correction note at the head of section 2 and the section "Research attributions, corrected"; (2) the section "Measured results (kept)"; (3) the outcome of slice H5 and of the questions of section 6. H5 is split: release scope is ADR 0019 (mechanism PI-2 of the new design), planning to the next boundary is deferred (PI-12). The file name is cited by code comments (`taskplanner/select.go`, `engine/planning.go`) and stays.

Status as written on 2026-11-24: **direction agreed by the owner on 2026-11-24, revised the same day against the architecture sources. H1 to H4 are built (ledger E18, E19): typed ports, the derivation `ExpandAnswer`, bindings in the plan, resolution by the engine, types on the platform capabilities, capability gaps and values of the person, and the choice from an index above 20 capabilities. H5 is not.** The owner's reason: a planner that hands every tool description to the model and lets it compose the steps is the ReAct pattern; this product is meant to be a Goal Manager, a Task Planner and a Behavior Tree that take their patterns from planning in autonomous systems, so that what can be derived by code is derived by code, and the model keeps what needs language.

File name kept for history (the first draft proposed hand-written "methods"; the sources below argue against that, see section 2).

**Sources, read for this revision** (the earlier version, `docs/robotelos-target/source-inputs/`, and the target documents that adapt them): `2026-10-27-goal-planner-semantic-behavior-runtime.md` (sections 2, 27 to 32), `2026-10-30-semantic-skills-planning-behavior-tree-architecture.md` (sections 8, 10 to 12, 20, 25, 29), `robotelos-target/20`, `23` (sections 3, 4, 6.1) and `24` (decision D6). They cite Colledanchise and Ögren, *Behavior Trees in Robotics and AI*, and H-AIM/EmboTeam (arXiv 2601.11063); **the papers themselves were not read**, only these documents' account of them.

## 1. What is wrong today

- `renderCatalog` writes every offered capability, with every input line, into the system prompt of every planning call: 11,188 characters with 3 capabilities, 17,665 with 31 (ledger E15, E16); the answer schema grows with it. `planner-design.md` names the limit: about 20.
- The model composes the steps: which capabilities, in which order, with which inputs. Where one step needs the output of another (the version a write is fenced by is the output of a read), nothing can express it: `Step.Input` is a fixed JSON value.
- The sources say the opposite of both: "The Planner MUST NOT be required to see every Skill and Capability in the entire system" (10-30, section 10) and "The LLM should not perform deterministic reasoning that can reliably be derived from semantic contracts" (section 29).

## 2. What the sources prescribe

> Correction, 2026-11-25: "the sources" in this section are **internal source-input documents** of the earlier version project (10-27, 10-30) and the target documents that adapt them. The rules in the table (backward search for a producer, dependency resolution without a model, progressive disclosure, planning to the next boundary) **cite no paper and are not prescribed by any research source**. They are design rules of this product. What the research literature supports and does not support is in the section "Research attributions, corrected" below and in [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), section 6.

| Source | Rule | What it means here |
|---|---|---|
| 10-30 §8 | Capabilities carry **preconditions and effects** over semantic facts. If a precondition is false, the planner **searches for a capability that produces it**: `CreateReservationProposal` then `RequestBookingApproval` then `ReserveRestaurant` is derived, "without the Restaurant Skill explicitly defining those steps" | Goal-oriented backward search from the unmet precondition. This is the core mechanism, not hand-written decompositions |
| 10-30 §12 | "Dependency resolution based on preconditions, effects, semantic types should not require an LLM"; a Robotelos-owned intermediate representation; validate, resolve, analyze, test | The derivation is a deterministic step between the proposal and the tree |
| 10-30 §29 | "Skills are not workflows." "Skills should not repeat information that can be derived from semantics, Capability contracts, Policies or State." | **My first draft (hand-written method per task) is rejected as the core**: it writes down what the contracts already say. Explicit procedure stays only where it cannot be derived, and then as guidance of a Skill, not as a workflow language |
| 10-30 §11, 10-27 §32 | **Progressive disclosure**: goal, semantic discovery, relevant domain, relevant skills, relevant capabilities, detailed contracts. Read-only planner tools: `capability.search`, `capability.describe`, `planning_skill.search`, `planning_skill.describe` | The prompt shows an index, not contracts. Contracts of the candidates are loaded after the choice |
| 10-30 §20 | "Plan only to the next meaningful Task, Skill, domain or Capability boundary" | A goal that needs several domains is planned one domain at a time (Goal Manager decomposes; doc 24 D1 to D3) |
| 10-27 §27 to 30, doc 20 | The model writes a **semantic plan**, never tree nodes; the compiler adds guards, pre- and postconditions, wrappers | Already how it is built (semantic-v2, `Lower`) |
| 10-30 §25 | The LLM is for intent, interpretation, ambiguity, open-ended planning and language; the planner and the tree structure the execution | The division in section 5 |
| doc 23 §3 | The planner strategy may be LLM, HTN, graph search, a deterministic strategy or a hybrid; version-pinned, chosen by code; the model's output is an untrusted proposal | The derivation is one strategy; the model call stays one |

## 3. The design

```
request --(model: which capabilities, which values)--> semantic proposal (as today, but short)
        --(code: derive)--> proposal with the steps the contracts require, and bindings
        --(Validate, Admit, Compile: as today)--> Plan --> Behavior Tree --> engine
```

### 3.1 Typed ports (the semantic part of the contract)

A capability's inputs and outputs may carry a **semantic type**, a stable name of a kind of fact (`agent.version`, `reservation.proposal`, `booking.approval`), and an **entity**: the inputs that say which thing the value is about.

```json
{"id": "platform.agents.get",
 "outputs": ["id", "version", ...],
 "outputTypes": {"version": {"type": "agent.version", "of": ["agentId"]}}}
{"id": "platform.agents.update",
 "inputTypes": {"expectedVersion": {"type": "agent.version", "of": ["agentId"]}}}
```

An input with a type and no value from the model is a **precondition**: the fact must exist before the step runs. An output with a type is an **effect**: the capability makes that fact true for that entity. This is the light form of PDDL/HTN that `planner-design.md` option (d) already reserved ("requires and effects when guards arrive"), restricted to what the capabilities can state without a world model.

### 3.2 Derivation (deterministic, no model)

For each step of the model's proposal, for each typed input the model did not give:
1. find the capabilities whose output has that type; keep those whose own required inputs are all covered by the same-named inputs of the step or by what the model gave (`agentId` is shared because both name the entity);
2. exactly one: add its step before the consumer, with its inputs bound; none: the precondition is open, the step cannot be planned: ask (`INPUT_REQUIRED`) or `UNSUPPORTED` with a capability-gap reason (doc 24 D20); several: the model chooses among them (the only place the model picks), or the owner's policy does;
3. recurse on the added step's own typed inputs, bounded (depth 3, no cycles, a producer is never its own consumer).

The added step gets a derived key (`<consumer>_<last segment of the producer>`, for example `rename_get`: a step key may not hold a dot, because the keys of the Goal's criteria come from it), `dependsOn` is added, and the binding `expectedVersion = <producer>.version` is recorded. The model never wrote any of this. A request "rename agent x to y" becomes: `platform.agents.get(x)`, then `platform.agents.update(x, y, expectedVersion = get.version)`, with the approval of the write.

### 3.3 Bindings

A step has `bindings`: input name to `{step, output}`. The input schema of the capability is checked against the inputs and the bindings together (a bound field counts as given, its type must equal the port's). The engine resolves a binding when it dispatches the step: it reads the output recorded for the producer's operation, puts it into the input, validates the input against the capability schema, and records the resolved input with the operation, so that a replay uses what was recorded. The plan holds the binding, not the value, so its digest does not change with the world. A producer that failed leaves the consumer unsent, as a dependency does today.

**What the version fence means.** Bound to a read in the same plan it protects against a change between the read and the write (seconds), not against a change since the person looked at a screen. A write that wants the second protection takes the version as a value the person or the screen gives: a typed input with a value from the model is not derived.

### 3.4 Progressive disclosure

The planner prompt carries, per capability, **name and one line** (the index), grouped by domain. The model names the capabilities it needs; the code loads their contracts (the inputs it must fill, the descriptions of the values) and the contracts of what the derivation adds; the model fills the values. In the first version this is two model calls (choose, then fill) in place of one with everything; the answer schema of the second call holds only the chosen capabilities. The index is also filtered by the **release** of the agent (MA-CAP-01) and by policy before the model sees it, so a booking agent never sees `platform.*`.

This is the discovery of the sources (`capability.search`, `capability.describe`) done by the planning pipeline instead of by tool calls of the model: same information, deterministic order, no loop. If a loop of read-only discovery tools turns out better, it can replace stage one without touching the rest.

### 3.5 What the model decides, and what code decides

| Code | Model |
|---|---|
| Which steps a chosen capability needs before it (derivation), their order, bindings | Which capabilities the request means, from the index |
| Approvals, fences, retry safety, the criteria of the Goal (from effects and outcomes) | The values, from the words of the person, with provenance |
| Which capabilities are offered at all (release, policy) | Whether to ask, and what; the choice among several producers |
| The days of a plan (`DaySpec`) | Which day the person means |

## 4. Slices, each test first and measured

| Slice | Content | Proof |
|---|---|---|
| H1 | Typed ports on `CapabilityDef`; the derivation (pure function); bindings in `Proposal`, `Plan` and `Step`; validation of bindings; compile with the bindings in the digest; the behavior tree and the engine carry and resolve them | unit: golden derivations (get then update; a chain of two; no producer; two producers; a cycle; depth bound; a type mismatch), digest stable, bound field counts as given; engine on PostgreSQL: a read then a write with the bound version, one effect on a redelivered step and on a restart; the existing scenarios unchanged |
| H2 | Types on the platform capabilities (reads produce `agent.version`, `model.version`, `server.version`, `agent.draft.revision`; writes consume them); the conversation of E17 with a real Control API where **the request carries no version** | integration: the plan reads, asks for the yes, writes with the bound version; a change between read and write is refused |
| H3 | Effects as Goal criteria for derived steps; preconditions that no capability produces (`INPUT_REQUIRED`, `capability_gap`) | scenario: missing producer asks the person, never fabricates |
| H4 | Progressive disclosure: the index prompt, stage two with the chosen contracts; the format `semantic-v3` or the same format with a shorter first call | planner dataset on qwen3:8b, k 3, against the baseline (113 failed checks, ledger E12); prompt size before and after; no rise of `right-status` or `no-invented-value` |
| H5 | The index by release (MA-CAP-01) and policy; hierarchical: plan to the next domain boundary | an agent without the group never sees or runs its capabilities |

> Outcome, 2026-11-25: H1 to H4 are built. H5 was never built as one slice and is split: "the index by release" is adopted as a list of capability ids in the release (ADR 0019 stage 1; PI-2 of the new design; not built); "plan to the next domain boundary" is deferred with a named trigger (PI-12), because the repository holds no measurement that one-shot planning fails and no paper tests the boundary rule.

### Measured results (kept)

Quoted from the ledger (`ROBOTELOS-AGENT-PROGRESS.md`; rows E12, E15, E16, E18 and E19 on these subjects; several row ids of the ledger are used twice) and from ADR 0027. One model, qwen3:8b on local Ollama. Not measured again on 2026-11-25.

| What | Result |
|---|---|
| Planning prompt before H4 | 11,188 characters with 3 capabilities, 17,665 with 31 |
| Planner dataset before H4 (the baseline H4 was to be compared with) | k 3, 237 runs: 113 failed checks |
| H4, the choice from the index | 31 capabilities, 14 requests in English and German, k 3: the choice found what the request needs in 42 of 42 runs and chose nothing beyond it |
| H4, choice, plan and derivation of the read together | right in 12 of 12 runs (rename an agent, archive a model, publish a draft, bring back an MCP server) |
| H4, prompt size | 4,363 characters for the choice plus 10,856 for the plan = 15,219, against 17,665 for one call with everything: 14 per cent less text for one more model call |
| The stop for an unusable choice | reason `selection_unusable` exists |

Not measured: tokens (none are recorded yet); the latency of the choice; any catalog above 31; the miss rate of the choice as the catalog grows; the choice with conversation history; derived against model-written bindings on the same cases; any other model on these slices.

## 5. Risks and limits

- **Typing is a new thing to get right.** A wrong `of` binds a version of one agent to a write on another. Mitigation: the entity inputs must be inputs of both capabilities with the same name and the same schema; the derivation refuses anything else; an integration test against the real Control API with two agents.
- **The model still picks the capability.** A short index is easier than a long catalog, but the one-line descriptions are prompts and need measuring (H4).
- **Two model calls cost latency.** Measured in H4; the first call has a small answer.
- **No fallback to the full catalog.** A request no capability of the index covers is `UNSUPPORTED` or a question. A fallback in which the model composes from every contract is the pattern this design avoids.
- **Revisions.** The plan of a running goal is revised by step keys (`ReviseStale`); derived keys are stable (`<consumer>_<producer>`), so a revision still names steps.
- **What derivation cannot do.** Open requests with no typed chain are still the model's to plan, within the capabilities it chose.

## 6. Questions for the owner

1. Semantic types as declared data on the capability definition (my proposal), or inferred from names? The sources say "semantic identity is explicit and never inferred" (doc 20 §2).
2. Is a fixed derivation depth of 3 and "exactly one producer, else the model chooses" right?
3. For the fence: derived (default for writes done in one go) or a value the person gave (when a screen shows the version)? Both stay possible.
4. Progressive disclosure first as two stages of the pipeline (proposal), or as read-only planner tools in a loop (the sources' wording)?
5. May a release allow the full catalog for a developer sandbox?

> Outcome, 2026-11-25 (read from the code, not from a recorded answer): 1. declared data (`PortType` on the definition; never inferred). 2. depth 3 (`maxDerivationDepth`); exactly one producer is taken, several are the issue `AMBIGUOUS_PRODUCER` that the model resolves by planning the producer it means. 3. both: a typed input the model gave with the person's words behind it is not derived. 4. two stages of the pipeline. 5. still open: ADR 0019, open point 5.

## Research attributions, corrected (2026-11-25)

The header of this file says that the source documents "cite Colledanchise and Ögren, *Behavior Trees in Robotics and AI*, and H-AIM/EmboTeam (arXiv 2601.11063); the papers themselves were not read". For the consolidation of 2026-11-25 the primary sources were read (40 papers, through a page-extraction tool: every number should be checked against the paper before it is quoted outside this project). The corrections:

| # | What the Robotelos documents attributed to the sources | What the sources say |
|---|---|---|
| 1 | EmboTeam (H-AIM) has a clean separation: semantic interpretation by the model, then formal planning, then compilation; "the LLM does not generate the executable Behavior Tree, it generates a structured semantic plan" | In the version that was described (v2), the planning stage itself uses a few-shot prompted model as a "semantic coordinator" to merge sub-plans, a model first simplifies each problem, and the model writes PDDL problem files, not a semantic plan. Only the tree compilation is free of the model |
| 2 | EmboTeam inserts synchronization "based on temporal dependencies between robot plans" | The compiler inserts synchronization nodes through a shared blackboard, after the model-based merge decided the order. Deriving it from a plan graph is Robotelos's rule, not the paper's method |
| 3 | The paper "supports the architectural separation of semantic reasoning, formal plan and BT compilation" | What was measured: 42 simulated tasks of the authors' own benchmark, no repeated runs, and an ablation row for "no BT compiler" that is identical to the external baseline's row, so the effect of the tree is not isolated. The paper claims no generality and nothing about smaller models; its first version reported weaker models collapsing in the same pipeline and said the ceiling is the model's reasoning ability |
| 4 | Cited as "EmboTeam: Grounding LLM Reasoning into Reactive Behavior Trees via PDDL", with Fast Downward | That is **v2**. The current **v3** (5 November 2026) has another title ("Asymmetric State Grounding for Heterogeneous Multi-Robot Collaboration"), names no planner, has the model emit structured state expectations per step, and says the symbolic plans are not compiled directly into the tree. **Cite arXiv 2601.11063 with its version** |
| 5 | Section 2 of this file: backward search for a producer, "dependency resolution should not require an LLM", progressive disclosure, "plan only to the next boundary" as "what the sources prescribe" | These come from an internal source input that cites no paper. Neither EmboTeam nor the behavior-tree book contains progressive disclosure or the boundary rule. The backward search has a real precedent that the documents did not cite for it: backchaining in behavior trees (Colledanchise, Almeida, Ögren, arXiv 1611.00230; chapter 7 of the book). That precedent works at run time over world conditions, not at plan time over typed ports, has no quantitative evaluation, and assumes that a conflict-free order exists |
| 6 | "The HTN paper" and "the hybrid HTN/BT paper" (source inputs) | Not named. Neufeld, Mostaghim and Brand (AIIDE 2018) fits the description and supports "plan strategically, recover tactically" with one game experiment; it is not confirmed as the paper meant |
| 7 | SkiROS2 "demonstrates" automatic construction of a planning domain | It describes it and shows three qualitative use cases; there is no measurement |
| 8 | "Self-critique does not detect errors reliably; validators do" (`planner-design.md`) | Supported, with one exception in the source: self-critique improved one domain (Blocksworld) from 40 to 55 per cent |
| 9 | This file: "the papers themselves were not read"; another target document says the book's local copy "was inspected in relevant sections" | A minor inconsistency between the two documents; the statement of this file is the one that held for this design |

What follows for the design, in one sentence each: the tree must not be written by the model (well supported); deriving edges and bindings in code is supported by the finding that models pick tools far better than they wire them (TaskBench, arXiv 2311.18760); the index is supported for catalogs of about 50 tools and more, not for the threshold of 20 and not in its two-call form; reactivity of behavior trees and deterministic replanning are supported only in robotics and games; **no primary source shows an untuned 1 to 8B model reaching large-model reliability on multi-step tool use through architecture alone**. The full table is in [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), section 6, and in ADR 0027, "Evidence limits".
