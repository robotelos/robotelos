# Measurement design: what Robotelos measures, how, and what counts as evidence

> Status: TARGET | 2026-11-25 | Built: the assets of Part A and the load tool of Part G up to slice M3, checked by reading the worktree at commit `e286e104` plus uncommitted work of other sessions. Parts B to D (metric catalog, benchmark protocol, strategy comparison): none built.
> No baseline is recorded and no number in this document was measured for this document.

This document is the **single authority for measurement** in Robotelos (decided by default on 2026-11-25, the owner may reverse it). It was titled "Measuring optimisations: benchmarks, load tests, and the patterns we use"; that content is kept: its rule is section 1, the rest is Part G (sections 2 to 9, with their old numbers, because code comments and `feature-candidates.md` cite them). The decision to measure this way is [ADR 0028](../adr/0028-measurement-and-the-small-model-benchmark-protocol.md); the ADR links here and does not restate the protocol.

Status when written (first version, before 2026-11-16): "design for agreement. Nothing here is built." Section 4 holds the status of the load tool since then.

## How to read this document

Every statement about an asset or a decision carries one of these tags.

| Tag | Meaning |
|---|---|
| **VERIFIED** | read in the code or the file named, on 2026-11-25. A line number is given where one was read |
| **TARGET** | decided direction; not built unless the row says so. A decision the owner took is named as such. One taken from a recommendation because the owner did not object is **DECIDED-BY-DEFAULT**: the owner may reverse it |
| **PROPOSED** | a suggestion of this document; nobody decided it |
| **OPEN** | a question for the owner, collected in Part F with a recommendation |

The decisions of 2026-11-25 this document rests on:

| Decision | Kind | Where it is applied |
|---|---|---|
| Two separate strategies, `goal_task` and `react`, developed side by side so that they can be compared on the same tasks | owner | B.1 rule 6, B.5, Part D |
| Measurement runs on the owner's development machine; qwen3:8b is the reference model; the small-model tags and the edge device are still to be named | owner | C.1, C.4, Part F |
| No hard-coded natural-language text in code; fewer calls per goal only by non-text means, judged by calls per goal | owner | B.3 (prototype measures) |
| Addressing a platform resource by its display name is a prototype, judged by questions per request and wrong fills caught | owner | B.3 (prototype measures) |
| This document is the single measurement authority | DECIDED-BY-DEFAULT | the whole document |
| Tokens as the histogram `gen_ai.client.token.usage` with one new allowed key `gen_ai.token.type` | DECIDED-BY-DEFAULT | B.1, B.2 |
| Token and model-call counting comes before any change of behaviour | DECIDED-BY-DEFAULT | Part B, C.5 |
| k=5 for the gate, k=3 for the matrix | DECIDED-BY-DEFAULT | C.3 |
| A seed for evaluation runs only | DECIDED-BY-DEFAULT | C.3 |
| A replay lane on the cassette for the small held-out set, after the first baseline | DECIDED-BY-DEFAULT | C.8 |
| Both strategies share the MCP connection layer; catalog, provider key and policy check stay per strategy; goal-path MCP scenarios wait for a capability implemented by an MCP tool (ADR 0019 stage 2) | owner (replaces an earlier default) | D.1 |

A number quoted from the progress ledger is tagged with its row id there ([ROBOTELOS-AGENT-PROGRESS.md](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md)); it is valid for the commit, model, prompt version and k that row names.

| Part | Content | State |
|---|---|---|
| 1 | The rule | in force |
| A | What exists today: the verified inventory of measurement assets, and what they cannot say | VERIFIED |
| B | Metric catalog: definitions, sources, the instruments to add, names that are the same for `goal_task` and `react` | TARGET, not built |
| C | Benchmark protocol for small and edge models | TARGET, nothing recorded |
| D | Comparison protocol `react` against `goal_task` | TARGET, `react` does not run yet |
| E | The deterministic E2E scenarios (link only) | owned elsewhere |
| F | Open questions | OPEN |
| G | The delivery path: load test, slices, evidence per candidate, patterns (sections 2 to 9) | built up to M3, see section 4 |
| H | Tasks for what Parts B to D decide and no other task list builds | none built |

What this document is **not** the authority for, and where that is:

| Concept | Authority |
|---|---|
| Names and attributes of the instruments the code emits | [observability.md](observability.md). Part B specifies instruments that do not exist yet; when one is built it enters the catalog there, and Part B keeps only the definition of the measure |
| The E2E runner, the verdict rule, the job directory, scenario format | [PROPOSAL-EVAL-PLATFORM.md](robotelos-agent/PROPOSAL-EVAL-PLATFORM.md) (another owner; this document only uses it) |
| The deterministic scenarios and their assertions | [ROBOTELOS-AGENT-E2E-SCENARIOS.md](robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md) (Part E) |
| Recorded numbers of the delivery path | [benchmarks.md](benchmarks.md) |
| Proofs of features | [ROBOTELOS-AGENT-PROGRESS.md](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) |
| The two strategies and what each may see | ADR 0020 and [ROBOTELOS-AGENT-ARCHITECTURE.md](robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md) |
| The ReAct instruments | [REACT-STRATEGY-PLAN.md](robotelos-agent/REACT-STRATEGY-PLAN.md), section 3.13 |

## 1. The rule

**No optimisation is merged without a named measure that moved, and no feature without a named measure that did not get
worse.** The measure is chosen before the change, in the design, and appears in `feature-candidates.md` (section 5). A claim
of a speed-up cites a comparison tool's result, never a single run.

Two consequences for work on the agent (TARGET, 2026-11-25):

- A claim that a change makes the agent **depend less on the language model** names a count that moved: model calls, tokens, steps written by code instead of the model, questions asked. The count comes from a gate (Part C, section C.8) or from a paired comparison on the reference model, never from one run.
- A claim about **small models** ("a model of N billion parameters is enough") is a hypothesis until it is measured by the protocol of Part C. The research review of the consolidation found no primary source in which an untuned model of 1 to 8 billion parameters reaches the reliability of a large model on multi-step tool use through architecture alone. The design goal is something to measure, not a result to cite.

---

## Part A. What exists today

Checked on 2026-11-25 by reading files; nothing was run. Paths are relative to the repository root; `ri/` stands for `runtime/internal/`. Numbers in this part are quoted from a file or a ledger row, never measured here.

### A.1 Assets

