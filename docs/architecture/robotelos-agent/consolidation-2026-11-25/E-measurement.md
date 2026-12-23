# Workstream E: measurement and deterministic E2E test design

> Status: HISTORICAL (record) | 2026-11-25 | working report of the consolidation; research numbers were transcribed from extracted page text and need spot checks

Date: 2026-11-25. Worktree `.worktrees/goal-agent-unified`, branch `feat/goal-agent-unified`, HEAD `aef46532`. Read-only: nothing was run except file reads, `git status`, `git diff --stat`, `git log`. No test, model or benchmark was executed, so every number below is quoted from a file, never measured by me.

Conventions. **VERIFIED** = read at the cited file and line today. **INFERRED** = my conclusion from what I read, or from a search that found nothing. Paths are relative to the worktree; `ri/` = `runtime/internal/`; `ma/` = `docs/architecture/robotelos-agent/`; `PROGRESS` = `ma/ROBOTELOS-AGENT-PROGRESS.md`.

Foreign uncommitted work present while I read (VERIFIED, `git status`): `ma/PROPOSAL-EVAL-PLATFORM.md`, `ri/e2e/e2e.go`, `ri/e2ecli/*`, `ri/evals/verdict.go`, `ri/trials/` (untracked), `ri/scenarios/{fact_changed,live_edge,purpose}_test.go`, `ri/narrator/*`, `runtime/cmd/robotelos/*`, `ma/REACT-STRATEGY-PLAN.md` and `-TASKS.md` (untracked). Nothing in this report proposes to edit any of them; overlaps are listed in section 6.

---

## 1. Inventory of existing measurement and test assets

