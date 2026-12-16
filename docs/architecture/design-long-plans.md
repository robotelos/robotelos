# Design: measuring plans of four to six steps

> Status: DRAFT for agreement | 2026-12-03 | A measurement design. Its red tests are built (issue 37 and 48), M1 and M2 were run on 2026-12-14: [NOTE-LONG-PLANS-MEASURED.md](robotelos-agent/NOTE-LONG-PLANS-MEASURED.md). Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read. What is "expected to break" is a prediction from the code and from earlier numbers, to be confirmed by the red tests.

## 1. Why

No test and no live run covers a plan of more than three steps with dependencies. Reading the code shows why none could pass:

- **The limit that binds is 3, not 16.** `MaxSteps = 16` (`taskplanner/proposal.go:25`) bounds a compiled proposal (`proposal.go:177`). The model's plan is bound by `MaxPlanSteps = 3` (`taskplanner/answer.go:35, 179`), and the answer schema allows at most 3 steps and 2 dependencies per step (`taskplanner/schema.go:82, 117`). With constrained decoding the model cannot write a fourth step at all.
- The 3 is counted after code added derived steps (`taskplanner/next.go:198-210`). This is PI-1 of `DESIGN-DETERMINISTIC-PLANNING.md` (ADOPT, not built).
- Only the limit itself is tested (`taskplanner/answer_test.go:174`, `revise_test.go:185`). A revised plan may hold 6 (`taskplanner/revise.go:13`).

So today "book a table, a taxi there, a reminder and a taxi back" is a request the planner must shorten or fail. Before the limit is raised, we should know what else breaks.

## 2. What is measured

One scenario, written once and used at every layer:

> "Book a table for four at Luigi's on Friday at 19:00. Get me a taxi there for 18:30 and a taxi back home at 22:00, and remind me at 17:30 to get ready."

Wanted plan, four steps: `restaurant.reserve`; `taxi.book` (there) after the table; `taxi.book` (back) after the table; `reminder.create` after the table. Variants: (a) five steps, with "and remind me on Thursday at 20:00 to confirm with Anna"; (b) six steps, with a second table on Saturday; (c) the base request with no times, to load the questions; (d) the base request with "or at Mario's if Luigi's is full".

Capabilities: `restaurant.reserve`, `taxi.book` and `reminder.create` are the catalog of `capabilities.Registry()` (`capabilities/registry.go:27-33`). `conversation.post` and `progress.emit` are the engine's own report and status capabilities (`engine/engine.go:1112-1116`) and are not planned by the model; whether they appear in the planner's catalog on the dev stack was not traced.

Looked at, per run: whether a plan is valid; the capabilities; the `after` edges; planner calls used; questions asked; the order in which Operations were created; what was done when a middle step was refused; whether partial answers complete the plan.

## 3. What is expected to break, and why

| # | Expectation | Reason in code |
|---|---|---|
| B1 | No plan of four steps: the model writes three (drops or merges one) or the run stops | schema `maxItems` 3 (`schema.go:117`); a longer answer is `TOO_MANY_STEPS`, and the same fault twice stops the run (`next.go:99-103`) |
| B2 | **Values beyond the fifth question are sent as the planner's placeholders.** Variant (c) has nine missing values (3 for the table, 2 per taxi, 2 for the reminder). `planAsks` cuts the list to `MaxQuestions` = 5 (`answer.go:37`, `next.go:319-321`), and the engine marks open only the fields that are in the list (`engine/planning.go:118-128`). A field that was cut is not open, so its step is sent with whatever the model wrote for it. Reachable today with three steps and seven missing values | by reading; **the first red test of this document, and a second way to a booking at a time nobody said** |
| B3 | A step the model writes before the table, without `dependsOn` on it, runs before the table | independent steps run in the order the planner wrote them, dependencies first (`taskplanner/plan.go`, `order`; issue 495, before which they ran by key, so a taxi there written after the table could still run before it); an alternative set ranks by its first written branch. In a revision (`taskplanner/revise.go`, `ReviseStale`) the steps that stay come first, in the order of the old plan (a settled set stays whole at its rank), and the steps of the answer after them in the order written; a replaced step ranks as new, even when the answer reuses its key, so a new independent step does not overtake a kept step that is still pending. Written order is only a tie-break: a step written first without the edge is still sent before a later refusal. "wait, then remind" order was right in 5 of 18 runs on `qwen3:8b` (`NOTE-OPEN-QUESTION-CASES.md`) |
| B4 | A refused table leaves a reminder written before it (already created, B3) and no taxis; a refused first taxi drops the taxi back and the reminder although they do not depend on it | one root sequence, the first failure stops the rest (`behavior/behavior.go:241-243`); effects already made stay |
| B5 | Two `taxi.book` steps: the model quotes the same words for both times, and the second becomes a guess and is asked | `quoteLedger` (`taskplanner/grounding.go:128-175`): intended, but it adds questions as plans grow |
| B6 | Answers to several open questions at once are misnamed by the small model (`taxi_there.time` against `time`) | qualified names when a field is asked twice (`goalagent/obligations.go:29-48`); renaming by `resolveAnswerNames` fits one value or none (`obligations.go:300-322`) |
| B7 | The whole plan waits for the last missing value; nothing is booked while one taxi time is open | all input gates come first (`behavior.go:88-97`), by decision |
| B8 | Plan validity falls with length on `qwen3:8b` | 15 of 42 runs gave no usable plan on the fallback file (same note); wiring is the weak point of small models (TaskBench, arXiv 2311.18760, as cited in `DESIGN-DETERMINISTIC-PLANNING.md`) |
| B9 | A change in the middle ("make the taxi back 23:00") after two steps ran exceeds 6 steps in variants (a) and (b) | `MaxRevisedSteps` (`revise.go:13`) |

