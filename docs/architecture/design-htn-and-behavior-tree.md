# Design: hierarchical planning and the behavior tree, what exists and the next small slice

> Status: DRAFT for agreement | 2026-12-03 | Section 4, step one, is implemented (2026-12-14); the rest is not built. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run. The authority for planning stays `robotelos-agent/DESIGN-DETERMINISTIC-PLANNING.md` (TARGET); this document proposes one slice inside it and changes none of its decisions. Papers are cited from the repository's own studies, or from general knowledge where marked; **no paper was read for this document.**

## 1. Why

The product is described as a Goal Manager, a Task Planner and a Behavior Tree (ADR 0020, the `goal_task` strategy). Before anything is added, it has to be clear which parts of hierarchical decomposition and of tree control exist in code. The honest answer: a flat plan of at most three steps, one derivation rule, and a tree with a sequence and a fallback. This is by decision, not by neglect, and most of what is missing is deferred behind stated triggers. One thing is missing that already costs something today.

## 2. What exists (verified)

**Decomposition**

| Mechanism | State | Where |
|---|---|---|
| One plan per request, written by the model in one call (up to three with repairs) | built | `taskplanner/next.go:16-18, 87-105` |
| At most 3 steps per plan, counted after derived steps are added | built | `taskplanner/answer.go:35, 179`, `next.go:198-210`, schema `taskplanner/schema.go:117` |
| Backward derivation: a typed input the model left out is bound to the step that produces it, and that step is added, up to depth 3 | built | `taskplanner/derive.go:17-18, 30-117` |
| Dependencies between steps (`dependsOn`), topological order, a cycle is refused | built | `taskplanner/plan.go:223-288`, `answer.go:300-302` |
| A revision in the middle of a run: kept steps plus new ones, at most 6 | built | `taskplanner/revise.go:13, 30-130` |
| Several goals in one conversation, each its own run, at most 5 | built | `engine/submit.go:68` *Note (2026-12-29, [ADR 0065](../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): the limit of 5 goes. Until built, the code still has it.* |
| Tasks under tasks, methods, sub-goals, relations between goals, planning to the next boundary | **not built** | `taskplanner/proposal.go:33-35` says so; PI-12 is deferred |

**Tree control**

| Node or behaviour | State | Where |
|---|---|---|
| `SEQUENCE` over one region per step, in plan order; memory is the committed outcomes alone | built | `behavior/behavior.go:61-124, 235-245` |
| `FALLBACK` over the branches of a set (2 sets of 2 or 3 branches at most) | built | `behavior.go:246-266`, `proposal.go:59-63` |
| `AWAIT` (approval or confirmation before a step), `AWAIT_INPUT` (open values; all gates come first, the plan waits as a whole) | built | `behavior.go:80-97, 213-234` |
| One intent at a time | built | `engine/engine.go:505` |
| Evaluation is a pure function; the tree is lowered from the stored plan on every step, with a pinned version | built | `behavior.go:27-29, 190-192`, `engine.go:475` |
| Retries | in the ledger, not in the tree: reconcile of an unknown outcome, 5 tries for a report, 3 for a model call | `engine.go:31, 38, 1053-1110` |
| `PARALLEL`, conditions and guards over facts, decorators (retry, timeout, invert), reactive re-evaluation, a sub-tree per goal | **not built** | `behavior.go:9-14` |

One consequence of the single root sequence matters for this document: **the first failed step stops every later step, also steps that do not depend on it** (`behavior.go:241-243`), and independent steps run in the order of their keys (`plan.go:281-282`).

## 3. Known work, and what it says for us

| Work | What it is | Use here |
|---|---|---|
| HTN planning (Erol, Hendler and Nau 1994; SHOP2, Nau et al. 2003; general knowledge, not read) | Tasks are decomposed by hand-written methods into primitive actions | The repository rejected hand-written methods as the core (`DESIGN-HTP-METHODS.md`, HISTORICAL: contracts already say what a method would repeat) and full HTN or PDDL modelling (`DESIGN-DETERMINISTIC-PLANNING.md`, section 7, D5; Guan et al., arXiv 2305.14909: declarations are the main source of error). Not reopened |
| Behavior trees in robotics and games (Colledanchise and Ögren, arXiv 1709.00084) | Sequence, fallback, parallel, decorators, reactive ticking | Reactivity pays off where conditions are cheap to check; the book itself names the transfer risk. Here a condition check is a remote call and effects are not repeatable, so regions are memory sequences (same section, 6.1). We take the node vocabulary, not the ticking |
| LLM and tree: BTGenBot (arXiv 2403.12761), EmboTeam / H-AIM (arXiv 2601.11063), PA-BT | The model writes or expands a tree | Supported finding: the model must not write the tree. Already how it is built: the model writes a semantic plan, `Lower` writes the tree |
| Decompose on failure: ADaPT (arXiv 2311.05772); plan up front: ReWOO | Hierarchy only when a step fails | The best-measured form of hierarchy. It is the shape of PI-14 (repair ladder), deferred until a trigger |
| TaskBench (arXiv 2311.18760) | Models choose tools better than they wire dependencies, worst at 7B to 13B | The case for deriving edges and order in code, and for not asking `qwen3:8b` for longer hand-wired plans |
| Rasa CALM flows and Mantle (`learnings-rasa-and-planning.md`) | Flows on a stack with `collect` steps and repair patterns; Mantle is one model in a loop | Flows are authored workflows, which the product does not want as its core; Mantle contradicts engine-owned progression. The repair patterns are the useful part and are in the other designs of this series |
| Predecessor (the earlier implementation, `packages/behavior-tree`: `all-join.ts`, `compiler-input/parallel-safety.ts`; file names read, not the code) | A compiled tree with an all-join and parallel-safety bindings | Shows the cost: parallel dispatch needed its own safety model and was switched off in that product (`DESIGN-DETERMINISTIC-PLANNING.md`, N4) |

Already decided and not proposed again: no parallel dispatch (N4), no hand-written methods, no PDDL or HTN world model, PI-12 (plan to the next boundary) and PI-13 (conditions over facts) only after their triggers G-12 and G-13.

## 4. The smallest slice with real value: a refused step stops only what may not run without it

> Status of this section: **step one is implemented** (branch `feat/49-refusal-stops-dependents`): the rule below, the mark on the plan step and the report. **Step two is not built**: nothing in production sets the mark yet; a later release stamps it at Admit from a declaration in the capability catalog. Until then every admitted plan is unmarked and behaves exactly as before.

**What it does.** The plan already holds the dependency graph. Before this slice a refused step ended the run and nothing after it started. The approved rule: after a refused unit of the root (a step outside any set, or a set whose branches were all refused by their providers), a later unit still runs only if every step in it is marked to run after a refusal (`Step.AfterRefusal`), needs no approval or confirmation, and every unit it depends on succeeded (`dependsOn` names a step key or the key of a set, never a branch). A later set runs only if all its branches qualify. Everything else is skipped. Inside one set, a refused branch still hands over to the next as before. When nothing more can run, the result is the first refusal, and the stop report lists the skipped steps beside the effects.

**What still stops everything.** A failure that is not a refusal (no evidence that nothing was done) stops at once, as before. A declined approval or confirmation stops everything (`Decision.Declined`): it is set on the refused `AWAIT`, and on a set whose branches were all refused when at least one of them was declined; a set refused only by providers lets the root continue, and a set that succeeded never passes it on. An expired or closed approval is classed as a failure without a refusal and so stops everything too.

**Why this one.** It is the only missing tree behaviour with a cost that can be shown now: in a plan of table, taxi and reminder, a refused table today also drops the reminder, although the person asked for it and it needs nothing from the table. It needs no new model output, no parallel dispatch (still one intent at a time), no condition language and no world model.

**How (built in step one).**
- `taskplanner`: `Step.AfterRefusal` (`json:"afterRefusal,omitempty"`). A proposal has no such field (decoded strictly) and Admit never sets it. `Plan.WithStepAfterRefusal` marks a step and recomputes the digest, which the engine verifies on load; tests use it now.
- `behavior`: the root `SEQUENCE` of a plan with a marked step applies the rule above; `Decision` gains `Skipped []string`, `Declined` and `RootFailed`. After a refusal every result of the root carries `Skipped`: on a failure (the first refusal, or a later failure that is not a refusal) the steps passed over before it, on a running or waiting result only the steps passed over so far, never the units not yet reached. A plan with no marked step is evaluated exactly as before. No `LoweringVersion` bump and no new stored status.
- The input gates stay first and the plan still waits as a whole.
- `engine`: the run stays RUNNING while a marked step can run, then pauses or cancels with the codes of today; the `work.stopped` report carries `skipped` (step and words of the capability) when steps were left out, also when such a run then stops for another reason: every stop report adds it (`stopWith`, and the report of an outcome dropped after a changed fact), for example an outcome that is not known (`r/stop/uncertain`), a binding that cannot be resolved, a held cancellation refused by the provider, or a refused booking reference (unknown, ambiguous, changed). There the list is extra data of the report only; it is omitted for a ReAct run, a run without a plan, or when the tree cannot be evaluated, and never holds back the report. The narrator prompt is unchanged. The progress line "done, next" is not written once a unit of the root failed; a run whose set recovered from a refused branch keeps its lines.
- The planner is not touched; a revision of the plan is admitted afresh and carries no marks.
- Unchanged: when an earlier branch of a set was declined and the set recovered, a later refusal is still reported with the code of a declined approval, as before. The tree side is tested (`behavior`, `TestAfterRefusal`); the report code of this case and a change request that arrives while a run goes on past a refusal have no scenario test yet.
- Tests: `behavior` `TestAfterRefusal` (including a later failure and a running unit after a refusal), `engine` `TestStopSkippedNamesThePassedOverStepsOnEveryStopAfterARefusal` and `TestStopReportDataCarriesTheSkippedStepsForEveryReason`, and the `TestAfterRefusal_` scenarios (integration).

## 5. What is not covered

- Running steps at the same time.
- A step that should not run when an unrelated one failed ("only if everything works out"): the person has no way to say that today; without `dependsOn` the steps are independent by the planner's own rule (`planner.md:15`).
- Undoing what was done when a later step fails (compensation). The person is told; nothing is undone.
- Sub-goals, methods, conditions, decorators: see section 3.

## 6. Parity (CLI, MCP, UI)

| Surface | Change |
|---|---|
| CLI (chat, inspect) | through the server; the run record shows skipped steps |
| UI (`ui/`, through the SDK) | the same record; a plan view shows skipped beside failed |
| MCP | work started through MCP runs on the same tree; no tool change |

## 7. Tests (red first) and measure

- `behavior` table tests, red today: three independent steps, the second failed: the third gets an intent (today: failure, no intent). A step that depends on the failed one is skipped, also through a set. All succeeded: success. A set among independent steps keeps its own order. Version 1 plans give today's decisions.
- Engine scenario: table, taxi (refused), reminder with no dependencies: the reminder Operation exists, the run stops as refused, the report fact lists one effect done, one refused, none skipped. With the reminder depending on the taxi: skipped, no Operation.
- Restart in the middle: the same Operations, none twice (the evaluation is from outcomes alone).
- Measure: the long-plan scenario of `design-long-plans.md` with a refusal injected at each step in turn. Report, before and after, the share of independent steps that ran, and the number of effects per run. No model is involved in the difference, so one run per position is enough.

## 8. Risks

- More effects after a failure: a reminder for an evening whose table was refused. It is what the plan says (no dependency), and the report names it; if this is unwanted the fix is a dependency, which the planner often omits (`NOTE-OPEN-QUESTION-CASES.md`: 5 of 18). This risk is why the slice is last and waits for the long-plan measurement.
- Two lowering versions to keep while old runs exist.

## 9. Open questions for the owner

1. Is "a failed step stops only what depends on it" the wanted rule, or should a refusal keep stopping everything until the person decides (the predecessor asked: retry, accept the partial result, change the plan)?
2. Build this only if the long-plan measurement shows the case, as proposed?