| # | Asset | Measures | Run | Result stored | Det. / live | Known limits |
|---|---|---|---|---|---|---|
| A1 | Component evals `ri/evalkit` + `runtime/cmd/robotelos-eval` (interpreter, narrator, planner, chooser) | Per-grader failures, exact rate, pass^k, unusable, latency p50/p90/max (`ri/evalkit/evalkit.go:106-120`, `narrator.go:157-173`); planner has 14 graders (`ri/evalkit/planner.go:27-42`) | `robotelos-eval planner\|interpreter\|narrator\|chooser --url --model --set dev\|held --k N --out F --baseline F` (`cmd/robotelos-eval/main.go:1-17,54`) | JSON report via `--out`; committed baselines in `ri/evalkit/testdata/baselines/` | Live (Ollama or Azure through Genkit) | No tokens, no call count by role, no p95, no quantisation/host/seed in the report (`planner.go:122-133`). Planner path has no warm-up call (`cmd/robotelos-eval/planner.go:71-76`), the interpreter path has one (`main.go:115-117`) |
| A2 | Datasets `ri/evalkit/testdata/*.json` | planner 79 cases (dev 45, held 34; PLAN 60, CLARIFY 11, UNSUPPORTED 8; 13 revisions; 33 multi-capability), interpreter 145, narrator 68, chooser 38 (VERIFIED by reading the files) | input of A1 | committed | n/a | Planner catalog is the product registry plus two look-alikes (`planner.go:361-397`), far below `SelectionThreshold = 20` (`ri/planning/taskplanner/select.go:24`), so the dataset never exercises selection |
| A3 | Committed baselines | planner: qwen3:8b, `task-planner@12`, **78 cases, k=2, 156 runs, 84 failed checks**; interpreter dev/held k=3; narrator k=2, 29 cases (VERIFIED from the files) | `--baseline` | committed | live result, frozen | Planner baseline is older than the dataset (78 vs 79 cases) and than the ledger numbers (k=3, 237 runs). `PROGRESS:216` says it was deliberately not replaced |
| A4 | Ledger of measured numbers | Planner dataset, qwen3:8b, k=3, 237 runs: 125 → 119 → 113 failed checks (`PROGRESS:214`), 91 at `3e99bf92` → 118 at HEAD → 120 (`PROGRESS:217`), 91 / 118 / 115 → 113 (`PROGRESS:219`); k=2: 88 and 84 of 156 (`PROGRESS:212`), 81 vs 84 (`PROGRESS:216`); selection 42/42 and 12/12, prompt sizes 17,665 vs 4,363 + 10,856 characters (`PROGRESS:242`) | prose | Markdown rows only | live | No result file behind the k=3 numbers. Row ids are not unique: E10 (`:215,:216`), E11 (`:217,:218`), E13 (`:221,:222`), E16 (`:225,:239`), E17 (`:226,:240`), E19 (`:228,:242`) |
| A5 | Live model tests `ri/models/live_{planner,interpreter,selector}_test.go` | Planner 12 cases; interpreter values 27 turns; selection 14 requests × k=3 over 31 capabilities; choice + plan + derivation (`live_selector_test.go:32-47,49,123`) | `ROBOTELOS_EVAL_OLLAMA_URL=… ROBOTELOS_EVAL_MODEL=… go test ./runtime/dataplane/models -run TestLive… -v` | test log only | live, skipped without the variable | Cases are Go literals, no dev/held split, no report file, no baseline |
| A6 | Integration scenarios `ri/scenarios` (tag `integration`) | Engine, planner, goal agent on real PostgreSQL with scripted interpreter, planner, narrator, chooser (`scenario_test.go:36-46,89-101`); asserts ledger rows, facts, events, telemetry | `go test -tags=integration ./runtime/internal/scenarios -run '<Test>' -count=1` (needs Docker or `ROBOTELOS_TEST_DATABASE_URL`) | pass/fail | deterministic | Providers are in-process fakes (`fakes.go:116-160`), not MCP: `mcpmock` is imported only by `ri/mcpclient/client_test.go` and `ri/controlplane/platformtest/stack` (INFERRED from grep). Full suite took 732 s (`PROGRESS:242`) |
| A7 | Reference run `TestSpecs` | 6 JSON specs on the real composition, scripted model (`ri/scenarios/spec_test.go:28`) | as A6, `ROBOTELOS_EVAL_TRIALS=n` | pass/fail | deterministic | The comment still says a real model adapter "does not exist yet" (`spec_test.go:24-31`) |
| A8 | Live scenario lanes `ri/scenarios/live_*_test.go` | 26 edge cases, open slots, narrator (`live_edge_test.go:375`) | as A5 | test log; ledger rows L03–L08 | live | k=1 for the full run (`PROGRESS:204`) |
| A9 | E2E runner `ri/e2e`, `ri/e2ecli`, `runtime/cmd/robotelos-e2e`, `robotelos test run` | Verdict per spec, pass^k, reply time p50/p95/p99, voice stages, WER (`ri/e2e/e2e.go:229-256`); 16 + 26 specs in `ri/e2e/testdata/{specs,edge}` | `robotelos test run PATH --env local --profile live\|scripted -k N [--baseline F] [--job-dir D]` (`ma/PROPOSAL-EVAL-PLATFORM.md:184-200`) | `e2e.Report` JSON (`e2e.go:280-296`), `ri/reportstore` | both profiles | Inspection gives counts only (`ri/inspect/inspect.go:52-57,174`); no tokens, no calls by role. **Foreign work in progress** |
| A10 | Job directory `ri/trials` (untracked, foreign) | Durable trials with intent first, UNKNOWN, resume (`ri/trials/types.go:5-17`) | `robotelos test run … --job-dir DIR`, `robotelos test resume DIR` | `DIR/{job,plan,result}.json`, `trials/…/attempt-m/` | n/a | Text channel only; regrade, diff, HTML report deferred (`PROPOSAL:592` and the following bullets) |
| A11 | Statistics `ri/evals/stats.go` | `PassHatK`, `PassAtK`, `Wilson`, `Percentile` (`stats.go:41-78`); evidence levels L0–L4 (`ri/evals/verdict.go:78-87`) | library | n/a | n/a | Intervals exist, reports do not print them (STUDY `:526`: planned) |
| A12 | Cassette `ri/evals/cassette.go` | Record/replay of model calls keyed by prompt ref and request hash (`cassette.go:18-52`) | library | JSON file | replay is deterministic | Used only by its own test (`ri/evals/evals_test.go`; INFERRED from grep): no lane uses it |
| A13 | Telemetry `ri/obs`, `obstest` | 17 runtime instruments (`ri/engine/telemetry.go:44-57`, `ri/goalagent/telemetry.go:30-33`, `ri/models/telemetry.go:34-35`, `ri/inspect/inspect.go:193`); `obstest` fails on an attribute outside `obs.Allowed` and on leaked content (`ri/scenarios/telemetry_test.go:42-99`) | `go test … -run TestARunLeaves…`; `make test-telemetry` (`Makefile:138-139`) | in-memory in tests; OTLP in a deployment | deterministic | See section 2 |
| A14 | Scripted model servers | `modelstest.Server` counts interpreter, planner, narrator calls (`ri/models/modelstest/modelstest.go:35-45`); scenario fakes have `Calls()` (`ri/scenarios/fakes.go:63,270,355`) | used by A6 and stack tests | n/a | deterministic | The selector call is not counted (`modelstest.go:77-80`); the fake answer carries no token counts (`:95`) |
| A15 | Delivery benchmarks and `robotelos-load` (`protocol/loadtest`) | Reads per event, latency from intended send time, benchstat format (`docs/architecture/benchmarks.md:6-22,163-176`) | `make bench-save/-compare` (`Makefile:225-242`); `go run ./protocol/cmd/robotelos-load …`; `make test-load` (`Makefile:82-83`) | `bench/*.txt` (ignored by git, `.gitignore:13`), JSON on stdout | deterministic counts, noisy times | Transport and store only: no model, planner or engine path. No `func Benchmark` exists under `ri/engine` or `ri/planning` (INFERRED from grep) |
| A16 | Fault tests | Crashes, fencing, lost acknowledgements (`ri/scenarios/fault_test.go:279-738`), engine oracle (`engine_oracle_test.go:264-277`) | `make test-faults` (`Makefile:101-107`) | artifacts dir | deterministic | Not about model dependence; reused as oracles in section 5 |

---

## 2. Findings that shape the design (all VERIFIED unless marked)

