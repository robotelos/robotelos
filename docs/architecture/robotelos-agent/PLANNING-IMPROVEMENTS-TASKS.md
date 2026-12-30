# Task list: planning improvements for the `goal_task` strategy

> Status: PLAN | 2026-11-25 | Executed: no task; no box is ticked. Verified: every file named without "new" was seen to exist in branch `feat/goal-agent-unified` on that day; test names marked "red" do not exist yet.

Derived from [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) (the specification: mechanism ids `PI-0` to `PI-14`) and [PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md) (the order and the decision gates `G-7` to `G-14`). Scenario ids `DET-…` are in [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md), part 2. **The design is the specification; this file is the checklist. If they disagree, stop and ask.**

Notation: `ri/` = `runtime/internal/`; `tp/` = `runtime/dataplane/planning/taskplanner/`.

## How to use this list (read once)

- Work **top to bottom, skipping a task whose "needs" are not all ticked or answered**. A task may start only when everything under "needs" is ticked and every owner gate it names is answered. Tasks marked "parallel with" may run in any order.
- Tick a task `[x]` **only when every sub-box of it is ticked**, the slice is committed, and you have appended the short commit hash to its line: `(abc1234)`. Never tick on intent. Never tick a sub-box for a check you did not run.
- If a task is blocked, leave it unticked and add `BLOCKED: <reason>` below it. If something differs from this list (a file moved, a line number wrong), note `NOTE:` below the task and carry on only if the change is small; otherwise stop and ask.
- Keep this file current in the same commit as the slice it ticks (only this file's own line changes).
- This list is for the `goal_task` strategy only (tasks 27 to 29 also change code that `react` uses). Do not touch `ri/react`, `ri/steps`, `ri/reactagent`, `ri/mcptools` or the `stepper*.go` files of the engine: they belong to [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md). The shared MCP connection layer `ri/mcpconn` (owner decision O14) is built there (its tasks 2 and 14) and is used here by the stage 2 block.

### Definition of done for every slice (the sub-boxes of each task stand for these)

1. **Red**: write the slice's first test, run it, paste the failing output into your report.
2. **Red (telemetry)**: write the slice's telemetry test (`runtime/internal/testsupport/obstest`: the value, `UnboundedMetricAttributes()` empty, `Leaks(...)` empty, as `ri/suites/scenarios/telemetry_test.go` does), see it fail. Slices that say "telemetry: none" skip this.
3. **Green**: the smallest change that passes both; paste the passing output.
4. **Gate**: `./scripts/check.ps1`; the coverage command for the touched package (no floor lowered, no exclusion added).
5. **Headers and tree**: `pwsh scripts/license-headers.ps1 -Fix`, then `git status`: it touched only your files.
6. **Review**: a read-only review of the slice's diff by the project's `reviewer` agent (when available) against the design; valid findings fixed, affected checks rerun.
7. **Commit**: `git add <your paths>` (never `-A`), one commit, the message ends with the `Co-Authored-By` line of your own session.
8. **Report**: plan outcome, files, review findings and what became of them, exact commands and results; nothing claimed that was not run.

At the end of each phase: `make check` (needs `$env:DOCKER_HOST='npipe:////./pipe/docker_engine'` and a container engine).

### Hard rules

- **No natural-language word of any language in Go code** (owner decision O12): no word list, no fixed sentence, no template. A reason is a code (`contract_changed`), never a text. Words live in prompt files (`ri/prompts/files/*.md`) and in what the model writes. If a task seems to need a word in code, stop and ask. This is a TARGET rule with two known deviations in the code (`ri/narrator/narrator.go`, `protocol/server/approvals.go`); tasks 28 and 29 remove them. Do not extend them.
- Never send a capability call before its Operation is committed. Never re-dispatch an Operation in state `DISPATCHING` or `UNKNOWN` whose capability has an effect and no provider evidence.
- No tool, server, model or account name on a metric; no prompt, input, result or credential in a log or a trace. A metric attribute key must be in `obs.Allowed` (`ri/obs/obs.go:88-91`).
- Every new row has `account_id`; every migration follows `db/AGENTS.md` (new file, DDL that can run twice, row-level security, pgTAP test).
- Never edit generated code. Never `git add -A`. Never commit another session's files (`git status` first; on 2026-11-25 these were foreign: `ri/goalagent/agent.go`, `ri/suites/scenarios/fact_changed_test.go`, `ri/suites/scenarios/live_edge_test.go`, `ri/suites/scenarios/purpose_test.go`, `robotelos.exe`).
- New scenario tests go into **new files** `ri/suites/scenarios/consolidation_*_test.go` (build tag `integration`, package `scenarios`).
- A prototype (phase 4) ships behind a configuration switch that is **off by default**. It is switched on by default only by task 26 and only when its gate says ADOPT.
- Stop and ask when a slice passes about 300 changed lines.

Commands (PowerShell, repository root; once per shell `$env:DOCKER_HOST='npipe:////./pipe/docker_engine'`):

- unit: `go test ./runtime/dataplane/planning/taskplanner/ -run '<Test>' -count=1`
- integration: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run '<Test>' -count=1`
- coverage: `go test -tags=integration -covermode=atomic -coverprofile="$env:TEMP\cover.out" ./<pkg>/; go tool cover -func "$env:TEMP\cover.out"`
- database tests (pgTAP runs inside the integration target): `make test-integration`
- a component evaluation (needs a model host): `go run ./evalkit/cmd/robotelos-eval planner --url $env:ROBOTELOS_EVAL_OLLAMA_URL --model qwen3:8b --set held --k 5 --out "$env:TEMP\planner.json"`

---

## Owner gates (answers needed; the agent never decides these)

Question numbers refer to the design, section 9.

- [ ] **Q2** A release without a capability list keeps the whole offered catalog; an empty list means nothing can be planned (also ADR 0019 open point 2). Blocks 14.
- [ ] **Q3** `DefaultMaxAttempts = 3`; at the limit a `QUERY` fails and an `ACTION` stops the run as uncertain. Blocks 12.
- [ ] **Q4** The three-way fill rule (fill for a read, fill under an approval, confirm otherwise). Blocks 22.
- [ ] **Q5** Entity lookup by name is resolved at planning time by a ledgered read. Blocks 23.
- [ ] **A19** ADR 0019 open point 1: where the capability list lives in the release (a key of `settings`, or a top-level key and schema 5). Blocks 15.
- [ ] **RA** The ReAct approval slices exist (REACT-STRATEGY-TASKS tasks 20 to 23 ticked; owner gate OI7 there; D2 was answered on 2026-11-25). Blocks 18.
- [ ] **O9** The small-model matrix: tags at about 1B, 2B and 4B, and one edge device. Blocks only the matrix runs of 9; the gates use qwen3:8b.
- [x] **Q6** ANSWERED 2026-11-25 (O12-fix): the three deviations are removed by tasks 27 to 29.
- [ ] **A19-B** How the fleet agent learns which capability ids the engine of its fleet knows (the fleet agent is another process and `fleet` may not import `runtime/internal`). Blocks 15d.
- [ ] **S2-OP4** ADR 0019 open point 4: how an MCP tool becomes the implementation of a capability (read-only to `Kind` and `RetrySafe`, `needsApproval` to `RequiresApproval`, who declares the outcome and outputs). Blocks S2-4.
- [ ] **S2-OP3** ADR 0019 open point 3: the per-account execution policy. Blocks S2-7.
- [ ] **A26-OP4** ADR 0026 open point 4: the owner's explicit agreement to purge engine rows (it deletes data; the standing rule of `db/AGENTS.md` forbids that; ADR 0004 is Proposed). Ruled 2026-11-25: **not now**. Blocks ADR 0026 task T1.
- [ ] **A26** ADR 0026 open point 1 (what a customer may see of an effect) and a named consumer for a task list. Blocks ADR 0026 tasks T3 and T2.

## Preparation

- [ ] **P0** Read, in this order: `AGENTS.md`, `db/AGENTS.md`, the design (sections 1 to 4 and the card of your task), the roadmap, `docs/adr/0027-typed-ports-derivation-and-progressive-disclosure.md`, `docs/adr/0019-…`, `docs/architecture/measurement-design.md`. Run `git status` and `git log --oneline -5`; write down which dirty files are foreign. Confirm branch `feat/goal-agent-unified`.
- [ ] **P1** Run `./scripts/check.ps1` once on the untouched tree; record the result (red or green) in your report so later failures are attributed correctly.

---

## Phase 0: count (PI-0)

**Component responsibility.** `ri/models` knows what a call cost. `ri/engine` stores the cost of the calls it owns (planner and selector Operations). `ri/goalagent` counts the calls of a turn. `ri/evalkit` reports them per case. Nothing changes behaviour.

- [ ] **1. Usage from the model call**: `ri/models/models.go`, `ri/models/telemetry.go`, `ri/models/modelstest/modelstest.go`, `ri/obs/obs.go`. Needs: none. Parallel with 5, 7.
  - Interface: `type Usage struct { InputTokens, OutputTokens int64; Known bool }` in `ri/models`. `generateRaw` returns it with the text (read `resp.Usage` of the Genkit response). The tools path (`RequestTools`) already reads the usage and records it through the same `callTelemetry.observe` (`runtime/dataplane/models/tools.go`, role `react`); this task does not change it. `Known` is false when the provider reported nothing; **never record an unknown count as zero**.
  - `modelstest.Server`: the scripted answer carries fixed `prompt_eval_count` and `eval_count`; `Calls` also counts selector calls (a new field; `Counts()` keeps its three results, add `Selector() int`).
  - `obs.Allowed` gains the one key `gen_ai.token.type` (values `input`, `output`). The ReAct track adds `robotelos.tool.kind` to the same map: check `git log -3 -- runtime/internal/obs/obs.go` first and add only your key.
  - [ ] red `TestGenerateReportsTheTokensTheProviderCounted`, `TestAProviderWithoutUsageReportsUnknownNotZero` (`ri/models/models_test.go`)
  - [ ] red telemetry `TestAModelCallRecordsItsTokensByRoleAndDirection` (`ri/models/telemetry_test.go`): histogram `gen_ai.client.token.usage`, attributes `gen_ai.token.type`, `robotelos.model.role`, `robotelos.model.provider`; no point is recorded when `Known` is false
    - Done 2026-12-13 (slice 1 of card D0/PI-0) without the `Usage` type: the histogram replaces the counter `robotelos.model.tokens`, buckets the powers of 4 from 1 to 67108864, asserted in the existing `TestAModelCallRecordsItsTokensAndNeverItsContent` (exactly the three keys, 11 and 7 for the role that called), `TestAnUnwrapFailureStillRecordsTheTokensOfTheCall`, `TestAnAzureCallRecordsItsTokens`, `TestAReActStepRecordsItsTokensAndDigestAndNeverItsContent` and `TestADirectionOfZeroTokensIsNotRecorded`; "nothing recorded" is a missing data point (`obstest.Histogram`). An absent usage and a stated zero both record nothing, as before; the `Known` distinction, `TestGenerateReportsTheTokensTheProviderCounted` and `TestAProviderWithoutUsageReportsUnknownNotZero` remain open.
  - [ ] green; the instrument name and attributes match `docs/architecture/measurement-design.md` (if they differ, stop and ask)
  - [ ] gate, headers, review, commit
  - Acceptance: with the scripted server sending 11 and 7, the histogram sums are 11 (`input`) and 7 (`output`) for the role that called; no attribute outside `obs.Allowed`; no prompt text in a span.
- [ ] **2. Usage on planner and selector Operations**: new migration (`robotelos db migrate new operation_usage --dir db/migrations`), new `db/tests/engine-operation-usage.test.sql`, `ri/engine/types.go` (`Model`), `ri/engine/engine.go` (`dispatch`, `record`, `recordTx`), `ri/models/planner.go` (`plannerModel.Complete`), `ri/suites/scenarios/fakes.go` (`ScriptedModel.Complete`), new `ri/suites/scenarios/consolidation_tokens_test.go`. Needs: 1.
  - Data model: `ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS usage json` (nullable; `{"input_tokens":n,"output_tokens":m}`, the field names `measurement-design.md` fixes; `NULL` when unknown). The column serves both strategies (ReAct task 37 writes it too). **Not inside `result`**: the result is the model's raw answer, decoded strictly, and `result_digest` is its hash. No new table, no new policy (the table has its policies); the application role gets no grant on the column.
  - Interface: `engine.Model.Complete` returns the usage beside the answer (`type ModelResult struct { Answer json.RawMessage; Usage ModelUsage }`, with `ModelUsage` declared in `ri/engine` so that the engine does not import `ri/models`). Change every implementer in this slice: find them with `git grep -n "Complete(.*engine.ModelRequest"`.
  - [ ] red (pgTAP) the column exists, is nullable, and a second run of the migration changes nothing
    - Done 2026-12-13 (slice 2 of issue #464) as storage only: migration `db/migrations/20261214095158_engine_operation_usage.sql` (type `json`, a JSON object only on kind `model`, no default, no grant to the application role) and `db/tests/engine-operation-usage.test.sql`. No Go type, writer or reader yet; the rest of this task remains open.
  - [ ] red `TestAPlanningOperationRecordsItsTokens` (scenario DET-TOK-1): one request, scripted planner with usage 11 and 7; the row of `m1` has `usage = {"input_tokens":11,"output_tokens":7}`; a scripted model without usage leaves `NULL`
  - [ ] red telemetry: in the same test the token histogram holds the planner's 11 and 7 once (not twice: the engine stores, `ri/models` records)
  - [ ] green; the whole `ri/suites/scenarios` package passes; gate, headers, review, commit
  - Acceptance: `SELECT sum((usage->>'input_tokens')::int) FROM robotelos_engine_operations WHERE run_id = $1 AND kind = 'model'` returns the scripted sum; a restart between dispatch and record stores the usage of the attempt that was recorded.
- [ ] **3. Model calls per turn, per run and per planning stage**: `ri/goalagent/telemetry.go`, `ri/goalagent` (a counting wrapper around the interpreter, chooser and narrator models it is given; do not edit `agent.go` while it has foreign uncommitted edits: wire the wrappers where the agent is constructed), `ri/engine/telemetry.go`, `ri/engine/planning.go` (`adoptWith`), `ri/engine/engine.go` (`runEnded` callers). Needs: 1.
  - Instruments (names per `measurement-design.md`): `robotelos.agent.turn.model_calls` (histogram, attribute `robotelos.model.role`), `robotelos.engine.run.model_calls` (histogram, attribute `robotelos.outcome`, counted from the committed ledger so that a restart counts the same), `robotelos.plan.calls` (counter, attributes `robotelos.kind` = `select`, `plan`, `repair`, `revise`, and `robotelos.result`), `robotelos.plan.adopted_steps` (counter, attribute `robotelos.kind` = `model`, `derived`; **not** `robotelos.plan.steps`, which is already a span attribute key, `obs.KeyPlanSteps`). `robotelos.engine.operation.duration` is not built here: measurement task MT-1 builds it.
  - [ ] red telemetry `TestATurnCountsItsModelCallsByRole`, `TestARunCountsItsModelCallsFromTheLedger`, `TestAnAdoptedPlanCountsItsModelWrittenAndItsDerivedSteps` (new `ri/suites/scenarios/consolidation_calls_test.go`)
  - [ ] scenario DET-DRV-2 `TestADerivedStepCostsNoModelCall` (setup of `bindings_test.go:86`: exactly one `kind='model'` Operation; `taskplanner.StructureDigest` of the stored plan equal over 5 repeats; needs task 6 for the digest, else assert the step keys and bindings) and DET-DRV-3 `TestAVersionTheModelMadeUpIsNotWhatIsSent` (the write is sent with the read's version)
  - [ ] green; gate, headers, review, commit
  - Acceptance: for `TestTheWriteIsSentWithTheVersionTheReadRecorded`'s setup, `robotelos.plan.adopted_steps{kind=derived}` = 1 and `{kind=model}` = 1; a derived step is one whose key the model's answer did not contain.
- [ ] **4. The call budget as a gate (DET-CALL-1)**: new `ri/suites/scenarios/consolidation_budget_test.go`. Needs: 3. Test only.
  - One table: scenario, expected calls of interpreter, chooser, selector, planner, narrator, and expected `kind='model'` Operations. Rows: the setups of `TestS1_RequestBecomesAnAchievedGoal` (`scenario_test.go:271`), `TestTheWriteIsSentWithTheVersionTheReadRecorded` (`bindings_test.go:86`), `TestAPlannerThatChoosesFromTheIndexPlansWithTheContractsOfWhatItChose` (`bindings_test.go:140`), `TestAFaultyPlanIsRepairedFromCodesAndPathsOnly` (`planner_test.go:67`), `TestAChangeOfMindWhileAnApprovalWaitsRevisesThePlanOfTheSameRun` (`replan_test.go:55`).
  - [ ] `TestTheModelCallsOfEachScenarioStayWithinTheirBudget`: the numbers are read from the scripted fakes' `Calls()` and from the ledger; the first run records them; the test fails when a number **rises**. A change that lowers a number lowers the table in the same commit.
  - [ ] three tests of what is built, in new `ri/suites/scenarios/consolidation_selection_test.go` (they must pass without a production change; if one fails, stop and report: it is a finding): DET-SEL-2 `TestSelectionAtTwoHundredCapabilitiesKeepsThePlanningCallSmall` (the planning request of 200 fillers plus the two things has the size of the one with `bigCatalog`; Operations `s1` then `m1`), DET-SEL-3 `TestAChoiceThatMissesIsNotRepairedByShowingEverything` (selector picks a filler, planner answers `UNSUPPORTED`: no provider call, no request of the scripted model ever held the full catalog, two model Operations), DET-SEL-4 `TestAChoiceOutsideTheCatalogStopsTheRun` (stop reason `selection_unusable`, zero capability Operations, one stop report)
  - [ ] gate, headers, review, commit
- [ ] **5. Prompt-size ceilings (baseline B6)**: new `tp/render_size_test.go`. Needs: none. Test only. Parallel with 1.
  - [ ] `TestThePlanningPromptStaysUnderItsCeiling` and `TestTheSelectionPromptStaysUnderItsCeiling` at 5, 31 and 200 capabilities (fillers built in the test, as `bigCatalog` does in `ri/suites/scenarios/bindings_test.go:117`); ceilings = the measured size plus 5 per cent, written into the test with the date
  - [ ] gate, headers, review, commit
- [ ] **6. Evaluation reports carry tokens, p95 and a digest of the structure**: `ri/evalkit/evalkit.go`, `ri/evalkit/planner.go`, `ri/evalkit/report.go`, `tp/plan.go`, `evalkit/cmd/robotelos-eval`. Needs: 1.
  - Interface: `func StructureDigest(p Plan) string` in `tp`: the hash of steps (key, capability, input, dependsOn, bindings, open), alternatives and pins, **without** `Goal.Statement` and without `Digest`. Report fields: `input_tokens`, `output_tokens` per run (absent when unknown), `latency_p95_ms`, `runs_with_failure`, `structure_digest` per run, `deterministic_cases` per report. The planner path gets a warm-up call before timing, as the interpreter path has.
  - [ ] red `TestTwoPlansThatDifferOnlyInTheGoalStatementHaveTheSameStructureDigest`, `TestAChangedInputChangesTheStructureDigest` (`tp/plan_test.go`); `TestThePlannerReportCarriesTokensAndP95` (`ri/evalkit/report_test.go`)
  - [ ] green; old baseline files still load; gate, headers, review, commit
- [ ] **Phase 0 gate:** `make check` green; one planner evaluation run printed tokens per case (paste three lines); plan outcome written.

## Phase 1: the step limit (PI-1)

- [ ] **7. The limit of three counts the model's steps**: `tp/next.go` (`judge`, `NextRevisionStale`), `tp/answer.go` (`DerivePlan`), new `ri/suites/scenarios/consolidation_limit_test.go`. Needs: none. Parallel with 1, 5.
  - Rule: before `ExpandAnswer`, more than `MaxPlanSteps` (3) steps in the model's answer is the issue `TOO_MANY_STEPS` at path `steps`; after `ExpandAnswer`, the expanded plan is checked against `MaxSteps` (16, `tp/proposal.go:25`). A revision counts the model's **new** steps the same way (read `tp/revise.go` for the limit it passes today and keep its meaning for kept steps).
  - [ ] red `TestDerivedStepsDoNotCountAgainstTheModelsStepLimit` (two fenced writes on two things, the catalog of `tp/derive_test.go`: the decision is `DecidePlan` with four steps), `TestFourStepsWrittenByTheModelAreStillTooMany` (the decision is `DecideAsk` with `TOO_MANY_STEPS`), `TestAnExpandedPlanBeyondTheCompileBoundIsRefused` (`tp/next_test.go`). **The first test must fail before the change; if it passes, the inference of the design is wrong: stop and report.**
  - [ ] red scenario DET-LIM-1 `TestTwoWritesInOneRequestAreSentWithTheVersionsTheirReadsRecorded` (catalog `thingCatalog`, `ri/suites/scenarios/bindings_test.go:57`; one planning Operation, two reads, two writes, no repair call)
  - [ ] telemetry: `robotelos.plan.rejected` stays 0 in the scenario (existing instrument; no new one)
  - [ ] green; `TestTheDecisionIsAPureFunctionOfTheAnswers` and the whole `tp` package pass; gate, headers, review, commit
- [ ] **Phase 1 gate:** `make check` green.

## Phase 2: baselines (no behaviour change)

- [ ] **8. Planner cases of 4 to 6 steps over two domains**: `ri/evalkit/testdata/planner.json`. Needs: 7.
  - [ ] at least 6 cases in `dev` and 6 in `held`: requests whose plan needs 4 to 6 steps after derivation, of which at most 3 are written by the model, and at least 3 cases that need 4 model-written steps (expected status today: the model is told `TOO_MANY_STEPS`; they are the measurement for gate G-12)
  - [ ] the dataset digest in the report changes; record old and new digest in the ledger row; gate, review, commit
- [ ] **9. Record the baselines B0 to B6** as `docs/architecture/measurement-design.md` specifies them. Needs: 2, 4, 5, 6, 8; a model host for B0 to B4 (`ROBOTELOS_EVAL_OLLAMA_URL`). No code.
  - [ ] B0 first: the planner set twice at the same commit, qwen3:8b, k = 5; the A/A flip count is written into the ledger row
  - [ ] B1 (planner per model, k = 3; the matrix models only when gate O9 is answered), B2 (interpreter held, narrator, chooser), B3 (live selection and derivation, log saved), B4 (live scenarios, k = 3), B5 (task 4's table), B6 (task 5's ceilings)
  - [ ] one ledger row per run with commit, dataset digest, model, k, cases clean in every run with the Wilson interval, per-grader failures, p50 and p95, tokens, result file path; a cell that cannot run is recorded as UNRUNNABLE with the reason
- [ ] **10. Classify the 15 right-order failures**: reading task on `ri/evalkit/testdata/baselines/planner-qwen3-8b.json` and the B1 result. Needs: 9. No model, no code.
  - [ ] a table (case id, what was wrong, class: `alternative chained`, `missing precondition`, `wording of a description`, `other`) appended to the roadmap section 5 as evidence for gate G-13; if the share of `missing precondition` is zero, write that down: it keeps PI-13 deferred

## Phase 3: adopt

**Component responsibilities.** `tp` owns pure rules over plans and contracts (`PinFault`, limits). `ri/engine` owns when a rule is applied and what is committed. Capability owners (`ri/capabilities`) own the declarations. No model is involved in any task of this phase.

- [ ] **11. Pin check at dispatch (PI-3)**: new `tp/pins.go`, new `tp/pins_test.go`, `ri/engine/engine.go` (`executing`, beside `resolveBindings`), new `ri/suites/scenarios/consolidation_pins_test.go`, `ri/capabilities/registry_test.go`, new `ri/capabilities/testdata/contracts.golden.json`. Needs: none. Parallel with 12, 13.
  - Interface: `func PinFault(p Plan, s Step, cat Catalog) string` returns `""`, `"capability_removed"` (the catalog no longer has it) or `"version_changed"` (its `Version` differs from the plan's pin). Pure.
  - Engine: before `createOp` for an intent, `if f := taskplanner.PinFault(...); f != ""` then `e.stop(ctx, st, "contract_changed", f, stopInternal)`. Nothing is sent. The reason is a code; write no sentence.
  - [ ] red `TestPinFaultNamesARemovedCapabilityAndAChangedVersion`
  - [ ] red scenario DET-PIN-1 `TestAStepWhoseContractChangedAfterAdmissionIsNotSent`: a step that needs approval is adopted; the test catalog's version of its capability is raised (a test-only catalog whose definitions can be swapped); the person approves; the provider counted zero calls; the run is stopped with `contract_changed`; exactly one stop report
  - [ ] red telemetry: one stop of class internal on the existing stop counter (`stopReport` in `ri/engine/telemetry.go`); no new instrument
  - [ ] red `TestAContractThatChangedHasANewVersion`: for every capability of `capabilities.RegistryWithTest()` and `platform.Defs()`, `{id, version, taskplanner.CatalogDigest of that one definition}` equals the golden file; a changed digest with an unchanged version fails with the id
  - [ ] green; gate, headers, review, commit
- [ ] **12. Bounded retries (PI-4)**: `tp/plan.go` (`CapabilityDef.MaxAttempts`), `tp/registry.go` (refuse a negative value), `ri/engine/engine.go` (`reconcile`), new `ri/suites/scenarios/consolidation_retry_test.go`. Needs: **Q3**.
  - Data model: `MaxAttempts int` with `json:"maxAttempts,omitempty"`; `const DefaultMaxAttempts = 3` in `tp`. Zero selects the default. The report and progress capabilities keep `MaxReportAttempts`.
  - Rule in `reconcile`, where the Operation would be authorized again (`ri/engine/engine.go:999-1003`): when `o.Attempt >=` the limit, then for `def.Kind == KindQuery` set `FAILED` with error code `unknown_exhausted`; for `KindAction` leave `UNKNOWN` and stop the run with `unknown_outcome` and `stopUncertain` (the existing path of `:1005`).
  - [ ] red DET-RTY-1 `TestARetrySafeReadWithoutEvidenceIsGivenUpAfterItsLimit` (provider always errors, `Lookup` finds nothing: three attempts, the Operation is `FAILED`, an alternative branch runs when the plan has one)
  - [ ] red DET-RTY-2 `TestARetrySafeActionWithoutEvidenceStopsAsUncertainAndNeverHandsOver` (same provider, an `ACTION` in a set of alternatives: three attempts, state `UNKNOWN`, the second branch has no Operation, the run is stopped as uncertain)
  - [ ] red telemetry: `robotelos.engine.operations{state=failed}` and `robotelos.engine.operations.unknown` hold the expected points; the attempt on the row is 3
  - [ ] green; `TestAnUnknownOutcomeNeverHandsOverToTheNextBranch` still passes; the contract golden file of task 11 is updated only if the catalog digest includes the new field; gate, headers, review, commit
- [ ] **13. The fence rule, pinned (PI-14, the decided part; DET-FNC-1)**: new `ri/suites/scenarios/consolidation_fence_test.go`. Needs: none. Test only; if it needs a production change, stop and report.
  - [ ] `TestARefusedFencedWriteIsNotReadAgainAndSentAgain`: the read returns version 7, the write's provider refuses with `engine.ErrRefused` (a conflict); exactly one read Operation, one write Operation in state `FAILED`, no planner Operation after `m1`, no second approval asked, the run stops and tells the person once
  - [ ] gate, headers, review, commit
- [ ] **14. Release capability list, engine side (PI-2)**: `ri/engine/types.go` (`Agent`), `ri/engine/planning.go` (`allowedCatalog`, the two `Admit` calls), `ri/engine/replan.go` (the `Admit` call), new `ri/suites/scenarios/consolidation_release_test.go`. Needs: **Q2**. Parallel with 11, 12.
  - Data model: `engine.Agent.Capabilities []string` and `engine.Agent.Scoped bool`. `Scoped == false`: no list, today's behaviour. `Scoped == true`: only the listed ids, in whatever order; an empty list offers nothing.
  - Rule: `allowedCatalog` admits the agent first (when `Config.Agents != nil` and the run names an agent; admission is pinned per conversation, so calling it here and again at dispatch returns the same release), intersects the process catalog with the list, then asks the policy. An admission error ends the run exactly as `TestARunWhoseAgentIsNotAvailableFailsWithoutCallingTheModel` (`ri/suites/scenarios/scenario_test.go:542`) asserts today: read that test first and keep its assertions; if they cannot be kept, stop and ask.
  - `taskplanner.Admit` is called with the catalog frozen in the first planning call (`seen`), not with `e.cfg.Catalog`. The pin check of task 11 covers a contract that changed since.
  - [ ] red DET-REL-1 `TestAnAgentSeesOnlyTheCapabilitiesOfItsRelease` (the planning request holds only the listed contracts), `TestAPlanThatNamesACapabilityOutsideTheReleaseIsNotAdmitted` (scripted planner names one: no provider call; also for a `semantic-v1` answer)
  - [ ] red DET-REL-2 `TestAReleaseOfFewCapabilitiesPlansWithoutASelectionCall` (process catalog `bigCatalog`, the release names 2: no Operation `s1`, one model Operation), `TestAReleaseWithoutAListSeesTheWholeCatalogAsBefore`, `TestAnEmptyListCanPlanNothing`, `TestTheListIsFrozenWithThePlanningCall` (the admitter returns another list after `m1`: the decision still uses the first)
  - [ ] telemetry: none new; the scripted model's selector count is the assertion
  - [ ] green; every existing scenario passes unchanged; gate, headers, review, commit
- [ ] **15. Release capability list, data-plane side**: `ri/dataplane/configprovider/config.go` (`Config`, `artifact`, `Parse`), `ri/dataplane/configprovider/engine.go` (`engineAdmitter.Admit`). Needs: 14, **A19**. The authoring side is tasks 15a to 15d. `config.go` and `engine.go` are also edited by ReAct tasks 11 and 12a: agree the order. The list has an effect outside tests only once the engine role admits releases (ReAct task 15).
  - [ ] red `TestParseReadsTheCapabilityListOfAGoalTaskRelease`, `TestAReleaseWithoutTheKeyIsUnscoped`, `TestAReactReleaseCarriesNoCapabilityList` (`ri/dataplane/configprovider`)
  - [ ] green; gate, headers, review, commit
- [ ] **15a. The agent spec carries the list** (ADR 0019 stage 1, authoring): `api/proto/robotelos/controlplane/v1/platform.proto` (a field on the agent spec; `make generate`), `ri/controlplane/agents/agents.go`, `ri/controlplane/platformapi/agents.go`. Needs: **A19**. A list that changes makes a new agent version; a save without a change makes none.
  - [ ] red (first failing test) `TestAReactSpecThatNamesCapabilitiesIsRefused` (`ri/controlplane/agents/rules_test.go`); then `TestTheCapabilityListSurvivesTheControlApiRoundTrip` (integration, `platformapi`), `TestSavingTheSameCapabilityListCreatesNoVersion`
  - [ ] telemetry: none
  - [ ] green; `go test -tags=integration ./runtime/controlplane/agents/ ./runtime/controlplane/platformapi/ -count=1`; gate, headers, review, commit
  - Acceptance: the list is stored per agent version; `react` plus a list is a validation error that names the field.
- [ ] **15b. Manifest key and MCP tool input**: `runtime/cmd/robotelos/platformcmds.go`, `ri/mcpapi/agents.go`. Needs: 15a. The same files get the `strategy` key from story MA-PARITY-01 of [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md): agree the order.
  - [ ] red (first failing test) `TestTheManifestCarriesTheCapabilityList` (`runtime/cmd/robotelos/platformcmds_test.go`); then `TestTheMCPAgentToolCarriesTheCapabilityList` (`ri/mcpapi/mcpapi_agents_test.go`); extend the existing parity maps
  - [ ] telemetry: none; `go test ./runtime/cmd/robotelos/ ./mcpserver/mcpapi/ -count=1`; gate, headers, review, commit
  - Acceptance: CLI, MCP tool and Control API accept the same list.
- [ ] **15c. The compiled release holds the list**: `ri/controlplane/releases/compile.go` (and `SchemaVersion` if A19 says a top-level key), `fleet/types.go` (the schema version it knows), `ri/controlplane/releases/compile_test.go`. Needs: 15a, 15. Readers first: every reader of a release must accept the new schema before the compiler writes it.
  - [ ] red (first failing test) `TestCompileCarriesTheCapabilityListOfAGoalTaskAgent`; then `TestAReactReleaseHasNoCapabilityList`, `TestTheCapabilityListIsPartOfTheDigest`
  - [ ] telemetry: none; `go test ./runtime/controlplane/releases/ ./fleet/ ./runtime/dataplane/internal/configprovider/ -count=1`; gate, headers, review, commit
  - Acceptance: old releases keep their digest and their behaviour.
- [ ] **15d. An unknown capability id is `Blocked`** (ADR 0019 decision 2): `fleet/agent.go`, `fleet/agent_test.go`, `operator/cmd/fleet-agent/main.go`, `ri/dataplane/configprovider/engine.go`. Needs: 15c, **A19-B**.
  - [ ] red (first failing test) `TestAReleaseThatNamesAnUnknownCapabilityIsBlocked` (`fleet`); then `TestTheEngineAdmitterRefusesAnUnknownCapabilityId` (`ri/dataplane/configprovider`)
  - [ ] telemetry: none new; the refusal names the id as a status message, never as a metric label
  - [ ] green; `go test ./fleet/ ./runtime/dataplane/internal/configprovider/ -count=1`; gate, headers, review, commit
  - Acceptance: the rollout reports `Blocked` with a named reason; the previous release stays active.
- [ ] **16. A revision plans with the frozen selection (PI-5, first half)**: `ri/engine/replan.go` (`replanning`), `ri/engine/planning.go` (`planningCall` takes the catalog), new `ri/suites/scenarios/consolidation_revision_test.go`. Needs: 14.
  - Rule: when the run has an Operation `s1` in state `SUCCEEDED`, the catalog of the revision's planning call is `taskplanner.NarrowCatalog(ids, frozen)` where `frozen` is the catalog recorded in `s1`'s input and `ids` = the choice decoded from `s1`'s result ∪ the capabilities of the kept steps. Without `s1`: unchanged.
  - [ ] red DET-REV-1 `TestARevisionPlansWithTheChoiceOfTheFirstSelection` (catalog `bigCatalog`: the planning request of `mr1/1` holds only the chosen and the kept capabilities; no selection Operation is added; one model Operation for the revision)
  - [ ] telemetry: `robotelos.engine.replans{outcome=applied}` = 1 (existing)
  - [ ] green; `ri/suites/scenarios/replan_test.go` passes unchanged; the prompt ceiling of task 5 gets a row for a revision at 31 capabilities; gate, headers, review, commit
- [ ] **17. Re-selection when the narrowed catalog cannot serve the change (PI-5, second half)**: `ri/engine/replan.go`. Needs: 16.
  - Rule: the decision of the planning calls `mr<rev>/<n>` is `DecideUnsupported`, **and** the allowed catalog has capabilities outside the narrowed one, **and** no Operation `sr<rev>` exists: create the selection Operation `sr<rev>` (kind `model`, capability `planner`, input = the allowed index and the words of the change). When it succeeded: plan again with `NarrowCatalog(its choice ∪ kept, allowed)` under the keys `mr<rev>b/<n>`; the decision of that second round reads the catalog frozen in `mr<rev>b/1`. At most one `sr<rev>` per revision; an unusable choice refuses the change (`refuseReplan`), it does not stop the run.
  - [ ] red DET-REV-2 `TestARevisionThatNeedsAnotherCapabilitySelectsOnceMoreAndPlans` (scripted: `mr1/1` unsupported, `sr1` picks, `mr1b/1` plans; the revision is applied once), `TestARevisionSelectsAgainAtMostOnce` (second round unsupported: the change is refused and told once), `TestACrashBetweenTheSelectionAndThePlanAsksTheSameQuestionAgain`
  - [ ] telemetry: `robotelos.plan.calls{robotelos.kind=select}` rises by one in the first test
  - [ ] green; gate, headers, review, commit
- [ ] **18. Structured answers on the goal path (PI-6)**: `ri/goalagent/agent.go` (`Resume`) and what the protocol slices of the ReAct track provide, new `ri/suites/scenarios/consolidation_answers_test.go`. Needs: **RA**; check `git status` for foreign edits of `agent.go` first.
  - Rule: an approval answered through the obligation command goes to `engine.RequestApproval` with the wait id, the decision and the responder; a value answered as data goes to `engine.AnswerObligation` with the obligation id, its version, the responder and the values. Neither calls the interpreter. The message after it is written by the narrator as today.
  - [ ] red DET-ANS-1 `TestAnApprovalAnsweredAsDataLetsTheStepRunWithoutAnInterpreterCall`, `TestARejectAnsweredAsDataEndsTheWorkWithoutAnInterpreterCall`
  - [ ] red DET-ANS-2 `TestAValueAnsweredAsDataFillsTheStepWithoutAnInterpreterCall`, `TestAStructuredAnswerForAnOldVersionChangesNothing`, `TestAStructuredAnswerOfAnotherPrincipalIsRefused`
  - [ ] red telemetry: `robotelos.agent.turn.model_calls{role=interpreter}` records 0 for these turns; `robotelos.engine.commands{kind=approve}` = 1
  - [ ] green; the call budget of task 4 gets these rows; gate, headers, review, commit
- [ ] **Phase 3 gate:** `make check` green; every existing goal scenario still passes; the budget table of task 4 is current.

## Phase 4: prototypes (each behind a switch that is off)

- [ ] **19. Selection at scale: the measurement (PI-10)**: the selection suite of `measurement-design.md` (dataset with needed, either-of and must-not sets; distractors at 50, 100 and 200 entries). Needs: 9, MT-5 (builds the suite). Needs a model host. No product change.
  - [x] the suite and the command (robotelos/robotelos#962): `robotelos-eval selector --url … --model qwen3:8b --set held --k 3 --out …` measures the catalog of the product, 100 and 200 entries, by the index and by all contracts. Another way to choose, such as a graph of capabilities, is one more `evalkit.SelectorApproach` and is compared on the same cases
  - [ ] run it for qwen3:8b with and without the index; record recall, precision, tokens and latency by catalog size and by position of the right entry; one ledger row per run
  - [ ] write the three decisions of gate G-10 (threshold, history, ranker) with their numbers into the roadmap
- [ ] **20. History for the selector (PI-10)**: `tp/select.go` (`SelectionInput.History []HistoryItem`, `RenderSelection`), `ri/engine/types.go` (`Request` gains the last messages, frozen when the run is submitted: at most 4 items of at most 500 characters, the bounds are counts, not words), `ri/engine/planning.go` (`selection`), `ri/prompts/files/selector.md` (agree with the session that tunes prompts first), switch `engine.Config.SelectorHistory`. Needs: 19.
  - [ ] red `TestTheSelectionPromptCarriesTheLastMessagesWhenTheyAreGiven`, `TestWithoutHistoryTheSelectionPromptIsAsBefore` (`tp/select_test.go`); scenario `TestTheSelectionCallOfAFollowUpRequestHoldsTheEarlierMessages`
  - [ ] green with the switch off by default; gate, headers, review, commit
- [ ] **21. Port types on person-given inputs (PI-7, prerequisite)**: `ri/capabilities/registry.go`, `tp/derive.go` (`ModelInputSchema`), `tp/derive_test.go`. Needs: 9.
  - Rule: `ModelInputSchema` keeps a typed input **required** for the model when its port is `FromPerson`; only typed inputs that are facts of the system leave the required list. Then give the person-given inputs of the domain capabilities a `FromPerson` port type (for example `party_size`); the type names are identifiers of the contract, chosen by the capability's owner.
  - [ ] red `TestAnInputThePersonGivesStaysRequiredForTheModelWhenItIsTyped`
  - [ ] green; the contract golden file of task 11 is updated with raised versions; the planner set is run before and after on qwen3:8b, k = 5: **no counting regression** (roadmap section 4), else stop and report
  - [ ] gate, headers, review, commit
- [ ] **22. Known values and the fill (PI-7)**: `tp/render.go` (`PlanningInput.Known`), `tp/dates.go` (`When.Known`), `tp/next.go` (after `planAsks`), `tp/slots.go` (`SourceHistory`, `FieldSource.Ref`), `tp/plan.go` (`Step.Provenance`), `ri/engine/planning.go` (collect and freeze), switch `engine.Config.FillFromHistory`, new `tp/fill.go`, new `tp/fill_test.go`, new `ri/suites/scenarios/consolidation_memory_test.go`. Needs: 21, **Q4**.
  - Types: `type KnownValue struct { Type string; Of map[string]json.RawMessage; Value json.RawMessage; Ref string }`. `Step.Provenance map[string]FieldSource` with `json:"provenance,omitempty"`.
  - Collect (engine, when `m1` is created): for each `FromPerson` port type of the offered catalog, the newest value of that type among the step inputs of earlier runs with the same `account_id` and `conversation_id`, started by the same principal, whose Goal is `ACHIEVED`. `Ref` = `run_id/step_key`. Freeze the list in the planning Operation's input.
  - Fill (pure, `tp.Fill(asks, plan, known, cat)`): for an ask with reason `MISSING` whose field has such a type and a known value that passes the capability's input schema: capability `Kind == QUERY`: fill; `RequiresApproval`: fill; any other `ACTION`: the ask becomes `CONFIRM` with `Assumed` = the value. A filled field gets `FieldSource{Source: "history", Ref: ...}`.
  - [ ] red `TestAKnownValueFillsAMissingInputOfARead`, `TestAKnownValueFillsAStepThatNeedsApproval`, `TestAKnownValueForAnActionWithoutApprovalIsOfferedForConfirmation`, `TestAKnownValueOutsideTheContractIsNotUsed`, `TestTheSourceOfAValueSurvivesAdmission`, `TestProvenanceIsInThePlanDigestAndNotInTheStepIdentity`
  - [ ] red DET-MEM-1 `TestAValueGivenEarlierInTheConversationIsNotAskedAgain` (first request books with a value; second request of the same conversation leaves it out: no input wait is opened, the provider receives the stored value, the step's provenance names the first run; no extra model call)
  - [ ] red DET-MEM-2 `TestAValueOfAnotherPrincipalOrAnotherConversationIsNotUsed`, `TestTheKnownValuesAreFrozenWithThePlanningCall` (a crash after `m1` and a new earlier value: the decision is the same)
  - [ ] red telemetry: `robotelos.plan.values` (name per `measurement-design.md`) with `robotelos.outcome` = `filled`, `confirmed_guess`, `asked`
  - [ ] green with the switch off by default; with the switch off every existing scenario passes unchanged; gate, headers, review, commit
- [ ] **23. Entity lookup by display name (PI-8, owner decision O11)**: in three slices. Needs: **Q5**, 14.
  - [ ] **23a. The resolver declaration**: `tp/plan.go` (`PortType.Resolver *Resolver`, `type Resolver struct { Capability, Query, Items, ID, Label string }`), `tp/registry.go` (refuse a resolver that is not a `QUERY` of the catalog, or whose `Query` is not one of its inputs, or whose `Items` is not one of its outputs). Red `TestAResolverMustBeAReadOfTheCatalogWithItsQueryAndItsItems`. Read the input schema of `platform.agents.list` first and note the name of its text filter in your report.
  - [ ] **23b. One match fills**: `ri/engine/planning.go` (before admission: for a field with a resolver whose value does not satisfy the id format of the input schema, create the Operation `q/<step>/<field>`, kind `capability`, the resolver with `Query` = the value; decide from its recorded result), new `ri/suites/scenarios/consolidation_names_test.go`, switch `engine.Config.ResolveNames`. Red DET-NAM-1 `TestAnAgentNamedByItsNameIsLookedUpAndTheWriteGoesToItsId` (one item: the id is filled, source `lookup` with the Operation as reference, the derived read uses the id, no question).
  - [ ] **23c. Several ask, none asks**: the obligation kind `choice` (`ri/engine/obligation.go`, `ri/engine/openinputs.go`), a narrator fact kind for it with a rule in `ri/prompts/files/narrator.md` (no fixed sentence in Go), the answer read by `interaction.Chooser` over the candidates' refs plus none. Red DET-NAM-2 `TestTwoAgentsOfTheSameNameAreAskedAboutAndNothingIsSentUntilTheAnswer` (**the first item is never taken**), DET-NAM-3 `TestANameThatMatchesNothingIsAskedFor`, `TestAChoiceOfNoneLeavesTheQuestionOpen`.
  - [ ] red telemetry: `robotelos.waits{robotelos.kind=input,robotelos.state=opened}` (the existing instrument, `ri/engine/telemetry.go`) counts the choice; no label text in a span or a metric
  - [ ] green with the switch off by default; gate, headers, review, commit
- [ ] **24. The acknowledgement in the interpretation call (PI-9)**: `ri/models/schemas.go` (one optional member of the interpretation schema), `ri/interaction/interpreter.go`, `ri/prompts/files/interpreter.md` (agree with the session that tunes prompts first), `ri/goalagent` (use the text when the narrator's code check accepts it; else call the narrator as today), switch in the goal agent's configuration. Needs: 9.
  - [ ] red DET-ACK-1 `TestAWorkTurnIsAcknowledgedByTheInterpretationCallAndTheNarratorIsNotAsked`, `TestAnAcknowledgementThatClaimsSomethingFallsBackToTheNarrator`, `TestWithTheSwitchOffTheNarratorAcknowledgesAsBefore`
  - [ ] red telemetry: `robotelos.agent.turn.model_calls{role=narrator}` records 0 for the first test
  - [ ] green with the switch off by default; gate, headers, review, commit
- [ ] **25. Repair measurements (PI-11)**: `evalkit/cmd/robotelos-eval` and `ri/evalkit/planner.go` (two options of the planner evaluation: repair `feedback` or `resample`; a second model for the repair calls). Needs: 9. No product change.
  - [ ] run both arms on the planner set, qwen3:8b, k = 5; record valid-after-repair within three calls and failed checks; ledger rows
- [ ] **26. Gate runs and decisions**: Needs: the prototype's task and 9.
  - [ ] G-7 (task 22), G-8 (task 23), G-9 (task 24), G-10 (tasks 19, 20), G-11 (task 25): run as the roadmap section 4 says; one ledger row each with the verdict ADOPT, REJECT, REDESIGN or INCONCLUSIVE
  - [ ] for each ADOPT: the owner confirms; then one commit that turns the switch on by default, lowers the budget table of task 4, and updates the status of the mechanism in the design
  - [ ] for each REJECT: one commit that removes the prototype's code and its switch, and moves the mechanism to section 7 of the design with the measured reason
- [ ] **Phase 4 gate:** `make check` green; every prototype has a recorded verdict.

## Phase O: remove the natural-language text from code (O12-fix)

Owner decision of the fix round. None of these replaces a word list or a sentence by another one in any language. Needs no measurement; independent of phases 0 to 4.

- [x] (robotelos/robotelos#930) **27. A choice is answered by an index the model picks, not by a word list**: `ri/goalagent/bind.go` (delete `positions` and `fillers`), `ri/goalagent/bind_test.go`, `ri/goalagent/agent.go` (check `git status` for foreign edits first), `ri/interaction/chooser.go`, `ri/prompts/files/work-chooser.md` or a new prompt file (agree with the session that tunes prompts), `ri/goalagent` tests. Needs: none.
  - Rule: code still binds without a model when the message equals exactly one option's label or id (case and punctuation ignored; no word is removed) or is a bare digit that is an option's position. Otherwise, while a choice is open, one structured inference gets the message and the numbered options and answers with an index or `none` (schema-enforced, the pattern of `interaction.Chooser`). `none`, an index out of range, an unavailable model, or matches in two choices bind nothing.
  - [ ] red (first failing test) `TestAnOrdinalAnswerIsBoundByTheModelsIndexNotByAWordList` (a scripted model returns index 2 for a message in a language the code knows nothing about); then `TestNoIndexBindsNothing`, `TestAnExactLabelBindsWithoutAModelCall`
  - [ ] red telemetry `robotelos.model.calls` counts the call under its role; no message text in a span
  - [ ] green; `go test ./runtime/dataplane/goalagent/ ./runtime/dataplane/interaction/ -count=1`; the call budget of task 4 gets a row; gate, headers, review, commit
  - Acceptance: `ri/goalagent` holds no word of any language used for matching; `TestBindChoiceNeverGuesses` still passes.
- [ ] **28. When the narrator model cannot write, the server delivers a fact code**: `ri/narrator/narrator.go` (delete `Fallback` and `StoppedFallback`; a function from facts to a code), `ri/goalagent/reporter.go`, `protocol/wire.go` (`MessageContent`), `protocol/schema/robotelos-protocol-v1.schema.json`, `protocol/README.md`, `ui/lib/robocop/types.ts`, `ui/lib/robocop/view.ts`, `ui/public/locales/en/common.json`, `ui/public/locales/de/common.json`, `apps/web/src/components/conversation-workbench.tsx` (renders message parts), tests in `ri/narrator`, `ri/goalagent`, `ui/lib/robocop/view.test.ts`. Needs: none.
  - Rule: the message carries a closed code and no sentence (for example `refused`, `uncertain`, `not_allowed`, `declined`, `expired`, `internal`, `work_revised`, `work_paused`, `work_resumed`, `work_limit`, `which_work`, `work_cancelled`), plus a flag that effects already happened; `which_work` carries the work titles as data. The client localises the code. Facts that were not covered by a fallback still wait for the model. The member on the wire is a public protocol change: write its name and schema in the slice's design note and **stop for the owner's yes before code**.
  - [ ] red (first failing test) `TestAStopReportWithoutAModelIsAFactCodeAndNoText` (`ri/goalagent`); then `TestEveryStopReasonHasACode`; client test: each code has an entry in both locale files
  - [ ] telemetry: `Leaks` empty; no new metric label
  - [ ] green; `go test ./runtime/dataplane/narrator/ ./runtime/dataplane/goalagent/ ./protocol/... -count=1; pnpm --dir ui test`; gate, headers, review, commit
  - Acceptance: no sentence for a person is left in `ri/narrator`; a client that does not know the member still shows the message as having no text, not an error. `apps/web` (the reference client) shows the code in the same slice.
- [ ] **29. Approval surface: codes, localised by the client**: `protocol/server/approvals.go` (`approvalSurface`), `protocol/server/choices.go` (check for fixed text too), `protocol/schema/robotelos-protocol-v1.schema.json`, `ui/lib/robocop/a2ui.ts`, `ui/app/workspace/[account]/chat/_components/a2ui-surface.tsx`, `ui/public/locales/en/common.json`, `ui/public/locales/de/common.json`, tests in `protocol/server`, `ui/lib/robocop/a2ui.test.ts`. Needs: none; agree the order with ReAct task 21, which edits the same Go file.
  - Rule: the labels "Approval required", "Approve", "Reject", "Approved", "Rejected", "Approval" and the two fallback sentences become label codes the client localises; the tool's or capability's own summary stays as data. How a code travels inside the A2UI component is a public protocol change: write it down and **stop for the owner's yes before code**.
  - [ ] red (first failing test) `TestTheApprovalSurfaceHoldsLabelCodesAndNoText` (`protocol/server`); client test: every code is localised
  - [ ] telemetry: none new
  - [ ] green; `go test ./protocol/... -count=1; pnpm --dir ui test`; protocol conformance suite green; gate, headers, review, commit
  - Acceptance: `approvals.go` holds no label or sentence for a person.

## Stage 2: a capability implemented by an MCP tool (ADR 0019 decision 3a, O14)

Next after stage 1 (tasks 14, 15, 15a to 15d) and before any Wasm work and before ReAct task 38. The ids are those of ADR 0019. Shared with `react` and built in its list: `serving_connections` (ReAct task 13), the secret resolver and auth header (ReAct task 14), the runner `ri/mcpconn` (ReAct task 2). Not shared: catalog, provider key, policy question. Every task ends with gate, headers, review, commit.

- [ ] **S2-1. The `Capability` resource**: new `api/proto/robotelos/controlplane/v1/capabilities.proto`, new migration in `db/control/migrations` with a pgTAP test in `db/control/tests`, new `ri/controlplane/capabilityresources/`, `ri/controlplane/platformapi`, `runtime/cmd/robotelos`, `ri/mcpapi`, `ri/controlplane/agents/agents.go` (an agent version pins capability version ids). Needs: 15a to 15c. Write the resource's field list in a short design note first and get the owner's yes.
  - [ ] red (first failing test) `TestApplyingACapabilityCreatesAVersionAndAnotherAccountCannotReadIt` (integration); then `TestASaveWithoutAChangeCreatesNoVersion`
  - [ ] telemetry: none (store and API)
  - [ ] verify: `make test-integration`; acceptance: the resource has a contract and an `implementation` (type `mcp` only), row-level security, CLI kind and MCP tool.
- [ ] **S2-2. The release holds contract and implementation**: `ri/controlplane/releases/compile.go`, `compile_test.go`, `fleet/types.go`, `ri/dataplane/configprovider/config.go`. Needs: S2-1, S2-4.
  - [ ] red (first failing test) `TestCompileWritesTheCapabilitiesWithContractAndImplementation`; then `TestACompilerRefusesARetrySafeCapabilityOnAToolThatIsNotReadOnly`
  - [ ] telemetry: none (compile)
  - [ ] verify: `go test ./runtime/controlplane/releases/ ./fleet/ ./runtime/dataplane/internal/configprovider/ -count=1`; acceptance: schema bump, readers first; no secret in the artifact.
- [ ] **S2-3. The engine builds a run's catalog from the pinned release**: `ri/engine/types.go`, `ri/engine/planning.go`, `ri/dataplane/configprovider/engine.go`, `ri/dataplane/engine_role.go`. Needs: S2-2.
  - [ ] red (first failing test) `TestARunPlansWithACapabilityThatExistsOnlyInItsRelease`; then `TestAnUnknownImplementationTypeIsBlocked`, `TestTheRegistryRefusesACapabilityIdThatIsAReactKey` (ADR 0020 decision 10)
  - [ ] telemetry: none new
  - [ ] verify: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run TestARunPlansWithACapability -count=1`; acceptance: the catalog is frozen with the planning call.
- [ ] **S2-4. MCP tool definition to capability contract**: new `ri/capabilities/mcpcap/{contract.go,contract_test.go}`. Needs: **S2-OP4**, S2-1.
  - [ ] red (first failing test) `TestAReadOnlyToolBecomesARetrySafeQueryAndOtherToolsNeedApproval` (adjust the name to the recorded answer); then `TestACapabilityWithoutADeclaredOutcomeIsRefused`
  - [ ] telemetry: none (pure mapping)
  - [ ] verify: `go test ./runtime/dataplane/capabilities/... -count=1`; acceptance: outcome and outputs are declared by the capability's owner, never guessed from the tool.
- [ ] **S2-5. Goal-path provider for the implementation type `mcp`**: new `ri/capabilities/mcpcap/{provider.go,provider_test.go}`, `ri/dataplane/engine_role.go`. Needs: S2-3, S2-4; ReAct tasks 2, 10, 13, 14.
  - [ ] red (first failing test) `TestAnMcpImplementedCapabilityCallsItsToolOnceUnderItsOwnProviderKey`; then `TestRefusingTheReactPolicyKeyDoesNotRefuseTheCapability` and the reverse
  - [ ] telemetry: `robotelos.engine.operations{robotelos.capability=<the capability id>}`; no server or tool name on a metric; `Leaks` empty
  - [ ] verify: `go test ./runtime/dataplane/capabilities/... -count=1`; acceptance: the provider uses `ri/mcpconn`, imports neither `ri/react` nor `ri/mcptools` (rule in `internal/architecture`), and its key is neither `mcp` nor another reserved `react` key; an unknown outcome of a writing tool is never re-dispatched.
- [ ] **S2-6. One mock for both (DET-MCP-1)**: new `ri/suites/scenarios/consolidation_mcp_test.go`. Needs: S2-5; ReAct tasks 5 and 13.
  - [ ] red (first failing test) `TestAGoalCapabilityAndAReactToolReachTheSameMockThroughOneConnection` (one connection row, one secret reference, two Operation capability values, two policy questions); then `TestACrashAfterDispatchOfAWritingCapabilityDoesNotCallTheMockAgain` (tool `slow`, which is not read-only; `echo` is read-only and is used for the read case)
  - [ ] telemetry: the first test also asserts no key outside `obs.Allowed` and `Leaks` empty
  - [ ] verify: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run 'TestAGoalCapabilityAndAReactTool|TestACrashAfterDispatchOfAWritingCapability' -count=1`; acceptance: the call counter of the mock proves one call per effect.
- [ ] **S2-7. Per-account execution policy as data** (ADR 0019 decision 8). Needs: **S2-OP3**. First deliverable: a design note, not code. First failing test when designed: `TestAnAccountThatMayNotUseACapabilityIsRefusedBeforeDispatch`.

## Phase 5: deferred (do not start before the trigger)

- [ ] **D1** PI-12 hierarchical planning: trigger G-12 (roadmap section 5). First deliverable when triggered: a design note, not code. Scenario DET-HIE-1 is written with it.
- [ ] **D2** PI-13 guards: trigger G-13. First deliverable: `FactCondition` on one capability, a `Condition` node, `behavior.LoweringVersion` 2.
- [ ] **D3** PI-14 repair ladder: trigger G-14. First deliverable: rung 1 (re-run stale reads) with scenario DET-FCT-2.
- [ ] **D4** DET-MCP-1 (a capability of the goal path implemented by a tool of the MCP mock): written by stage 2 task S2-6. No longer deferred on a trigger.

## ADR 0026: persistence of Task and Effect (gated block)

[ADR 0026](../../adr/0026-persistence-of-task-and-effect.md) was accepted on 2026-11-25: **no `robotelos_tasks` and no `robotelos_effects` table**. A Task is a step of an admitted plan; an Effect is a capability Operation; reads are projections over the plan and the ledger. Its implementation tasks T1 to T7 are listed there; the ones a coding agent can take are below. Do not create a task or effect table; if a task seems to need one, the ADR's revisit conditions (its decision 6) apply: stop and ask.

- [ ] **A26-T4. Persist the evidence reference**: new migration (`robotelos db migrate new operation_evidence_ref --dir db/migrations`: `ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS evidence_ref text`), new `db/tests/engine-operation-evidence.test.sql`, `ri/engine/provider_outcome.go`, `ri/engine/engine.go` (`recordTx`). Needs: none (if task 2 is in flight, agree the migration order; both are additive).
  - [ ] red (pgTAP) column exists and is nullable; red `TestAnAppliedOutcomeKeepsItsEvidenceReference` (extend the setup of `ri/suites/scenarios/provider_outcome_test.go:126` in a new file `consolidation_evidence_test.go`): the row holds the reference; a legacy provider leaves `NULL`
  - [ ] the column holds a reference, never a payload; telemetry: none; green; gate, headers, review, commit
- [ ] **A26-T1. OWNER GATE A26-OP4: not to be started.** Purge the engine tables with their conversation: new migration (grants and policies for `robotelos_retention` on `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_engine_commands`, `robotelos_engine_plan_revisions`, `robotelos_engine_runs`, `robotelos_goal_events`, `robotelos_goals`, and `robotelos_facts` of scope `goal`), `ri/retention/retention.go` (`purgeOne`, deleting in foreign-key order: Operations, waits, commands, plan revisions, then runs, goal events, goals; facts by `scope_id`), new pgTAP test. Needs: **A26-OP4** (ruled "not now" on 2026-11-25); A26-T4 first when both are taken; ADR 0026 open point 2 (whether a skeleton is kept) answered.
  - [ ] red (pgTAP) `robotelos_retention` deletes every engine row of a purged conversation and no row of another conversation or account
  - [ ] red integration `TestAPurgedConversationLeavesNoEngineRows` (`ri/retention`); telemetry: none; green; gate, headers, review, commit
- [ ] **A26-T6. Remove or re-document the empty packages** `ri/tasks/doc.go`, `ri/effects/doc.go`: with the removals of ADR 0022. Needs: owner confirmation of the deletion.
- [ ] **A26-T2. A task and effect reader** in `ri/inspect` (the state of each step derived with `behavior.Lower` and `behavior.Next`, never recomputed in SQL). Needs: **A26** (a named consumer).
- [ ] **A26-T3. A declared summary of an effect for the application role.** Needs: **A26** (a design note first).
- [ ] **A26-T5. Transition history.** Only on an audit requirement; a design note first.

## Closing

- [ ] **Z1** Update the design (status of each mechanism, the "what is built" table, open questions answered), the roadmap (gate results), and add ledger rows to `ROBOTELOS-AGENT-PROGRESS.md` for what was built and measured (the evidence: tests and commands that were run).
- [ ] **Z2** Final report to the owner: what was built, what was measured (with the A/A spread), which prototypes were adopted or rejected and on which numbers, what is still open.
