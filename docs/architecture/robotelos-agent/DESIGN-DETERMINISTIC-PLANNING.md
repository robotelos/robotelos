# Design: deterministic planning for the `goal_task` strategy

> Status: TARGET | 2026-11-25 | Built: none of the mechanisms PI-0 to PI-14; section 1 describes what exists. Verified: every statement marked VERIFIED was read in the code of branch `feat/goal-agent-unified` on that day (path and line given); nothing was run; numbers marked QUOTED come from the ledger `ROBOTELOS-AGENT-PROGRESS.md` or a committed baseline file and were not measured again.

This is the single authoritative design for how the Goal Manager, the Task Planner (planning in a hierarchy is deferred, PI-12), the Behavior Tree, the Semantic Capabilities with their typed ports, and the shared state work together **in the `goal_task` strategy**. The `react` strategy is a separate design ([REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md), ADR 0020, owner decision O2): it never sees semantic capabilities or the capability graph, and nothing in this document applies to it unless a section says so.

It supersedes [DESIGN-HTP-METHODS.md](DESIGN-HTP-METHODS.md) (now HISTORICAL; its measured results are kept there). Work order: [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md). Checklist for coding agents: [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md). Deterministic scenarios: [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md), part 2. Metric names and the benchmark protocol: `docs/architecture/measurement-design.md` (the measurement authority; if a name here differs from it, that document wins).

**Goal.** Reduce what the product needs from the reasoning of a language model, so that smaller, faster, cheaper and edge models suffice. The means: what code can derive from declared contract data, code derives; the model keeps what needs language. **This goal is a hypothesis to be measured, not a result** (section 6).

**Standing rule (owner decision O12).** No natural-language word of any language in Go code. Every mechanism below is keyed on declared contract data (`Outcome`, `InputTypes`, `OutputTypes`, `Approval`, `RetrySafe`, `Kind`, `Serves`) or on structure (a count, a digest, a version), never on words. Confirmations, questions, progress and results stay model-written.

**Labels.** VERIFIED = read at the cited line on 2026-11-25. QUOTED = a number from the ledger or a baseline file, cited by row or file. INFERRED = a conclusion from verified facts, not observed in a run. TARGET = decided direction (owner decision or a default of the consolidation, marked DECIDED-BY-DEFAULT where the owner may reverse it). PROPOSED = this document's proposal, not yet decided. OPEN = a question for the owner.

**Sources of this document.** Three working papers of the consolidation of 2026-11-25 are cited as "report C" (the research review: 40 primary sources), "report D" (the planning study: a read-only reading of the code and the ledger) and "report E" (the measurement study, whose content is carried by `docs/architecture/measurement-design.md`). They are kept as historical records in [`consolidation-2026-11-25/`](consolidation-2026-11-25/README.md); what this design needs from them is carried here (section 3 from report D, section 6 from report C), and a code statement taken from report D is marked VERIFIED only where its path and line were read again for this document; the ledger numbers it quotes were not re-read.

**Notation.** `ri/` = `runtime/internal/`; `tp/` = `runtime/dataplane/planning/taskplanner/`. Ledger rows are cited as "ledger E19".

---

## 1. What is built

All rows VERIFIED unless marked.