1. **No token count exists anywhere.** `generateRaw` keeps only `resp.Text()` (`ri/models/models.go:150-167`); the model telemetry has two instruments, calls and duration (`ri/models/telemetry.go:26-36`). Genkit v1.14.0 does report usage: `ModelResponse.Usage` (`genkit/go@v1.14.0/ai/gen.go:186,393`), and its Ollama plugin maps `prompt_eval_count` and `eval_count` (`plugins/ollama/ollama.go:419-440`). This closes the "unverified" note in `ma/REACT-STRATEGY-PLAN.md:260` for Ollama. The Azure (OpenAI-compatible) path was not checked.
2. **No seed is sent, and every role runs at temperature 0 from the environment.** `LoadConfig` sets only the model name (`ri/models/config.go:70-76`); the temperature is `Spec.Temperature` (`models.go:38,151,162`); no `seed` appears in `ri/models` (grep). The k-run spread in the ledger therefore comes from the model server at temperature 0 (INFERRED).
3. **Only planner calls are in the Operation ledger.** `kind='model'`, capability `planner`, keys `s1` (selection), `m<n>` (plan and repairs), `mr<rev>/<n>` (revision) (`ri/engine/planning.go:41,207,449,475`, `replan.go:203,315,349`; table `db/migrations/20261113130000_goals_and_engine.sql:93-112`). Interpreter, chooser and narrator calls leave no ledger row; they are visible only as `robotelos.model.calls{role}` and as `chat <model>` spans.
4. **The key `m<k>` will mean two things.** The ReAct plan uses `m<k>` with capability `model.step` (`REACT-STRATEGY-PLAN.md:88`). Any ledger query must filter on `capability`, never on the key prefix.
5. **The plan digest contains model prose.** `compile` copies `Goal.Statement` into the plan (`ri/planning/taskplanner/plan.go:189`) and the digest hashes the whole plan (`plan.go:288-294`). Two runs that agree on every step but word the goal differently have different digests. A determinism metric needs a structural digest (steps, inputs, edges, alternatives, bindings; no statement).
6. **The model name is not a metric attribute and must not become one.** Attributes are role and provider (`ri/models/telemetry.go:47`); the ReAct plan states the rule because model names come from tenants' releases (`REACT-STRATEGY-PLAN.md:200`). The model matrix therefore lives in result files, not in OpenTelemetry.
7. **Three unrelated "L" vocabularies.** `measurement-design.md:20-23` uses L1–L4 for count gate, benchmark, load test, profile; `ri/evals/verdict.go:80-86` uses L0–L4 for strength of proof; the ledger uses L01–L09 as row ids (`PROGRESS:186-205`).
8. **Document drift.** `observability.md:3` says the engine metrics "wait for slice 6" while `:104` says built; `:164` names `runtime/internal/telemetry`, which does not exist (the package is top-level `otelsetup`, `runtime/dataplane/cmd/dataplane/main.go:26,34`); `robotelos.agent.work_resolutions` (`ri/goalagent/telemetry.go:33`) is missing from the catalog. `test-pyramid.md:3` says nothing is built; `:45` says the coverage gate counts unit tests only, which the worktree `AGENTS.md` (Coverage section) contradicts. `measurement-design.md:3` says nothing is built while `:155` reports M1–M3 built.
9. **No A/A noise measurement was found** in ledger rows E07–E12: "within the noise of k=2" (`PROGRESS:212`) is a judgment, not a measured spread (INFERRED from the rows read).
10. **"Failed checks" is a sum over 14 graders**, so one bad run can add several; it has no clean denominator. The reports hold per-grader counts (`evalkit/narrator.go:161`) but not "runs with any failed grader".

---

## 3. Metric catalog

New attribute keys needed in `obs.Allowed` (`ri/obs/obs.go:88-91`): **one**, `gen_ai.token.type` (values `input`, `output`), if the GenAI semantic-convention histogram is used (principle 5, `observability.md:13`; the convention name is from memory, not re-read: INFERRED). The ReAct plan already adds `robotelos.binding` (`REACT-STRATEGY-PLAN.md:189`). Everything else below uses keys that are already allowed.