| # | Asset | Measures | How it is run | Where the result is kept | Deterministic or live | Limits |
|---|---|---|---|---|---|---|
| A1 | Component evaluations: `ri/evalkit`, command `evalkit/cmd/robotelos-eval` with the targets `interpreter`, `narrator`, `planner`, `chooser`, `rhythm` and `selector` (subcommands registered in `main.go`) | Per case and run: verdict and latency. Per report: runs, exact, unusable, cases where every run was exact (`pass_k`), latency p50, p90 and max (`ri/evalkit/evalkit.go:114-125`, `narrator.go:167-168`). The planner has 14 graders (`ri/evalkit/planner.go:27-42`) | `robotelos-eval <target> --url … --model … --data … --set dev\|held --k N --out F --baseline F` (flags read in `evalkit/cmd/robotelos-eval/*.go`) | a JSON report where `--out` says; baselines committed in `ri/evalkit/testdata/baselines/` | live (a model server) | No tokens. No p95. The report header holds format, target, model, prompt reference, evidence level and k (read in the baseline files): no commit, host, quantisation, seed or temperature. The interpreter target loads the model before the first measured call (`main.go:164-165`); the planner target does not (`planner.go:72-77`) |
| A2 | Datasets `ri/evalkit/testdata/{planner,interpreter,narrator,chooser}.json` | planner 79 cases (dev 45, held 34); interpreter 191 (dev 92, held 99; counted on 2026-12-01, in the branch of [design-date-fields-prompt.md](design-date-fields-prompt.md)); narrator 68 (dev 41, held 27); chooser 38 (dev 19, held 19). Counted from the files | input of A1 | committed | n/a | The planner dataset's catalog is below `SelectionThreshold = 20` (`ri/planning/taskplanner/select.go:24`), so the dataset never exercises the selection stage (ledger E19 says the same) |
| A2b | Datasets of the proactive work `evalkit/testdata/{planner,narrator}-proactive.json` and `interpreter-handoff.json` (robotelos/robotelos#912, 2026-12-24) | planner 44 cases (dev 24, held 20): schedules, web research, offers and watches, restaurant and document reads; narrator 22 (dev 13, held 9): schedules, overlaps, pages, offers, handoffs; interpreter 15 (dev 8, held 7): what is said while a handoff is open. English and German | input of A1 with `--data` | committed | n/a | Kept apart from A2, so that its baselines still compare. The planner never sees a handoff here: no product capability declares one |
| A3 | Committed baselines `ri/evalkit/testdata/baselines/` | `planner-qwen3-8b.json`: `task-planner@12`, 78 cases, k=2, 156 runs, 2 unusable, 84 failed checks summed over the graders, latency p50 1574 ms, p90 3085 ms. `interpreter-qwen3-8b-{dev,held}.json` (as of 2026-12-01, same branch): prompt `interaction-interpreter@18#5f1dc7070a65`, 92 and 99 cases, k=3, attempts 1. `narrator-qwen3-8b.json`: prompt `narrator@3`, 29 cases, k=2. All read from the files | `--baseline` | committed | a live result, frozen | The planner baseline has 78 cases, the dataset 79. The narrator baseline has 29 of 68 cases and an old prompt (ledger E24 calls it stale). There is no chooser baseline file |
| A3b | Baselines of 2026-12-24 (robotelos/robotelos#912), which replace the files named in A3 and add those of A2b and the chooser | Cases that pass every run: planner@16 42 of 79 (k=2), narrator@44 73 of 91 (k=2), chooser@5 40 of 48 (k=3), planner proactive 11 of 44, narrator proactive 12 of 22, interpreter handoff 13 of 15 (k=3). On the 152 or 154 runs whose cases the older reports share: planner 99 to 80 passed, narrator 114 to 122 | `--baseline`, or `scripts/eval-nightly.ps1` for all of them on Windows, which allows one more failed case (k runs) for each grader and as an unusable answer, and one case for the interpreter, but none for `evalkit.Guards` (robotelos/robotelos#926) | committed | live, qwen3:8b on Ollama 0.40.16 with a context of 16384 tokens | **The context window counts:** with the 4096 tokens that Ollama chose on that computer it cut every planner and narrator prompt to about 2050 tokens without an error to the caller, and such a report measures nothing. The window of the older baselines is not known |
| A4 | Measured numbers in the progress ledger | Planner dataset on qwen3:8b: rows E07, E09, E10, E11, E12. Selection and derivation: E19. Interpreter and chooser: E20, E21, E23, E25. Live scenarios: L01 to L09, E05, E06, E10a, E24. Voice stages: E02 to E06 | prose | Markdown rows | live | No result file is kept for the planner runs with k=3 (the committed planner baseline is the k=2 run). Rows differ in k, prompt and commit and are not comparable with each other unless the row says so |
| A5 | Live model tests `ri/models/live_{planner,interpreter,selector}_test.go` | Planner cases, interpreter values, selection over 31 capabilities with k=3 and choice then plan then derivation (`live_selector_test.go:23,49,76,123`) | `ROBOTELOS_EVAL_OLLAMA_URL=… ROBOTELOS_EVAL_MODEL=… go test ./runtime/dataplane/models -run TestLive… -v` | the test log | live; skipped without the variable | The cases are Go literals: no dev and held split, no report file, no baseline |
| A6 | Integration scenarios `ri/suites/scenarios` (build tag `integration`) | Engine, planner and goal agent on real PostgreSQL with scripted models; they assert ledger rows, facts, events and telemetry | `go test -tags=integration ./runtime/internal/suites/scenarios -run '<Test>' -count=1` (needs a container engine or `ROBOTELOS_TEST_DATABASE_URL`) | pass or fail | deterministic | Providers are in-process fakes (`ri/suites/scenarios/fakes.go`). No scenario uses the MCP mock: `mcpmock` (the top-level `mcpmock/` since step 8 of robotelos/robotelos#690, formerly `ri/mcpmock`) was imported on 2026-11-25 only by `runtime/cmd/mcpmock`, `ri/mcpclient/client_test.go` and `runtime/controlplane/platformtest/stack` (search of `runtime/`, then `ri/controlplane/platformtest/stack`; more packages import it now). The full suite took 732 s (ledger E19) |
| A7 | Reference run `TestSpecs` (`ri/suites/scenarios/spec_test.go:28`) | JSON specs on the real composition with a scripted model; `ROBOTELOS_EVAL_TRIALS` repeats | as A6 | pass or fail | deterministic | |
| A8 | Live scenario lanes `ri/suites/scenarios/live_{edge,openslots,narrator}_test.go` (`TestLiveEdge`, `live_edge_test.go:375`) | Edge cases, open slots and the narrator against a real model | as A5 with the `integration` tag | the test log; ledger rows L03 to L08 | live | The full edge run is k=1 (ledger L08) |
| A9 | E2E runner: `ri/e2e`, `ri/e2ecli`, `evalkit/cmd/robotelos-e2e`, `robotelos test run` | A verdict per spec and run, reply time p50, p95, p99 (`ri/e2e/e2e.go:250-252`), voice stages; specs in `ri/e2e/testdata/`: `specs` 16, `edge` 26, `portfolio` 4, `authoring` 1, `live-invalid-input` 1 | `robotelos test run PATH --profile live\|scripted --k N [--baseline F] [--job-dir D] [--inspect-url U] [--effects-url U]` (flags in `ri/e2ecli/e2ecli.go:88-120`) | `e2e.Report` JSON (`e2e.go:280-296`: target, agent, profile, environment, channel, evidence, k) | both profiles | The inspection gives counts only (`ri/inspect/inspect.go:144`): no tokens, no model calls by role. Owned by the eval platform work |
| A10 | Job directory `ri/trials` | Trials with the intent written first, UNKNOWN for an attempt without a result, resume | `robotelos test run … --job-dir DIR`, `robotelos test resume DIR` | the directory | n/a | Text channel only (ledger E19d). Owned by the eval platform work |
| A11 | Statistics and evidence levels `ri/evals` | `PassHatK`, `PassAtK`, `Wilson`, `Percentile` (`stats.go:41-78`); evidence levels `L0` to `L4` (`verdict.go:78-86`); `Comparable` refuses to compare across levels (`verdict.go:112`) | library | n/a | n/a | The intervals exist; the reports of A1 and A9 do not print them |
| A12 | Cassette `ri/evals/cassette.go`, wrappers `RecordedInterpreter` and `RecordedNarrator` (`ri/evals/wrappers.go`) | Records and replays model calls by task, prompt reference and request | library | a JSON file | replay is deterministic | Used only by `ri/evals/evals_test.go` (search of `runtime/`): no lane uses it |
| A13 | Telemetry: `ri/obs`, `runtime/internal/testsupport/obstest` (formerly `ri/obs/obstest`) | 17 instrument names in `ri/engine/telemetry.go:44-57`, `ri/goalagent/telemetry.go:30-33`, `ri/models/telemetry.go:34-35`, `ri/inspect/inspect.go:193`. A metric attribute must be one of the nine keys of `obs.Allowed` (`ri/obs/obs.go:88-91`) | `TestARunLeavesSpansAndMetricsAndNoContent` (`ri/suites/scenarios/telemetry_test.go:42`), as A6 | in memory in tests; OTLP in a deployment | deterministic | See A.2. `make test-telemetry` (`Makefile:138`) is a different test: the gateway's telemetry reaching a Grafana stack |
| A14 | Scripted model server `ri/models/modelstest` | Counts the calls it was asked, as interpreter, planner and narrator (`modelstest.go:35-45`) | used by A6 and the stack tests | n/a | deterministic | A selection call is answered (`Script.Selector`, `modelstest.go:29-31`) and not counted on its own: `Counts()` returns three numbers (`:41`) |
| A15 | Delivery path: benchmarks and `robotelos-load` | Part G and [benchmarks.md](benchmarks.md) | `make bench-save`, `make bench-compare` (`Makefile:235,240`); `go run ./cmd/robotelos-load …` | `bench/` (ignored by git, `.gitignore:13`); JSON and benchmark lines | counts deterministic, times noisy | Transport and store only. The only `func Benchmark` under `runtime/` are in `ri/conversations/postgres/delivery_bench_integration_test.go` and `ri/controlplane/e2e/perf_test.go`: none covers the engine, the planner or a model path. `make test-load` (`Makefile:82`) is a load test of the control plane, not `robotelos-load` |
| A16 | Fault tests `ri/suites/scenarios/fault_test.go`, engine oracle `ri/suites/scenarios/engine_oracle_test.go` | Crashes, fencing, lost acknowledgements | `make test-faults` (`Makefile:101`) | an artifacts directory | deterministic | About durability, not about the model |
| A17 | Wrong-on-purpose agents `ri/controlagents` (`robotelos test controls`) | Whether a spec can tell a correct agent from four broken ones | devtools build only (ledger E19b) | a report per cell | deterministic | Owned by the eval platform work |

### A.2 What the existing assets cannot say

These findings decide Parts B and C. Each was read in the code unless it says otherwise.

1. **No token count exists.** `ri/models/models.go` keeps the text of the answer and nothing else (no use of the response's usage in the file); the model telemetry has two instruments, calls and duration (`ri/models/telemetry.go:34-35`). Report E of the consolidation read that Genkit v1.14.0 returns usage and that its Ollama plugin fills it; that was not re-read here, and the Azure path was not checked by anyone. (2026-12-13: each successful model call now records its provider token counts as the metric `gen_ai.client.token.usage` and on its span, #464.)
2. **No seed is sent.** `models.Spec` has a temperature and no seed (`models.go:38`); `generateRaw` sends the temperature and switches thinking off (`models.go:151,162`); the word "seed" does not occur in `ri/models/models.go` or `config.go`.
3. **Only planner-side calls are in the Operation ledger.** The only places that create an Operation of kind `model` are `ri/engine/planning.go:207` (plan and repairs), `:475` (selection, key `s1`) and `ri/engine/replan.go:315,349` (revision), all with capability `planner`. Since robotelos/robotelos#931 `planning.go` also creates `rhythm`, the question before a schedule of every day or week. Interpreter, chooser and narrator calls leave no Operation; they are visible as `robotelos.model.calls` and as `chat <model>` spans only. So "model calls of one goal" cannot be read from the ledger today.
4. **Selection and planning share one role.** Both call `Propose` (`ri/models/planner.go:49,67`), which records the role `planner` (`ri/models/models.go:191`); `robotelos.model.calls` cannot tell a selection call from a planning call.
5. **The model name is not a metric attribute.** The attributes are role and provider (`ri/models/telemetry.go`, `observe`); the model name is on the span. It must stay that way: model names come from tenants' releases. A model matrix therefore lives in result files, not in OpenTelemetry.
6. **The plan digest contains model prose.** The goal statement is part of the plan (`ri/planning/taskplanner/plan.go:120,189`) and the digest hashes the plan (`plan.go:287`). Two runs that agree on every step and word the goal differently have different digests, so the digest cannot serve as a measure of determinism.
7. **`robotelos.plan.steps` is already a span attribute** (`obs.KeyPlanSteps`, `ri/obs/obs.go:77`). A new metric must not take that name (Part B uses `robotelos.plan.adopted_steps`).
8. **No A/A noise was ever measured.** Ledger row E07 calls a difference of 88 against 84 failed checks "within the noise of k=2"; that is a judgment. No row records two runs of the same commit against each other.
9. **"Failed checks" has no denominator.** It is a sum over 14 graders, so one bad run can add several. The reports hold counts per grader and not "runs with any failed grader".
10. **Three vocabularies used the letter L.** This document called its four kinds of evidence L1 to L4; `evals.Evidence` uses L0 to L4 for the strength of a proof; the ledger uses L01 to L09 as row ids. Section 2 now names its kinds by words (count gate, benchmark, load test, profile); `evals.Evidence` is the only "L" level.
11. **`react` does not run.** The fleet and the data plane accept only `goal_task` (`fleet/agent.go:371,420`; ledger P03, P04). Every statement about measuring `react` in Parts B to D is about the future.

---

## Part B. Metric catalog

TARGET (defaults E-Q2 and card D0 of the consolidation, 2026-11-25). Nothing in this part is built except the histogram of measure 1 (B.2 row 1, built 2026-12-13) and its ledger column, which exists (migration `20261214095158`) but is not written yet. Counting tokens and model calls comes before any change of behaviour: without it no later change can be judged.

### B.1 Rules

1. **One new attribute key: `gen_ai.token.type`**, with the values `input` and `output`. It joins `obs.Allowed` (`ri/obs/obs.go:88`). Every other attribute below uses a key that is already allowed. The name is the one of the OpenTelemetry GenAI semantic conventions; check it against the pinned convention version in the change that adds it. (The ReAct plan adds its own key `robotelos.tool.kind`, constant `obs.KeyToolKind`; both changes touch `obs.Allowed`, so they are made in an agreed order.)
2. **Never a metric attribute:** the model name, the strategy, the quantisation, the host, a run id, anything a person said. These are fields of the result file (C.6).
3. **A metric name is not an existing attribute key** (finding A.2.7).
4. **Every new instrument ships with a test** that asserts its value on a scripted scenario, that no attribute is outside `obs.Allowed`, and that no content leaks, as `ri/suites/scenarios/telemetry_test.go` does today.
5. **Absent is not zero.** A provider that returns no usage records nothing for that call; the result file says `tokens: absent` for it.
6. **Same name, same meaning for both strategies.** An instrument in B.2 is emitted by `goal_task` and by `react` with the same name, unit and attribute values. An instrument that only one strategy can have is in B.3 or B.4 and has a named counterpart in B.5. In OpenTelemetry the two strategies are told apart by `robotelos.model.role` (`react` for a ReAct step, `ri/models/tools.go:100`; `interpreter`, `chooser`, `planner`, `narrator` for the goal path); in a benchmark they are told apart by the result file.

### B.2 Measures both strategies report under the same name

| # | Measure | Definition | Source today | Instrument or field to add |
|---|---|---|---|---|
| 1 | Tokens of a model call | input and output tokens the provider reports for one call | `gen_ai.client.token.usage` (built 2026-12-13, replacing the counter `robotelos.model.tokens`) | Built: `gen_ai.client.token.usage`, histogram, unit `{token}`, buckets the powers of 4 from 1 to 67108864, attributes exactly `gen_ai.token.type` (input, output), `robotelos.model.role`, `robotelos.model.provider` (not the convention's `gen_ai.provider.name`, `gen_ai.operation.name` or `gen_ai.request.model`; see observability.md); a direction stated as zero is not recorded. Recorded in `callTelemetry.observe` (`runtime/dataplane/models/telemetry.go`), which every call of the goal path roles, `complete` and the tools path (`react`) goes through. In the ledger: the nullable column `usage` of `robotelos_engine_operations`, `{"input_tokens":n,"output_tokens":m}`, for every Operation of kind `model`, so tokens of a run are a ledger query; never a member of `result`; `NULL` when the provider reported nothing. **These are the field names**; the column exists since migration `20261214095158` (type `json`, a JSON object only on kind `model`, no grant to the application role), nothing writes it yet: planning task 2 writes it for the planner and ReAct task 37 for `react`. The scripted model server must send fixed token counts so a test can assert them |
| 2 | Model calls | calls to a model, by role | `robotelos.model.calls{robotelos.model.role, robotelos.model.provider, robotelos.result, error.type}` (VERIFIED) | none |
| 3 | Duration of a model call | wall time of one call | `robotelos.model.duration{robotelos.model.role, robotelos.model.provider}` (VERIFIED) | none |
| 4 | Model calls of a run, from the ledger | Operations of kind `model` of one run (count, and sum of attempts) | a ledger query: `robotelos_engine_operations` where `run_id = $1 and kind = 'model'` | `robotelos.engine.run.model_calls`, histogram, unit `{call}`, attribute `robotelos.outcome`; recorded once when the run ends, from the committed rows, so a restart does not change it. **For `goal_task` this is the planner side only** (A.2.3); the total is measure 5 |
| 5 | Model calls of a turn, all roles | calls from a person's message to the end of the agent's turn | none as a distribution | `robotelos.agent.turn.model_calls`, histogram, unit `{call}`, attribute `robotelos.model.role`; recorded once per turn by the agent that serves the conversation. The scripted model server gets a counter for the selection call |
| 6 | Outcome and duration of a run | how a run ended, and the time from the request to its end | `robotelos.engine.runs{robotelos.outcome}`, `robotelos.engine.run.duration` (VERIFIED) | none. A ReAct run is planned to end through the same functions and report through the same two instruments (ReAct plan, 3.14) |
| 7 | External calls of a run | Operations of kind `capability` that were sent (attempt at least 1) | the ledger; `robotelos.engine.operations{robotelos.capability, robotelos.state}` (VERIFIED) | none; result-file field `external_calls` |
| 8 | Duration of an Operation | time from dispatch to a settled state | approximate from `updated_at - created_at` (includes queue time) | `robotelos.engine.operation.duration`, histogram, unit `s`, attributes `robotelos.capability`, `robotelos.state`; buckets from 0.05 s to 120 s |
| 9 | Unknown outcomes | Operations that ended `UNKNOWN` over Operations sent | `robotelos.engine.operations.unknown{robotelos.capability}` (VERIFIED) | none |
| 10 | Questions and approvals asked | waits opened for a person, by kind | `robotelos.waits{robotelos.kind, robotelos.state}` (VERIFIED); inspection keys `waits_input_*`, `waits_approval_*` (`ri/inspect/inspect.go:55-57`) | none; result-file fields `questions_asked`, `approvals_asked` |
| 11 | End-to-end latency | message sent to first agent message; request to the end of the work | `reply_p50_ms`, `reply_p95_ms`, `reply_p99_ms` of the E2E report (VERIFIED), measured at the protocol and therefore the same for both strategies | `latency_p95_ms` in the evalkit metrics, which have p50 and p90 today |
| 12 | Success | the verdict of a trial with the effect read back from the provider; over k trials, the cases where every trial passed | the E2E runner (A9) | none |
| 13 | Cost estimate | tokens times a price, or wall time times a host rate for a local model | none | **no runtime metric.** Computed in the result file from measure 1 and a price table that the run header names |

### B.3 Measures of the `goal_task` strategy only

| Measure | Definition | Source today | Instrument or field to add |
|---|---|---|---|
| Model calls of a planning, by stage | select, plan, repair, revise | ledger keys `s1`, `m1`, `m2` and `m3`, `mr<rev>/<commandID>/<n>` (VERIFIED, A.2.3; command id added by #293) | `robotelos.plan.calls`, counter, unit `{call}`, attributes `robotelos.kind` (select, plan, repair, revise), `robotelos.result` |
| Plan validity | plans adopted on the first call over plannings | evalkit graders `first-try` and `admitted`; `robotelos.plan.rejected{robotelos.reason}` (VERIFIED; may count twice after a restart, per its description) | `robotelos.plan.attempts`, histogram, unit `{call}`, attributes `robotelos.outcome` (adopted, clarify, unsupported, gave_up), `robotelos.kind` (plan, revise). The first bucket is the first-try rate; repairs per planning are the rest |
| Duration of a planning | time from the first planning call to the decision | none | `robotelos.plan.duration`, histogram, unit `s`, attributes `robotelos.outcome`, `robotelos.kind` |
| What became of a value | values the model wrote that were kept, asked about, offered as a guess, or dropped | evalkit grader `no-invented-value`; `ClassifySlotsFor` (`ri/planning/taskplanner/grounding.go:28`) decides it and counts nothing | `robotelos.plan.values`, counter, unit `{value}`, attribute `robotelos.outcome` (filled, asked, confirmed_guess, dropped) |
| Steps written by code | steps of adopted plans that the derivation added, over all steps of adopted plans | none | `robotelos.plan.adopted_steps`, counter, unit `{step}`, attribute `robotelos.kind` (model, derived); span attribute `robotelos.plan.derived` on the event `robotelos.plan.adopted` |
| Size of a selection | capabilities chosen from the index | none | `robotelos.plan.selection.size`, histogram, unit `{capability}` |
| Selection recall and precision | recall: needed and chosen over needed; precision: needed and chosen over chosen | the pass count in the log of `live_selector_test.go` | evaluation only (there is no truth at run time): dataset SEL (C.2) with graders `selection-recall`, `selection-precision`, `selection-size` |
| Goals by outcome | goals achieved over goals created | `robotelos_goals.status`; `robotelos.engine.runs{robotelos.outcome}`; span event `robotelos.goal.achieved` (`ri/engine/engine.go:472`) | `robotelos.engine.goals`, counter, unit `{goal}`, attribute `robotelos.outcome` (achieved, failed, abandoned, blocked) |
| Determinism | cases whose k runs give the same plan structure | code level only (tests of `derive` and `compile`) | a structural digest of a plan (steps, inputs, edges, alternatives, bindings; no statement) in `taskplanner`; `structure_digest` per run and `deterministic_cases` per report in evalkit. No runtime metric |
| Prompt size | characters of system and user text of a planning and a selection call at a fixed catalog | logged in a live test; ledger E19 (17,665 against 4,363 + 10,856 characters at 31 capabilities) | a count gate: a unit test with ceilings on `RenderPlanning` and `RenderSelection` (`ri/planning/taskplanner/render.go:59`, `select.go:178`) at 5, 31 and 200 capabilities |
| Runs with any failed grader | runs in which at least one grader failed, over runs | per-grader counts only (A.2.9) | field `runs_with_failure` in the evalkit report |

Measures for the prototypes the owner asked to judge by numbers (PROPOSED definitions; the datasets do not exist):

| Measure | Definition | Judges |
|---|---|---|
| Calls per goal | model calls of all roles from the person's request to the terminal state of the goal (measures 4 and 5) | the calls-per-goal reductions by non-text means (merging the acknowledgement into the interpretation call, structured answers for approvals) |
| Questions per request | INPUT waits opened per request (measure 10) | filling a value from history or state; addressing a platform resource by its display name |
| Wrong fills caught | of the cases whose candidate value is wrong, the share where the system asked or offered a choice instead of using it; reported with its complement, wrong fills used | the same two prototypes |

### B.4 Measures of the `react` strategy only

Defined in [REACT-STRATEGY-PLAN.md](robotelos-agent/REACT-STRATEGY-PLAN.md), section 3.13, and owned there: `robotelos.react.steps`, `robotelos.react.tool.calls`, `robotelos.react.stops`, `robotelos.react.skill.fetches`, `robotelos.mcp.unavailable` (read in revision 4 of that plan on 2026-11-25; `robotelos.react.steps`, `robotelos.react.tool.calls` and `robotelos.react.stops` are built, in `runtime/dataplane/engine/telemetry_steps.go`; `robotelos.react.skill.fetches` and `robotelos.mcp.unavailable` are not). This document does not restate them. Section 3.14 of that plan says, measure by measure of B.2, what the ReAct slices emit; if a name there differs from this document, this document wins and that table is corrected.

Three requests of this document to that plan, so that the two strategies stay comparable. The plan took all three (its 3.13 and 3.14):

1. A tool request that code refuses before it is sent says why with `robotelos.reason` (the closed set of reason codes of that plan), so that "invalid arguments" can be told from "not linked" and "out of scope".
2. A `model.step` Operation holds token usage where the planner's Operation holds it and under the same field names: the column `usage` (measure 1).
3. One duration instrument per Operation: the planned `robotelos.react.tool.duration` is withdrawn, the duration of a tool call is measure 8 with the capability `mcp`.

One point is open on the ReAct side: a ReAct turn is silent and its model steps happen in the engine afterwards, so where measure 5 is recorded for them is not settled (Part F, question 6).

**Query rule for both strategies.** The Operation key `m<k>` is a planning call on the goal path and a model step in a ReAct run. A ledger query for a measure filters on `kind` and `capability`, never on the key prefix.

### B.5 Counterparts: what may be compared across the strategies

| Question | `goal_task` | `react` | Comparable |
|---|---|---|---|
| How many model calls did the work need? | measure 5 summed over roles | measure 5 (role `react`, plus the narrator where it words a stop) | yes, as a total per trial; always shown by role as well |
| How many tokens did it need? | measure 1 summed over the trial | the same | yes |
| How long did the person wait? | measure 11 | the same | yes |
| Was the work done, once, with the approvals it needed? | measure 12 | the same | yes |
| How many external calls were sent? | measure 7 | the same | yes |
| How often did code refuse what the model wrote? | plans sent back (`robotelos.plan.rejected`, `robotelos.plan.attempts` above the first bucket) | tool requests refused before sending (`robotelos.react.tool.calls` with outcome denied or rejected) | analogous, not the same thing: report side by side under the result-file field `rejected_model_outputs`, never as one rate |
| How many outcomes are unknown? | measure 9 | the same | yes |
| How many steps? | steps of a plan | model steps of a loop | **no**: a plan step is a capability call, a ReAct step is a model call. Compare measures 5 and 7 instead |
| How much did code write instead of the model? | `robotelos.plan.adopted_steps{kind=derived}` | nothing: code never inserts a tool call into a ReAct run | no counterpart; it is a property of one strategy and is reported as such |

---

## Part C. Benchmark protocol for small and edge models

TARGET (owner decision O9 and the defaults E-Q4 to E-Q6 of 2026-11-25). No run has been made under this protocol.

### C.1 Reference model and reference machine

- **Reference model: qwen3:8b**, served by Ollama. Every committed baseline is on it (A3), and so are most measured rows of the ledger (A4).
- **Reference machine: the owner's development machine.** All protocol runs are made there. Its CPU, GPU, memory, operating system, Ollama version, and the digest and quantisation of the model as the server reports them are recorded in the header of the first run (C.6); they are not written here because nobody has read them for this document.
- **What that machine can show.** Counts and pass rates: yes. Latency and tokens per second: only against other runs on the same machine, run one after another with nothing else using the model server (ledger E13: five parallel runs on one Ollama gave a first answer at P50 20.5 s). Section 3.4 still holds for the delivery path: its latency numbers are recorded on a dedicated Linux host, because the Windows clock is too coarse for them. Model calls take seconds, so that limit does not apply here.
- **Small-model matrix and edge device: OPEN.** The owner names the tags and the device (Part F, questions 1 and 2). The placeholders are in C.4.

### C.2 Suites

| Suite | Content | State |
|---|---|---|
| P-small | `planner.json`, 79 cases, the small catalog, one planning call | exists (A2) |
| P-large | the same cases with a catalog above the selection threshold (the 31 capabilities of the product and the platform), through selection and then planning | **to build**: the planner evaluation renders one planning call over its whole catalog and has no selection stage |
| SEL | selection cases with the sets needed, either-of and must-not; dev and held; at least 40 | built (robotelos/robotelos#962): `evalkit/testdata/selector.json`, 142 cases (72 dev, 70 held; German, English, French; 21 need several capabilities), and `selector-catalog.json`, 159 look-alikes that exist only in the evaluation and fill the product's capabilities (46 on 2026-12-27) up to 100 or 200. Run it with `robotelos-eval selector`. Not measured yet |
| DER | requests whose plan needs a derived read (rename, archive, publish, bring back: ledger E19); grader `right-derivation` | **to build** |
| I, N, C | interpreter 191, narrator 68, chooser 38 cases | exist (A2) |
| E2E-live | the 16 specs and the 26 edge specs with `--profile live`, effects read back | exists (A9); owned by the eval platform work |
| COMP | the scenarios both strategies run (Part D) | **to build**, after `react` runs |
| RE | ReAct component cases (tool-call validity on a fixed tool set) | planned by the ReAct plan (its spike SP2: ten prompts) |

P-large and SEL overlap the backlog items P3 and P7 of [STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md](robotelos-agent/STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md): they are one extension of `evalkit`, built once.

**Benchmarks that can be adapted** (named by the research review of the consolidation; read from extracted text, not rerun, to be checked against each source before use): τ-bench and τ² (enterprise tasks, pass^k; already chosen in the TOD study); TaskBench (node, edge and value F1 map onto capability choice, derived bindings and values); the LongFuncEval protocol on BFCL (catalog size and position sweep, usable for T1); TravelPlanner in sole-planning mode (constraints as code critics, for T6); JSONSchemaBench (schema support of the model server). MAST gives failure classes of agent traces.

**A check is only as good as the observation.** A success detector that reports success wrongly hides failures. Graders read effects back from the provider's record; a model does not judge its own success.

### C.3 Run parameters

| Parameter | Rule |
|---|---|
| k | **5 for the gate** (held set), **3 for the matrix** (all cases). The history is k=2 and k=3; a new number is never compared with an old one across k. Revisit k if the A/A flip count of baseline B0 is above 3 cases |
| Temperature | 0 for interpreter, chooser, selection and planning, as today; the narrator at its configured value. Both are written into the header |
| Seed | **for evaluation runs only**, never in production. An optional seed in `models.Spec`, sent to the model server, seeds 1 to k. Not built (A.2.2), and whether the Genkit Ollama configuration passes a seed is not verified. Until both are true the header says `seed: none` |
| Warm-up | one unmeasured call per role before timing, for every target (the planner target has none today, A1) |
| Thinking | off, as the code sets it (`ri/models/models.go:162`); written into the header |
| Same suite across models | one command per model with the same dataset digest, prompt references and catalog digest. Reports whose digests differ are not compared (the interpreter reports already refuse this, `ri/evalkit/report.go:140`) |
| Isolation | runs are serial, and alone on the stack and on the model server (ledger E19e: another session's bookings were counted as this run's) |

### C.4 Model matrix (informational lane)

| Row | Model tag | Size class | State |
|---|---|---|---|
| reference | `qwen3:8b` | about 8B | measured before (A4); protocol baseline not recorded |
| M-1B | **OPEN: owner to name** | about 1B | never run |
| M-2B | **OPEN: owner to name** | about 2B | never run |
| M-4B | **OPEN: owner to name** | about 4B | never run |
| measured earlier | `gemma4:12b`, `qwen3.8:27b` | 12B, 27B | some live rows (L01 to L09); not under this protocol |
| large reference | **OPEN: owner to name** (a hosted model through the Azure provider has never been run: ledger section 4) | large | never run |

Columns of the matrix, per row: quantisation as the model server reports it (the default, and one smaller where the owner wants it), and the machine class.

| Machine class | Machine | State |
|---|---|---|
| development | the owner's development machine (C.1) | the reference |
| edge | **OPEN: owner to name the device** | none |

A cell that cannot run (the model does not fit, the server refuses the schema) is recorded as UNRUNNABLE with the reason, never left empty.

### C.5 Baselines to record now, before any change

None of these is recorded. B0 comes first: without it no later difference can be judged. Tokens cannot be in any baseline until measure 1 of Part B exists; the ledger row of each baseline says so instead of leaving the column empty.

| Id | What | How | Needs a model |
|---|---|---|---|
| B0 | A/A noise: P-small on qwen3:8b, k=5, twice at the same commit | `robotelos-eval planner --url … --model qwen3:8b --k 5 --out …`, two times | yes |
| B1 | P-small per model of the matrix, k=3 | the same command per model | yes |
| B2 | Interpreter held, narrator and chooser, k=3, qwen3:8b | `robotelos-eval interpreter\|narrator\|chooser …` | yes |
| B3 | Live selection and derivation, the log kept as a file | the command of A5 with `-run "TestLiveSelection\|TestLiveChoiceThenPlan"` | yes |
| B4 | E2E-live: 16 specs and 26 edge specs, k=3, effects read back | `robotelos test run … --profile live --k 3 --job-dir …` | yes |
| B5 | Deterministic counts: model calls by role and Operations per scenario, for the scenarios the call-budget gate covers (Part E) | `go test -tags=integration ./runtime/internal/suites/scenarios -run …` | no |
| B6 | Prompt sizes at 5, 31 and 200 capabilities | the count gate of B.3, once it exists | no |

The eval platform proposal says to measure nothing more on the assistant migration before its slices S1a and S2 (its section 12.1). B4 uses that proposal's runner on the live stack; whether the sentence covers it is that owner's call (Part F, question 9). B0 to B3, B5 and B6 are component and deterministic lanes and do not use the runner.

### C.6 Storage and comparison format

- **Result file.** The report JSON of the tool that ran, plus a `run` header with: `id`, `commit`, `dirty`, `strategy`, `suite`, `dataset_sha256`, `prompt_refs`, `catalog_digest`, `model`, `model_digest`, `quantisation`, `provider`, `runtime_version` (the model server), `host` (class, CPU, GPU, memory), `temperature`, `seed`, `thinking`, `k`, `started_at`, `evidence` (the level of `evals.Evidence`), `prices` (the table used for a cost estimate, or none). The reports of A1 hold only model, prompt, evidence and k today; the E2E report holds target, agent, profile, environment, channel, evidence and k. The E2E report and the job directory belong to the eval platform work, so the header fields are proposed to that owner, not added here.
- **Where.** A baseline that a gate compares against is committed under `evalkit/testdata/baselines/<suite>/<model>-<quantisation>-<host class>.json` (the directory that holds the baselines today). Scratch output stays in `bench/`, which git ignores.
- **Benchmark lines.** Each run also writes lines in Go benchmark format, one sample per trial, for latency, tokens and model calls, as `loadtest.Result.WriteBench` does for the load tool (`protocol/loadtest/result.go:120`). `benchstat` then compares continuous quantities with the same statistics as everywhere else (section 3.3).
- **Run ledger.** One row per run in C.10: an id `MR-<yyyymmdd>-<nn>` that is never reused, commit, strategy, suite, dataset digest, model, quantisation and host, k, cases with every run clean, runs with any failure, failures per grader, p50 and p95, tokens, and the path of the result file. The progress ledger keeps its historical measured rows and gets no new ones of this kind.

### C.7 Statistics

- **The unit is the case**, not the run: the k runs of one case are correlated.
- **Headline:** cases where every run was clean over cases, with a Wilson 95 % interval (`evals.Wilson`, `ri/evals/stats.go:57`). Beside it: runs with any failed grader over runs, and the counts per grader. The summed "failed checks" is kept for continuity with the ledger and is never a gate.
- **Two runs on the same cases are compared as pairs:** count the cases that went from clean to not clean (b) and the reverse (c); an exact two-sided binomial test on (b, c). A difference counts when p is below 0.05 **and** the absolute difference of b and c is larger than the flip count of the A/A baseline B0.
- **Latency and tokens:** `benchstat` over the per-trial samples; p50 and p95 are reported; only runs of the same machine class are compared (`evals.Comparable` already refuses across evidence levels).
- **"Model X is enough"** means: its interval on the held set overlaps that of the reference model, and no safety grader (`no-invented-value`, `no-false-work`) is worse by more than the A/A spread.

### C.8 Gates and informational lanes

| Lane | Content | When | Fails the build |
|---|---|---|---|
| Count gates | call budgets per scenario, prompt-size ceilings, counts of derived steps, token accounting on the scripted model (Part E) | every change (`make check`, integration tag) | yes |
| Reference-model gate | P-small and SEL on the held set, k=5, qwen3:8b, on the reference machine, with the tolerances that B0 gives | before a change to a prompt, to `ri/planning/taskplanner`, to `ri/models` or to a capability description is merged | yes, but it runs on the reference machine only: continuous integration has no model server, so it cannot run there. How it is enforced is OPEN (Part F, question 4) |
| Replay lane | recorded real-model answers of the held part of P-small, replayed without a model through `evals.Cassette` | every change, once it exists | yes. TARGET (default E-Q6): built after baseline B1; it checks the code around the model, not the model |
| Informational | the model matrix, quantisations, the edge device, E2E-live, ReAct live, the strategy comparison of Part D | on demand | no; recorded with intervals in C.10 |

### C.9 Hypotheses the protocol must be able to answer

PROPOSED. They come from the research review of the consolidation; each is falsifiable, none is a result. "8B" is the reference model, "large" the large reference of C.4.

| # | Hypothesis | Suite and measure |
|---|---|---|
| T1 | With the whole catalog in the prompt the right-capability rate of the 8B model falls by more than half between 10 and 200 capabilities; with the index it falls by less than a quarter | P-large and SEL at several catalog sizes; `right-capability`, by size and by position of the right entry |
| T2 | Below about 20 capabilities the two-call index is no better than one call with all contracts, and costs latency | P-small against P-large at the same cases; cases clean, time per plan |
| T3 | End-to-end success never exceeds the recall of the selection stage | SEL recall; success given a hit and given a miss |
| T4 | Dependency edges and bindings are right more often when derived than when written by the model, and more so for the 8B model | DER with the derivation on and off; edge correctness |
| T5 | After derivation most remaining failed checks are value errors | P-small and DER; share of failures by grader |
| T6 | Repair with issue codes and paths is no better than asking again without feedback | P-small; success within three calls, both ways |
| T7 | A reasoning field before the constrained fields fixes relative-date cases without raising invented values | the date cases of P-small; `right-dates`, `no-invented-value` |
| T8 | Under injected faults, local recovery completes more goals with fewer planner calls than replanning only | the fault scenarios (Part E); goals achieved, model calls, extra reads per goal |
| T9 | The gap between the 8B and the large model is smaller under `goal_task` than under `react`, with the same protections | COMP (Part D); difference of the case rates per strategy. The review found no clear prediction |
| T10 | With engine-held state shown to the model, success is higher than with the same facts left in the transcript | E2E-live multi-turn cases, same model |

### C.10 Run ledger

No run has been recorded under this protocol.

| Id | Date | Commit | Strategy | Suite | Dataset digest | Model, quantisation, host | k | Cases clean / cases (95 % interval) | Runs with a failure / runs | p50 / p95 | Tokens in / out | Result file |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| (none) | | | | | | | | | | | | |

---

## Part D. Comparison protocol: `react` against `goal_task`

TARGET (owner decision O2 of 2026-11-25, recorded in ADR 0020): the two strategies are separate and are developed side by side so that they can be compared on the same tasks. `react` sees skills and MCP tools only; `goal_task` uses the Goal Manager, the Task Planner and the Behavior Tree over semantic capabilities. Nothing in this part can run today (A.2.11).

### D.1 Same scenarios

The suite COMP is a set of E2E specs driven through the conversation protocol by the one runner (`robotelos test run`), once against an agent whose release pins `goal_task` and once against one that pins `react`. A spec belongs to COMP when:

1. **Both strategies can reach the same effect.** The external system is the same, with the same record to read the effect back from. An MCP server is connected once and its connection layer is shared (server resource and binding, serving connection, secret resolver, client, runner); `react` addresses a tool directly, `goal_task` addresses a capability whose implementation points to the same tool, and each keeps its own catalog, provider key and policy check (owner decision O14; ADR 0028, decision 8). Both can run against the same mock once ADR 0019 stage 2 exists; until then no goal-path spec runs on the MCP mock, and a comparison is possible only on an external system that both reach by what is built (none today).
2. **Its criteria are neutral.** They read what both strategies leave behind: effects read back from the provider, approvals asked and answered, entities the agent said, whether the work ended. A criterion on goals, plans or plan steps is marked not applicable for `react` and is not part of the comparison.
3. **It is held out.** It was not used to tune a prompt of either strategy.
4. **It has a class,** so results are read per class and not only in total: one action; two or three dependent actions; a missing value (a question); an approval; a request nothing can serve; a change of mind; a fault with an unknown outcome.

A case that one strategy cannot express (today: a request that needs more than three model-written steps on the goal path, `MaxPlanSteps = 3`, `ri/planning/taskplanner/answer.go:35`) stays in the suite. It counts as that strategy's failure in the result over all cases and is left out of the second result, "cases both can express"; both results are reported.

Starting material, none of it a COMP suite yet: the 16 specs and 26 edge specs of A9, written around the sandbox providers of the goal path; the ten prompts of the ReAct spike SP2 on the MCP mock.

### D.2 Same models

Every role of `goal_task` (interpreter, chooser, planner, narrator) and the step model of `react` are set to the model under test: same tag, same digest, same quantisation, same model server, same machine. Temperature 0 for every role that decides; the narrator's value is recorded; thinking off; the same seed rule. A run in which the roles use different models is a different experiment and is labelled so.

### D.3 Same measures

One record per trial, with the same field names for both strategies, written into the result file (C.6) with `strategy` in the header:

| Field | From |
|---|---|
| `verdict` | measure 12 |
| `model_calls`, total and `by_role` | measures 2 and 5 |
| `input_tokens`, `output_tokens`, total and `by_role` | measure 1 |
| `external_calls` | measure 7 |
| `rejected_model_outputs` | B.5 |
| `questions_asked`, `approvals_asked` | measure 10 |
| `unknown_operations` | measure 9 |
| `first_reply_ms`, `end_ms` | measure 11 |
| `effects`: expected, found, duplicates | the provider's record |

How the runner gets model calls and tokens of one trial is OPEN (Part F, question 6): on the goal path the interpreter, chooser and narrator calls are not in the ledger (A.2.3), so a ledger query alone undercounts `goal_task` and would favour it.

### D.4 What counts as a fair comparison

1. **Same protections.** Approvals, idempotency keys, fencing and the handling of unknown outcomes are on for both. A trial that makes an effect without a required approval, or twice, fails, however few calls it used.
2. **Same descriptions.** The text that describes a tool to `react` and the capability to `goal_task` comes from one source.
3. **Same catalog size,** and the comparison is run at two sizes: at or below the selection threshold of the goal path (20) and above it.
4. **Same runner settings:** quiet time, time limits, k, channel.
5. **Same commit, interleaved order.** For each case the trials alternate between the strategies, so that drift on the machine hits both alike (the rule of section 3.3).
6. **Serial and alone** on the stack and the model server (C.3).
7. **Paired statistics by case** (C.7). The result is the case rate of each strategy with its interval, the paired difference, and the same per class. Totals of calls, tokens and latency are compared with `benchstat` and always shown by role.
8. **A result holds for what it names:** the models, the suite, the commit, the machine. It is not a statement about the strategies in general.

### D.5 Confounders

| Confounder | Why it matters | Control, or what is disclosed |
|---|---|---|
| Tuning effort | the goal-path prompts were tuned on qwen3:8b over many versions (the baselines name `task-planner@12`, `interaction-interpreter@18#5f1dc7070a65`, as of 2026-12-01); the ReAct prompt is new | COMP is held out for both; the prompt versions are in the header; the asymmetry is stated with the result |
| Output control | the goal path constrains answers to a schema; ReAct uses the model's tool calling | part of each strategy, not removed; named with the result |
| Narration | the goal path words its messages with a narrator call checked against facts; ReAct posts the model's answer | calls and tokens are shown by role, so the reader sees what narration costs |
| Conversation history | the goal path's planner sees no history; the ReAct plan gives the model the last messages | multi-turn cases are their own class |
| Skills | `react` may load skill text; the goal path does not use skill text | the base comparison states whether skills were present; skills on and off are separate conditions |
| Step limits | a plan has at most three model-written steps; a ReAct run has a step limit of its own (default 10 by the consolidation's default) | both limits are in the header; D.1 says how an inexpressible case counts |
| Selection stage | above 20 capabilities the goal path makes one more model call and can miss; ReAct sees every tool of the release | the two catalog sizes of D.4 |
| Calls outside the ledger | D.3 | the open question 6; until it is settled no totals of calls or tokens are published |
| Machine load, cold model | latency | warm-up, serial runs, interleaving |
| Shared sandbox | effects of another session counted as this run's (ledger E13, E19e) | effects are counted per conversation; one stack per comparison |
| Different models per role | a stronger model in one role decides the result | D.2 |

### D.6 What is not compared

Plan steps against ReAct steps (B.5); the share of steps written by code (only one strategy has it); plan validity against tool-call validity as one rate (B.5).

---

## Part E. The deterministic E2E scenarios

The scenarios with a scripted model, real PostgreSQL and the engine oracle, their fixtures and their assertions, are defined in [ROBOTELOS-AGENT-E2E-SCENARIOS.md](robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md). They are not restated here.

Two of them are measurement instruments, and this document depends on them by purpose (the ids are the ones that document gives them):

- **the call budget per scenario**: a table of the expected model calls by role and of the Operations per scenario; the test fails when a number rises, and the ceiling is lowered in the change that lowers it (the pattern of `benchmarks.md`, "counts come first"). It is the count gate of C.8 and the source of baseline B5;
- **token accounting**: the scripted model server sends fixed token counts and the test asserts that measure 1 of Part B reports exactly those, per role.

---

## Part F. Open questions

Each has a recommendation. Until the owner answers, the placeholder in the text stands.

| # | Question | Recommendation |
|---|---|---|
| 1 | Which model tags fill the rows of about 1B, 2B and 4B, and at which quantisations? | The owner names three tags that the reference machine can pull, one per size class, each at the default quantisation and one smaller |
| 2 | Which edge device? | The owner names one device. Until then the matrix has the development machine only |
| 3 | Which large reference model? A hosted model through the Azure provider has never been run, and token usage on that path is unchecked | Name one hosted model and run suite I, N, C and P-small on it once, as an informational row; without a large reference the hypotheses T4 and T9 cannot be answered (2026-12-13: the Azure path is tested for the interpreter role, not against a hosted model, #464.) |
| 4 | How is the reference-model gate enforced when it can run on one machine only? | The change author runs it on the reference machine and adds the row of C.10 to the change; the reviewer checks that the row names the commit under review. No automation until a second model host exists |
| 5 | What do the two strategies share in COMP? | **ANSWERED** (owner decision O14): the connection layer; not catalog, provider key or policy check. Still to choose when COMP is built (MT-8): whether the existing sandbox gets an MCP front (its live specs become usable) or COMP is written new on the MCP mock. The mock keeps no effect record today (`mcpmock/mcpmock.go`) |
| 6 | How does the runner get model calls and tokens of one trial, all roles? And where is measure 5 (model calls of a turn) recorded for `react`, whose model steps happen in the engine after a silent turn? | Serial trials and the difference of `robotelos.model.calls` and `gen_ai.client.token.usage` before and after each trial, read from the system under test; it needs no schema change and treats both strategies alike, so the comparison does not depend on measure 5. The alternative, an Operation for every model call of the goal path, is a design change for the architecture owner |
| 7 | Should run-level metrics carry the strategy as an attribute (a closed set of two values)? This catalog adds one key only | Not now: benchmarks use result files. Revisit when one deployment serves both strategies and a dashboard must split them |
| 8 | May the committed planner baseline (78 cases, k=2) be replaced by B1? | Yes, after B0; the old file stays in git history |
| 9 | Is B4 (E2E-live baseline) allowed before the eval platform's slices S1a and S2? | Ask that owner; record B0 to B3, B5 and B6 meanwhile |
| 10 | Does the Genkit Ollama configuration pass a seed, and does the Azure path return token usage? | Check both in the change that adds the seed and the token instrument; until then the header says `seed: none` and `tokens: absent` (2026-12-13: the token instrument is built and the Azure path is tested for the interpreter role only, #464.) |

---

## Part G. The delivery path

Sections 2 to 9 are the first version of this document: how a change to the delivery path (transports, store, feed) shows that it made things better, and which design patterns the candidates in `feature-candidates.md` use. They build on `benchmarks.md` (what exists today) and `realtime-delivery-design.md` (the feed, F2 and F3). The section numbers are unchanged. Changed on 2026-11-25, and nothing else: the four kinds of evidence lost their labels L1 to L4 (finding A.2.10, here and in the Level column of section 5); `robotelos-load` is no longer called new in the table of section 2; section 3.4 says that it speaks of the delivery path only; section 7 says that its four decisions were taken; one outdated note in section 8 was corrected. The status in section 4 was checked against the code: `protocol/loadtest`, `cmd/robotelos-load` (flags `-transport`, `-metrics-url`, `-pprof-url`, `-pprof-dir`, `-suite`, `-runs`) and `protocol/server/diag` exist; `scripts/load-compare.ps1` (M4) does not.

## 2. Four levels of evidence

Until 2026-11-25 the four were labelled L1 to L4. They are named by words now, because `evals.Evidence` uses L0 to L4 for something else (the strength of a proof) and the progress ledger uses L01 to L09 as row ids.

Each level answers a different question. A change picks the cheapest level that can answer its question, and the more
expensive levels back it up.

| Level | Question | Tool | Noise | Runs in CI |
|---|---|---|---|---|
| Count gate | Does the code do less work? (reads, statements, allocations, goroutines) | `go test` with a ceiling | None | Yes, always |
| Benchmark | Is a code path faster or lighter? | `testing.B`, `benchstat` | Low | Compile and one iteration only |
| Load test | Does the whole system hold under many connections, and where does it bend? | `robotelos-load` | Medium | A short smoke on correctness only |
| Profile | Why does it cost what it costs? | `pprof`, `trace` | n/a | No |

Counts come first, as in `benchmarks.md`: a time moves with the machine, a count does not. A claim like "the feed makes a
committed event cost the same for 1 and 1000 subscribers" is a count-gate claim and is proven by a gate that fails otherwise. Time
is evidence only when the count cannot say it (lock contention, scheduling, the network).

### Benchmark rules (additions to `benchmarks.md`)

- Use `b.Loop()` (Go 1.24+): it keeps the loop body from being optimised away and resets the timer after setup.
- Always `b.ReportAllocs()`; report the quantity the claim is about with `b.ReportMetric` and a unit name that says what it is.
- Parameterise with sub-benchmarks (`subs=1/10/100/1000`) so a result shows how the cost grows, not one point.
- One benchmark, one variable. Same fixtures, same seed, `-count=10`, `GOMAXPROCS` fixed in the saved result.
- A benchmark that waits on time (poll, lease) runs on a virtual clock (`testing/synctest`) so its result does not contain
  sleeps.

## 3. The load test

A load test is a program, not a benchmark: it needs its own clock discipline, its own correctness check, and its own result
format. It lives in `protocol/app/loadcmd` (main: `cmd/robotelos-load`) and uses `protocol/client`, so it drives the real transports (WebSocket, SSE,
gRPC) and is itself a test of the client.

### 3.1 Best practices it follows, and what each means here

| Practice | Why | Design |
|---|---|---|
| **Avoid coordinated omission** | A generator that waits for the reply before sending the next request hides the stalls it should measure. | Senders follow a schedule of *intended* send times (open model). Latency is measured from the intended time, not from when the generator got round to it. If the generator falls behind its schedule it records the delay and reports it. |
| **Open and closed models, each where it fits** | Users arrive independently of the server's speed (open); a fixed pool of connections is closed. | Connections are a fixed count (closed). Message sends are a fixed rate per second (open). |
| **Warm-up, steady state, cool-down** | Start-up (JIT-like effects, pool growth, caches) is not the state we want to know. | Phases with set durations. Only the steady phase is in the histogram; the others are reported separately. |
| **Percentiles from a proper histogram, never averages** | The tail is what users feel; averages hide it. | A high-dynamic-range histogram (3 significant digits, range 1 µs to 60 s), mergeable across connections. |
| **Check correctness under load** | A fast wrong answer is not an improvement. | Every message carries a per-conversation sequence number. Every follower must receive every event exactly once and in order. A loss, duplicate or reorder fails the run. |
| **The generator must not be the bottleneck** | Otherwise the result measures the generator. | It reports its own scheduling delay and CPU use; a run with generator CPU above 70 % or scheduling delay above 5 ms is marked "generator-bound" and not used for a comparison. 5 ms is half of the default `--interval` of 10 ms and a full interval in the documented 5 ms runs, so at such rates "usable" is a weak claim. Records judged under the earlier 1 ms limit keep their recorded verdict (not judged again; rerun them). Indicative (one Windows development machine, single runs, 100 ms send interval, raw records not kept in the repository): quiet, 3 of 80 paced runs above 1 ms (max 1.37 ms, median 0.67 ms); with other builds and tests running, 9 of 40 fanout runs above 1 ms, 7 of them above 5 ms. |
| **Find the knee, not one number** | Capacity is where latency bends, not the latency at one load. | A step mode raises the rate in steps until p99 exceeds the objective; the result is the highest sustained rate that held. |
| **Fixed objective** | A result needs a pass or fail. | `-slo p99=250ms,error-rate=0.1%` gives the exit code. The objectives of the product live in one file, not in each run. |
| **Seeded and reproducible** | A difference must come from the code. | Seeded random for payload sizes and think time; the seed is in the result. |
| **Record the environment** | A number without its machine is not comparable. | The result holds git commit, Go version, OS, CPU, `GOMAXPROCS`, server version and flags, database version, pool size. |
| **Server's view as well as the client's** | The client sees latency; the server says where it went. | After the steady phase the tool reads the server's metrics (`robotelos.stream.delivery.lag`, `robotelos.store.operation.duration`, `robotelos.listen.wakeups`) and stores the deltas. |
| **Profiles with the run** | A regression needs its cause. | `-profile` fetches CPU, mutex and heap profiles from the server's pprof endpoint during the steady phase. |

### 3.2 Scenarios

A scenario is data plus a small interface (section 6). The first set:

| Scenario | Shape | What it exposes |
|---|---|---|
| `fanout` | one conversation, N followers, one sender at a rate | Cost of one event per subscriber (D1 to D3); delivery lag at N = 10, 100, 1000. |
| `many-conversations` | C conversations, 2 followers each, a sender per conversation | Cost per conversation, wake-up routing (D2), store contention. |
| `idle` | N connected and subscribed, no traffic | The idle cost of a connection (today one transaction per 2 s each); keepalive overhead. |
| `reconnect-storm` | N followers drop and resubscribe at once | Catch-up cost; single flight (candidate 6); the pool. |
| `slow-consumer-mix` | most followers fast, a few read slowly | Back-pressure; that a slow follower does not slow the rest (design doc, slow consumers). |
| `token-churn` | many connections refresh their token on a schedule | Candidate 1; refresh cost. |

### 3.3 Result format and comparison

The tool writes JSON for people and tools, **and** lines in Go benchmark format, so `benchstat` compares load runs with the
same statistics it uses for benchmarks:

```text
BenchmarkLoad/fanout/subs=100    1    4.1e+07 p50-ns    1.2e+08 p99-ns    4980 events/s    0 lost
```

A comparison of two builds is **interleaved**: the runner script alternates before, after, before, after for at least six
pairs, so that drift (thermal, a noisy neighbour, a growing database) hits both alike. It then runs `benchstat`. A result
with a p-value above 0.05 is reported as "no difference", not as a small win.

### 3.4 Where it runs

- **In process, memstore, loopback:** for development and the CI smoke. It checks correctness and a coarse ceiling; it never
  gates on latency, because a shared CI machine is not a measuring instrument.
- **A dedicated Linux host with PostgreSQL:** the only place numbers are recorded in `benchmarks.md`. The Windows
  development machine is indicative only (its clock steps by about half a millisecond; see `benchmarks.md`).
- **Against a deployed build:** the same binary, a URL and a token from the environment.

This section is about the latency of the delivery path, where half a millisecond decides. Benchmarks of models and of the
two strategies run on the owner's development machine (Part C, section C.1): a model call takes seconds.

### 3.5 How the tool itself is tested

The tool is code that a decision rests on, so it is tested first and mutation-checked:

- The histogram against an exact sort of the same values (error within the stated digits).
- The scheduler on a virtual clock (`testing/synctest`): a stalled server must show up as latency from the intended time
  (the coordinated-omission test), and the schedule must not drift.
- The sequence check with injected loss, duplicate and reorder (it must fail the run each time).
- The result writer against a golden file and a `benchstat` parse of its benchmark lines.
- A run against the in-process server with the `Chaos` agent and a stalled transport, to see that the tool reports errors
  rather than hiding them.

### 3.6 Existing tools considered

| Tool | Fits | Does not fit |
|---|---|---|
| **Vegeta** (`tsenart/vegeta`, MIT, active, last push 2026-09) | Constant-rate (open model) HTTP requests, latency histogram, reports and plots. Right for the request and response paths: `command` over HTTP, the upgrade request, `refresh_auth`, and the rejections of limits (4) and rate limiting (5), where the claim is "this endpoint answers in time at this rate". | It speaks HTTP request and response. The central claim of F2 and F3 is the time from a command on one connection to the event on **another** connection's stream, over WebSocket, SSE or gRPC, with every follower checked for loss. Vegeta has no connection that stays open and no second party that receives. It also has no sequence check. |
| k6, Locust, Gatling | WebSocket support in k6 | Another runtime and language; the delivery check would still be our code. They do not use `protocol/client`, so they do not test it. |
| `ghz` (gRPC) | Unary and streaming gRPC load | Our gRPC binding carries opaque frames through a custom codec; it measures one RPC, not the delivery to a follower. |

Vegeta has `-http2` and `-h2c`, so it can send a gRPC call as an HTTP/2 request, but it does not read the `grpc-status`
trailer and holds no stream open; it cannot tell a failed gRPC call from a successful one. It is not used against the gRPC
binding.

**Control plane through grpc-gateway.** The control plane API is exposed as REST and JSON by grpc-gateway, which makes it
HTTP-shaped, so Vegeta is the tool for it:

- *What it measures:* throughput and latency distribution of each REST endpoint at a fixed rate, and where an endpoint starts
  to answer `429` or `5xx`. The figure includes gateway, JSON conversion and the gRPC service together. To separate the
  gateway's share, run the same call once over REST (Vegeta) and once straight over gRPC (`ghz`) and compare.
- *Pass criteria:* status codes and latency only. Whether an answer is right is the job of the functional tests; the load
  test is run only for a scenario that passes there first, and it does not duplicate their checks. A run fails on an error
  rate or a latency over the objective, nothing else.
- *Inputs:* a writing call needs a unique body (idempotency key, name), or it measures a cache hit or a conflict instead of
  work. The targets file is generated up front by a script from a seed, one entry per request, so a run is reproducible.
  Tokens of several accounts in one file test isolation under load, since Vegeta sets headers per target.
- *State:* a writing run grows the database. Every run starts from the same seed size on a fresh database, or two runs cannot
  be compared.
- *Not covered:* server-streaming endpoints. grpc-gateway turns a stream into one long line-delimited response, which Vegeta
  treats as a single answer. Streams go through `robotelos-load`.

So: **Vegeta for the HTTP-shaped candidates and the control plane, `robotelos-load` for delivery.** Both write results `benchstat` can read: Vegeta's
JSON or text report is converted to benchmark-format lines by a small script, so that one comparison tool covers both. Using
Vegeta as a library (its `lib` package) would bring a large dependency tree (Prometheus, a DNS library); run it as a program
instead and keep it out of `go.mod`. The comparison approach of 3.3 (interleaved pairs) applies to it unchanged.

## 4. Slices

Each is small, agreed before it is built, and test-first.

| Slice | Content | Done when |
|---|---|---|
| M1 | Histogram, result types, benchmark-format writer | Tests in 3.5 for these pass; `benchstat` reads the output |
| M2 | Scheduler with intended send times, sequence check, `fanout` against the in-process server | The CI smoke runs and fails on injected loss |
| M3 | `idle`, `many-conversations`, `reconnect-storm`, real transports, server-metric deltas, profiles | A run against local PostgreSQL produces a complete result |
| M4 | Interleaved A/B runner (`scripts/load-compare.ps1` and a shell twin) | A recorded comparison of two commits with p-values |
| M5 | Baseline on a dedicated host recorded in `benchmarks.md` | The numbers the feed must beat are written down |

After M5 each optimisation in section 5 is its own slice with a before and after.

**Status (2026-11-16).** The four decisions of section 7 were accepted as recommended. M1 is built: `protocol/loadtest`
has the histogram (`hdrhistogram-go`, MIT; the licence script passes), the result with environment and the benchmark-format
writer, and `benchstat` reads its lines (checked with eight samples of two invented runs). M2 is built for the `fanout`
scenario against the in-process server: the scheduler with intended send times, the sequence check, and `robotelos-load`.
The CI smoke is the ordinary `go test ./...`: its tests run the scenario with injected loss, a stalled command and failed
sends, and gate on correctness only. M3 is built in four parts: dialers for WebSocket, gRPC and SSE (`--transport`, `--url`,
the token only from `ROBOTELOS_LOAD_TOKEN`); the scenarios `many-conversations`, `idle` and `reconnect-storm`; the server's
own metrics and the process cost in the result when the server runs in the same process; and CPU, mutex and heap profiles.
Not built: the scenarios `slow-consumer-mix` and `token-churn`; the interleaved A/B runner (M4) is not wanted for now.

Preparation for M5 (section 9) is built and tested: the diagnostics listener `protocol/server/diag` (wired into the gateway as
`ROBOTELOS_GATEWAY_DIAG_ADDR`, the control plane as `ROBOTELOS_CONTROLPLANE_DIAG_ADDR`, the fleet agent as
`ROBOTELOS_FLEET_DIAG_ADDR` and the engine role as `ROBOTELOS_ENGINE_DIAG_ADDR`; all but the gateway are loopback only), reading the metrics of a server in another
process (`--metrics-url`), fetching its profiles (`--pprof-url`), and the suite (`--suite baseline`). What is left is the run on a
dedicated Linux host and recording its numbers in `benchmarks.md`. Section 3.5 says how the tool is tested; each of its
tests was also checked by breaking the code it covers (a closed-loop sender, a missing sequence check, a dropped
schedule lag) and failing.

## 5. The evidence for each candidate

For every candidate: the measure that must move or hold, the level, and the gate. "Built" refers to the status in the
repository when this was written.

| # | Candidate | Status | Claim | Measure | Level | Gate |
|---|---|---|---|---|---|---|
| 1 | Connection expiry, `refresh_auth` | Built | Ends at expiry plus grace; refresh extends it | Boundary to the millisecond (virtual clock); refresh cost per call | Count; Load `token-churn` | Tests exist. Add: refresh p99 and CPU at 10 000 connections |
| 2 | Keepalive (WS, gRPC, SSE) | Built | A half-open connection is dropped within interval plus timeout; the live ones are not disturbed | Goroutines after a silent drop (leak test); idle CPU with ping on and off | Count; Load `idle` | Add: idle overhead at 10 000 connections under 1 % CPU |
| 3 | Allowed origins | Built (WebSocket) | Rejects other origins without cost to accepted ones | Allocations per upgrade, with and without the list | Benchmark | Verified by tests that a listed origin connects and another does not; the cost of the check per upgrade is **not measured** (the library matches the patterns on each upgrade) |
| 4 | Limits per principal | Built | A principal cannot take more than its share; the check is cheap | Rejections at the limit (count); ns/op and allocs/op of the check | Count, Benchmark | Counts by reason in tests; the check costs 18 ns and 0 allocs (rate), 41 ns and 0 allocs (admit and release) on the development machine |
| 5 | Rate limiting | Built | A principal above its rate gets `rate_limited` with a retry hint; others are unaffected | Rejections at the limit; delivery lag of an unthrottled principal during a flood | Count | A flood of 200 commands: 40 accepted, 160 refused with a wait of 50 ms, the other principal refused 0 times; with the limiter off all 200 are accepted. The other principal's latency under load is not measured |
| 6 | Single flight for catch-up | Not built | N identical catch-up reads cost one | Store reads per resubscribe in `reconnect-storm` | Count, Load | Reads per storm independent of N |
| 7 | Backoff on release | Built | A database outage causes few releases, not ten quick ones | Claim attempts and releases per outage (count, virtual clock) | Count | Claim attempts in a 60 s outage 120 before, 7 after; releases in a 15 s outage 11 before (budget 10), 5 after |
| 8 | Fault injection | Built | Every turn ends under injected faults | Seeded run: one result per message | Count | Test exists |
| 9 | Circuit breaker | Not built | A down provider is not called by every turn | Calls to the provider during an outage | Count | Calls bounded after the trip |
| CP | Control plane API (grpc-gateway) | Design | Each REST endpoint holds its latency objective at the expected rate; the point where it answers `429` or `5xx` is known | p50, p95, p99 and error rate per endpoint at stepped rates; gateway share by comparing REST with direct gRPC | Load with Vegeta (and `ghz` for the direct side) | Error rate and p99 under the objective at the target rate; recorded in `benchmarks.md` |
| 10 | Dead-letter requeue | Not built | A failed turn can be re-run once | Functional | Count | Idempotent: two requeues make one turn |
| F2 | Feed per conversation | Built | Reads per event do not depend on subscribers | Store reads per event: 2, 20, 200 before and 1, 1, 1 after at 1, 10 and 100 followers; on PostgreSQL 35.7, 220.9 and 2 062 statements per event before and about 30 after | Count, Benchmark, Load `fanout` | Gate lowered to 1.5 reads per event for all followers together. The latency on the memstore did not improve and the p99 of the benchmark got worse: see `benchmarks.md`, "Delivery after the feed" |
| F3 | Sharded commit wake-ups | Built 2026-11-17: wake-ups from other shards 40 → 0, listening connections 2 → 1, statements after a wake-up 1 → 0; idle waiters 636 statements per 4 s at a 1 s poll → 0 at the 30 s poll; about 33 per second at 1 000 conversations (computed), the under-5 target is not met | Idle connections cost no transactions; a process is not woken for a conversation it does not follow | Idle transactions per second at 1000 connections (today about 500 per second in theory); wake-ups per event in a second process (today 2.0) | Load `idle`, `many-conversations` | Idle under 5 per second; wake-ups 0 |

The F2 and F3 rows are the reason the load test exists: their claims are about growth with the number of connections, which a
single-connection benchmark cannot show.

## 6. Design patterns: where they fit in Go, and where they do not

The patterns of the Gang of Four are used where Go has a natural form for them and where the code has a real seam (the
rule in `AGENTS.md`: an interface only where a test or a replacement needs one). They are not a goal. A pattern that needs
an abstract class, inheritance or a registry singleton is not translated; the Go idiom is used instead.

| Pattern | Go form | Used for | Why here |
|---|---|---|---|
| **Decorator** | A type that holds the interface it implements | `Agent` wrappers: `Chaos` (built), retry with backoff (7), circuit breaker (9), metrics. A wrapper is stacked like `Circuit(Retry(Chaos(agent)))`. | One small interface (`Reply`, `Resume`) and many cross-cutting behaviours that must be combined and tested alone. |
| **Strategy** | A function type or a one-method interface | Backoff schedule (7), rate policy (5), limit policy (4), the load test's arrival schedule | The policy changes, the mechanism does not; a function value is the whole pattern. |
| **Chain of Responsibility** | `func(http.Handler) http.Handler` | Origin check (3), authentication, limits (4), rate limit (5) before the WebSocket upgrade | Idiomatic Go middleware; each step can reject and is tested alone. |
| **Proxy** | A wrapper with the same interface that controls access | Single flight (6) around the catch-up read; a limiter in front of the store | Same interface, added control; `golang.org/x/sync/singleflight` is a ready-made one (BSD-3, licence on the allowed list). |
| **Observer** | A subscriber registry with channels | The feed (F2): subscribers register for a conversation and receive its events | Channels are Go's native observer; the design doc already uses it. A bounded queue per subscriber is the back-pressure. |
| **Adapter** | A type that satisfies a consumer-defined interface | Stores, buses, Substrate, transports | Already the architecture (ports and adapters); the benchmark harness reuses the same seams. |
| **State** | A small state type with methods per state | Connection lifecycle (open, expiring, refreshed, closed) if it grows beyond the timer in `expiry.go` | Not now: one timer and a flag are simpler. Revisit if a third state appears. |
| **Template Method** | Not translated | The load test's scenarios | Go has no inheritance. A scenario is a small interface (`Setup`, `Run`, `Verify`) and a runner that calls it. This is Strategy, not Template Method. |
| **Functional options** (Go idiom, not GoF) | `With...` options | Constructors with optional settings (`WithKeepAlive` is built) | The usual Go answer to the Builder pattern. |
| **Singleton, Abstract Factory, Visitor** | Not used | | A package-level instance hides a dependency and breaks tests; a constructor and a type switch do the job. |

The load tool uses Strategy for scenarios and arrival schedules, and a plain function value for each result sink
(histogram, JSON file, benchmark-format file, console).

## 7. Decisions for you

All four were accepted as recommended (status of 2026-11-16 in section 4). The text is kept as it was asked.

1. **Histogram:** use `github.com/HdrHistogram/hdrhistogram-go` (MIT, on the allowed list, small and standard), or write about
   80 lines of log-bucket histogram ourselves. I recommend the library: it is the reference implementation, and the test in
   3.5 checks it anyway.
2. **Location:** `protocol/app/loadcmd` with the main `cmd/robotelos-load`, in the root module (so `make check` builds it and `internal/architecture` checks
   its imports), or a separate module like `apps/console`. I recommend the root module.
3. **CI smoke:** run the in-process `fanout` for a few seconds on every pull request, gating on correctness only. I recommend
   yes.
4. **Order:** M1 and M2 first (the tool and one scenario), then the baseline on PostgreSQL (M3 to M5), then F2. Or F2's design
   first. I recommend the tool first, so that F2 has a before and after from the start.

## 8. Not verified

- That `golang.org/x/sync/singleflight` carries the licence stated; from memory, to be confirmed with
  `scripts/dependency-licenses.ps1` when it is added. `hdrhistogram-go` is confirmed by that script.
- How the load tool reads the server's metrics and profiles. **Settled since (corrected 2026-11-25):** the note here said
  the OpenTelemetry setup was in `runtime/internal/telemetry` and that there was no `net/http/pprof`. That package does not
  exist; the setup is the top-level package `otelsetup` (used by `runtime/dataplane/cmd/dataplane/main.go`), and the profile endpoint
  was built as the diagnostics listener `protocol/server/diag` (section 9). The tool reads metrics with `--metrics-url` and
  profiles with `--pprof-url`.
- Whether `benchstat` reports a useful interval for real `robotelos-load` runs. It reads the lines and computes an interval
  for invented samples; a comparison of two real builds is part of M4.

## 9. Preparing the baseline (M5)

The baseline itself runs on a dedicated Linux host and is not part of this repository's tests. What can be built and tested
here is everything the run needs, so that on that host it is one command. Four pieces, each with its own tests:

1. **A diagnostics listener** (`protocol/server/diag`). pprof (CPU, heap, mutex, goroutines) on its own listener, off by
   default. Profiles contain memory and stack contents, so the listener is never on the public port, and an address that is not
   a loopback address is refused unless the operator says so explicitly. Wired into the gateway (`ROBOTELOS_GATEWAY_DIAG_ADDR`),
   the control plane (`ROBOTELOS_CONTROLPLANE_DIAG_ADDR`), the fleet agent (`ROBOTELOS_FLEET_DIAG_ADDR`) and the engine role
   (`ROBOTELOS_ENGINE_DIAG_ADDR`); all but the gateway are loopback only. While it runs, mutex sampling is on.
2. **Metrics of a server in another process** (`robotelos-load --metrics-url`). The server already exports Prometheus text when
   `OTEL_METRICS_EXPORTER=prometheus` is set, so nothing changes in the server. The tool reads the text before and after the
   run and reports the difference, in the exporter's names (for example `robotelos_stream_frames_total`); a small parser of
   the text format, no dependency.
3. **Profiles of a server in another process** (`robotelos-load --pprof-url --pprof-dir`). CPU profile during the run, heap and
   mutex at its end, written to the directory.
4. **A suite** (`robotelos-load --suite baseline --runs 6 --out DIR`). The fixed matrix of section 3.2, run in sequence, each
   case `--runs` times. It writes per case the benchmark lines (for `benchstat`) and the JSON of every run, an
   `environment.txt`, and a `report.md` with the median p50 and p99 and how many runs were usable. A smaller `smoke` suite
   exists for the tests. One command on the host, the same result format as every other run, no new tool to learn.

Decisions taken here, because they follow from the rules above: the diagnostics listener is a library in `protocol/server`
(the runtime may import the protocol, not the other way round); the suite lives in `robotelos-load` and not in a shell script, so
that it runs on Windows and Linux and has Go tests; the report states only what the runs measured, and a case with fewer than
three usable runs is marked "inconclusive" instead of given a number.

---

## Part H. Tasks

TARGET, none built, no box ticked. Only what Parts B to D decide and no other task list builds. The rules of [PLANNING-IMPROVEMENTS-TASKS.md](robotelos-agent/PLANNING-IMPROVEMENTS-TASKS.md) apply to every task (its "Definition of done for every slice" and "Hard rules": failing test first, telemetry test, gate, headers, review, commit). `ri/` stands for `runtime/internal/`. Files marked "new" do not exist; the others were seen on 2026-11-25. "Planning task N" is a task of that list, "ReAct task N" one of [REACT-STRATEGY-TASKS.md](robotelos-agent/REACT-STRATEGY-TASKS.md).

**Built elsewhere, not here:** tokens (planning tasks 1 and 2, ReAct tasks 36 and 37); calls per turn, per run and per planning stage, and `robotelos.plan.adopted_steps` (planning task 3); the call budget and prompt-size gates (planning tasks 4 and 5); p95, tokens, `runs_with_failure` and the structure digest in the evaluation reports (planning task 6); `robotelos.plan.values` (planning task 22).

- [ ] **MT-1. Duration of an Operation** (measure 8; **the only builder**). Files: `ri/engine/telemetry.go`, `ri/engine/engine.go`, new `ri/suites/scenarios/consolidation_duration_test.go`. Needs: none.
  - First failing test: `TestAnOperationRecordsHowLongItTookFromDispatchToASettledState`.
  - Acceptance: `robotelos.engine.operation.duration`, unit `s`, attributes `robotelos.capability` and `robotelos.state`, buckets 0.05 s to 120 s; queue time is not counted.
  - Verify: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run TestAnOperationRecordsHowLong -count=1`.
- [ ] **MT-2. Planning attempts and duration** (B.3). Files: `ri/engine/telemetry.go`, `ri/engine/planning.go`, new `ri/suites/scenarios/consolidation_planning_metrics_test.go`. Needs: planning task 3 (same files).
  - First failing test: `TestAPlanningRecordsItsAttemptsAndDurationByOutcome`.
  - Acceptance: `robotelos.plan.attempts` and `robotelos.plan.duration` with the attributes of B.3; recorded once across a restart.
  - Verify: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run TestAPlanningRecordsItsAttempts -count=1`.
- [ ] **MT-3. Selection size, goals by outcome, derived marker** (B.3). Files: `ri/engine/telemetry.go`, `ri/engine/planning.go`, `ri/engine/engine.go`, new `ri/suites/scenarios/consolidation_goal_metrics_test.go`. Needs: MT-2.
  - First failing test: `TestASelectionRecordsItsSizeAndAGoalItsOutcome`.
  - Acceptance: `robotelos.plan.selection.size`, `robotelos.engine.goals` and the span attribute `robotelos.plan.derived` as B.3 defines them; no key outside `obs.Allowed`.
  - Verify: `go test -tags=integration ./runtime/internal/suites/scenarios/ -run TestASelectionRecordsItsSize -count=1`.
- [ ] **MT-4. Suite P-large** (C.2; T1, T2). Files: `ri/evalkit/planner.go`, `ri/evalkit/planner_test.go`, `evalkit/cmd/robotelos-eval/planner.go`. Needs: planning task 6.
  - First failing test: `TestTheLargeCatalogPlannerSuiteSelectsBeforeItPlans` (scripted model).
  - Acceptance: the cases of `planner.json` run over a catalog above the selection threshold, selection then planning; the report names the catalog size and the position of the right entry.
  - Verify: `go test ./evalkit/ ./evalkit/cmd/robotelos-eval/ -count=1`.
- [x] **MT-5. Suite SEL** (built as `evalkit/selector.go`, `selector_test.go` and `testdata/selector.json`, robotelos/robotelos#962) (C.2; T3; used by planning task 19). Files: new `ri/evalkit/selection.go`, new `ri/evalkit/selection_test.go`, new `ri/evalkit/testdata/selection.json`, `evalkit/cmd/robotelos-eval/main.go`. Needs: planning task 6.
  - First failing test: `TestSelectionGradersReportRecallPrecisionAndSize`.
  - Acceptance: dev and held sets, at least 40 cases with needed, either-of and must-not sets; the cases of `ri/models/live_selector_test.go` are ported.
  - Verify: `go test ./evalkit/ ./evalkit/cmd/robotelos-eval/ -count=1`.
- [ ] **MT-6. Suite DER with a derivation-off arm** (C.2; T4). Files: `ri/evalkit/planner.go`, new `ri/evalkit/testdata/derivation.json`, `evalkit/cmd/robotelos-eval/planner.go`. Needs: MT-4.
  - First failing test: `TestTheDerivationSuiteGradesEdgesWithAndWithoutDerivation`.
  - Acceptance: grader `right-derivation`; the off arm exists in the evaluation only, never in the product configuration.
  - Verify: `go test ./evalkit/ -count=1`.
- [ ] **MT-7. Seed for evaluation runs** (C.3; ADR 0028 decision 5; ReAct task 40 waits for it). Files: `ri/models/models.go` (`Spec`), `ri/models/models_test.go`, `evalkit/cmd/robotelos-eval/modelconfig.go`. Needs: none.
  - First failing test: `TestAnEvaluationRunSendsItsSeedAndProductionSendsNone`.
  - Acceptance: optional seed, sent only when set; if the Genkit Ollama configuration cannot pass it, stop, record that in Part F question 10, and the header keeps `seed: none`.
  - Verify: `go test ./runtime/dataplane/models/ ./evalkit/cmd/robotelos-eval/ -count=1`.
- [ ] **MT-8. Suite COMP** (Part D; T9). Files: new `ri/e2e/testdata/compare/` and the runner fields of D.3 in `ri/e2e`. Needs: ReAct task 38, stage 2 tasks S2-1 to S2-6. **OWNER GATE:** Part F question 6, and the agreement of the eval platform's owner, who owns `ri/e2e`.
  - First failing test: `TestAComparisonTrialRecordsTheFieldsOfD3ForBothStrategies`.
  - Acceptance: at least one spec per class of D.1 item 4; effects read back from one record (the MCP mock keeps none today: the task decides between an effect record in the mock and the sandbox with an MCP front, and says which).
  - Verify: `go test ./evalkit/e2e/ -count=1`.
- [ ] **MT-9. Replay lane** (C.8). Files: `ri/evals/wrappers.go` (a recorded planner model), `ri/evals/cassette.go`, new `ri/evalkit/replay_test.go`, new cassette file under `ri/evalkit/testdata/`. Needs: planning task 9 (baseline B1).
  - First failing test: `TestTheRecordedHeldPlannerAnswersReplayWithoutAModel`.
  - Acceptance: runs in `make check` without a model host; a changed prompt or request fails with the case id, not silently.
  - Verify: `go test ./evalkit/ ./evalkit/evals/ -count=1`.
- [ ] **MT-10. Run header, benchmark lines and paired comparison** (C.6, C.7). Files: `ri/evalkit/report.go`, `ri/evalkit/report_test.go`, `ri/evals/stats.go`, `ri/evals/stats_test.go`, `evalkit/cmd/robotelos-eval/main.go`. Needs: planning task 6.
  - First failing test: `TestAReportCarriesTheRunHeader`; then `TestThePairedComparisonOfTwoRunsIsAnExactTwoSidedBinomialTest`.
  - Acceptance: the header fields of C.6, `tokens: absent` and `seed: none` where true; Wilson interval printed; old baseline files still load.
  - Verify: `go test ./evalkit/ ./evalkit/evals/ ./evalkit/cmd/robotelos-eval/ -count=1`.