## 4. How it is measured

**M0, red tests (no model).**
- `taskplanner`: the wanted four-step answer derives and compiles. Red today (`TOO_MANY_STEPS`). Making it green is PI-1 plus a higher `MaxPlanSteps`; the number is the owner's (section 8).
- `taskplanner` and engine scenario for B2: a plan with seven missing values. Wanted: no step with a missing value is ever sent; either all are asked over more than one round, or the run tells the person it needs too much. Red today by reading.
- `behavior` and engine scenario with a scripted planner (the wanted plan handed in, as `runtime/internal/scenarios` does): the order of Operations; a refusal injected at each of the four steps in turn, asserting which Operations exist and what the stop report lists. These pin today's behaviour for B3 and B4 and turn red only where a design changes it (`design-htn-and-behavior-tree.md`).
- Scenario for B6 and B7 with a scripted interpreter: variant (c), answers given one value per message, in step order and in reverse; asserts that every value lands in its step and that nothing is sent before the last.

**M1, planner eval (model, no stack).** A new file `evalkit/testdata/planner-long.json`: the base request and variants (a), (b), (d), each in two wordings, split `dev` and `held`. Wanted: status, capabilities, `after` edges, alternatives. Not part of a committed baseline; run with `--data`, `qwen3:8b` k=3 and `qwen3.8:27b` k=1.

**M2, live (dev stack, test capabilities on).** One e2e spec `long-evening.json` in English for the scenario runner, base request, `qwen3:8b`, k=5: the four effects exist once each with the values of the request, in an order that respects the edges. Then the same with the test capability refusing the table, and refusing the first taxi. Then variant (c) with the answers given over several messages. Reported per run: effects, their values, their order, questions, planner calls, technical errors apart.

**Reading rule, fixed before any run.** M1 and M2 are findings, not a gate: this document decides nothing by a threshold. The numbers go to the owner with the proposal for the limit.

## 5. What is not covered

- Catalogs above the selector threshold; more than one domain beyond the three capabilities; voice.
- Plans above six steps.
- Fixing what is found: B1 is PI-1; B2 needs its own small design (ask in rounds, or refuse); B3 is `design-planner-fallback-ordering.md`, fault F5 (issue 495 made independent steps run in the written order; a missing edge stays the model's fault); B4 is `design-htn-and-behavior-tree.md`.

## 6. Parity (CLI, MCP, UI)

| Surface | Use in the measurement |
|---|---|
| CLI | `robotelos-eval planner --data` for M1, `robotelos-e2e` for M2 |
| UI (`ui/`) | not driven; the same server path. One manual pass of the base request to see that four effects and several questions are shown readably |
| MCP | not driven; work started through MCP is planned by the same code. No claim is made for it |

## 7. Risks

- Raising the limit before B2 is fixed makes B2 more likely. B2 is fixed first whatever the limit.
- A scripted planner proves the engine, not the model; M1 and M2 must both be reported, and not merged into one number.
- k=5 live runs are slow on the owner's machine; a cold model gives technical errors that are reported apart and not counted.

## 8. Open questions for the owner

1. Which limit after PI-1: 6 model-written steps (matches the revision limit and this scenario), with the compile bound of 16 for derived steps?
2. B2: ask the missing values in rounds of five, or tell the person the request needs too many values and ask them to say more at once?
3. Should the four-step scenario become a required e2e spec once it passes, or stay a measurement?