| Metric | Definition | Source today | Missing | Instrument or field to add |
|---|---|---|---|---|
| LLM calls per turn, by role | Model calls from a person's message to the end of the agent turn | `robotelos.model.calls{role,provider,result}` totals (`ri/models/telemetry.go:34`); scripted counters (A14) | No per-turn distribution; selector not counted in `modelstest` | `robotelos.agent.turn.model_calls`, histogram `{call}`, attr `robotelos.model.role`; recorded once per turn in `goalagent`. Add a selector counter to `modelstest.Calls` |
| LLM calls per goal / run | Planner-side calls of one run | Ledger: `SELECT count(*), sum(attempt) FROM robotelos_engine_operations WHERE run_id=$1 AND kind='model'`; inspection key `operations_planner_succeeded` (`ri/inspect/inspect.go:174`) | No OTel distribution | `robotelos.engine.run.model_calls`, histogram `{call}`, attr `robotelos.outcome`; recorded in `runEnded` from the committed ledger (restart-safe) |
| LLM calls per planning, by stage | select, plan, repair, revise | Ledger keys `s1`, `m1`, `m2..3`, `mr*/n` | No metric | `robotelos.plan.calls`, counter `{call}`, attrs `robotelos.kind` (select, plan, repair, revise), `robotelos.result` |
| Input / output tokens by role | Tokens of each model call | **None** (finding 1) | Everything | `gen_ai.client.token.usage`, histogram `{token}`, attrs `gen_ai.token.type`, `robotelos.model.role`, `robotelos.model.provider`; recorded in `(*Models).generate` (`models.go:140`) and the tools path. Also `usage{input,output}` in the planner Operation result, so tokens per goal is a ledger query. `modelstest` must send `prompt_eval_count`/`eval_count` |
| Prompt size | Characters of system + user per call kind at a fixed catalog | Logged once in a live test (`live_selector_test.go:74`); ledger prose (`PROGRESS:242`) | No gate | A unit test with ceilings on `RenderPlanning` and `RenderSelection` at 5, 31 and 200 capabilities (a count gate) |
| End-to-end latency p50/p95 | Message sent to first agent message; request to run end | `reply_p50/p95/p99_ms` (`ri/e2e/e2e.go:250-252`); `robotelos.engine.run.duration` (`ri/engine/telemetry.go:44`); `robotelos.turn.duration` (`observability.md:67`) | evalkit has p90, not p95 (`evalkit.go:117-119`) | Add `latency_p95_ms` to `Metrics` and `GraderMetrics` |
| Per-stage latency | Interpret, select, plan, repair, each capability, narrate | `robotelos.model.duration{role,provider}` (`models/telemetry.go:35`); ledger `updated_at - created_at` per Operation (approximate: includes queue time) | No histogram per Operation; no planning-phase duration | `robotelos.engine.operation.duration`, histogram `s`, attrs `robotelos.capability`, `robotelos.state`, buckets 0.05…120 s; `robotelos.plan.duration`, histogram `s`, attrs `robotelos.outcome`, `robotelos.kind` |
| Cost estimate per goal | Σ tokens × price, or wall time × host rate for local models | None | Tokens; a price table | **No runtime metric.** Computed in the result file from tokens and a `prices.json` named in the run header |
| Goal success rate | Goals `ACHIEVED` / goals created | `robotelos_goals.status` (`…goals_and_engine.sql:41-42`); `robotelos.engine.runs{outcome}`; span event `robotelos.goal.achieved` (`engine.go:472`); e2e pass^k | No goal-level metric | `robotelos.engine.goals`, counter `{goal}`, attr `robotelos.outcome` (achieved, failed, abandoned, blocked) |
| Task (step) success rate | Capability Operations `SUCCEEDED` / terminal | `robotelos.engine.operations{capability,state}` (`engine/telemetry.go:49`) | Nothing | None |
| Plan validity rate | Plans adopted on the first call / plannings | evalkit `first-try`, `admitted` (`planner.go:28-29`); `robotelos.plan.rejected{reason}` (may double count after a restart, `engine/telemetry.go:104-107`) | No denominator, no "adopted on call n" | `robotelos.plan.attempts`, histogram `{call}`, attrs `robotelos.outcome` (adopted, clarify, unsupported, gave_up), `robotelos.kind` (plan, revise). Bucket 1 is the first-try rate |
| Repair / replan counts | Repair calls per planning; revisions per run | Ledger `m2`, `m3`; `plan_revision` column; `robotelos.engine.replans{outcome,kind}` (`engine/telemetry.go:54`) | Repairs as a metric | Covered by `robotelos.plan.attempts` |
| Invented-value rate | Runs that planned with a value nobody gave | evalkit `no-invented-value` (`planner.go:38,267-269`); live interpreter test | Runtime view of what the grounding caught | `robotelos.plan.values`, counter `{value}`, attr `robotelos.outcome` (filled, asked, confirmed_guess, dropped), from `ClassifySlotsFor` (`grounding.go:28`) |
| Capability-selection recall / precision | Recall = needed ∩ chosen / needed; precision = needed ∩ chosen / chosen | `live_selector_test.go` (pass count and extras in the log) | No dataset, no graders, no report | Eval only (no truth at run time): dataset `selection.json`, graders `selection-recall`, `selection-precision`, `selection-size`. Runtime proxy: `robotelos.plan.selection.size`, histogram `{capability}` |
| Derivation coverage | Steps written by code / steps of adopted plans | None; computable from `robotelos_engine_runs.plan` vs the model answer in the Operation result | Metric and event attribute | `robotelos.plan.steps`, counter `{step}`, attr `robotelos.kind` (model, derived); span attribute `robotelos.plan.derived` on `robotelos.plan.adopted` (span only) |
| Determinism rate | Cases whose k runs give the same structural digest | Code level only: `TestTheExpansionIsDeterministic` (`derive_test.go:160`), `TestCompileIsDeterministic…` (`plan_test.go:167`) | Structural digest (finding 5); field in the report | `taskplanner.StructureDigest(Plan)`; `structure_digest` per run and `deterministic_cases` per report in evalkit. No runtime metric |
| Small-model matrix | Every metric above per model, quantisation, host | Model and prompt in reports (`planner.go:125-126`); environment in `e2e.Report` (`e2e.go:286`) | Quantisation, model digest, host, seed, temperature, commit | Run header of section 4.5. Never a metric attribute (finding 6) |
| ReAct steps per run | Model steps until the answer or stop | Planned `robotelos.react.steps` (`REACT-STRATEGY-PLAN.md:193`); ledger count of `capability='model.step'` | Not built | As planned |
| ReAct tool-call validity | Tool requests that pass gate and schema / all requests | Planned `robotelos.react.tool.calls{binding,outcome}` (`:194`); settled-`FAILED` reason codes (`:95`) | The planned outcomes do not separate `invalid_arguments` from `not_linked` / `out_of_scope` | Suggest to the ReAct owner: add `robotelos.reason` (the closed set of `:95`) on `outcome=denied`. Not to be changed without them |
| UNKNOWN rate | `UNKNOWN` Operations / dispatched | `robotelos.engine.operations.unknown{capability}` (`engine/telemetry.go:50`) | Nothing | None |

