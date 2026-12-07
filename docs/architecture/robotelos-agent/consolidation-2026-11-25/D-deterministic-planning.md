# Workstream D: deterministic planning mechanisms in Robotelos

> Status: HISTORICAL (record) | 2026-11-25 | working report of the consolidation; research numbers were transcribed from extracted page text and need spot checks

Date 2026-11-25. Worktree `.worktrees/goal-agent-unified`, branch `feat/goal-agent-unified`. Read-only: nothing was run, no test was executed. Line numbers are those of the working tree on that day; other sessions commit and edit in the same tree while this was written (`narrator/narrator.go` changed state during the read), so a line may have moved by a few.

Notation: `ri/` = `runtime/internal/`, `tp/` = `runtime/dataplane/planning/taskplanner/`, `PROGRESS` = `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md` (the ledger; rows cited as E07, L09 and so on), `BL/` = `ri/evalkit/testdata/baselines/`.

Labels: **VERIFIED** = read at the cited line, or a number taken from the ledger or a baseline file. **INFERRED** = my conclusion from verified facts, not observed in a run. **EVIDENCE-NEEDED** = a question for workstream C (literature) or for a measurement.

---

## 1. Who decides what today

### 1.1 Responsibility map (goal_task strategy)

| # | Step | Decided by | LLM calls | Code evidence | Measured (qwen3:8b on local Ollama unless stated) |
|---|---|---|---|---|---|
| 1 | Routing | Code. Only an empty turn is ruled out | 0 | `ri/interaction/router.go:38-44` | none |
| 2 | Interpretation (acts, values, disposition) | LLM proposes; code decodes strictly, corrects once against what is open, decides | 1 (up to 2 attempts, one of them a correction) | `ri/interaction/interpreter.go:118-165`, `:169-189`; `decide.go:37-84`; `ri/goalagent/agent.go:156` | prompt v15: dev 217 of 243 exact, 0 unusable; held 165 of 192, 3 unusable; latency p50 542 / 534 ms, p90 745 / 718 ms (`BL/interpreter-qwen3-8b-{dev,held}.json`, `metrics`). Values of an answer: 26 of 27 (L09) |
| 3 | Which goal a wish is about | Code with 0 or 1 candidate; LLM chooser over a closed list of refs otherwise; "none" asks the person | 0 or 1 | `ri/goalagent/agent.go:539-578` | chooser v3: dev 48 of 57, held 51 of 57, wrong work 0 (E23) |
| 4 | Objective | The planner LLM writes `goal.statement`; it becomes the Goal's objective. The interpreter's objective is kept for the log only. Criteria are code | 0 extra | `ri/engine/planning.go:247-251`; `ri/interaction/decide.go:27-30`; `tp/answer.go:178-203` | none separately |
| 5 | Capability selection | Code filters by policy (allow-all today). Above 20 capabilities an LLM chooses from a one-line index, answer limited by an enum schema; code narrows the catalog to the choice plus producers of typed inputs | 0 or 1 (`s1`) | `ri/engine/planning.go:57-69`, `:461-493`; `tp/select.go:24-30`, `:64-106`, `:109-169`; `ri/dataplane/engine_role.go:198-206` | 42 of 42 choices on 31 capabilities, 14 requests, k 3; prompt 4,363 characters; latency not measured (E19) |
| 6 | Planning (capabilities used, values with source and quote, alternatives, `dependsOn` between its own steps, ask or refuse) | LLM | 1 to 3 (`m1..m3`), each sent up to 3 times by the transport | `tp/next.go:18`, `:87-105`; `ri/engine/engine.go:29`, `:741-746` | 78 cases, k 2: p50 1,574 ms, p90 3,085 ms, max 7,098 ms; 149 of 156 runs needed one call, 7 needed two; failed checks: right-status 28, no-needless-question 18, right-order 15, no-invented-value 7, first-try 5 (`BL/planner-qwen3-8b.json`, E07). Latest k 3: 113 failed checks in 237 runs (E12). Prompt 11,188 characters with 3 capabilities, 17,665 with 31 (E15, E16) |
| 7 | Derivation (the day, prerequisite steps, bindings, facts, criteria, order, digest) | Code | 0 | `tp/dayspec.go:94`; `tp/derive.go:30-117`; `tp/answer.go:178`; `tp/plan.go:178-210`, `:215-280` | choice, plan and derived read right in 12 of 12 runs (E19) |
| 8 | Validation and admission | Code: schema-enforced decoding, duplicate effects, dates, grounding of values in the request, structure, policy, pins. The repair decision is a pure function of the recorded answers | 0 (it causes the repair calls of row 6) | `tp/answer.go:127`, `:442`; `tp/dates.go:34`; `tp/slots.go:60`; `tp/grounding.go:28`, `:131`; `tp/proposal.go:158`; `tp/plan.go:155-173`; `tp/next.go:59-105` | invented value 0 of 12 after the quote rule (P26) |
| 9 | Missing values | Code decides what is asked, from the model's labels; narrator LLM words the question; interpreter LLM reads the answer; code accepts, fills, writes a plan revision. No planner call | 2 (question, answer) plus an optional acknowledgement | `tp/next.go:302-323`; `ri/engine/planning.go:106-130`; `ri/engine/openinputs.go:30-80`; `ri/engine/obligation.go:72`, `:133`; `ri/engine/answers.go:273`, `:383` | end to end 12 of 12 (L03), 18 of 18 (L05); 30 of 156 planner runs ended in a slot question (`asked_by_slots`) |
| 10 | Approval | Code decides the need (owner's flag on the capability) and the fingerprint; narrator words the question; interpreter reads yes or no; code applies | 2 | `tp/plan.go:170`, `:198`; `tp/approval.go:80`; `ri/engine/approvals.go:433`; `ri/goalagent/agent.go:262-269` | approve and reject 9 of 9 and 6 of 6 in the confusion matrix of the interpreter baselines |
| 11 | Scheduling | Code: tree recomputed from the plan on every step; sequence in plan order, fallback for alternatives, one intent at a time | 0 | `ri/planning/behavior/behavior.go:65-124`, `:190-269`; `ri/engine/engine.go:413-454` | none |
| 12 | Dispatch | Code: binding resolution, intent before send, epoch fence | 0 | `ri/engine/bindings.go:21-63`; `engine.go:622-694`, `:751-821` | none |
| 13 | Evaluation | Code: facts from declared outputs, three-valued criteria, UNKNOWN resolved by provider evidence | 0 | `engine.go:910-937`, `:455-474`, `:954-1007`; `ri/goals/criteria.go:89-108` | none |
| 14 | Replan | Person's change: interpreter act, then code computes what is kept, then the planner LLM, then code merges. Fact change: code computes the stale set, **then the planner LLM is still called** | 1 to 3 (`mr<n>/1..3`) plus one narration; at most 2 revisions per run | `ri/engine/replan.go:43`, `:218-261`, `:293-316`, `:340-359`; `tp/invalidate.go:29-71`; `tp/revise.go:37` | change reaches the step 2 of 2 on two models, fails 2 of 2 on qwen3.8:27b (L07) |
| 15 | Narration | LLM for every message: turn reply, question, approval, up to 3 progress lines, result, stop. Code checks assertions against facts, retries up to 3 times, has English fixed sentences for a few facts | 1 per message | `ri/goalagent/agent.go:378`; `ri/goalagent/reporter.go:57`; `ri/goalagent/progress.go:86`; `ri/engine/progress.go:38-45`; `ri/narrator/narrator.go:332-382`, `:171-260` | baseline is stale (prompt 3, 29 of 68 cases, E24): 14 of 58 runs not accepted; p50 511 ms, p90 739 ms (`BL/narrator-qwen3-8b.json`) |

There is no judge model and no separate revision model: the roles are interpreter, chooser (same model spec as the interpreter), narrator, planner (kinds `select` and `plan`) and the unused `react` step (`ri/models/models.go:36-56`, `:99-120`; `ri/models/planner.go:24-32`). VERIFIED.

### 1.2 Calls per goal (INFERRED from the map; not measured end to end)

| Case | LLM calls |
|---|---|
| One step, catalog of at most 20, nothing missing, no approval | 4: interpreter, acknowledgement, planner, result |
| Same with one missing value | 6 or 7 |
| Same with an approval | 6 |
| Two or three steps | plus 1 to 3 progress narrations |
| Catalog above 20 | plus 1 selector |
| A change of mind or a changed fact | plus 1 to 3 planner calls and 1 narration |

Summing the role medians gives about 3.1 s of model time for the first row. That is an addition of separate measurements, not a measured turn. Measured end to end: the agent's part of a voice turn P50 1.5 s, P95 2.1 s (E06); "the planner took about 5 s to ask" on the real stack (E10); first answer P50 20.5 s with five parallel runs on one Ollama (E13).

### 1.3 Measurement gaps (VERIFIED)

- **No token count is recorded anywhere.** `ri/models/telemetry.go:28-29` has calls and duration by role; a search of `models`, `engine`, `narrator`, `interaction`, `goalagent` for usage or token counts finds nothing. The ledger reports characters, never tokens.
- **Interpreter, chooser and narrator calls are not Operations.** Only planner and selector calls are in the ledger (`planning.go:207`, `:475`). Calls per goal can only be read from aggregate metrics.
- The selector's latency, the planner with a catalog above the threshold, and a revision with a large catalog are unmeasured (E19).

---

## 2. The components as they exist

### 2.1 State: where it lives, who writes, who reads

| State | Lives in | Written by | Read by | Target documents promise, code lacks |
|---|---|---|---|---|
| Goal | `robotelos_goals`, `robotelos_goal_events` | Engine: adopt (`planning.go:245-289`), achieve (`engine.go:468`), revise criteria (`replan.go:497`), suspend, abandon | Engine each step (`engine.go:298`, `:358`), inspection, `OpenWork` | A Goal Manager that coordinates goals (PRD 5.3). Today a goal is one to one with a run (`planning.go:247`), is created only from an admitted plan, and its objective is the planner's sentence. No relations, no shared facts (`DESIGN-MULTI-GOAL.md` layers 2, 3) |
| Plan | JSON on `robotelos_engine_runs.plan`, older ones in `robotelos_engine_plan_revisions` | adopt, `applyReplan` (`replan.go:453-461`), answers and changes (`answers.go:383`) | Engine; digest verified on every load (`engine.go:176`) | Nothing missing for today's scope |
| Task state | Not stored. Derived from plan and Operations | n/a | n/a | As decided (`DESIGN-TASK-CONTRACT.md` problem 6) |
| Behavior tree | Not stored. `Lower(plan)` on every step (`engine.go:413`) | n/a | `behavior.Next(tree, outcomes)` | Node kinds are Sequence, Fallback, Await, AwaitInput, Capability (`behavior.go:34-42`). No Condition, guard, Decision or Parallel. **The tree reads Operation outcomes only, never facts.** `goal-planner-behavior-plan.md` 5.3 promises `Next(tree, outcomes, snapshots)`, reactive guards and drain before switch |
| Capability catalog | Go code: `ri/capabilities/registry.go:27-33`, `ri/capabilities/platform/catalog.go`. Immutable registry with a digest (`tp/registry.go:29-72`). One per process (`engine_role.go:256`) | Build | Engine; frozen into every planning Operation (`planning.go:200-203`) | Release scope (MA-CAP-01, ledger "Open"). A PostgreSQL graph: `ROBOTELOS-AGENT-CURRENT-STATE.md:14` speaks of "a semantic capability graph stored in PostgreSQL"; no migration under `db/` creates a capability table (search of `CREATE TABLE`). Skills as realizations of capabilities, domains and types as data (PRD 5.3) |
| Typed-port graph | Not stored. Computed per call (`derive.go:157-186`, `select.go:64-106`) | n/a | Planner | Only version fences are typed: four reads give, six writes need (`platform/catalog.go:67-205`). The domain capabilities carry no type (`registry.go:35-106`). Entity ids such as `agentId` are untyped |
| Facts | `robotelos_facts`, six scope kinds allowed (`db/migrations/20261113130000_goals_and_engine.sql:59-68`) | Engine, scope `goal` only (`engine.go:885-893`, `replan.go:483-488`) | Engine, scope `goal` only (`engine.go:530-547`) | Scopes account and principal are unused. No provenance class and no `qualified_until` (promised in `goal-planner-behavior-plan.md` 5.1). An upsert replaces a value silently (`engine.go:889-890`; named as a gap in `DESIGN-MULTI-GOAL.md:89`) |
| Provenance of a value | In the planner's answer (source, quote, confidence), used by `ClassifySlotsFor` | Model | Planner checks before admission | **Lost at admission:** `Step` has no provenance field (`tp/plan.go:125-145`). `DESIGN-TASK-CONTRACT.md` section 4 wants source, record and freshness stored on the task |
| Memory, preferences | Nowhere. No hit in `engine`, `goalagent`, `planning`, `interaction`, `goals` | n/a | n/a | Context fill (decision 4 of `DESIGN-TASK-CONTRACT.md`, ledger G3 "Open") |
| Conversation history | Protocol store | Protocol server | Interpreter and narrator: last 6 messages, 500 characters each (`interpreter.go:123-133`, `narrator.go:344-354`); chooser | **The planner and the selector see no history.** `PlanningInput.History` exists (`tp/render.go:41`) and is never set (`planning.go:200-203`); `SelectionInput` has catalog and request only (`tp/select.go:172-175`). E19 names the effect: "a short answer like 'the second one' has nothing to choose from" |
| Waits, obligations, commands | `robotelos_engine_waits`, `robotelos_engine_commands` | Application role records, engine decides | Engine, goal agent | A durable pending "which one?" (E21 to E23, open) |

### 2.2 Interplay in one paragraph

A message is interpreted (LLM), resolved against open questions, approvals and work (code, sometimes the chooser), and either answered or turned into a run. The run selects (LLM, large catalogs only), plans (LLM), derives and validates (code), adopts plan and Goal in one fenced decision, lowers the plan to a tree on every step (code), dispatches one Operation at a time, writes facts from declared outputs, evaluates the criteria three-valued, and reports through the narrator (LLM). A change re-enters through a durable command and the planner. Two properties matter for what follows: (a) the only shared state between turns of one goal is plan, ledger, facts and waits; nothing carries over between goals; (b) every deterministic mechanism that exists is keyed on declared contract data (`Outcome`, `InputTypes`, `OutputTypes`, `RequiresApproval`, `RetrySafe`, `Serves`), never on words (rule P26).

---

## 3. Candidate improvements

Verdicts: ADOPT, PROTOTYPE FIRST, DEFER, REJECT. "Moves" names the responsibility that goes from LLM to code.

### D0. Count tokens and model calls per run

- **Problem:** section 1.3. No card below can be judged on tokens, and calls per goal only in aggregate.
- **Mechanism:** read the provider's usage from the Genkit response in `Models.generate` and `Propose`; a counter by role and direction; store usage in the result of model Operations; add `model_calls` per run to the inspection.
- **Moves:** nothing.
- **Interfaces:** one metric (`robotelos.model.tokens`; attribute role, which the call metrics already carry, and a new closed attribute for the direction, to be added to the allowed keys in `ri/obs`); two integer fields in the recorded result of `kind='model'` Operations; no table.
- **Effect:** none on behaviour. **Complexity:** low. **Risk:** provider adapters that return no usage (report as absent, never as zero).
- **Measure:** the planner evaluation prints prompt and completion tokens per case next to `latency_ms`.
- **Verdict: ADOPT, first.** It is the precondition of the measurements the other cards ask for.

### D1. The step limit counts derived steps

- **Problem (VERIFIED code, INFERRED effect):** `MaxPlanSteps = 3` (`tp/answer.go:35`) is checked in `derivePlanWithout` (`answer.go:198-203`) on the plan **after** `ExpandAnswer` added the derived steps (`tp/next.go:198-210`). Two fenced writes with their two derived reads are four steps and give `TOO_MANY_STEPS`. That issue goes back to the model as repairable feedback, and the model cannot repair steps it did not write. No test in the ledger covers two writes in one request (E18, E19 use one).
- **Mechanism:** count model-written steps against `MaxPlanSteps` and all steps against a larger compile bound (`MaxSteps = 16` already exists, `tp/proposal.go:25`).
- **Moves:** nothing; removes an LLM repair loop that cannot succeed.
- **Complexity:** a few lines; a red test first ("archive two models" on the platform catalog). **Risk:** longer plans meet the sequence-only tree; acceptable, order is derived.
- **Verdict: ADOPT** once the red test confirms the inference.

### D2. Release-scoped catalog (H5, first half)

- **Problem (VERIFIED):** the catalog is one per engine process (`engine_role.go:256`); the policy allows everything (`:198-206`) and has no agent or release argument (`tp/plan.go:92-94`); the ledger lists MA-CAP-01 as open. Admission uses today's catalog (`planning.go:109`, `:135`) while the decision uses the frozen one (`:86-87`). Every goal agent of an account therefore sees every capability, and a narrow agent pays the selector call for capabilities it should not have.
- **Mechanism, minimal:** the release names capability ids; the engine already admits the agent per model call (`engine.go:779-786`) and intersects the catalog with that list before selection and planning. The full form (capabilities as control-plane resources, `capabilities[]` in the release) is track T2 of `REACT-STRATEGY-PLAN.md` section 7.
- **Moves:** "which capabilities exist for this agent" from the model's attention to code (`DESIGN-HTP-METHODS.md` 3.5 already assigns it to code).
- **Interfaces:** `engine.Agent.Capabilities []string`; `allowedCatalog` takes the agent; no table for the minimal form.
- **Effect (INFERRED):** an agent with 20 or fewer capabilities plans in one call instead of two; the prompt shrinks roughly by the contract lines removed (E15, E16: 6,477 characters for 28 more capabilities). Success with small models: EVIDENCE-NEEDED, see D4.
- **Complexity:** low for the filter; high for T2. **Risk:** a run pinned to a release whose list changes: freeze the list with the planning Operation, as the catalog is frozen today.
- **Measure:** the proof named in the design ("an agent without the group never sees or runs its capabilities"); selector calls per run by agent.
- **Verdict: ADOPT the filter; DEFER the PostgreSQL resource to T2.** A stored graph has no measurable benefit at 31 capabilities (see N1).

### D3. Plan to the next boundary, hierarchical planning (H5, second half)

- **Problem:** the sources ask for it (`DESIGN-HTP-METHODS.md` section 2, 10-30 paragraph 20). In the code a plan is one call for the whole request, at most three model steps. The repo holds **no measurement that this fails**: the dominant planner failures are wrong status, needless questions and wrong order on plans of one to three steps (row 6); no dataset has a catalog above the threshold (E19).
- **Mechanism (if built):** code partitions the selector's choice into groups (id prefix, or connected components over typed ports) and plans one group at a time, the next after the first is admitted. Goals per group would need `dependsOn` between goals (`DESIGN-MULTI-GOAL.md` layer 2, not designed further).
- **Moves:** decomposition across domains from the planner to code.
- **Effect:** more calls (one per group), each smaller. Net effect on success unknown.
- **Complexity:** high (goal relations, partial adoption, questions across groups). **Risk:** two half-plans that conflict.
- **EVIDENCE-NEEDED:** does plan-to-boundary beat one-shot planning for small models on tasks of 4 to 8 steps, and from which length?
- **Measure first:** add cases of 4 to 6 steps over two domains to the planner dataset after D1; if one-shot holds, do not build.
- **Verdict: DEFER.** Trigger: a required scenario with more than three model-written steps that one-shot planning fails in measurement.

### D4. Capability selection: index, ranking, grouping

- **Problem:** selection works at 31 (42 of 42) but saves little (15,219 against 17,665 characters, 14 per cent, for one more call; E19). Three gaps (VERIFIED): the choice does not see the conversation (`select.go:172-175`); a revision does not select again and renders the whole allowed catalog (`replan.go:295` through `planning.go:162-168`); the index is sorted by id, not grouped (`select.go:34-46`), although the design says "grouped by domain".
- **Mechanism, in order of cost:** (a) a revision reuses the frozen choice `s1`, united with the capabilities of the kept steps, as its catalog; if the answer is UNSUPPORTED on that, select again. Deterministic, saves the large prompt on every revision. (b) Pass the last messages to the selector. (c) Grouping and a lexical or embedding pre-rank only when a measurement at a larger catalog shows a miss rate.
- **Moves:** (a) moves the catalog of a revision to code. (c) would move part of the choice to code.
- **Interfaces:** `PlanningInput` unchanged; `SelectionInput.History`; no new store.
- **Effect:** (a) INFERRED: a revision prompt at 31 capabilities drops from about 17.7k to about 10.9k characters. (b) and (c) unknown.
- **Risk:** (a) a change that needs a capability outside the choice costs one extra call. (c) a ranker in code needs either words or an embedding model; the first breaks rule P26.
- **EVIDENCE-NEEDED:** recall of one-line-index selection by small models as the catalog grows to 100 and more; recall of lexical and embedding retrieval for tool selection, multilingual.
- **Measure:** a selector dataset with distractors built from the 223 inventory operations at 50, 100 and 200 entries; miss rate and tokens.
- **Verdict: ADOPT (a); PROTOTYPE FIRST (b) and the scale measurement; REJECT a ranker now** (no measured miss to fix).

### D5. Preconditions and effects beyond typed ports: guards, outcome criteria

- **What exists (VERIFIED):** a typed input without a value is a precondition "a fact of this type exists for this thing"; a typed output is its effect (`tp/plan.go:50-66`); `Outcome` is a postcondition on one result field (`plan.go:68-74`) and becomes the criterion. There is no condition over a fact's **value**, no effect that makes a fact false, no guard node, no post-verification (L06 lists them as not ported).
- **Problem observed:** none measured. `right-order` failures (15 of 156, E07) are the candidate, but the ledger's examples are alternatives chained by mistake and wording effects of a description (E07, E09), not missing preconditions. Whether declared preconditions would have derived the right order is unknown.
- **Mechanism (if built):** `CapabilityDef.Requires []FactCondition{Type, Of, Op, Value}` evaluated by a `Condition` node before the leaf, three-valued with `goals.Evaluate`; UNKNOWN does not pass (PRD 5.3). Not a world model: conditions read recorded facts only.
- **Moves:** order between steps with a declared dependency; the re-check of S34.
- **Complexity:** medium (tree kind, lowering version 2, facts into `Next`). **Risk:** the typing burden named in `DESIGN-HTP-METHODS.md` section 5.
- **EVIDENCE-NEEDED:** how much of small-model ordering error declared preconditions remove in practice; classify the 15 right-order failures first (a reading task on `BL/planner-qwen3-8b.json`, no model needed).
- **Verdict: PROTOTYPE FIRST, and only with S34** (external state change), which is the first scenario that needs a guard. **REJECT** full PDDL or HTN modelling (`planner-design.md` section 3, option d: per-capability world modelling, poor fit for open requests; nothing measured argues against that).

### D6. Validation after admission

- **Problem (VERIFIED):** the plan pins contract versions (`tp/plan.go:204-207`) and the pin is part of the step identity (`tp/approval.go:59-61`), but nothing compares the pin with the catalog at dispatch: `.Pins` is read nowhere else, and `resolveBindings` validates against whatever `e.cfg.Catalog` holds now (`bindings.go:57-61`). INFERRED: after a deployment that changes a contract, a running plan is sent against the new contract, with an approval given for the old one.
- **Mechanism:** before an intent is created, compare the pinned version with the current definition; on a difference stop with a named reason (later: revise). One more check, same place as binding resolution.
- **Moves:** nothing from the LLM; closes a gap in PRD invariant 4.
- **Complexity:** low. **Measure:** a scenario test that changes a capability version between adoption and dispatch.
- **Verdict: ADOPT.** Validation before admission is already complete for today's contract and needs no new layer.

### D7. State tracking and a memory model: fill before asking

- **Problem (VERIFIED):** the planner sees only the request; nothing from earlier turns, other goals, the account or the person reaches it (section 2.1). Asking is the main planner cost in the data: 18 needless questions and 30 slot questions in 156 runs (E07). Context fill is decided (decision 4 of the task contract) and not built (G3).
- **Mechanism:** a deterministic fill step between `planAsks` and adoption. For each open field with a port type marked `FromPerson`, look up a value of the same type and entity in (1) answers and step inputs of this conversation's goals, (2) facts of scope `principal` and `account`. A found value is validated against the contract; for a consequential field it becomes a CONFIRM ask (`AskConfirm` exists), otherwise it fills. Matching is by declared type, never by words.
- **Moves:** "ask or reuse" from the model's guess to code; carry-over between goals.
- **Data model:** reuse `robotelos_facts` with scopes `principal` and `account`; add `provenance` (user, history, preference, account, observed) and `qualified_until`; add `Provenance map[string]FieldSource` to `tp.Step` so that the source of a value survives admission (it is in the digest). Port types on the person-given inputs of domain capabilities (`party_size`, `destination`) are the precondition and do not exist yet.
- **Effect (INFERRED):** fewer questions per request; one narrator and one interpreter call saved per avoided question. Wrong fills are the risk and are bounded by CONFIRM.
- **Complexity:** medium (migration with pgTAP and row-level security per `db/AGENTS.md`). **Risk:** stale or cross-goal values; rule 4 of the task contract (ignore or show a conflict) must be code.
- **EVIDENCE-NEEDED:** slot carry-over accuracy of deterministic rules against model-based state tracking with small models; staleness policies for remembered preferences.
- **Measure:** the metrics of G6: questions per request, questions avoided, wrong fills caught.
- **Verdict: PROTOTYPE FIRST**, source `history` only, after D0.

### D8. Reactive execution and repair without the LLM

- **Problem (VERIFIED):** on a fact change code already computes exactly which steps are stale and which stay (`tp/invalidate.go:29-71`, `replan.go:238-261`) and then calls the planner (`replan.go:293-316`). A refused step ends the run unless the plan has an alternative (`engine.go:331-342`, `:475-485`). The endpoint that would bring a fact change from outside is parked (`DESIGN-FACT-CHANGE-ENDPOINT.md`, status line); the tree cannot react to a fact because it does not read facts (section 2.1).
- **Mechanism: a repair ladder, model last.** (1) Re-derivation: every stale step is a QUERY or was never sent: run it again, keep the plan, no planner call. (2) Substitution: the stale step is a branch of a set with untried branches: take the next one (the Fallback node exists). (3) Otherwise the planner, as today.
- **Moves:** replanning for stale reads and for failed branches.
- **Interfaces:** a pure `tp.Repair(plan, invalidation, outcomes) (Plan, RepairKind)`; the existing counter of `replan.go:382`, `:507` gets a closed `repair` attribute (derived, alternative, model).
- **Effect (INFERRED):** rungs 1 and 2 save 1 to 3 planner calls each; frequency in real use unknown, because no fact change reaches a deployed stack.
- **Risk, to state as a rule:** a refused fenced write must **not** be repaired by reading the version again and sending again. The bound fence protects only the seconds between read and write (`DESIGN-HTP-METHODS.md` 3.3); an automatic re-read makes the last writer win, and the approval fingerprint would not change, because the plan holds the binding and not the value. Repair of a conflict needs a new approval.
- **EVIDENCE-NEEDED:** share of plan failures in deployed agents that local repair fixes without replanning.
- **Verdict: DEFER with S34 and the endpoint; decide the fence rule now.** Rung 2 is close to free once D5's guard exists.

### D9. A bounded retry policy

- **Problem (VERIFIED):** an UNKNOWN outcome of a retry-safe capability with no provider record is authorized again without a limit; the cap of five exists only for the two system capabilities (`engine.go:998-1004`). The backoff tops out at 30 s (`:1018-1025`). The ledger records what this pattern did before the cap: 126 attempts of one report, which starved the model server (L08). INFERRED: any retry-safe domain capability whose provider keeps failing behaves the same way.
- **Mechanism:** `CapabilityDef.MaxAttempts` with a default; at the limit the Operation becomes FAILED with a reason, and the tree decides (alternative or stop).
- **Moves:** nothing; bounds a loop.
- **Complexity:** low; one red scenario test. The ReAct plan already sets three attempts for read-only tool calls (section 3.5 there): one rule for both strategies.
- **Verdict: ADOPT.**

### D10. Argument grounding: an entity named by its name

- **Problem (VERIFIED code, INFERRED effect):** entity ids are untyped inputs the model must write (`platform/catalog.go:175-205`: `About: "agentId"` is the anchor of the version type, not a typed port). A producer is derivable only if its required inputs are covered by the consumer's inputs under the same name (`derive.go:166-173`), so "list, then pick, then get" cannot be derived. A request that names an agent by its display name has no deterministic path. Whether the 12 path cases of E19 named ids or names is not stated in the ledger.
- **Mechanism:** a typed id port (`agent.id`, `FromPerson`) with a declared resolver capability (`platform.agents.list` with `query`). One match binds; several open a choice obligation (kind `choice`, designed in the task contract section 2, not built); none asks.
- **Moves:** entity resolution from the planner's guess to a lookup; the model only extracts the name.
- **Interfaces:** `PortType.Resolver string`; an obligation kind `choice`.
- **Complexity:** medium. **Risk:** a lookup is an extra read with the person's delegation; ambiguity must never be resolved by taking the first.
- **EVIDENCE-NEEDED:** error rate of small models copying opaque identifiers against name lookup with confirmation.
- **Verdict: PROTOTYPE FIRST**, after the owner says whether naming by display name is a requirement (question 10).

### D11. Interpretation: structured answers instead of inference

- **Problem (VERIFIED):** a yes, a no and a value are read by the interpreter even when the client could send them as data: `goalagent.Resume` returns "approvals are not supported yet" (`agent.go:415-417`), and the approval path goes through acts (`agent.go:262-269`). Known misreads sit exactly here: the bare "no" (L02, L09), rejects phrased "No, not the hotel" (E23). The ReAct plan answers approvals by digest, "No interpreter, no yes/no words" (section 3.7 there).
- **Mechanism:** `robotelos.answer_obligation` for approval and input obligations of the goal path goes to `engine.RequestApproval` and `engine.AnswerObligation` directly. Free text still goes through the interpreter.
- **Moves:** interpretation of structured answers to code.
- **Effect:** such a turn costs 0 LLM calls instead of 1 or 2; the misreads above cannot occur on it. Voice gains nothing.
- **Complexity:** medium; the protocol side is slices 20 to 23 of the ReAct plan, built once for both.
- **Verdict: ADOPT**, sequenced with those slices.
- **Rejected variant:** a trained intent classifier in place of the interpreter. The data set has 145 cases; the call costs about 0.54 s at the median; nothing measured says a classifier would be more accurate across languages. EVIDENCE-NEEDED if the owner wants it reconsidered.

### D12. Narration: status instead of sentences where nothing is claimed

- **Problem:** every message is a model call (row 15). A work turn pays an acknowledgement that may claim nothing (`agent.go:385-390`), and a plan of two or more steps pays up to three progress lines. On a single local model these calls compete with planning (L08, E13). The rule "no hard-coded answers" forbids templates as speech and allows a machine-readable status rendered by the client (`conversation-model.md` section 1 and section 4, last bullet).
- **Mechanism:** on text channels send the acknowledgement and the progress as the existing ephemeral `progress` kind with structured data (step keys, counts) instead of narrated text; keep model-written narration for questions, approvals, results and stops, where claims are checked. Voice keeps speech.
- **Moves:** two message classes from LLM to protocol data.
- **Effect (INFERRED):** one call less per work turn and up to three less per multi-step goal; about 0.5 s each at the median. Success is unaffected by construction.
- **Risk:** product feel; clients must render the status.
- **Verdict: PROTOTYPE FIRST behind a channel policy; owner decision** (question 5). **REJECT** templates as agent speech: it reverses a decided rule (P26 and `conversation-model.md`) without evidence.

### D13. Model cascade and routing by difficulty

- **What exists:** one model per role (`models.go:36-56`). The ledger shows that a larger model is not uniformly better: qwen3.8:27b fails the answer-and-change case 2 of 2 and always asks first (L07); gemma4:12b is best on the interpreter (27 of 27, L09).
- **Problem:** none measured that a cascade would fix. Only 7 of 156 planner runs needed a repair call, and the failed checks are mostly semantic (status, order, needless question), which no validator detects and so no escalation trigger would see.
- **Mechanism (if tried):** escalate the repair calls `m2`, `m3` to a second model; the trigger is the validator, not a difficulty predictor.
- **EVIDENCE-NEEDED:** do cascades triggered by verifiers help when most errors pass the verifier; cost and accuracy of difficulty routing for structured outputs.
- **Measure:** the planner dataset with `m2` on gemma4:12b; valid-after-repair and total failed checks.
- **Verdict: REJECT a difficulty router (a new classifier with no evidence); PROTOTYPE FIRST escalation on repair** only as a measurement, low priority.

### No-ops: attractive, rejected

| Id | Proposal | Why rejected |
|---|---|---|
| N1 | Store the capability graph in PostgreSQL now, or add a graph or ontology engine | Adjacency is computed in two short loops per call over 31 entries. The benefit that matters is release scope (D2), which needs a list, not a graph. `planner-design.md` section 3, option c: an index "only derived, never written by hand" |
| N2 | A Goal Manager service with priorities across goals | Already rejected after review (`DESIGN-MULTI-GOAL.md` section 6, items 10, 11): nothing orders work; the claim orders by `wake_at` |
| N3 | A shared blackboard or state store beside plan, ledger, facts, waits | A second source of truth for state the engine already commits in fenced decisions. D7 extends the facts table instead |
| N4 | Parallel dispatch of independent steps | Switched off in the earlier version too (L06); the plan waits as a whole by decision (P29); no latency number shows step execution as the bottleneck. Reconsider only with a measured slow read-only group |
| N5 | A compiled, persisted tree artifact | `goal-planner-behavior-plan.md` section 9: no second artifact. Lowering is pure and versioned |
| N6 | A judge model or self-critique of plans | `planner-design.md` section 2 (validators, not self-critique) and L04 (a second model is the costlier option, not needed). No judge role exists |
| N7 | A deterministic one-step planner ("capability request" from the interpreter, no planner call) | The values still need language. Putting slot extraction into the interpreter enlarges its context, and the measured effect of more interpreter context was 4 of 16 against 15 of 16 (L02, `agent.go:143-146`) |

---

## 4. Interplay with the accepted ReAct strategy

**What carries over, as shared platform mechanisms (not as planner code):**

1. **Release scope.** ReAct takes tools and skills only from the pinned release (plan sections 3.9 to 3.11). D2 gives the goal path the same property. Both meet at one policy check (`Config.Policy.Authorize(account, "mcp")`, plan 3.10) and at track T2.
2. **Progressive disclosure.** Both strategies already use the same pattern with different owners: the goal path shows an index and loads contracts in code (`tp/select.go`); ReAct shows skill names and descriptions and the model loads content with `fetch_skill`, which narrows the tool set (`react.Gate`). The measurement of D4 (recall against catalog size) informs both. The code should not be shared: one is a pipeline stage, the other a tool call inside the loop.
3. **A gate before the intent.** `react.Gate` and `taskplanner.Admit` have the same shape: a pure refusal with a closed reason code before anything is written. Keep the shape, keep them separate.
4. **Obligations for approvals.** D11 puts the goal path on the structured path the ReAct plan builds.
5. **Retry and UNKNOWN.** D9 gives one bounded rule; ReAct already states three attempts for read-only calls.
6. **Telemetry.** D0 counts role `react` with the others.

**What does not apply:** derivation over typed ports. MCP tool definitions in a release carry no semantic types and no declared outcome; `needsApproval` is the only signal (plan fact 5). Code must not insert derived tool calls into a ReAct run: the model's own requests are the ledger chain there (plan 3.3).

**What must not leak:**

- No planner, derivation or tree in a ReAct run; no fall-through from a failed goal plan into a tool loop (`DESIGN-HTP-METHODS.md` section 5, "No fallback to the full catalog"; architecture section 1).
- The strategy is read from `Request.Strategy` only (plan 3.2), never from a capability name.
- ReAct text is the model's answer verbatim (plan 3.8); goal-path text is narrated from facts and checked. Neither rule moves to the other side.
- "Skill" means two things: in ReAct, prompt content with a permit list; in the PRD, a versioned realization of a semantic capability. ReAct skill content must not become planner guidance without a decision.
- Two validators stay two: the planner's input profile is restricted because of constrained decoding (`planner-design.md` section 5); ReAct tools need full JSON Schema (`toolschema`). `RequestTools` still refuses schemas outside the planner profile (plan fact 3).

**One finding for T2 (INFERRED):** the same MCP tool will be described twice, as a release tool definition and as a `CapabilityDef`. The registry refuses a capability without `Outcome` and `Outputs` (`tp/registry.go:86-92`), and an MCP tool declares neither, so the goal path cannot use a raw MCP tool. T2 needs one mapping function (read-only to `Kind` and `RetrySafe`, `needsApproval` to `RequiresApproval`) and an owner-declared outcome, or approval and read-only status will have two sources of truth.

---

## 5. Decisions for the owner, in priority order

| # | Decision or question | Recommendation |
|---|---|---|
| 1 | Record tokens and model calls per run before changing behaviour (D0)? | Yes, first. Without it no card can be judged on tokens |
| 2 | Should the three-step limit apply to the model's steps only (D1)? | Yes, after a red test for two fenced writes in one request |
| 3 | Release scope now as a list of capability ids in the release, or wait for capabilities as control-plane resources (D2)? Related: `ROBOTELOS-AGENT-CURRENT-STATE.md` describes a capability graph in PostgreSQL that the code does not have; which is authoritative? | The list now; the resource with T2; correct the document |
| 4 | Bound retries of retry-safe capabilities and check contract pins at dispatch (D9, D6)? | Yes to both; small, each with one red scenario test |
| 5 | May acknowledgement and progress on text channels be protocol status instead of model-written sentences (D12)? | Yes on text, speech stays on voice; measure calls per goal before and after |
| 6 | Put structured answers to approvals and questions on the goal path, built together with ReAct slices 20 to 23 (D11)? | Yes |
| 7 | Rule for a refused fenced write: may the engine read the version again and retry without asking (D8)? | No. A conflict needs a new approval. The repair ladder itself stays parked with S34 |
| 8 | Build context fill (source `history`, typed, with confirmation) as the next planner slice (D7)? It needs port types on person-given inputs, provenance on the step, and a facts migration | Prototype after 1 to 4, judged on questions per request and wrong fills caught |
| 9 | Hierarchical planning and guards (D3, D5): build ahead of a scenario? | No. Add 4 to 6 step cases to the planner dataset and classify the 15 right-order failures first; build guards with S34 |
| 10 | Is naming a platform resource by its display name ("rename the billing agent") a requirement for the authoring assistant (D10)? Did the 12 path cases of E19 use ids or names? | If yes, prototype typed id ports with a lookup and a choice obligation; if requests always carry ids, drop the card |

### Open EVIDENCE-NEEDED items for workstream C, collected

1. Plan-to-boundary against one-shot planning for small models, by task length (D3).
2. Recall of index-based tool selection by small models as the catalog grows; lexical and embedding retrieval for tool selection across languages (D4).
3. How much ordering error declared preconditions and effects remove (D5).
4. Deterministic slot carry-over against model-based state tracking; staleness rules for remembered values (D7).
5. Share of plan failures that local repair fixes without replanning (D8).
6. Copying opaque identifiers against name lookup with confirmation (D10).
7. Intent classifiers against small LLMs with little multilingual data (D11, rejected variant).
8. Cascades triggered by verifiers when most errors pass the verifier; difficulty routing for structured outputs (D13).