| Part | What it does today | Where |
|---|---|---|
| Goal | Created only when a plan is adopted, one Goal per run (`goal_<run>`), objective = the planner's `goal.statement`, criteria derived by code from the capabilities' `Outcome` | `ri/engine/planning.go:245-289`; `tp/answer.go:173-180` |
| Several goals in one conversation | Open work items with stable refs, run-scoped questions and approvals, a chooser model over a closed list of refs, a cap of five open goals | `ri/engine/workitems.go:41`, `ri/engine/submit.go:48`, `db/migrations/20261125100000_waits_per_run.sql`; tests `ri/suites/scenarios/multigoal_test.go` *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): the cap of five goes. Until built, the code still has it.* |
| Planner call | One call for the whole request (`m1`), at most two repairs (`MaxPlanningCalls = 3`); the repair decision is a pure function of the recorded answers; feedback is codes and paths only | `tp/next.go:18`, `:59-105`; `ri/engine/planning.go:51-145` |
| Budget of model calls | Every run of either strategy has a budget of model calls (`engine.Config.MaxModelCalls`, `ROBOTELOS_ENGINE_MAX_MODEL_CALLS`, default `DefaultMaxModelCalls = 64`, robotelos/robotelos#771). The count is derived from the ledger (Operations of kind `model`, whatever their state), so a restart counts the same calls. A model call beyond it is never committed: the run tells the person (`work.stopped`, reason `BUDGET_SPENT`) and ends `CANCELLED`, its goal is given up with the reason `budget_spent` and is never `ACHIEVED`. Wall-clock time is not budgeted: a run may legitimately wait days for a person or watch a source for weeks, and a step is already bounded by `ModelTimeout` and the lease. Not yet: a budget per release (with this setting as the platform maximum) | `ri/engine/budget.go`; `ri/engine/engine.go` (`createOp`, `process`) |
| Answer format | `semantic-v2`: the model writes capabilities, values with a source label and a quote, alternatives, `dependsOn` between its own steps; never criteria, facts, bindings or tree nodes. Strict decoding refuses unknown fields | `tp/answer.go:21-171` |
| Derivation | For each typed input the model left out, code finds the producing step or the one producing capability, adds the step, binds the input, orders the steps; depth 3; a model-written binding is refused; a made-up value of a system fact is dropped and derived | `tp/derive.go:18`, `:30-117`, `:157-186` |
| Typed ports | `PortType{Type, Of, FromPerson}` on inputs and outputs. Only version fences of the platform capabilities are typed: reads give `agent.version`, `agent.revision`, `model.version`, `mcp_server.version`; six writes need them | `tp/plan.go:50-66`; `ri/capabilities/platform/catalog.go:62-205`, `:285-307` |
| Bindings | The plan holds `{step, output}`, not the value; the engine resolves it at dispatch from the producer's recorded result and validates the resolved input | `tp/plan.go:131-133`; `ri/engine/bindings.go:21-63` |
| Selection (progressive disclosure) | Above 20 offered capabilities one model call (`s1`) chooses at most 6 ids from a one-line index, limited by an enum schema; code adds the producers of typed inputs; the planning call holds only those contracts. An unusable choice stops the run (`selection_unusable`) | `tp/select.go:24-30`, `:34-46`, `:64-106`, `:109-169`; `ri/engine/planning.go:57-69`, `:461-493` |
| Catalog | Go code, one registry per engine process, filtered to capabilities that have a provider; frozen with its digest into every planning Operation; the decision reads the frozen catalog | `ri/dataplane/engine_role.go:272-339`; `ri/engine/planning.go:85-87`, `:187-204` |
| Policy | `allowAll`: every account may use every capability; no agent or release argument | `ri/dataplane/engine_role.go:198-206`, `:256`; `tp/plan.go:92-94` |
| Validation before admission | Schema-enforced decoding, duplicate effects, date bounds, grounding of a value in the request (quote), structure, authority, pins | `tp/next.go:183-248`; `tp/dates.go:34`; `tp/grounding.go:28`; `tp/plan.go:155-173` |
| Days | The model translates the person's words into a `DaySpec` (weekday identifier, days from today, month and day); code computes the date and checks "not before today, not after 1826 days". No word list | `tp/dayspec.go:17-88`, `:94`; `tp/dates.go:22`, `:34-73` |
| Open values | A plan that lacks only values of the person is adopted with open slots; each step waits (`AwaitInput`); an answer fills the slot and writes a plan revision without a planner call | `ri/engine/planning.go:106-130`; `ri/engine/answers.go:151`; `tp/withinput.go:29` |
| Behavior Tree | Not stored: `Lower(plan)` on every step. Node kinds `SEQUENCE`, `FALLBACK`, `AWAIT`, `AWAIT_INPUT`, `CAPABILITY`. `Next(tree, outcomes)` reads Operation outcomes only, never facts. One intent at a time | `ri/planning/behavior/behavior.go:29-41`, `:65`, `:190`; `ri/engine/engine.go:413-454` |
| Dispatch | Intent committed before the call, attempt counted under the epoch fence; a model call is asked at most 3 times | `ri/engine/engine.go:29`, `:741-821` |
| Evaluation | Facts written from declared outputs (scope `goal`), criteria three-valued, UNKNOWN resolved by provider evidence | `ri/engine/engine.go:455-474`, `:885-893`, `:954-1007` |
| Replan | A person's change or a `FACT_CHANGED` command: code computes kept, stale and unchanged steps, **then the planner model is called** (`mr<rev>/<commandID>/1..3`: a refused change does not advance the revision, so the next change gets calls of its own), code merges; at most 2 revisions per run. A revision whose added unbound action steps all repeat a step refused with evidence (`NOT_APPLIED`; capability and canonical input, frozen as `refused` in the first call, not rendered) is repaired with `REPEATS_REFUSAL`, checked after `DROPPED_OUTCOME` (#293 part A); a rejected change costs up to 3 planner calls; real-model repair is unproven until part B (planner.md does not explain the code). Known limits: the check ignores step key and pin version, so a person who deliberately asks for the same refused step again (for example because the world changed) is refused too until part B decides how that is allowed; a replan already in flight under the old key `mr<rev>/<n>` costs one extra planner call after the deploy | `ri/engine/replan.go:43`, `:238-261`, `:293-316`, `:340-359`; `tp/invalidate.go:29-71` |
| Promised outcomes after a changed fact (issue 292) | A revision caused by a `FACT_CHANGED` command must still deliver every outcome the goal promised and has not durably reached. Demanded are the criteria of the old plan whose step or set the revision cancels, and (a deliberate deviation from the issue, decided by the owner) those of a stale step. Only a criterion owner the revision adds may cover one: the same capability, or a capability with an outcome that shares a non-empty `Serves` purpose; a set is one unit; one to one by maximum bipartite matching with demanded and added units in the byte order of their keys (of two outcomes competing for one new step the earlier key wins). An uncovered outcome is a `DROPPED_OUTCOME` issue (`outcomes.<key>`, detail its capabilities) on the repair path. When the revision ends without a plan after such an issue (repair exhausted, same issue twice, or a later failure), the engine records the fact, cancels the invalidated unsent steps and closes their approvals and questions, sends the stop report (reason `CHANGED`), then rejects the command (`DROPPED_OUTCOME`) and pauses the run; the goal stays `ACTIVE`. The person's own `REPLAN` is not checked. The stop report has a fixed neutral fallback sentence for reason `CHANGED` (owner decision: a stop never leaves the person without a message). Open: a `Pending` list in `PlanningInput` and its sentence in `planner.md`, which need the planner-dataset pass^k measurement of ADR 0028 first; the replacement by a capability that shares `Serves` is proven by the `taskplanner` unit tests and one scenario with `route.walk` (the scenario catalog has no `test.walk`); resuming a run after this stop is untested and unspecified (a `CANCELLED` taxi Operation counts as started in `executing`, `ri/engine/engine.go` around line 487); an abandon between the two decisions is covered by one scenario (the run ends `CANCELLED`, the `FACT_CHANGED` command stays `PENDING`), the abandon of a paused run is issue 291 (PR 323), not in this branch | `tp/dropped.go`; `tp/next.go` (`NextFactRevision`, `reviseJudge`); `ri/engine/dropped.go`; `ri/engine/replan.go` (`replanning`); tests `tp/dropped_test.go`, `ri/suites/scenarios/dropped_outcome_test.go`, `ri/suites/scenarios/fact_changed_test.go` |
| Model roles | interpreter, chooser (same model as the interpreter), narrator, planner (kinds `plan` and `select`); a `ReAct` spec exists and is not used by the goal path. No judge model | `ri/models/models.go:43-59`, `:104-136`, `:184-207`; `ri/engine/engine.go:773-777` |

**Not built** (VERIFIED by search on 2026-11-25): a capability table or graph in PostgreSQL (no `CREATE TABLE` for capabilities under `db/`); a release-scoped catalog; token counts anywhere in `ri/models`, `ri/engine`, `ri/narrator`, `ri/interaction`, `ri/goalagent` (`ri/models/models.go:150-168` keeps only `resp.Text()`; `ri/models/telemetry.go:26-36` has calls and duration); a comparison of plan pins with the catalog at dispatch (`.Pins` is read only in `tp/approval.go:61` and written in `tp/plan.go:205`); a retry limit for retry-safe domain capabilities (`ri/engine/engine.go:998-1004` limits only the report and progress capabilities, `MaxReportAttempts = 5`); history for the planner or the selector (`PlanningInput.History` exists at `tp/render.go:41` and is never set at `ri/engine/planning.go:200-203`; `SelectionInput` has catalog and request only, `tp/select.go:172-175`); provenance on an admitted step (`tp/plan.go:125-145` has no such field); structured answers (`ri/goalagent/agent.go:420-421` returns "approvals are not supported yet"); guards, conditions or parallel nodes in the tree; memory or preferences. (2026-12-13: provider token counts are recorded per model call, not per Operation or run, #464.)

---

## 2. Who decides what: the model and the code

"Today" is VERIFIED (code references in section 1 and in the mechanism cards). "Target" is the state after the ADOPT items of section 3. "If the gates pass" is the state after the prototypes, only where their decision gate ([roadmap](PLANNING-IMPROVEMENTS-ROADMAP.md), section 4) is met.

| # | Step | Today: who decides, model calls | Target (ADOPT items) | If the gates pass (prototypes) |
|---|---|---|---|---|
| 1 | Routing | Code, 0 | unchanged | unchanged |
| 2 | Interpretation of a message | Model proposes, code decodes strictly, corrects once, decides: 1 call (2 attempts at most) | A structured answer (approve, reject, a value as data) skips the interpreter: 0 calls for that turn (PI-6) | unchanged |
| 3 | Which goal a wish is about | Code with 0 or 1 candidate, else the chooser: 0 or 1 | unchanged | unchanged |
| 4 | Objective and criteria | Objective: the planner's sentence. Criteria: code | unchanged | unchanged |
| 5 | Which capabilities exist for this agent | Process catalog and an allow-all policy: every agent sees everything | Code: the release's capability list, then policy (PI-2) | unchanged |
| 6 | Capability selection | Above 20 capabilities the model chooses from an index: 0 or 1 call (`s1`) | The same; a revision reuses the frozen choice instead of rendering the whole catalog (PI-5) | The selector sees the last messages (PI-10) |
| 7 | Planning | Model: 1 to 3 calls (`m1..m3`) | The same; the step limit counts only the model's steps, so derived steps no longer cause an unrepairable repair loop (PI-1) | unchanged |
| 8 | Derivation (prerequisite steps, bindings, order, facts, criteria, the date of a day) | Code, 0 | unchanged | Entity ids named by a display name are looked up, not written by the model (PI-8) |
| 9 | Validation and admission | Code, 0 | Plus a pin check at dispatch (PI-3) | unchanged |
| 10 | Missing values | Code decides what is asked from the model's labels; narrator words the question; interpreter reads the answer: 2 calls per question | The same; an answer sent as data needs no interpreter call (PI-6) | A value the person already gave in this conversation is filled or offered for confirmation by code (PI-7) |
| 11 | Approval | Code decides the need and the fingerprint; narrator asks; interpreter reads yes or no: 2 calls | An approval answered through the obligation needs no interpreter call (PI-6) | unchanged |
| 12 | Scheduling | Code: tree recomputed from the plan, sequence, fallback, one intent at a time | unchanged | unchanged |
| 13 | Dispatch and retries | Code; retry-safe capabilities are retried without a limit | Code with a bound (PI-4) | unchanged |
| 14 | Evaluation | Code, three-valued | unchanged | unchanged |
| 15 | Replan | Code computes the scope, **the model plans the rest**: 1 to 3 calls | The same with a smaller catalog (PI-5) | unchanged (repair without the model is deferred: PI-14) |
| 16 | Narration | Model, 1 call per message, checked against facts by code | unchanged (O12) | The acknowledgement of a work turn is written by the interpretation call (PI-9) |

Calls per goal today (INFERRED from the map, report D section 1.2; **not measured end to end**): one step, small catalog, nothing missing, no approval: 4 (interpreter, acknowledgement, planner, result); with one missing value 6 or 7; with an approval 6; two or three steps add 1 to 3 progress lines; a catalog above 20 adds 1; a change adds 1 to 3 planner calls and 1 narration. PI-0 makes this a measured number before anything else changes.

---

## 3. The mechanisms

Verdicts: **ADOPT** (build, test first), **PROTOTYPE FIRST** (build behind a switch, judge by the named measurement, then decide), **DEFER** (not now; the trigger is named), **REJECT**. The verdicts are those of the phase 1 study of this consolidation (report D, the planning study), weighed against the research review (report C, summarised in section 6) and fixed by the owner decisions O8, O11, O12 and the defaults recorded for the consolidation (DECIDED-BY-DEFAULT: the owner may reverse them). Hypothesis ids T1 to T10 are defined in section 6.2.

Every "expected effect" below is a hypothesis with the measurement that can refute it. No number in an "expected effect" has been measured unless it says QUOTED.

### PI-0. Count tokens and model calls: ADOPT, first

- **Problem and evidence.** No token count is recorded (VERIFIED, section 1). Interpreter, chooser and narrator calls are not Operations: only planner and selector calls are in the ledger (VERIFIED: `ri/engine/planning.go:207`, `:475`). Calls per goal can be read only from aggregate metrics. No mechanism below can be judged on tokens, and calls per goal only in aggregate. (2026-12-13: provider token counts are recorded per model call, not per Operation or run, #464.)
- **Mechanism.** Read the provider's usage from the Genkit response in `(*Models).generateRaw` and the tools path, and record it by role (the tools path is instrumented by ReAct task 36, not by planning task 1). Count model calls per agent turn and per run. Store the usage of planner and selector Operations with the Operation.
- **Interfaces and data model (PROPOSED).**
  - `ri/models`: `type Usage struct { InputTokens, OutputTokens int64; Known bool }`. `Known` is false when the provider reports nothing: absent is never recorded as zero. `generateRaw` returns the usage with the text.
  - Metrics: the instrument names are those of `docs/architecture/measurement-design.md` (GenAI token histogram `gen_ai.client.token.usage` with the one new allowed key `gen_ai.token.type`: DECIDED-BY-DEFAULT E-Q2; per-turn and per-run call histograms). `ri/obs/obs.go:88-91` (`Allowed`) gains that one key; the ReAct track adds `robotelos.tool.kind` to the same map: one change, agreed order.
  - Ledger: a nullable column `usage json` on `robotelos_engine_operations`, holding `{"input_tokens":n,"output_tokens":m}` and written for the model Operations of both strategies (new migration in `db/migrations`, idempotent, pgTAP column test; ADR 0026 adds a column `evidence_ref` to the same table in its task T4: two additive migrations, in either order). **Correction to report D**, which proposed two fields inside the recorded result: the result of a planning Operation is the model's raw answer and is decoded strictly (VERIFIED: `ri/engine/planning.go:77-80`, `tp/answer.go:127-171`), and `result_digest` is the hash of it (`ri/engine/engine.go:853-856`), so the usage cannot live inside `result`. No new table.
  - `engine.Model.Complete` (`ri/engine/types.go:34-36`) returns the usage beside the answer. Every implementer changes in the same slice.
  - `ri/models/modelstest`: the scripted server sends fixed token counts and counts selector calls (today `Calls.Counts()` returns interpreter, planner and narrator only: `modelstest.go:35-45`).
  - `ri/evalkit`: prompt and completion tokens per case beside `latency_ms`.
- **Expected effect.** None on behaviour.
- **Risk.** A provider adapter that returns no usage. The Ollama plugin of Genkit maps `prompt_eval_count` and `eval_count` (report E, read in the Genkit v1.14.0 source; not re-read here); the Azure path is unverified.
- **Dependencies.** None. Everything else depends on it.
- **Measured by.** Scenarios DET-TOK-1 and DET-CALL-1; baseline B5 of the measurement protocol.
- **OPEN (question 1, section 9).** Complete tokens per goal on a live stack need the interpreter and narrator calls too, which are not Operations.

### PI-1. The step limit counts the model's steps: ADOPT

- **Problem and evidence.** `MaxPlanSteps = 3` (`tp/answer.go:35`) is checked in `derivePlanWithout` (`tp/answer.go:198-203`) on the plan **after** `ExpandAnswer` added the derived steps (`tp/next.go:198-210`: `*a.Plan = expanded`, then `DerivePlan(*a.Plan, cat)`). VERIFIED. INFERRED: two fenced writes in one request become four steps (two derived reads) and give `TOO_MANY_STEPS`; that issue goes back to the model as repairable feedback (`tp/next.go:240-247`, `:104`), and the model cannot repair steps it did not write. No test covers two writes in one request.
- **Mechanism.** Count the steps the model wrote against `MaxPlanSteps` **before** `ExpandAnswer`; check the expanded plan against the existing compile bound `MaxSteps = 16` (`tp/proposal.go:25`). The same in `NextRevisionStale`.
- **Interfaces.** No type changes. `judge` and `NextRevisionStale` in `tp/next.go`; `derivePlan` is called with `MaxSteps` for the expanded plan.
- **Expected effect.** Removes one repair loop that cannot succeed (up to 2 wasted planner calls and a stopped run for such requests). No effect on other requests.
- **Risk.** Longer plans meet the sequence-only tree; acceptable, the order is derived.
- **Dependencies.** None. Do it before the baselines that add 4 to 6 step cases.
- **Measured by.** Red test first (the inference must be confirmed by the failing test); scenario DET-LIM-1.

### PI-2. Release capability list: ADOPT the list (O8); the control-plane resource is ADR 0019

- **Problem and evidence.** One catalog per engine process and an allow-all policy without an agent argument (VERIFIED, section 1). Every `goal_task` agent of an account sees every capability, and a narrow agent pays the selector call for capabilities it should not have. Admission checks the proposal against today's catalog (`ri/engine/planning.go:109`, `:135`) while the decision uses the frozen one (`:86-87`).
- **Mechanism.** Section 4 is the full design. In short: the release of a `goal_task` agent names capability ids; the engine intersects the offered catalog with that list before selection and planning, freezes the result with the planning Operation (as today), and admits the plan against the frozen catalog.
- **Interfaces and data model.** `engine.Agent.Capabilities []string` and `engine.Agent.Scoped bool` (`ri/engine/types.go:50-58`); `allowedCatalog` (`ri/engine/planning.go:171-184`) admits the agent and intersects; `taskplanner.Admit` is called with the frozen catalog. No table. How the list is authored, compiled into the release and carried to the data plane is ADR 0019 (Capabilities as control-plane resources and the release capability list).
- **Expected effect (INFERRED).** An agent with 20 or fewer capabilities plans in one call instead of two; the prompt shrinks by the contract lines removed (QUOTED: 11,188 characters with 3 capabilities, 17,665 with 31, ledger E15 and E16 on prompt size). Effect on small-model success: hypothesis T1 and T2.
- **Risk.** A release whose list changes while a run is pinned: the list is frozen with the planning Operation. A release without the key: section 4.3.
- **Dependencies.** ADR 0019 for the release format. The engine side can be built and tested with a scripted `AgentAdmitter` before the format exists.
- **Measured by.** Scenarios DET-REL-1, DET-REL-2; selector calls per run by agent.

### PI-3. Pin check at dispatch: ADOPT

- **Problem and evidence.** The plan pins contract versions (`tp/plan.go:204-207`) and the pin is part of the step identity and of the approval fingerprint (`tp/approval.go:59-74`, `:80-82`), but nothing compares the pin with the catalog when a step is sent: `resolveBindings` validates against whatever `e.cfg.Catalog` holds now (`ri/engine/bindings.go:57-61`). VERIFIED. INFERRED: after a deployment that changes a contract, a running plan is sent against the new contract with an approval that was given for the old one.
- **Mechanism.** Before an intent becomes an Operation (`ri/engine/engine.go:442-454`, the place of `resolveBindings`), compare the pinned version of the step's capability with the current definition. Missing capability or a different version: stop the run with reason code `contract_changed` (stop class `INTERNAL`, which exists: `ri/engine/stop.go:18`), nothing is sent. Later, when a scenario needs it: revise instead of stop.
- **Interfaces (PROPOSED).** `func PinFault(p Plan, s Step, cat Catalog) string` in `tp` returning `""`, `"capability_removed"` or `"version_changed"`: pure, unit-tested. No data change.
- **A guard for the declarations (PROPOSED).** The check relies on the owner of a capability raising `Version` when the contract changes. A unit test with a golden list `{id, version, contract digest}` fails when a digest changes while the version did not.
- **Expected effect.** None on model calls. Closes a gap in the rule "persist the intent before execution against a pinned contract".
- **Risk.** A deployment that raises a version stops running plans of that capability; that is the intended behaviour and is visible as a stop report.
- **Dependencies.** None.
- **Measured by.** Scenario DET-PIN-1.

### PI-4. A bounded retry policy: ADOPT

- **Problem and evidence.** An UNKNOWN outcome of a retry-safe capability with no provider record is authorized again without a limit; only the report and progress capabilities stop at five (`ri/engine/engine.go:998-1004`); the delay tops out at 30 s (`:1018-1025`). VERIFIED. QUOTED: before the cap for reports existed, one report was attempted 126 times and starved the model server (ledger L08).
- **Mechanism.** A limit per capability. At the limit:
  - `Kind == QUERY`: the Operation becomes `FAILED` with a reason code; the tree decides (an alternative, or the end).
  - `Kind == ACTION`: the Operation stays `UNKNOWN` and the run stops as uncertain (`stopUncertain`, the path of `ri/engine/engine.go:1005`). It never hands over to another branch.
- **Why the two cases differ (PROPOSED; a deviation from report D, which sends both to `FAILED`).** A `FAILED` step of a set of alternatives starts the next branch (`ri/engine/engine.go:335-337`, the Fallback node). For an effectful capability "the provider has no record yet" is not proof that nothing happened, and the existing rule is that an unknown outcome never hands over (`ri/engine/types.go:135-142`; test `TestAnUnknownOutcomeNeverHandsOverToTheNextBranch`, `ri/suites/scenarios/alternatives_test.go:157`). The ReAct plan makes the same split: read-only calls end `FAILED(unknown_exhausted)` after 3 attempts, writing calls stop as uncertain ([REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md), the UNKNOWN rule of its section 3).
- **Interfaces and data model.** `CapabilityDef.MaxAttempts int` (`tp/plan.go:20-55`; zero selects `DefaultMaxAttempts = 3`, the number the ReAct plan uses). The field is part of the contract and of the catalog digest. No table.
- **Expected effect.** None on model calls in the normal case; bounds a loop that competes with model calls on a single local model server.
- **Risk.** A provider that is down for longer than three tries ends a read step that would have succeeded later; the person is told and can ask again.
- **Dependencies.** None.
- **Measured by.** Scenarios DET-RTY-1 and DET-RTY-2.

### PI-5. A revision reuses the frozen selection: ADOPT

- **Problem and evidence.** A revision does not select again and renders the whole allowed catalog: `replanning` calls `planningCall` (`ri/engine/replan.go:295`), which calls `allowedCatalog` (`ri/engine/planning.go:162-168`). VERIFIED. QUOTED: with 31 capabilities the planning prompt is 17,665 characters without selection and 10,856 after it (ledger E19 on selection).
- **Mechanism.** When the run has a succeeded selection Operation `s1`, the catalog of a revision is `NarrowCatalog(choice of s1 ∪ capabilities of the kept steps, catalog frozen in s1)`. If the planner answers `UNSUPPORTED` on that catalog and the allowed catalog is larger, the engine selects once more for this revision (Operation `sr<rev>`, request = the words of the change) and plans again with the new choice (Operations `mr<rev>b/<n>`). At most one re-selection per revision.
- **Interfaces.** `planningCall` takes the catalog from the caller; `replanning` computes it. `PlanningInput` unchanged. Ledger queries must filter on `capability`, never on a key prefix (the ReAct strategy also uses `m<k>` keys, with capability `model.step`).
- **Expected effect (INFERRED).** A revision prompt at 31 capabilities drops from about 17.7k to about 10.9k characters with no extra call in the common case; a change that needs a capability outside the choice costs one extra small call.
- **Risk.** A change that needs another capability and that the planner does not answer with `UNSUPPORTED` but with a wrong plan from the narrow catalog. The validators and the approval are the protection; the planner revision cases of the evaluation set measure it.
- **Dependencies.** PI-2 (the allowed catalog is the release's).
- **Measured by.** Scenarios DET-REV-1 and DET-REV-2; prompt-size ceiling test.

### PI-6. Structured answers on the goal path: ADOPT, sequenced with the ReAct approval slices

- **Problem and evidence.** A yes, a no and a value are read by the interpreter even when a client could send them as data: `goalagent.Resume` returns "approvals are not supported yet" (`ri/goalagent/agent.go:420-421`, VERIFIED). QUOTED misreads sit exactly here: the bare "no" (ledger L02, L09), rejects phrased with a negated object (ledger E23).
- **Mechanism.** A client answers an approval or an input obligation through the protocol's obligation command, as data. For the goal path the answer goes to `engine.RequestApproval` (`ri/engine/approvals.go:136`) or `engine.AnswerObligation` (`ri/engine/answers.go:151`) directly, with the obligation id, its version and the responder. Free text still goes through the interpreter. Voice gains nothing.
- **Interfaces.** `goalagent.Resume` is implemented; the protocol side (`server.RaiseApproval`, the answer command, the digest check) is built once by the ReAct track ([REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md), tasks 20 to 23, owner gates D2 and OI7 there). This is a shared **protocol** mechanism; it shares no planner or strategy code (O2). No data-model change on the engine side: `ApprovalDecision` and `ObligationAnswerRequest` already carry what is needed (`ri/engine/approvals.go:113-121`, `ri/engine/answers.go:34-43`).
- **Expected effect.** Such a turn costs 0 model calls for interpretation instead of 1; the misreads above cannot occur on it. The acknowledgement after it stays model-written.
- **Risk.** Two answer paths for one obligation (text and data) must end in the same engine command; the engine already takes the first valid answer and returns the recorded disposition for a repeat.
- **Dependencies.** ReAct tasks 20 to 23.
- **Measured by.** Scenarios DET-ANS-1, DET-ANS-2; calls per turn (PI-0).
- **Rejected variant.** A trained intent classifier in place of the interpreter: section 7.

### PI-7. Fill from history before asking: PROTOTYPE FIRST

- **Built for a request that refers to an earlier thing** (robotelos/robotelos#1055, `taskplanner/take.go`): the values come from the thing that is meant, not from the newest run of the conversation. The mechanism below, for a request that refers to nothing, is not built.
- **Problem and evidence.** The planner sees only the request; nothing from earlier turns or earlier goals reaches it (VERIFIED, section 1). Asking is the main planner cost in the data. QUOTED: 18 needless questions and 30 slot questions in 156 planner runs (baseline `ri/evalkit/testdata/baselines/planner-qwen3-8b.json`, ledger E07). Context fill was decided in [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) (decision 4) and is not built (ledger G3).
- **Mechanism (prototype scope: source `history`, the same conversation only).**
  1. A person-given input gets a port type with `FromPerson: true` (for example `party.size` on `party_size`). These types do not exist yet on the domain capabilities.
  2. When the first planning call is created, the engine collects the **known values**: for each `FromPerson` port type of the offered catalog, the value of that type in the step inputs of earlier runs of the same conversation, started by the same principal, whose Goal is `ACHIEVED`; the newest wins. They are frozen into the planning Operation, so the decision stays a pure function of recorded data.
  3. After `planAsks` (`tp/next.go:302-323`), for each ask with reason `MISSING` whose field has such a type and a known value: validate the value against the capability's input contract, then
     - capability `Kind == QUERY`: fill;
     - capability asks for approval (`Approval`): fill (the approval is asked for exactly this input: the fingerprint covers it);
     - any other `ACTION`: turn the ask into `CONFIRM` with the known value as the assumed value (`AskConfirm` exists: `tp/slots.go:117`).
  4. The source of every value survives admission.
- **Interfaces and data model (PROPOSED).**
  - `tp.PlanningInput.Known []KnownValue`, `type KnownValue struct { Type string; Of map[string]json.RawMessage; Value json.RawMessage; Ref string }` (`Ref` = `run_id/step_key`).
  - `tp.Step.Provenance map[string]FieldSource` with `json:"provenance,omitempty"`; a new source constant `SourceHistory = "history"` beside those of `tp/slots.go:18-21`, and `FieldSource.Ref string`. The field is in the plan digest and **not** in `StepIdentity` (`tp/approval.go:59-74` hashes key, capability, version and input only), so Operation keys and approvals do not change.
  - No migration for the prototype: the values are read from `robotelos_engine_runs.plan` of the conversation.
  - A switch in the engine configuration; off by default.
- **Later sources, not in the prototype (TARGET of the task contract, not designed further here).** `preference` and `account`, and history across conversations: facts of scope `principal` and `account` in `robotelos_facts` (both scope kinds are already allowed by the table: `db/migrations/20261113130000_goals_and_engine.sql:61`), with two new columns `provenance` and `qualified_until`, row-level security and pgTAP tests per `db/AGENTS.md`.
- **Expected effect (hypotheses).** Fewer questions per request; one narrator and one interpreter call saved per avoided question. Hypothesis T10 (state held by code and given to the model raises success, most for small models) is tested by a second arm that also renders the known values into the planning prompt.
- **Risk.** A stale or wrong fill. Bounded by the three-way rule above; a wrong fill is caught when the person answers the confirmation or the approval differently.
- **Risk of the typing itself (VERIFIED).** Today every typed input is taken out of the list of fields the model must give (`ModelInputSchema`, `tp/derive.go:278-300`), because typed inputs so far are facts of the system. A `FromPerson` port typed that way would stop being required of the model, and the model could leave more values out. The prototype therefore keeps a `FromPerson` port required for the model, and the planner dataset is measured before and after the typing alone.
- **Dependencies.** PI-0; port types on person-given inputs.
- **Measured by.** Questions per request, questions avoided, wrong fills caught (the metrics of ledger G6); scenario DET-MEM-1; decision gate G-7 of the roadmap.
- **What the literature says (section 6).** State owned by code is strongly supported; deterministic slot carry-over against model-based tracking with small models is not measured anywhere.

### PI-8. An entity named by its display name: PROTOTYPE FIRST (O11)

- **Problem and evidence.** Entity ids are untyped inputs the model must write: in `ri/capabilities/platform/catalog.go:175-205` `About: "agentId"` is the anchor of the version type, not a typed port (VERIFIED). A producer is derivable only if its required inputs are covered by the consumer's inputs under the same name (`tp/derive.go:157-186`), so "list, then pick, then get" cannot be derived. A request that names an agent by its display name has no deterministic path (INFERRED).
- **Mechanism (PROPOSED).** Resolution at planning time, by a ledgered read:
  1. An id input gets a port type with a declared **resolver**: a `QUERY` capability that takes a text and returns a list of `{id, label}`.
  2. The model writes what the person said into the field, labelled as the person's with the quote (as for every value). Code decides structurally whether the value is an id (it satisfies the id format of the input schema) or not. No word is read.
  3. Not an id: before the plan is admitted, the engine runs the resolver as an Operation of the run (key `q/<step>/<field>`, with the person's delegation, intent first, result recorded). The provider does the matching; code only counts the result.
  4. Exactly one item: the id is filled, source `lookup` with the Operation as reference. Several: the plan is adopted with the slot open and an input obligation of kind `choice` whose candidates are the items; the narrator words the question, and the answer is read by the existing chooser pattern over a closed list of refs plus "none" (QUOTED for that pattern: 48 of 57 and 51 of 57, wrong work 0, ledger E23). None: an ordinary `MISSING` ask. **Ambiguity is never resolved by taking the first.**
- **Interfaces and data model (PROPOSED).** `PortType.Resolver *Resolver`, `type Resolver struct { Capability, Query, Items, ID, Label string }` (the capability id, its text input, its list output, and the two members of an item); obligation kind `choice` (designed in [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) section 2, not built); a narrator fact kind for the choice question (a prompt rule, no fixed sentence). No table. Unverified: the exact name of the text filter input of `platform.agents.list` ("optionally filtered by a text", `catalog.go:62-65`).
- **Alternative considered.** Resolution at run time by a new tree node. Not chosen for the prototype: it needs a new node kind and an obligation raised during execution; resolution before admission needs neither and keeps `sameThing` (`tp/derive.go:190-202`) working on real ids.
- **Expected effect (hypotheses).** The model no longer copies opaque identifiers; requests by name become plannable. Cost: one read per named entity, and one question when the name is ambiguous.
- **Risk.** An extra read with the person's delegation; a label is text from a tenant and reaches the narrator as data only.
- **Dependencies.** PI-0; the `choice` obligation; the chooser.
- **Measured by (O11).** Questions per request and wrong fills caught; scenarios DET-NAM-1 to DET-NAM-3; decision gate G-8.

### PI-9. Fewer calls per goal by non-text means: PROTOTYPE FIRST (O12)

- **Problem and evidence.** Every message is a model call. A work turn pays an acknowledgement that may claim nothing, written by the narrator after the interpreter has already run (INFERRED from the call map; calls per goal are not measured until PI-0).
- **What O12 rules out.** Replacing acknowledgement and progress by a machine-readable status rendered by the client, or by fixed sentences (card D12 of the planning study): REJECTED, section 7.
- **Mechanism (prototype).** The interpretation call also returns the acknowledgement text for a turn that becomes work, as one more member of its answer schema. The text is still model-written and still checked by the narrator's code check of assertions against facts; when the check fails, the narrator is called as today. The second non-text means, structured answers, is PI-6.
- **Interfaces.** One optional member in the interpreter's answer schema (`ri/models/schemas.go`, `ri/interaction`), a switch in `ri/goalagent`. No data change.
- **Expected effect (hypothesis).** One model call less per work turn.
- **Risk.** QUOTED: more interpreter **context** cost accuracy before (4 of 16 against 15 of 16 with open work and open values both shown, ledger L02). This adds an output member, not context; whether it costs accuracy is exactly what the gate measures.
- **Dependencies.** PI-0; baselines B0 and B2.
- **Measured by.** Calls per turn; interpreter evaluation on the dev and held sets against the A/A spread; decision gate G-9.

### PI-10. Selection at scale: PROTOTYPE FIRST (a measurement, then one small change)

- **Problem and evidence.** QUOTED: selection works at 31 capabilities (42 of 42 choices, 14 requests, k 3, ledger E19) and saves 14 per cent of the prompt for one more call. The threshold of 20 has no source (section 6.1). The choice does not see the conversation (`tp/select.go:172-175`, VERIFIED); the ledger names the effect: a short answer has nothing to choose from (ledger E19). The index is sorted by id, not grouped (`tp/select.go:34-46`).
- **Mechanism.** (a) Measure first: a selection dataset with distractors at 50, 100 and 200 entries; miss rate (recall), precision, tokens, latency; with and without the index. (b) Then pass the last messages to the selector (`SelectionInput.History`). (c) Grouping by domain or a pre-rank only if (a) shows a miss rate that the index does not fix.
- **Expected effect (hypotheses T1, T2, T3).** The index protects a small model as the catalog grows; below about 20 it is no better and costs latency; end-to-end success never exceeds the recall of the choice.
- **Risk.** A ranker in code needs either words (forbidden by O12) or an embedding model (a new dependency): REJECTED now, section 7.
- **Dependencies.** PI-0; the selection suite of the measurement protocol.
- **Measured by.** Decision gate G-10.

### PI-11. Repair: feedback against a second sample, and escalation: PROTOTYPE FIRST (measurement only, low priority)

- **Problem and evidence.** QUOTED: 149 of 156 planner runs needed one call and 7 needed two; the failed checks are mostly semantic (right-status 28, no-needless-question 18, right-order 15), which no validator detects (baseline `planner-qwen3-8b.json`, ledger E07). The literature finds that the content of validator feedback mattered little compared with simply sampling again (section 6.1).
- **Mechanism.** Two measurements on the planner dataset, no product change: (a) repair with codes and paths against asking again without feedback, same validator (hypothesis T6); (b) the repair calls `m2`, `m3` on a second, larger model.
- **Verdict detail.** A difficulty router (a classifier that picks the model before the call) is REJECTED: section 7.
- **Measured by.** Valid-after-repair within three calls; total failed checks.

### PI-12. Hierarchical planning, plan to the next boundary: DEFER

- **Problem and evidence.** The source inputs of the earlier design ask for it. In the code a plan is one call for the whole request, at most three model-written steps. **The repository holds no measurement that this fails**: the dominant planner failures are wrong status, needless questions and wrong order on plans of one to three steps, and no dataset has a catalog above the threshold. No paper tests the boundary rule (section 6.1).
- **Mechanism (if built).** Code partitions the selector's choice into groups (connected components over typed ports, or the id prefix) and plans one group at a time. It needs relations between goals ([DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) layer 2, not designed further).
- **Expected effect.** More calls, each smaller; net effect on success unknown.
- **Trigger (DECIDED-BY-DEFAULT).** The planner dataset has cases of 4 to 6 steps over two domains (after PI-1), and a required scenario with more than three model-written steps fails with one-shot planning in measurement (decision gate G-12).

### PI-13. Guards and preconditions over the value of a fact: DEFER

- **What exists.** A typed input without a value is the precondition "a fact of this type exists for this thing"; a typed output is its effect; `Outcome` is a postcondition on one result field. There is no condition over a fact's value, no effect that makes a fact false, no guard node (VERIFIED: `tp/plan.go:50-74`; `behavior.go:34-41`).
- **Problem observed.** None measured. QUOTED: 15 right-order failures in 156 runs (ledger E07); the ledger's examples are alternatives chained by mistake and effects of a description's wording, not missing preconditions.
- **Mechanism (if built).** `CapabilityDef.Requires []FactCondition{Type, Of, Op, Value}` evaluated by a `Condition` node before the leaf, three-valued (UNKNOWN does not pass), reading recorded facts only: not a world model.
- **Trigger (DECIDED-BY-DEFAULT).** The 15 right-order failures are classified (a reading task on the baseline file, no model needed) and a share of them is a missing precondition; and the scenario "external state change" (S34) is scheduled, which is the first that needs a guard (decision gate G-13).
- **Rejected with it.** Full PDDL or HTN modelling of capabilities: section 7.

### PI-14. Repair without the model: DEFER; the fence rule is decided now

- **Problem and evidence.** On a fact change code already computes which steps are stale and which stay (`tp/invalidate.go:29-71`, `ri/engine/replan.go:238-261`) and then calls the planner (`ri/engine/replan.go:293-316`). VERIFIED. The endpoint that would bring a fact change from outside is parked ([DESIGN-FACT-CHANGE-ENDPOINT.md](DESIGN-FACT-CHANGE-ENDPOINT.md)); the tree cannot react to a fact because it does not read facts.
- **Mechanism (if built): a ladder, the model last.** (1) Every stale step is a `QUERY` or was never sent: run it again, keep the plan, no planner call. (2) The stale step is a branch of a set with untried branches: take the next. (3) Otherwise the planner, as today. A pure `tp.Repair(plan, invalidation, outcomes) (Plan, RepairKind)`.
- **Decided now (DECIDED-BY-DEFAULT): a refused fenced write is never repaired by reading the version again and sending again.** The bound fence protects only the seconds between the read and the write; an automatic re-read makes the last writer win, and the approval fingerprint would not change, because the plan holds the binding and not the value. A conflict needs a new approval. Scenario DET-FNC-1 pins this behaviour.
- **Trigger.** S34 and the fact-change endpoint are scheduled; hypothesis T8 is then testable (decision gate G-14).
- **What the literature says.** Thin: section 6.1.

---

## 4. Capability selection and release scope (owner decision O8)

### 4.1 The pipeline, in order

```
process catalog          every capability that has a provider in this engine process   (built)
  ∩ release list         the capability ids the agent's release names                   (PI-2, TARGET)
  ∩ policy               what the account may use; allow-all today                      (built, allow-all)
  = offered catalog
       │  more than SelectionThreshold (20) entries?
       ├─ no ──► planning call with every offered contract                              (built)
       └─ yes ─► selection s1: the model picks at most 6 ids from a one-line index      (built)
                 + producers of the typed inputs of the picked ones (NarrowCatalog)     (built)
                 = planning catalog ──► planning call                                    (built)
  frozen with its digest in the planning Operation; decision and admission read it      (admission: PI-2)
  a revision: choice of s1 ∪ capabilities of the kept steps; re-select once on UNSUPPORTED  (PI-5)
```

Rules that hold at every stage:

- **The model cannot propose what it is not shown** (`ri/engine/planning.go:147-148`), and code refuses a capability outside the frozen catalog.
- **No fallback to the full catalog.** A choice that misses ends in `UNSUPPORTED` or a question, never in a planning call over everything (scenario DET-SEL-3). A fallback in which the model composes from every contract is the ReAct pattern, which is the other strategy.
- **The strategy is never read from a capability name**, and a failed goal plan never falls through into a tool loop.

### 4.2 The release list (now) and the Capability resource (next)

TARGET per O8 and [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md): **stage 1, now**, a list of capability ids in the release of a `goal_task` agent; **stage 2, next after stage 1** (owner decision O14; first implementation type `mcp`), the Capability control-plane resource with a contract and an implementation, resolved into the release at compile time. The authoring surface, the compile rules and the place of the list in the release are ADR 0019's (its open point 1: a key of `settings` or a top-level key with a schema bump); this document fixes only what the engine does with the list:

1. `AgentAdmitter.Admit` returns the list with the release (`engine.Agent.Capabilities`, `Scoped`). The admission of a conversation is pinned (`ri/engine/types.go:72-78`), so every run of a conversation sees the same list. An id the engine process does not know is refused at admission with a named reason and reported as `Blocked` (ADR 0019 decision 2); it never reaches planning.
2. `allowedCatalog` intersects before the policy is asked. The result is what selection and planning see, and what is frozen.
3. `taskplanner.Admit` runs against the frozen catalog, so a plan (including a `semantic-v1` proposal on the legacy path, `tp/next.go:74-79`) cannot use a capability outside the release.
4. A `react` release carries no capability list, and a capability list is never shown to a ReAct run (O2).

A capability graph stored in PostgreSQL is **not** part of this step: adjacency over typed ports is computed per call in two short loops (`tp/derive.go:157-186`, `tp/select.go:64-106`), and the benefit that matters, release scope, needs a list, not a graph (section 7, N1). `ROBOTELOS-AGENT-CURRENT-STATE.md` is corrected accordingly by its owner (O8).

One finding for ADR 0019 (INFERRED): the registry refuses a capability without `Outcome` and `Outputs`, and an MCP tool declares neither, so the goal path cannot use a raw MCP tool. A capability implemented by an MCP tool needs an owner-declared outcome and one mapping (read-only to `Kind` and `RetrySafe`, `needsApproval` to `RequiresApproval`), or approval and read-only status get two sources of truth. This is the goal path's own catalog entry, provider key and policy question, none of them shared with ReAct (O2); the connection layer below them (server resource and binding, serving connection, secret resolver, client, runner) is shared (owner decision O14, ADR 0019 decision 3a). Tasks: the stage 2 block of the planning task list.

### 4.3 OPEN: a release without a list

Releases compiled before the change carry no list (the compiled document has `skills`, `tools`, `subAgents`, `settings`: `ri/controlplane/releases/compile.go:173-187`). This is open point 2 of ADR 0019, which recommends the same. Recommendation (question 2, section 9): `Scoped == false` (no key in the release) keeps today's behaviour, the whole offered catalog; every release compiled after ADR 0019 carries the key, and an empty list means the agent can plan nothing (`UNSUPPORTED`). Runs without an agent (tests, `Config.Agents == nil`) stay unscoped.

### 4.4 What is not yet known about selection

The threshold, the two-call form and the recall of the choice as the catalog grows are unmeasured for this product and unsupported in their specific form by the literature (section 6.1). PI-10 measures them before anything is tuned.

---

## 5. State and memory

### 5.1 What exists (VERIFIED)

| State | Lives in | Written by | Read by | Limit |
|---|---|---|---|---|
| Goal | `robotelos_goals`, `robotelos_goal_events` | Engine: adopt, achieve, revise, suspend, abandon | Engine each step; inspection; open work items | One Goal per run; no relations between goals; no shared facts (target for things that capabilities return: [ADR 0059](../../adr/0059-a-graph-of-the-things-capabilities-return.md)) |
| Plan | JSON on `robotelos_engine_runs.plan`; older revisions in `robotelos_engine_plan_revisions` | adopt, replan, answers, changes | Engine; the digest is verified on load | The digest covers the model's goal statement (`tp/plan.go:189`, `:287-295`): two plans with the same steps and different wording differ. A determinism metric needs a digest of the structure only |
| Task state | Not stored: derived from plan and Operations | | | Decided in [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md) (owner decision O6): Task and Effect get no tables of their own; a Task is a step of an admitted plan, an Effect is a capability Operation; reads are projections over the ledger. Four gaps on the existing tables are its tasks T1 to T7 |
| Behavior Tree | Not stored: `Lower(plan)` each step | | `Next(tree, outcomes)` | Reads outcomes, never facts |
| Facts | `robotelos_facts(account_id, scope_kind, scope_id, key, value, source, recorded_at)`; six scope kinds allowed | Engine, scope `goal` only (`ri/engine/engine.go:885-893`) | Engine, scope `goal` only (`:530-547`) | Scopes `account` and `principal` unused; no provenance class, no freshness; an upsert replaces a value silently |
| Provenance of a value | The planner's answer: source, quote, confidence, day (`tp/slots.go:29-37`) | The model | Code, before admission (`ClassifySlotsFor`) | **Lost at admission**: `Step` has no provenance field |
| Conversation history | Protocol store | Protocol server | Interpreter and narrator (last messages), chooser | The planner and the selector see none |
| Waits, obligations, commands | `robotelos_engine_waits`, `robotelos_engine_commands` | Application role records, engine decides | Engine, goal agent | A pending "which one?" is not durable ([DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md), open in layer 1) |
| Memory, preferences, concerns | Nowhere | | | Scenarios K and Q are specified only |

The only state shared between the turns of one goal is plan, ledger, facts and waits; nothing carries over between goals.

### 5.2 What is prototyped

- **Fill from history (PI-7).** Known values of this conversation, matched by declared type, frozen into the planning Operation, filled or offered for confirmation by code; provenance kept on the step.
- **Entity lookup by name (PI-8, O11).** A typed id port with a declared resolver; one match fills, several ask a choice, none asks.

### 5.3 Target, not designed further here

Preferences and account data as sources, history across conversations, freshness (`qualified_until`), concerns (scenarios K and Q): the rules are those of [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) section 4 (a preference never grants authority; a stale, conflicting or cross-account record is ignored or shown as a conflict; a filled value is never evidence that something happened). They extend `robotelos_facts`; they do not add a second store (section 7, N3).

### 5.4 The book's rules this design depends on

The normative source is the owner's book "Building Reliable and Durable AI Agents: Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems" (O10). The rules used here, cited by chapter title (the chapter texts were not re-read for this document; the earlier design notes cite them by section number of an older edition):

- *Conceptual model* and *Integrate goals, plans and behavior*: the model proposes a semantic plan; code validates, compiles and owns progression; the tree is compiled, never written by the model.
- *Knowledge for decisions*: history helps to interpret, evidence establishes state; a remembered value is never evidence of an effect.
- *Limits of LLM reasoning*: deterministic reasoning that follows from contracts is not asked of the model.
- *Coordination and human control*: an input or approval is a versioned obligation; the first valid answer commits.
- *Durability and recovery*: intent before execution; an ambiguous outcome is UNKNOWN and is never repeated blindly.

---

## 6. Evidence limits

Summary of the research review of this consolidation (report C: 40 primary sources read through a page-extraction tool; every number there should be checked against the paper before it is quoted outside this project). Source numbers below are the arXiv ids; version pins matter (EmboTeam changed title and content between v1, v2 and v3).

### 6.1 What the literature does **not** support

| Claim in earlier Robotelos documents | What the sources show |
|---|---|
| A threshold of "about 20" capabilities for the index | **No source.** The quantified sweeps start at 46 to 49 tools (LongFuncEval, arXiv 2505.10570; Less-is-More, arXiv 2411.15399). One result shows selection *hurting* where a small set was enough (MCP-Zero, arXiv 2506.01056) |
| The two-call form "index of one-liners, then the contracts" | **Not measured with any model.** The nearest results use trained retrievers or large-model agents at 43 calls per query (ToolLLM, AnyTool). And the choice is a ceiling: recall 0.949 lost four points against no selection at 16 tools (TinyAgent, arXiv 2409.00608) |
| "Plan only to the next domain boundary" | **No paper tests it**, and no result exists for models under 70B. Hierarchy is supported in direction; the best-measured form decomposes *on failure* (ADaPT, arXiv 2311.05772), and plans made up front win where information is foreseeable (ReWOO) |
| Deterministic replanning and local repair | **Thin.** One game study without statistics (Neufeld et al., AIIDE 2018) and one simulated ablation (EmboTeam v3: 0.71 to 0.33 without recovery, which reports neither frequency nor success of the recovery). The replanning results with numbers are replanning by a model |
| Behavior Tree reactivity pays off | Supported **only in robotics and games**, with weak statistics. The book on behavior trees itself names the transfer risk: condition checking can be expensive or infeasible, and in structured settings trees have no advantage over simpler architectures (Colledanchise and Ögren, arXiv 1709.00084, chapter 2). In enterprise tool use a condition check is a remote call. Robotelos lowers step regions to memory sequences and fallbacks for a reason that book does not treat (non-repeatable external effects), so its reactivity results do not apply inside those regions. What **is** supported: the model must not write the tree (BTGenBot, arXiv 2403.12761: 7B models, 0 to 28 per cent syntactically valid) |
| Architecture alone makes small models sufficient | **No primary source shows an untuned 1 to 8B model reaching large-model reliability on multi-step tool use through architecture alone.** What closed the gap in the literature, in order of evidence: fine-tuning on the tool set, fewer tools in the prompt, constrained decoding, narrow roles per call. This design plans the last three and not the first. The source paper of the architecture showed weaker models collapsing inside the same pipeline in its first version (EmboTeam v1) |
| Validators make plans good | Code validators beat model self-checks (strong: Valmeekam et al., Stechly et al., Gundawar et al.), but **validators do not create planning ability** (20.6 per cent on TravelPlanner after ten rounds), and the *content* of the feedback mattered little compared with sampling again. Published loops ran 10 to 15 rounds; Robotelos allows three calls |
| Typed-port producer matching over enterprise APIs | **Unmeasured anywhere.** The precedents are closed-world; the search is only as good as the declarations (Guan et al., arXiv 2305.14909: 53 errors in 22 actions written by a large model). The direct precedent, PA-BT, has no quantitative evaluation |
| A blackboard as a coordination mechanism | Not isolated in any source read |

What the literature **does** support for this design: models pick tools far better than they wire dependencies, and the gap is largest for 7B to 13B models (TaskBench, arXiv 2311.18760), which is the case for derivation in code; small models lose most as the catalog grows (LongFuncEval), which is the case for the index at larger catalogs; state held by code raises success, most for small models (Hudeček and Dušek, arXiv 2304.06556); constrained decoding removes syntax errors (ToolDec), with a caveat for fields that need calculation when thinking is off, which is why the date of a day is computed by code (`tp/dayspec.go`).

The corrected attributions of the earlier design (what the documents said the papers say, and what the papers say) are in [DESIGN-HTP-METHODS.md](DESIGN-HTP-METHODS.md), section "Research attributions, corrected".

### 6.2 The hypotheses this design is judged by

Each is falsifiable, on the planner dataset and the scenario suite, the reference model qwen3:8b against one large model, pass^k with intervals (protocol: `docs/architecture/measurement-design.md`). A mechanism's "expected effect" in section 3 refers to these.

| Id | Hypothesis | Metric | Refuted if | Used by |
|---|---|---|---|---|
| T1 | With the full catalog in the prompt the right-capability rate of the 8B model falls by more than half between 10 and 200 capabilities; with the index by less than a quarter | right capability by catalog size and by position of the right entry | the index is not better at 50 or more | PI-2, PI-10 |
| T2 | Below about 20 capabilities the two-call index is no better than one call with all contracts, and costs latency | pass^k, time per plan | the index is better below 20 | PI-10 (the threshold) |
| T3 | End-to-end success never exceeds the recall of the choice; recall under 0.97 gives a net loss | recall of the choice; success given a hit and given a miss | success with selection exceeds success without it at recall under 0.97 | PI-10 |
| T4 | Dependency edges and bindings are right more often derived than model-written, and the difference is larger for the 8B model | edge correctness, same cases with derivation off | the 8B model writes 95 per cent of the edges right | the derivation (built), PI-13 |
| T5 | After derivation most remaining failed checks are value errors | share of failures by class | another class dominates | PI-7, PI-8 |
| T6 | Repair with codes and paths is no better than asking again without feedback, with the same validator | success within three calls | a clear gain of feedback | PI-11 |
| T7 | A reasoning field before the constrained fields (or thinking on) fixes relative-date cases without raising invented values | date cases, `no-invented-value` | no gain | not planned: the date of a day is computed by code since `DaySpec`; kept only in case `right-dates` failures return |
| T8 | Under injected faults (a fact changes between read and write, a capability fails) local recovery completes more goals with fewer planner calls than replanning only | goal completion, planner calls, extra reads per goal | no gain, or the extra reads outweigh it | PI-14 |
| T9 | The gap between the 8B and the large model is smaller under `goal_task` than under `react`, with identical protections | difference in pass^k per strategy | the gap is not smaller | the comparison of the two strategies (O2, ADR 0020) |
| T10 | With state held by the engine and shown to the model, success is higher than with the same facts left in the transcript | pass^k, same model | no gain | PI-7 |

---

## 7. Rejected proposals

| Id | Proposal | Why rejected |
|---|---|---|
| D12 | Acknowledgement and progress as a machine-readable status instead of model-written sentences; or fixed sentences as agent speech | **Owner decision O12**: no hard-coded natural-language text in code, in any language; confirmations, progress and narration stay model-written. Calls per goal are reduced only by non-text means (PI-6, PI-9) |
| D8 (part) | After a refused fenced write, read the version again and send again without asking | The last writer would win and the approval would not change: a conflict needs a new approval (PI-14, decided now) |
| N1 | Store the capability graph in PostgreSQL now, or add a graph or ontology engine | Adjacency is computed per call in two short loops over the offered catalog; release scope needs a list, not a graph. No measurable benefit at 31 capabilities |
| N2 | A Goal Manager service with priorities across goals | Rejected after review ([DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) section 6, items 10 and 11): nothing orders work; the claim orders by `wake_at` |
| N3 | A shared blackboard or state store beside plan, ledger, facts and waits | A second source of truth for state the engine already commits in fenced decisions; the literature does not isolate a benefit. PI-7 extends the facts instead |
| N4 | Parallel dispatch of independent steps | Switched off in the earlier version product too; the plan waits as a whole by decision (ledger P29); no latency number shows step execution as the bottleneck. Reconsider only with a measured slow read-only group |
| N5 | A compiled, persisted tree artifact | No second artifact: lowering is pure; its version (`behavior.LoweringVersion`) is not stored yet (robotelos/robotelos#1012) |
| N6 | A judge model or self-critique of plans | Validators, not self-critique: a model as verifier misses up to 96 per cent of wrong answers in the literature (Stechly et al.); a second model is the costlier option (ledger L04) |
| N7 | A deterministic one-step planner (the interpreter emits a "capability request", no planner call) | The values still need language; putting slot extraction into the interpreter enlarges its context, and more interpreter context measured 4 of 16 against 15 of 16 (ledger L02) |
| D4c | A lexical or embedding ranker for capability selection, now | No measured miss to fix; a ranker in code needs words (O12) or an embedding model (a new dependency). Reconsider after PI-10 |
| D5 (part) | Full PDDL or HTN modelling of capabilities | Per-capability world modelling fits open requests poorly; the literature shows the declarations are the main source of error |
| D11 (part) | A trained intent classifier in place of the interpreter | 151 cases of data; nothing measured says it would be more accurate across languages |
| D13 (part) | A difficulty router that picks the model before the call | A new classifier with no evidence; most planner errors pass the validator, so no trigger would see them |
| — | A fallback to the full catalog when the choice from the index misses | It is the pattern this strategy avoids; it would also hide the recall of the choice (T3) |
| — | Hand-written decompositions ("methods") per task as the core | They write down what the contracts already say; rejected in the first revision of the earlier design |

---

## 8. Earlier design notes in this directory

Each keeps its file and carries a status banner. This document is the authority where they overlap.

| Note | Status | What still holds, and where it is used here |
|---|---|---|
| [DESIGN-HTP-METHODS.md](DESIGN-HTP-METHODS.md) | HISTORICAL (superseded by this document) | Typed ports, derivation, bindings, selection: built; described in section 1. Its slices H1 to H4 and their measured results stay there as evidence. H5 is split into PI-2 (adopted) and PI-12 (deferred) |
| [DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) | TARGET (built: its steps A to E) | Open slots, versioned input obligations, answers without re-planning: built. Context fill (its section 4) is PI-7 and section 5.3. The `delegate` mode and the kind `choice` are not built; `choice` is needed by PI-8 |
| [DESIGN-MULTI-GOAL.md](DESIGN-MULTI-GOAL.md) | TARGET (built: layer 1; layers 2 and 3 not designed) | Naming a goal by ref and the chooser: built (section 1). Layer 2 (`dependsOn` between goals) is a precondition of PI-12 |
| [DESIGN-LANGUAGE-FREE-DAYS.md](DESIGN-LANGUAGE-FREE-DAYS.md) | TARGET (built: the core, in a changed form) | The word lists are gone; the model writes a `DaySpec`, code computes the date (section 1) |
| [DESIGN-FACT-CHANGE-ENDPOINT.md](DESIGN-FACT-CHANGE-ENDPOINT.md) | PROPOSED, parked | The trigger of PI-13 and PI-14 (S34) |
| DESIGN-EARLY-GOAL.md (removed 2026-11-27) | HISTORICAL (superseded by DESIGN-TASK-CONTRACT.md) | Nothing: no `PLANNING` status was added |
| [DESIGN-ONE-SCENARIO-SUITE.md](DESIGN-ONE-SCENARIO-SUITE.md) | TARGET (built: steps 1 and 2 and parts of 3 and 4; the rest moved) | One capability set and the sandbox providers: built. The rest belongs to the evaluation platform proposal |

---

## 9. Open questions

| # | Question | Recommendation |
|---|---|---|
| 1 | PI-0: complete tokens and calls per goal on a live stack need the interpreter, chooser and narrator calls, which are not Operations. Record them where? | No new table now. Deterministic lane: in-memory telemetry per scenario. Live lane: serial runs and the metric totals of the run. Revisit only if a decision gate cannot be judged that way |
| 2 | PI-2: what does a release without a capability list mean (section 4.3)? | No key: today's behaviour, for releases compiled before ADR 0019. Key present and empty: nothing can be planned |
| 3 | PI-4: is `DefaultMaxAttempts = 3` right, and is the split "QUERY fails, ACTION stops as uncertain" accepted? It deviates from the planning study, which sent both to `FAILED` | Yes to both: 3 is the ReAct plan's number, and an unknown effect must not hand over to an alternative |
| 4 | PI-7: is the three-way rule (fill for a read, fill under an approval, confirm otherwise) the right meaning of "consequential"? | Yes for the prototype; it reads only declared contract data |
| 5 | PI-8: resolution at planning time by a ledgered read, or at run time by a tree node? | Planning time for the prototype |
| 6 | Existing code holds natural-language text: `ri/goalagent/bind.go` (ordinal words in English and German), `ri/narrator/narrator.go` (`Fallback`, `StoppedFallback`: fixed English sentences), `protocol/server/approvals.go` (labels). Does O12 require their removal? | **ANSWERED** (O12-fix, 2026-11-25): yes. A model-chosen index replaces the word list, a fact code localised by the client replaces the sentences, label codes replace the labels (planning tasks 27 to 29). Until built: three known deviations from a TARGET rule |
| 7 | The small-model matrix (tags at about 1B, 2B, 4B, one edge device) is not named (O9) | Owner names them; until then only qwen3:8b results count for a gate |

---

## 10. References

- Owner decisions and defaults of the consolidation of 2026-11-25: O2 (two strategies), O6 (Task and Effect persistence), O8 (release scope), O9 (reference model), O10 (the book), O11 (display names), O12 (no hard-coded text). They are recorded in the ADRs named below and in the consolidation rows of `ROBOTELOS-AGENT-PROGRESS.md`.
- [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) (capabilities and the release capability list), [ADR 0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md) (two execution strategies), [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md) (persistence of Task and Effect), [ADR 0027](../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md) (typed ports, derivation and progressive disclosure: the accepted decision for what section 1 describes as built), [ADR 0028](../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md) (measurement and the small-model benchmark protocol), under `docs/adr/`.
- `docs/architecture/planner-design.md` (the planner's answer format and schema profile), `docs/architecture/goal-planner-behavior-plan.md` (the earlier plan for goals, planner and tree), `docs/architecture/measurement-design.md`, `docs/architecture/observability.md`.
- The ledger: [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md).