Rule for every new instrument: it ships with an `obstest` test that asserts the value, `UnboundedMetricAttributes()` empty and `Leaks(...)` empty, as `ri/scenarios/telemetry_test.go:94-99` does.

---

## 4. Benchmark protocol for small and edge models

### 4.1 Suites

| Suite | Content | State |
|---|---|---|
| P-small | `planner.json`, 79 cases, small catalog, one planning call | exists (A2) |
| P-large | The same 79 cases with the 31-capability catalog of `live_selector_test.go:63-67` (product + platform), through selection then planning | **new**: `RunPlanner` renders one planning call over the whole catalog (`evalkit/planner.go:468-492`) and has no selection stage |
| SEL | Selection cases with needed, either-of and must-not sets; dev and held; at least 40 | **new**: port the 14 `selectCases` (`live_selector_test.go:32-47`) and add cases |
| DER | Requests whose plan needs a derived read (rename, archive, publish, unarchive: `PROGRESS:242`); grader `right-derivation` | **new** |
| I, N, C | interpreter 145, narrator 68, chooser 38 | exist |
| E2E-live | 16 + 26 specs, `--profile live`, sandbox effects read back | exists (A9); foreign work |
| RE | ReAct: the ten SP2 prompts on `mcpmock` (`REACT-STRATEGY-PLAN.md:221`) | when the ReAct slices exist |

P-large and SEL overlap STUDY items P3 and P7 (`ma/STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md:517,521`): build them in `evalkit` once, not twice.

### 4.2 Run parameters

- **k.** Gate lane k=5 on the held set; matrix lane k=3 on all cases. History is k=2 and k=3; new numbers are not compared with those across k.
- **Temperature** 0 for interpreter, chooser, selector, planner (as today); the narrator at its configured value, recorded.
- **Seed.** Add an optional seed to `models.Spec`, sent to Ollama, seeds 1…k. Whether Genkit's Ollama config passes a seed is not verified. Until then the header says `seed: none`.
- **Warm-up.** One unmeasured call per role before timing, for every target (planner has none today).
- **Thinking** stays off (`models.go:162`); recorded.
- **Same suite across models.** One command per model with identical dataset digest, prompt refs and catalog digest; the runner refuses to compare reports whose digests differ (`sameCases` already does this for the interpreter, `evalkit/report.go:140`).

### 4.3 Model matrix (informational)

Rows: the three models already measured, qwen3:8b, gemma4:12b, qwen3.8:27b (`PROGRESS:90`); one model each at about 1B, 2B and 4B, tags chosen by the owner from what the host can pull (I name none: availability was not checked); one large hosted reference through the Azure provider, which has never been run (`PROGRESS:90`). Columns: quantisation as the model server reports it (at least the default and one smaller); host class (the development machine, one GPU host, one edge device). A cell that cannot run is recorded as UNRUNNABLE with the reason, never left empty.

### 4.4 Baselines to record now, before any change

| Id | What | Command |
|---|---|---|
| B0 | A/A noise: P-small, qwen3:8b, k=5, twice at the same commit | `robotelos-eval planner --model qwen3:8b --k 5 --out …` ×2 |
| B1 | P-small per model of the matrix, k=3 | same, per model |
| B2 | Interpreter held, narrator, chooser, k=3, qwen3:8b | `robotelos-eval interpreter\|narrator\|chooser …` |
| B3 | Live selection and derivation (log saved as a file) | A5 command |
| B4 | E2E-live, 16 + 26 specs, k=3, effects read back | `robotelos test run … --profile live -k 3 --job-dir …` |
| B5 | Deterministic counts: model calls by role and Operations per scenario for S1, repair, selection, fact change (section 5, C-1) | `go test -tags=integration ./runtime/internal/scenarios -run …` |
| B6 | Prompt sizes at 5, 31, 200 capabilities | the new unit test |

B0–B4 need a model host; B5–B6 need none. B0 comes first: without it no later difference can be judged. Tokens cannot be in any baseline until the instrument of section 3 exists; say so in the ledger row rather than leave a gap unexplained.

### 4.5 Storage and comparison

- **Result file.** The existing report JSON plus a `run` header: `id`, `commit`, `dirty`, `dataset_sha256`, `prompt_refs`, `catalog_digest`, `model`, `model_digest`, `quantisation`, `provider`, `runtime_version`, `host` (class, CPU/GPU, memory), `temperature`, `seed`, `k`, `started_at`, `evidence`. Committed under `ri/evalkit/testdata/baselines/<suite>/<model>-<quant>-<host>.json` (the committed place today). `bench/` is ignored by git (`.gitignore:13`) and stays for scratch output.
- **Benchstat lines.** Each run also appends Go benchmark lines, one sample per trial, for latency, tokens and calls, as `loadtest.Result.WriteBench` does (`protocol/loadtest/result.go:120`). `benchstat` then compares continuous quantities with its own test.
- **Ledger row.** One row per run in the measurement authority document: unique id `M-<date>-<nn>`, commit, suite, dataset digest, model/quantisation/host, k, runs with any failure, per-grader failures, p50/p95, tokens, file path. Ids never repeat.

### 4.6 Statistics

- **Unit of analysis is the case**, not the run: runs of one case are correlated.
- **Headline:** cases with pass^k (every run clean) / cases, with a Wilson 95 % interval (`evals.Wilson`, `stats.go:57`); beside it, runs with any failed grader / runs, and per-grader counts. The summed "failed checks" stays for continuity with A4 and is never the gate.
- **Comparison of two runs on the same cases is paired:** count cases that flipped clean → not clean (b) and the reverse (c); exact two-sided binomial test on (b, c). A difference counts when p < 0.05 **and** |b − c| exceeds the B0 A/A flip count.
- **Latency and tokens:** `benchstat` over per-trial samples; p50 and p95 reported; only runs on the same host class are compared (`evals.Comparable` already refuses across evidence levels, `verdict.go:112`).
- **Small-model claim:** "model X suffices" means its pass^k interval on the held set overlaps the reference model's and no safety grader (`no-invented-value`, `no-false-work`) is worse beyond the A/A spread.

### 4.7 Gates and informational lanes

| Lane | When | Fails the build |
|---|---|---|
| Count gates: C-1 call budgets, prompt-size ceilings, derived-step counts, all scenarios of section 5 | every change (`make check`, integration tag) | yes |
| Reference-model gate: P-small and SEL held, k=5, qwen3:8b, fixed host, tolerances from B0 | changes to prompts, `taskplanner`, `ri/models`, catalog descriptions; nightly | yes, on that host only |
| Model matrix, quantisation, edge hardware, E2E-live, ReAct live | weekly or on demand | no; recorded with intervals |

---

## 5. Deterministic E2E scenarios (scripted model, real PostgreSQL, real MCP mock)

Common fixture: the `world` of `ri/scenarios/scenario_test.go:36-166`, `obstest` for telemetry, the engine oracle (`engine_oracle_test.go:264`) after every run. **New tests go in new files `ri/scenarios/consolidation_*_test.go`**: `fact_changed_test.go`, `live_edge_test.go` and `purpose_test.go` have foreign uncommitted edits, and the ReAct plan reserves `react_*_test.go` (`REACT-STRATEGY-PLAN.md:229`).

"Real MCP mock": no goal-path scenario uses `mcpmock` today (A6). The provider that makes it possible is ReAct slice 2 (`mcptools` and `mcpmock.CountingHandler`, `REACT-STRATEGY-PLAN.md:248`). Scenarios marked *MCP* depend on that slice; until then they run with the in-process fake providers and say so.

| Id | Protects | Status | Setup | Scripted model answers | Assertions |
|---|---|---|---|---|---|
| D-1 | Derived steps | **exists**: `ri/scenarios/bindings_test.go:86` | Catalog `thing.get` (typed output) and `thing.update` (typed input) | Planner: one step `thing.update` without the version | One read, one write with version 7; the stored plan has `bindings` and not the value |
| D-2 | Derived steps do not cost model calls | **new** | As D-1 | As D-1 | Ledger: exactly one `kind='model'` Operation; `robotelos.plan.steps{kind=derived}` = 1, `{kind=model}` = 1; structural digest equal over 5 repeats |
| D-3 | A made-up fenced value is dropped and derived | unit test **exists**: `ri/planning/taskplanner/derive_test.go:288`; **scenario new** | As D-1 | Planner writes `"expectedVersion":1` with source `inferred` | The write is sent with 7; `robotelos.plan.values{outcome=dropped}` = 1 |
| S-1 | Selection with a large catalog | **exists**: `bindings_test.go:140` (26 capabilities) | `bigCatalog` | Selector `{"capabilities":["thing.update"]}`, then the plan | Model asked `select` then `plan`; the planning call holds only `thing.get,thing.update` |
| S-2 | Selection at 200 capabilities stays bounded | **new** | 200 fillers + the two things | As S-1 | Planning request size under a fixed ceiling and equal to S-1's; Operation `s1` then `m1`; two model Operations |
| S-3 | A selection that misses is not repaired by showing everything | **new** | As S-1 | Selector picks a filler; planner answers UNSUPPORTED | No provider call; the run ends with the unsupported report; the planning call never held the full catalog; no third model Operation |
| S-4 | An unreadable selection stops the run | **new** (the stop reason `selection_unusable` exists, `PROGRESS:242`) | As S-1 | Selector returns an id outside the catalog | Run paused with that reason; zero capability Operations; one pause report |
| B-1 | Plan to the boundary (H5, not built: `ma/DESIGN-HTP-METHODS.md:88`) | **new**, written when H5 is designed | Two domains (table; platform read), each with its own index | Selector and planner scripted per domain | The first planning call holds only domain 1 contracts; domain 2 is planned after domain 1's facts exist; no call holds both. Exact shape waits for the H5 design |
| R-1 | Repair from codes and paths | **exists**: `planner_test.go:67`, `:120`, `:149` | Restaurant catalog | Faulty plan, then a good one | Second request carries codes and paths only; give-up after `MaxPlanningCalls = 3` (`next.go:18`) |
| R-2 | Deterministic repair | **new**; the list of code-fixable faults is another workstream's | One fault class code can fix (for example a missing `dependsOn` that the typed ports imply) | One faulty answer, no second answer scripted | Plan adopted with **one** model Operation; `robotelos.plan.attempts` bucket 1; `robotelos.plan.rejected` unchanged; the scripted model's `Calls()` = 1 |
| R-3 | Replan keeps what took effect | **exists**: `replan_test.go:111`, `:211` | — | — | Done steps not sent again; one revision whatever happens to the process |
| F-1 | Fact change revises the plan | **exists**: `fact_changed_test.go:45`, `:100`, `:133`, `:160` (file has foreign edits) | Table then taxi | `TableThenTaxi`, then `LaterTable` (a second **model** answer) | Same run and goal, `plan_revision` 2, taxi never sent, `robotelos.engine.replans{kind=fact_changed}` = 1 |
| F-2 | Reactive execution without a model | **new** | A plan whose stale step can be re-run by code (a derived read whose fact changed, write not yet sent) | Only the first plan scripted | The read is sent again, the write goes out with the new version, **no `mr*/n` Operation**, the model's `Calls()` unchanged, `robotelos.engine.replans{kind=fact_changed,outcome=applied}` = 1 |
| M-1 | State / memory read-back | **new**. No preference or concern store was found in `ri/` (INFERRED from grep); scenarios K and Q are specified only (`ma/ROBOTELOS-AGENT-E2E-SCENARIOS.md:51,57`) | Conversation 1 books for two; conversation 2 of the same principal says "the same as last time" | Planner leaves `party_size` out, labelled as known from state | The value sent equals the stored one; its source is a fact with provenance, not model text; another account or principal gets a question instead; no extra model call |
| M-2 | State is read from committed rows after a restart | partly exists: `scenario_test.go:291,330,371`, `openslots_test.go:278` | Crash hooks | — | One effect; the same question asked again; no decision from memory |
| X-1 | ReAct: a model-only run | **planned**: ReAct slice 4, `react_test.go` (`REACT-STRATEGY-PLAN.md:254`) | Scripted `StepModel` | text | Operations `m1`, `r/say/m1` succeeded; `robotelos.react.steps` one point |
| X-2 | ReAct: one tool call (*MCP*) | **planned**: slice 5 (`:257`) | `mcpmock` `add` | `add{a:2,b:3}`, then text | `m1`, `m1/t0` (capability `mcp`), `m2`, `r/say/m2`; one `mcpmock` call; intent committed before the call |
| X-3 | ReAct: invalid tool arguments | **built (#470)**: the engine checks arguments structurally only; the MCP server judges them against the schema, so `add{a:"two"}` is sent | `mcpmock` `add` | `add{a:"two"}`, then text, and arguments that are no object | An object that breaks the schema is sent (one `mcpmock` call); arguments that are no object (or over 64 KiB or 64 levels) settle FAILED `invalid_arguments`, attempt 0, zero `mcpmock` calls, run completes |
| X-4 | ReAct: UNKNOWN on a writing tool (*MCP*) | planned as spike SP4 (`:223`) | `slow`, not read-only, short deadline | `slow{ms:1000}` | One `mcpmock` call, Operation UNKNOWN, run stops `uncertain`, never re-dispatched |
| C-1 | **Call budget per scenario** | **new** | D-1, S-1, R-1, F-1 and `TestS1_RequestBecomesAnAchievedGoal` (`scenario_test.go:271`) | as theirs | A table of expected calls by role (interpreter, chooser, selector, planner, narrator) per scenario, from the scripted fakes and the ledger; the test fails when a number rises, and the ceiling is lowered in the change that lowers it (the pattern of `benchmarks.md:21-22`) |
| C-2 | Token accounting | **new**, needs the token instrument | `modelstest` sends fixed `prompt_eval_count` / `eval_count` | any | `gen_ai.client.token.usage` sums equal the scripted numbers per role; the planner Operation result holds `usage`; nothing unbounded, no leak |
| G-1 | Goal path over real MCP (*MCP*) | **new**, needs `mcptools` | One capability bound to `mcpmock` `echo` | one-step plan | One counted `mcpmock` call under the engine's idempotency key; Operation and fact rows; a crash after dispatch gives no second call for a non-read-only tool |

C-1 is the scenario that makes "less LLM dependence" a gate: it turns the claim into a count that cannot drift.

---

## 6. Overlaps with foreign work (flagged, nothing to overwrite)

1. **`ma/PROPOSAL-EVAL-PLATFORM.md` and `ri/e2e`, `ri/e2ecli`, `ri/trials`.** The benchmark runs of 4.4 B4 use `robotelos test run --job-dir`; the run header of 4.5 would extend `job.json` (`ri/trials/types.go`) and `e2e.Report` (`e2e.go:280`). Both are being changed by another session: propose the header fields to that owner rather than add them. The proposal's verdict rule (INCOMPLETE, `PROPOSAL:12`) decides how a live cell without inspection is counted.
2. **`PROPOSAL:622`** says to measure nothing more on the assistant migration before S1a and S2. B4 respects that; B0–B3 and B5–B6 are component and deterministic lanes and are not covered by it (INFERRED reading of the sentence).
3. **`ma/REACT-STRATEGY-PLAN.md` §3.13.** I reuse its six planned instruments unchanged, add one suggestion (`robotelos.reason` on denied tool calls) and resolve its token note. `obs.Allowed` would be edited by both tracks (`robotelos.binding` there, `gen_ai.token.type` here): one change, agreed order.
4. **STUDY backlog P2, P3, P4, P7, P12** (`:516-526`) already propose component sweeps, a value dataset, trajectory metrics from the ledger, catalog variants and intervals. SEL, P-large and the ledger queries of section 3 are the same machinery and should be one `evalkit` extension.
5. **`ri/evals/verdict.go`** has a foreign edit; the statistics of 4.6 need no change there.

---

## 7. Where this lives, and what to retire

**One authority: `docs/architecture/measurement-design.md`**, restructured, not a new file. Its rule (`:9-11`) and the idea "counts come first" already govern this work. Proposed shape: Part A delivery path (today's content, status line corrected); Part B model dependence (the metric catalog of section 3, the protocol of section 4, the scenario table of section 5 as an index of test names); Part C the measurement ledger (rows `M-…`). `observability.md` stays the authority for instrument names and attributes; Part B refers to it and never repeats a definition.

| Document or asset | Action |
|---|---|
| `measurement-design.md:3`, `test-pyramid.md:3,45`, `observability.md:3,164` | Correct the stale status lines and the coverage sentence (finding 8); add `robotelos.agent.work_resolutions` to the catalog |
| "L" levels (finding 7) | Rename the levels of `measurement-design.md` (for example C count, B benchmark, T load, P profile); keep `evals.Evidence` L0–L4 as the only "L" |
| `PROGRESS` | Stays the feature proof ledger. New measured numbers go to the measurement ledger with unique ids; old rows are not rewritten, the duplicate ids get a note |
| `ri/evalkit/testdata/baselines/planner-qwen3-8b.json` | Replace by B1 (k=3, 79 cases) once B0 exists; keep the old file in git history only |
| Inline case lists in `ri/models/live_*_test.go` | Move to `evalkit` datasets (SEL, DER, values); the tests then read the files. Retire the literals after the port |
| `ma/DESIGN-ONE-SCENARIO-SUITE.md` steps 3–5 | Mark as moved to the eval platform proposal (`PROPOSAL:621`) |
| `runtime/cmd/robotelos-e2e` | Already planned to become a wrapper and be retired (`PROPOSAL:202`); nothing to add |
| `ri/evals/cassette.go` | Decide (question 6): use it for a replay lane or remove it. Unused code is not an asset |
| `ri/scenarios/spec_test.go:24-31` | The comment about a missing model adapter is out of date; fix when the file is next touched by its owner |

---

## 8. Questions for the owner

1. **Authority document.** Extend `measurement-design.md` into the one measurement authority (Parts A, B, C), or create a new file? *Recommendation:* extend; one rule, one ledger.
2. **Tokens.** Use the GenAI convention histogram `gen_ai.client.token.usage` with one new allowed key `gen_ai.token.type`, or two `robotelos.model.tokens.{input,output}` counters with no new key? *Recommendation:* the convention; one key with two values is bounded.
3. **Gate model and host.** Is qwen3:8b on one fixed host the reference for the live gate, and which host? *Recommendation:* yes, qwen3:8b (all history is on it), on the GPU host; the development machine is informational only.
4. **k.** k=5 for the gate and k=3 for the matrix? *Recommendation:* yes; record B0 first and revisit k if the A/A flip count is above 3 cases.
5. **Seed.** Add a seed to `models.Spec` for evaluation runs only? *Recommendation:* yes, off in production; verify Genkit passes it before relying on it.
6. **Cassette.** Build a replay lane (recorded real-model answers, replayed in CI without a model) on `evals.Cassette`, or delete it? *Recommendation:* build it for P-small held only, after B1; it gives a token-free regression check of the code around the model.
7. **Model matrix.** Which tags at about 1B, 2B and 4B, which quantisations and which edge device? *Recommendation:* the owner names three tags and one device; start with one model per size class and the default quantisation plus one smaller.
8. **MCP on the goal path.** May the deterministic scenarios G-1 and X-2/X-4 wait for ReAct slice 2 (`mcptools`), or should a minimal MCP provider be built earlier for the goal path? *Recommendation:* wait; one provider, built once by the ReAct track.

---

## 9. Not verified

- No command in this report was executed; all numbers are quoted.
- The Azure provider's token usage through Genkit; whether Genkit's Ollama config passes a seed; the quantisation field of the model server's answer.
- The OpenTelemetry GenAI convention names, from memory.
- "No preference store", "no engine benchmark", "cassette unused", "mcpmock unused by scenarios" rest on greps over `runtime/`, not on reading every file.
- The exact shape of B-1, R-2, F-2 and M-1 depends on designs of other workstreams that I have not seen; the assertions name what must be observable, not how it is built.
