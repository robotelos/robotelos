# Task list: ReAct strategy (Skills + MCP tools)

> Status: PLAN | 2026-11-25 | Executed: task 1 (2026-11-29, not committed), task 3 (2026-11-29, not committed). Verified by reading the code on 2026-11-25: nothing of the ReAct runtime is built (`REACT-STRATEGY-PLAN.md` section 2). The other ticked boxes are owner answers, not work.

Derived from `REACT-STRATEGY-PLAN.md` (revision 5, 2026-11-25). **The plan is the specification; this file is the checklist.** If the two disagree, or the plan and an ADR disagree, stop and ask. Section and fact numbers below ("3.3", "fact 12", "D3", "SP3") refer to the plan. `OI<n>` is open item n of plan section 12. `ri/` stands for `runtime/internal/`. "Planning task N" and "stage 2 task S2-N" are tasks of `PLANNING-IMPROVEMENTS-TASKS.md`; "MT-N" is a task of `docs/architecture/measurement-design.md`, Part H.

Decisions are not restated here. They are in the ADRs the plan names: ADR 0020 (two strategies, separate and comparable), ADR 0021 (step executor and message set), ADR 0023 (directory, visibility, tenant isolation), ADR 0024 (ReAct on the Operation ledger), ADR 0025 (delegated credentials, Proposed), ADR 0028 (measurement). The roadmap that orders this work among the other tracks is `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`.

## Numbering (other documents cite these numbers)

| Ids | Meaning | Change against revision 3 |
|---|---|---|
| P0, P1 | Preparation | none |
| SP1 to SP4 | Spikes | none |
| 1 to 35, 16a | Slices of phases A to H | revision 5 replaces 12 by **12a** and **12b**; every other number means what it meant |
| 34a, 34b | Trace shape (one trace per run) | **new** in revision 5 |
| 36 to 40 | Phase I, comparability with `goal_task` | **new** in revision 4 |
| Z1, Z2 | Closing | none |
| D1 to D4, OI3, OI5, OI7, OI9 | Owner gates | same ids; new in revision 4: OI8, OI11 to OI14, OI16; new in revision 5: ADR24-OP4 |

Scenario ids of the consolidation's measurement report, for readers who come from the measurement authority (`docs/architecture/measurement-design.md`): X-1 is the first test of slice 4, X-2 of slice 5, X-3 the second test of slice 8 (and slice 29 for the Genkit adapter), X-4 is spike SP4 and the first test of slice 9. The ReAct suite of the benchmark protocol is the ten prompts of SP2.

## How to use this list (read once)

- Work **top to bottom, skipping a task whose "Needs" are not all ticked** (12b comes late on purpose). A task may start only when everything under "Needs" is ticked and every **OWNER GATE** it names is answered and recorded in the section "Owner gates". Tasks marked "Parallel with" may run in any order.
- Every task names its **files**, what it **needs**, its **owner gate** (or "none") and its **first failing test**. The first sub-box is always that test, written and seen red before any production code.
- Tick a task `[x]` **only when every sub-box of it is ticked**, the slice is committed, and you have appended the short commit hash to its line: `(abc1234)`. Never tick on intent. Never tick a sub-box for a check you did not run.
- If a task is blocked, leave it unticked and add `BLOCKED: <reason>` below it. If something differs from the plan (a file moved, a line number wrong), note `NOTE:` below the task and carry on only if the change is small; otherwise stop and ask.
- Keep this file current in the same commit as the slice it ticks (only this file's own line changes).

### Definition of done for every slice (the sub-boxes of each task stand for these)

1. **Red.** Write the slice's first test (named in the task), run it, paste the failing output into your report. The failure must be the missing behavior, not a compile error in an unrelated file.
2. **Red (telemetry).** Write the slice's telemetry test (`runtime/internal/testsupport/obstest`), see it fail. Slices that say "telemetry: none" skip this.
3. **Green.** Smallest change that passes both; paste the passing output.
4. **Boundaries.** The diff (a) reads or writes no capability list, capability contract or planner catalog (O2); (b) adds no natural-language string to Go code, in any language (O12); (c) adds no per-agent or per-release value to process configuration and needs no restart to take effect (R-DYN); (d) creates no `robotelos.react.*` instrument for a quantity a shared instrument already records (plan 3.14).
5. **Gate.** `./scripts/check.ps1`; the coverage command for the touched package (new files 75 % or more, new packages 80 % or more, no floor lowered, no exclusion added).
6. **Headers and tree.** `pwsh scripts/license-headers.ps1 -Fix`, then `git status`: it touched only your files.
7. **Review.** Read-only review of the slice's diff by the project's `reviewer` agent (when available) against the plan and the code review rules of `AGENTS.md`; valid findings fixed, affected checks rerun.
8. **Commit.** `git add <your paths>` (never `-A`), one commit; the message ends with the attribution line your session prescribes.
9. **Report.** Plan outcome, files, review findings and what became of them, exact commands and results; nothing claimed that was not run.

At the end of each phase: `make check` (needs `$env:DOCKER_HOST='npipe:////./pipe/docker_engine'` and a container engine), and the phase's row in `ROBOTELOS-AGENT-PROGRESS.md` with the commands that were run as proof.

### Binding requirement R-DYN (plan 1a)

A rollout, promotion, canary change or rollback of an agent **never requires a redeployment or restart of the gateway or the engine**. Per-agent and per-release data is read at run time from the release store; process configuration holds platform-wide limits only. Anything the process cannot run is refused at admission as `Blocked` with a reason. Tasks 14, 16a, 18 and 24 carry the tests; if any task would need a restart to take effect, stop and ask.

### Binding boundary O2 (plan section 3, ADR 0020)

`react` uses Skills and MCP tools only. It never sees semantic capabilities, typed ports or the capability catalog, and it shares no catalog, provider key, input format or policy check with them. Shared (owner decision O14): the connection layer (MCP server resource and binding, serving connection row, secret resolver, `mcpclient`, the runner of one call in `ri/mcpconn`), the engine below the strategy and the measurement of phase I. If a task seems to need more, stop and ask.

### Hard rules (the plan's "never" list)

Never run a tool before its Operation is committed; never re-dispatch a `DISPATCHING` or `UNKNOWN` writing Operation; no hard-coded natural-language text or word lists in Go; no tool, server, model or account name on a metric; no arguments, results, prompts or credentials in logs or traces; every row has `account_id`; no Genkit tool loop, skills middleware or MCP plugin; no `git add -A`; never commit another session's files, `robotelos.exe` or `api/proto/robotelos-buf.exe`; stop and ask when a slice passes about 300 changed lines.

Commands (PowerShell, repository root; once per shell `$env:DOCKER_HOST='npipe:////./pipe/docker_engine'`):
- unit `go test ./<pkg>/ -run '<Test>' -count=1`; integration `go test -tags=integration ./<pkg>/ -run '<Test>' -count=1`
- coverage `go test -tags=integration -covermode=atomic -coverprofile="$env:TEMP\cover.out" ./<pkg>/; go tool cover -func "$env:TEMP\cover.out"`

---

## Owner gates (answers needed; the agent never decides these)

A gate is ticked by recording the owner's answer and its date on the line, in the same change that records it in the plan. An open gate keeps the planner's recommendation (plan sections 4 and 12); a recommendation is not an answer.

- [x] **D1** `AgentDirectory` over the data plane's release store. ANSWERED 2026-11-25 with extra requirements: tenant isolation by the caller's token, a client names a public agent, personal agents only for their owner, a `public`/`internal` visibility scope (plan 4; ADR 0023). The rule for existing agents is O3: team agents with an active rollout become `public`. Added task 16a. Unblocks 17, 18.
- [x] **D2** ANSWERED 2026-11-25: no approval queue across runs; each run its own approval card; sequential within a run; waiting runs count toward the limit of five open runs (ADR 0024 decision 9). Unblocks 20 to 23. *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): the limit of five open runs goes, so waiting runs no longer count toward it. The answer stays as recorded. Until built, the code still has the limit.*
- [x] **D3** ANSWERED 2026-11-25: the claim is given back after every external call; no heartbeat in round one (ADR 0024 decision 5). Unblocks 4.
- [x] **D4** ANSWERED 2026-11-25, changed (D4-fix): one trace per run with attempt links (ADR 0024 decision 10). Tasks 34a, 34b, 34.
- [ ] **ADR24-OP4** OPEN (ADR 0024 open point 4): where the run-level trace context is kept between claims. Recommendation: one additive, nullable column on `robotelos_engine_runs`, written at submit. Blocks 34b.
- [x] **OI3** ANSWERED 2026-11-25 with D2: waiting runs count toward the limit of five open runs. (Whether a run stopped as `uncertain` should stop counting later is not decided; `ABANDON` clears it.) *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): the limit of five open runs goes, so waiting runs no longer count toward it. The answer stays as recorded. Until built, the code still has the limit.*
- [x] **OI5** ANSWERED 2026-11-25: the release tables are in the database the gateway and engine application roles connect to; variables `ROBOTELOS_GATEWAY_ENVIRONMENT`, `ROBOTELOS_ENGINE_ENVIRONMENT`. Unblocks 15.
- [ ] **OI7** OPEN. Recommendation: accept and document the `robotelos.approvals.open` drift in round one. Blocks 21.
- [ ] **OI8** OPEN, only if SP3 fails for keys. Recommendation: a process-wide key per provider. Blocks 25.
- [x] **OI9** ANSWERED 2026-11-25: slice 19 is required (ADR 0023 decision 3).
- [x] **OI11** ANSWERED 2026-11-29: "binding" in the ReAct names for the tool provider key is renamed to "Tool" (`steps.Invoke.Tool`, input object `tool{kind,...}`, constant `ToolKindMCP`, metric key `robotelos.tool.kind`, `obs.KeyToolKind`; the obs constant arrives with task 2).
- [ ] **OI12** OPEN in the measurement authority (its question 7), not here: whether run-level metrics carry the strategy. Its rule today is no; this list follows it. Blocks nothing.
- [x] **OI13** ANSWERED 2026-11-25 (O12-fix): codes with client-side localisation (planning task 29). Slice 21 does not extend the fixed labels.
- [x] **OI14** ANSWERED 2026-11-25 (O14): the connection layer is shared; catalog, provider key and policy check are not; both strategies run against one MCP mock once ADR 0019 stage 2 exists (stage 2 tasks).
- [x] **OI16** ANSWERED 2026-11-25 (O3-fix): an existing personal agent with an active rollout becomes `public`; its owner rule is unchanged.

OI15 (where R-DYN lives) needs no answer any more: ADR 0023, decisions 1 and 2, carries it.

## Preparation

- [ ] **P0** Read the files of plan section 11, step 2, in order. Run `git status` and `git log --oneline -5`; write down which dirty files are foreign (fact 17). Confirm branch `feat/goal-agent-unified`. Files: none. Needs: none. Owner gate: none.
- [ ] **P1** Run `./scripts/check.ps1` once on the untouched tree; record the baseline result (red or green) in your report so later failures are attributed correctly. Files: none. Needs: P0. Owner gate: none.

## Spikes (tests only, at most two hours each; report the output; keep the test only if it is a useful conformance test)

- [ ] **SP1** Schema passthrough (plan 5). Files: `ri/models/tools_test.go`. Test: a tool whose schema has a nested object, `anyOf` and `$schema` reaches the fake chat server unchanged for Ollama and the Azure path. Pass: `tools[0].function.parameters` equals the schema. Fail: tell the owner; slice 29 strips to a documented subset. Needs: none. Before 29.
- [ ] **SP2** qwen3:8b tool reliability. Files: a live test in `ri/models`. Test: 10 fixed prompts against `add`, `ROBOTELOS_EVAL_OLLAMA_URL`. Pass: at least 8 valid tool requests. Fail: slice 35 is informational only. Record the result as a row of the measurement ledger. Needs: none. Before 35.
- [ ] **SP3** Per-request model and key in Genkit. Files: `ri/models` test. Test: two calls, one instance, two fake servers; each sees its own model name and `Authorization`. Fail: stop slice 25 and ask (**OWNER GATE: OI8**). Needs: none. Before 24.
- [ ] **SP4** (optional) Lease and long call. Files: `ri/suites/scenarios/react_fault_test.go`. Test: `Lease` 300 ms, tool `slow` 1 s non-read-only, D3 in place; one mcpmock call, Operation `UNKNOWN`, run stops `uncertain`; with `Lease` 2 s it completes. Needs: 9. After 9.

---

## Phase A: walking skeleton

- [x] **1. Message set and `react.Next`.** Files: new `ri/steps/{steps.go,steps_test.go}`, new `ri/react/{next.go,next_test.go}`; `internal/architecture` (one rule). Needs: none. Owner gate: none (answer OI11 first if the names are to change). Parallel with 2, 3, 6, 11, 13, 26. (0cc2f1dc)
  - [x] red (first failing test) `TestNextAsksTheModelThenRunsItsToolThenAsksAgainThenAnswers`; then `TestStepTenComesAfterStepNine`
  - [x] red: architecture test in `internal/architecture`: `ri/steps` and `ri/react` do not import `ri/planning/taskplanner` or `ri/capabilities`, and `taskplanner` does not import them (ADR 0020, verification)
  - [x] telemetry: none (pure packages)
  - [x] green; pure, no I/O, no clock; coverage of the two packages 85 % or more
  - [x] boundaries, gate, headers, review, commit
  NOTE (2026-11-29): committed as 0cc2f1dc. `Invoke.Input` is exactly `{tool:{kind,server_id,server_version_id,server,name,tool_version_id}, read_only, timeout_ms, agent_id, release_digest, arguments, call_id}` (`steps.ToolInput`, read with `steps.DecodeToolInput`, which refuses any other field); the deadline of ADR 0024 decision 2 is `timeout_ms`.
  NOTE (2026-11-29): until slice 29 adds the model-visible names, `Next` matches a request against the pinned tool `name`; no match, or the same name on two servers, is `not_linked`. The `flag` member of a request is not read yet. The step limit is slice 7.
- [x] **2. `mcpconn` and `mcptools`: the shared MCP runner and ReAct's tool provider (key `mcp`).** (c9d6bd28, 1a488457) Files: new `ri/mcpconn/{runner.go,runner_test.go}` (imports neither strategy), new `ri/mcptools/{provider.go,telemetry.go,provider_test.go}`; `ri/mcpmock/mcpmock.go` (counting handler); `ri/obs/obs.go` (`KeyToolKind`); `internal/architecture` (rule for `ri/mcpconn`). Needs: none. Owner gate: none (OI11 before it if the names are to change). Parallel with 1, 3.
  NOTE (2026-12-01): split into 2a and 2b.
  - 2a, the shared runner (`ri/mcpconn`, the counting handler in `ri/mcpmock`, the architecture rule):
    - [x] red (first failing test) `TestRunnerCallsTheToolAndReturnsItsText`
    - [x] green; coverage of `ri/mcpconn` 80 % or more
    - [x] boundaries, gate, headers, review, commit (c9d6bd28)
  - 2b, ReAct's provider and its telemetry (`ri/mcptools`, `obs.KeyToolKind`):
    - [x] red (first failing test) `TestProviderCallsTheToolAndReturnsItsText`
    - [x] red telemetry `TestAToolCallLeavesASpanWithoutItsArguments` (span `execute_tool`, no leak)
    - [x] green; `Lookup` reports not found; coverage 80 % or more; `go test ./runtime/dataplane/mcpconn/ ./runtime/dataplane/mcptools/ ./internal/architecture/ -count=1`. Moved to task 15: "registered under key `mcp`" and "not entered in the capability catalog".
    - [x] boundaries, gate, headers, review, commit (1a488457; gate evidence in the commit message)
    NOTE (2026-12-02): "registered under key `mcp`" is deferred to the compose-registration task (task 15), which will have a named test that `Providers[steps.ToolKindMCP]` is a `*mcptools.Provider`.
    NOTE (2026-12-02): the boundaries: `TestMCPToolsImportsOnlyWhatItMay` (exact module imports; `ri/mcptools` and `ri/reactagent` are banned from the goal path in `TestGoalPathDoesNotImportStepsOrReact`), and `TestAToolCallLeavesASpanWithoutItsArguments` asserts no unbounded metric attribute. Gate, headers, review and commit are done (1a488457).
  NOTE (2026-12-01), owner decision: until task 10 every tool call failure is recorded as unknown, and the provider never forwards `mcpclient.ErrRefused` as `engine.ErrRefused`.
  NOTE (2026-12-02): one engine environment per engine (the provider is constructed with it). Credentials, the deadline (`timeout_ms`), the error mapping and the compose registration are later tasks. `CallResult.Structured` is dropped for now: the output is `{text}` or `{is_error,text}`.
- [ ] **Engine refactoring phases R0 to R3** (owner decision 2026-12-02; R0 to R2 before task 5, R3 after task 5). Each phase is its own local commit with a plan check, a failing test first, the full gate and an acceptance review. Task 5 needs R0 to R2. Not wanted: event sourcing, repository layer, command bus, chain of responsibility over `step()`.
  - [x] **R0 safety net** (`runtime/dataplane/engine`): a test for the `AfterDispatch` hook (no test sets it today); a characterization test of the capability path's shutdown behaviour (`record()` has no shutdown check, unlike `recordModelCall`); one test that PostgreSQL strings scan into a named Go string type.
  - [x] **R1 named states**: add `StateCancelled` and run and wait status constants; a Go test that compares the constants with the CHECK lists of the database (SQL strings keep their literals); replace the Go literals file by file (`engine.go` first); last, a named type.
    - [x] R1a to R1c: `steps.StateCancelled`, unexported run and wait status constants in `ri/engine/states.go`, `TestStateConstantsMatchTheDatabaseChecks` (per column, both directions, scoped to the schema), Go literals replaced by meaning. Left on purpose (other domains): `approvals.go` command outcomes (350, 352, 361), `engine.go` decline codes (542, 585), `stop.go` stop code, `types.go` provider outcome, `workitems.go` WorkItem status (93, 118). `ri/inspect` is untouched (adding EXPIRED and SUPERSEDED would change its counts).
    - [x] R1d, the named types `steps.OpState` (typed `steps.State*` constants, shared with react) and `engine.RunStatus` for `op.State` and `runState.Status`. The measured compile fallout was small (11 files, plain conversions; no `case string` on a state), so no owner check was needed. Wait statuses stay untyped. The state values are pinned by `TestStateConstantsMatchTheDatabaseChecks`; `steps/opstate_test.go` pins the type and UNKNOWN only.
  - [x] **R2 one shared send helper** (done, accepted; `markDispatching` and `sendMarked` in `runtime/dataplane/engine/send.go` and `engine.go`, span state pinned by `dispatchspan_integration_test.go`) (a function, not an interface) for `engine.dispatch` and `dispatchStep` (`stepper_model.go`); decode, admission and provider lookup stay outside; the crash tests (stepper, stale state, hardening, retry pause; they need Docker) are the proof. The shutdown behaviour of the capability path stays UNCHANGED (owner decision); changing it is a separate later change.
    - NOTE (2026-12-02): admission runs inside the send closure (it uses the call context), not outside as first planned; a refusal is recorded with `record` as FAILED, ends no span and fires no hook, as before. Four small deltas were accepted: no span for the no-provider case (it was never ended), one error text, a wrapped marshal error, no `endOnStop` at the `model.step` guard. Open follow-ups: the span test has no zero-span cases (admission refusal, no provider), and an admission refusal still starts a span that is never ended (older than this change).
  - [ ] **R3 after task 5**, once react has tools: move the goal path into its own method set with react's signature, then maybe a strategy seam with a shared run context; maybe telemetry as a provider wrapper and a shared helper for the six command queues.
  - Follow-ups noted at 2b: coverage floors for `mcpconn` and `mcptools` in `.testcoverage.yml`; harden the assertions of `provider_test.go`; the discarded loopback result at `runtime/dataplane/engine_role.go:143` (possible plaintext-token issue, unverified).
- [x] **3. `conversation.say`.** Files: new `ri/goalagent/{sayer.go,sayer_integration_test.go,main_integration_test.go}`. Needs: none. Owner gate: none. Parallel with 1, 2. (2048cc18)
  - [x] red (first failing test) `TestSayPostsTheTextOnceWhenInvokedTwice` (PostgreSQL); do not edit `ri/goalagent/agent.go`
  - [x] red telemetry: no leak of the text in spans
  - [x] green; boundaries, gate, headers, review, commit
  NOTE (2026-11-29): committed as 2048cc18. The gate did not pass in one run on this machine: time limits in untouched packages under parallel load; each package passed in one of two runs; coverage floors 91.4 %, vet and lint passed. The constants are those of task 1 (`steps.CapModelStep`, `steps.CapSay`, `steps.ToolKindMCP`); there is no `ri/engine/steps_caps.go`. `goalagent.Sayer` is not registered in compose yet (task 4). It refuses (`goalagent.ErrForeignConversation`, which wraps `engine.ErrRefused`) an input that does not name the conversation of the call, or a call without an account, before it touches the store.
  NOTE (2026-11-29), open follow-up: `goalagent.Reporter` (`conversation.post`) has the same account check gap: it writes to the `conversation_id` of its input without comparing it with the call. Not changed here.
- [x] **4. Step executor: a model-only run.** Files: new `ri/engine/{stepper.go,stepper_model.go,telemetry_steps.go}`; `ri/engine/{submit,types,engine}.go`; `ri/compose/compose.go`; new `ri/scenarios/{react_world_test.go,react_test.go}`. Needs: 1, 3. Owner gate: none (D3 answered). (e602119e, 7e07175c)
  - [x] red (first failing test) `TestAReactRunWithoutToolsPostsTheModelsAnswer`
  - [x] red telemetry `TestAReactRunCountsItsStepsAndLeaksNoText` (steps histogram, spans under `robotelos.run.process`, one log record per decision; the shared `robotelos.engine.runs{outcome=completed}` counts the run, plan Unverified 15)
  - [x] green; the diff in `engine.go` is the single insertion of plan 3.2; a run with empty `Strategy` behaves as before; a run whose admitted agent is not `react` stops and sends nothing
  - [x] whole `ri/scenarios` package passes; boundaries, gate, headers, review, commit
  NOTE (2026-11-29): `react.Next` must stop (`operation_key_conflict`) when `steps.ModelKey(k+1)` exists with a capability other than `model.step` (today it asks for that key again, and the idempotent key would loop), with a test in `ri/react`.
  NOTE (2026-11-29): `conversation.say` takes `event_id` from its input, so the step executor must derive `event_id` from the Operation key. A retry of one Operation then posts one message.
  NOTE (2026-11-29): split in two. **4a** (in the working tree, not committed): `engine.Request.Strategy`, `engine.Agent.{Strategy,React}`, `engine.Config.StepModel`, the insertion in `Engine.step`, new `ri/engine/{stepper.go,stepper_model.go}`, the `ri/react` key conflict guard, `effectsOf` leaves out `conversation.say`, and `ri/scenarios/{react_world_test.go,react_test.go}` (the test world builds the engine with `engine.New`, not compose). Besides the insertion, `engine.go` also scans the stored `result_digest` in `load()` (the input of a model step names what it follows by that digest). An Invoke fails closed in 4a (the run stops, nothing is sent; task 5 replaces it). **4b**: telemetry (`telemetry_steps.go`, the red telemetry test above) and the registration in `ri/compose/compose.go`. The startup check Lease >= timeouts + 15 s moves to the task that enables react in the engine role.
  NOTE (2026-11-29), 4a admission: `Config.Agents.Admit` runs before the first model step and on every later pass until the answer is posted. An error that wraps `engine.ErrRefused` stops the run once (`r/stop/not_allowed`, PAUSED, no model call, nothing posted); every other error is retried with the claim released (nothing sent, the run stays RUNNING). This deliberately differs from the goal path, which records every Admit error as a permanent FAILED Operation (`engine.go`, the `o.Kind == "model"` branch of dispatch). Once `r/say/m<k>` has SUCCEEDED, the run completes without asking for the agent (`react.Next` is decided first with an empty spec, which reaches only tool calls), so a refusal that arrives after the answer was posted does not pause it. Tests: `TestAReactRunRetriesATransientAdmissionFailureAndPostsOnce`, `TestAReactRunWhoseAgentIsRefusedStopsOnce`, `TestAReactRunRefusedAfterPostingCompletes`.
  NOTE (2026-11-29), 4a review fixes: (1) an unfinished Operation other than `model.step` (an answer AUTHORIZED, DISPATCHING or UNKNOWN) is advanced before admission is asked, so a refusal after a crash while posting neither posts twice nor pauses the run; sending it gives the claim back (D3), settling it by `Lookup` goes on in the pass; an unfinished model step still waits for admission. Test: `TestAReactRunRefusedAfterACrashWhilePostingCompletes`. (2) A further accepted `engine.go` change: `dispatch` never sends a `model.step` Operation to the planner model; after the DISPATCHING mark it records a permanent FAILED (a bare error would release the run with a retry forever). Test: `TestDispatchNeverSendsAModelStepToThePlanner`. (3) Two engines on one model step: `TestAReactModelStepThatOutlivesItsLeaseIsAnsweredOnce` (red when `record` drops its `attempt = $3` filter; the epoch fence in `commit` is not reached in that ordering, because the late engine only records and then gives the claim back) and `TestStaleModelStepDispatchAsksNothing` (red when `dispatchStep` drops `state = 'AUTHORIZED'`).
  NOTE (2026-11-29), open, to be revisited: a `conversation.say` left UNKNOWN without `Lookup` evidence pauses the run as `unknown_outcome`, although a repeat would be safe because the message is idempotent by `event_id`.
  NOTE (2026-11-29), open: plan 3.5 says the step executor does not call reconcile, but `stepper.go` reaches it through `advanceOp` (an Operation that is not AUTHORIZED is advanced by the goal path's evidence and retry rules). Either the plan or the code changes.
- [x] **5. Step executor: one tool call.** Files: `ri/engine/stepper.go`, new `ri/engine/stepper_invoke.go`; `ri/scenarios/react_test.go`. Needs: 2, 4. Owner gate: none. Parallel with 6.
  - [x] red (first failing test) `TestReactRunCallsOneToolAndPostsTheAnswer` (intent committed `AUTHORIZED` before the call: hook `AfterIntent` sees zero mcpmock calls)
  - [x] red telemetry (P2) (`robotelos.react.tool.calls{robotelos.tool.kind=mcp,outcome=ok}`, the shared `robotelos.engine.operations{capability=mcp,state=SUCCEEDED}`, `execute_tool` child span; no ReAct duration histogram, plan 3.14)
  NOTE (2026-12-02), package P2 follow-up: the counter knows the outcomes ok, error_result, unknown and refused; plan 3.13 also lists denied and rejected (with a reason on denied). Once task 8 stores a denied call as FAILED, this code would count it as refused: task 8 must extend the mapping.
  NOTE (2026-12-02), package P2: the counter is created in `telemetry_steps.go` and recorded next to `tel.operation` in `recordTx` and `setState` for capability `mcp` only. Outcomes (closed set of plan 3.13): SUCCEEDED is `ok`, or `error_result` when the stored `steps.ToolOutput` has `is_error`; UNKNOWN is `unknown`; FAILED is `refused`: most FAILED `mcp` records are not-sent cases, but not all (see gap 3). Tests: `TestAToolCallLeavesItsCounterAndNoContent`, `TestAToolThatAnswersWithAnErrorIsCountedAsAnErrorResult` (scenarios), `TestAToolCallIsCountedByItsOutcome`, `TestAToolCallThatIsUnknownAndThenSucceedsIsCountedTwice`, `TestAnotherCapabilityIsNotCountedAsAToolCall` and, in `reacttoolcalls_setstate_integration_test.go`, the `setState` sites (crash recovery, abandonment, cancelled and model-step cases, stale and fenced changes, a corrupt stored result) (engine); the goal run test asserts no `robotelos.react.tool.calls`. The `execute_tool` span is a child of the `robotelos.operation mcp` span, which is a child of the `robotelos.run.process` span (not a direct child of the process span).
  NOTE (2026-12-02), P2 gaps: (1) a CANCELLED tool call is not counted. (2) `recordTx` accepts UNKNOWN to SUCCEEDED, so one call can be counted twice (`unknown`, then `ok`); the counter counts outcomes reached, not calls; pinned by `TestAToolCallThatIsUnknownAndThenSucceedsIsCountedTwice`. (3) The FAILED to `refused` split is coarse by design: no finer reason is claimed, and some FAILED `mcp` records may have been sent: `settleEffect` (`abandon.go`) and `reconcile` (`engine.go`) set an UNKNOWN or DISPATCHING call to FAILED ("no provider to ask for evidence") when no provider is left to ask; such a call counts `refused` after `unknown`. Pinned by `TestAbandoningAToolCallCountsUnknownThenRefused` and `TestCrashRecoveryOfAToolCallCountsUnknown`. (4) `reconcile` sets UNKNOWN again on an Operation that is already UNKNOWN (the default branch of the `OutcomeProvider` case), which would count `unknown` twice; only an `OutcomeProvider` reaches it and `mcptools.Provider` is not one, so there is no test; revisit if it becomes one.
  - [x] green; no `Call.Tool` field on `engine.Call`; boundaries, gate, headers, review, commit (74643c44, 34caffda, 3b14aa6d, 5aee5b39, c0786308, e626257c and the P3b2b commit). The full gate never ran green in one go: coverage floors 91.4 %, make vet and make lint pass; only the untouched voice/datalane failed under load and passes alone.
  NOTE (2026-12-02), package P3a1 delivered: `ri/scenarios/react_fault_test.go` pins the crash behaviour of a tool call against the real mcpmock server: `TestACrashAfterTheIntentSendsOnce`, `TestARestartedRunDoesNotRepeatADispatchedWritingCall`, `TestAReadOnlyUnknownCallPausesTheRunToday`, `TestARestartAfterTheToolResultPostsTheAnswerOnce`. The claim is at most one call per operation key; no idempotency key reaches the MCP server. Not tested: a crash between `markDispatching` and the send (no hook sits there).
  NOTE (2026-12-02), package P3a2 delivered: `TestATakeoverDuringAToolCallDoesNotRepeatTheCall` (engine A held inside the call by a gate, its claim expires, engine B pauses the run and does not call again). Known gap, pinned as today's behaviour: `recordTx` records a result whatever the epoch (design: asks only for attempt 1 and state DISPATCHING or UNKNOWN), so the late result of the taken-over engine turns UNKNOWN into SUCCEEDED; but that result does not resume the PAUSED run (only the abandon branch does), and the one call is counted twice in `robotelos.react.tool.calls` (unknown by B, ok by A). Task 9 decides whether a late SUCCEEDED resumes the run.
  NOTE (2026-12-02), package P1 delivered: a linked tool call is committed AUTHORIZED as Operation `m<k>/t<i>` with capability `mcp` (`stepper_invoke.go`), sent through the shared `dispatch` path to `Providers[steps.ToolKindMCP]` once the agent is admitted (an AUTHORIZED `mcp` Operation is skipped by the pre-admission loop, so a refused agent sends no call), and the claim goes back after the call. `steps.ToolOutput` replaces the output type of `mcptools`. `StepRequest.ToolResults` carries the settled results to the step model; the models adapter renders them since task 11a (as tool-call and tool-response messages, never in the system frame). An unknown tool (`not_linked`, `Invoke.Local`) still stops the run with `tool_not_supported` until task 8. A transport failure of the call is UNKNOWN and goes through `reconcile` (the open point of plan 3.5 above). Not done in P1: the counter `robotelos.react.tool.calls`, the `execute_tool` span checks (package P2) and fault tests (package P3), so the boxes below stay open.
  NOTE (2026-12-02), package P1 follow-ups: (1) a FAILED tool call is dropped by `toolResultsOf` (`stepper_invoke.go`) and not told to the model, although plan 3.5 says it is; `toolresults_test.go` (case `m1/t2`) pins today's behaviour; the telling belongs to the error mapping (task 10). (2) The stored error text of a corrupt result keeps the encoding/json message (`stepper_model.go`), which `mcptools` avoids on purpose.
  NOTE (2026-12-03): package P3b1 delivered, in `runtime/internal/scenarios/react_fault_test.go`. `TestShutdownDuringAToolCallLeavesTheCallDispatching` pins that shutdown during a tool call leaves the row DISPATCHING/1 without a result (the cancelled context ends the call and `recordTx` fails at BeginTx; `record` has no shutdown check, unlike `recordModelCall`; owner decision: the capability path stays as it is, a change is a separate later change), and that a restarted engine sets UNKNOWN and pauses ("cannot safely be repeated") without a second call. `TestACancelledRunSendsNoToolCall` pins that a cancelled run with an AUTHORIZED tool intent sends no call (CANCELLED, run CANCELLED). `TestAPausedRunWithAToolIntentIsNotResumedByARestart` pins that a run paused under refused admission is not resumed by an engine started after admission is allowed again and sends no call. No claim about what an MCP server did with a call it received.
  NOTE (2026-12-03): package P3b2a delivered: `TestDuplicateDeliveryOfOneToolOperationIsOneCall` in `runtime/dataplane/engine/duplicatetool_integration_test.go`.
  NOTE (2026-12-03): package P3b2b delivered, in `runtime/internal/scenarios/react_fault_test.go` with a test-only option in `react_world_test.go` (`mcpOption`: `withMCPLimits`, `withMCPServer`). `TestATransportFailureIsUnknownAndPausesTheRun`: case `hijack` (the server counts the `tools/call` of echo, then closes the connection with no response) ends UNKNOWN/1 with no result, the run PAUSED ("cannot safely be repeated"), one call at the server and none after; case `closed_server` pins that a call that never left is also UNKNOWN today (owner decision 2026-12-01; task 10 maps a call refused before sending to FAILED/refused, and this case changes then). `TestAToolErrorResultIsRecordedSucceededAndTold`: the `fail` tool is SUCCEEDED/1 with a stored `is_error` output, the next step is told `IsError` and the text, the run completes. With P3 delivered, no further box of task 5 was ticked: the first red box has no recorded red evidence and the last box needs the green gate, review and commit.
- [x] **6. Models adapter, prompt, earlier turns.** Files: new `ri/models/{react.go,react_test.go}`, new `ri/prompts/files/react.md`; `ri/models/{tools,config}.go`; `ri/prompts/prompts.go`; `ri/engine/submit.go` (history). Needs: the `StepModel` type from 4. Owner gate: none. Parallel with 5.
  - [x] red (first failing test) `TestReActStepSendsEarlierTurnsBeforeTheNewMessage`; then `TestAFinalStepSendsNoTools`, `TestTheRequestOfAReactStepHoldsNoCapabilityIdAndNoContractText` (ADR 0020, verification)
  - [x] red telemetry (`robotelos.model.calls{role=react}`; no prompt text in a span)
  - [x] green; the system frame is the template, no wording in Go; `models` coverage not below its measured value
  - [x] boundaries, gate, headers, review, commit
  NOTE (2026-11-29, updated 2026-11-30): the Azure path (`openai-go` under `compat_oai`) retries by default. Retries are off for `react` only: the same Genkit instance registers a second plugin `azure-react` (`compat_oai.OpenAICompatible` with `WithMaxRetries(0)`, `ri/models/azure.go`); interpreter, narrator and planner keep `azurePlugin` unchanged. Ollama has no retries. Test: `TestAReactCallIsSentOnceAndOtherRolesKeepTheirRetries`.
  NOTE (2026-11-30): `Agent.Model` and `Agent.Parameters` of the release are ignored: the owner chose one process-wide model (`ROBOTELOS_MODELS_REACT`) on 2026-11-30. `NeedReAct` exists in `ri/models/config.go`; the wiring in the data plane stays with task 15.
  NOTE (2026-11-30): the step adapter offers no tools, so `TestAFinalStepSendsNoTools` gains meaning only when a later task offers tools to a non-final step. Offering the tools of a release to the model has no named task yet.
  NOTE (2026-11-30): committed as ad4a113f after `make check` passed on its third run.
- [ ] **Phase A gate:** `make check` green; plan outcome written; ledger row added.

## Engine hardening: agreed design

Applies to both strategies. Part one (the rules marked built, except the retry pause) is built in f4febd89; the retry pause is built after it.

| Rule | State |
|---|---|
| Each model call of a run ends after 60 s. A timeout is a failed call: `UNKNOWN`, asked again up to the usual three attempts. A report of the system has the same 60 s over all attempts of its writing; progress lines keep their own 20 s. | built |
| The lease is 75 s by default, and the engine role refuses less than the model timeout plus 15 s. It covers one call, not a whole goal-path pass with several calls. | built |
| After a failed call the pause before the retry is 1 s, then 5 s, stored on the run in `wake_at`; no pause after a refusal or the last attempt. Limit: while a model call waits for its retry only `ABANDON` acts at once; other commands wait until `wake_at` (normally at most 5 s; up to 30 s if a pass failed and fell back to the release's error delay). | built |
| A model answer that arrived is saved at shutdown, within 5 s. A shutting down engine gives its claim back, so a restarted one does not wait for the lease. | built |
| A person's stop (`ABANDON`) is looked for every 500 ms while a call is in flight. | built |
| Database round trips are measured first, then reduced: a `react` run no longer reads what only the goal path uses (counts below). | built for these reads; no caching, merged queries or schema change |
| Final admission refusals stay with task 12a. | not part of this step |

Known limit: a model call that a shutdown cut off still counts as a used attempt.

Measured round trips of the engine's database handle for a one-step run, from after submit to `COMPLETED` (`runtime/internal/suites/scenarios/react_roundtrips_test.go`; driven by `RunOnce`, so idle claims and the stop watcher's polls are not in them). They count statements and transactions and claim nothing about speed.

| Run | Queries | Execs | Begin | Commit | Rollback |
|---|---|---|---|---|---|
| `react`, one-step answer, before | 70 | 15 | 7 | 7 | 0 |
| `react`, one-step answer, after | 28 | 15 | 7 | 7 | 0 |
| goal, one step, before and after | 125 | 29 | 12 | 12 | 0 |

## Phase B: loop safety (7 to 10 parallel after 5)

- [x] **7. Step limit and forced final answer.** Files: new `ri/react/{budget.go,budget_test.go}`; `ri/engine/stepper.go`; new `ri/scenarios/react_budget_test.go`. Needs: 5. Owner gate: none.
  - [x] red (first failing test) `TestAtTheStepLimitTheModelAnswersWithoutTools`; then `TestAToolRequestInTheFinalStepEndsTheRunWithAReport` (slice A ebf0d885: pure rule in `ri/react/budget_test.go`; slice B 938cc46e: six scenarios in `react_budget_test.go`)
  - [x] red telemetry (`robotelos.react.stops{reason=final_forced}`, `{reason=max_steps}`) (slice C/D, this change: `react_stops_telemetry_test.go` `TestAForcedFinalAnswerIsCountedOnce`, `TestStoppingAtTheStepLimitIsCountedOnce`, `TestARunThatAnswersBeforeTheLimitCountsNoStop`, `TestAResumedMaxStepsRunCountsTheStopAgain`, `TestACrashBeforeTheForcedAnswerIsRecordedCountsTheStopOnce`; the "completes" subtest and the zero-limit test of `react_budget_test.go`; a goal run records no `robotelos.react.stops`)
  - [x] green; boundaries, gate, headers, review, commit (ebf0d885, 938cc46e, slice C/D, this change)
  Gate (2026-12-03): `make check` did not run green in one go: `make coverage` stopped at one test of an untouched package (`fleetsync` `TestWaitRevisionReturnsOnChangeOrTimeout`: the database dropped the connection under load; the package passes alone, 54 s). On the same tree the coverage floors (`scripts/coveragegate` on the profile of that run: 91.4% total, every shard PASS), `make vet` and `make lint` (0 issues, after two findings in the new code were fixed) pass. Engine and scenarios integration packages pass whole (`-tags=integration -timeout 40m`: engine 183 s, scenarios 777 s). Not claimed: a single green `make check`. License-header script not run (header checked by eye).
  NOTE (2026-12-03): the plan text (3.4 rule 7) differs from what task 7 delivers, both approved by the owner: (1) settling each request of the final step as `no_tools_in_final_step` was deferred from task 7 to task 8 and is done there (W3); (2) in a final step non-empty text wins over requests (the text is posted, the run completes). `TestAToolRequestInTheFinalStepEndsTheRunWithAReport` now expects the settled `m3/t0` (task 8, W3).
  NOTE (2026-12-03): the final flag is frozen in the stored model step input and read through `Op.Final` (`reactView`), so a lowered or raised limit cannot change a step that already ran (`TestTheFinalFlagSurvivesARestartWithAHigherLimit`).
  NOTE (2026-12-03): counter placement. `final_forced` is counted in `complete()` (`stepper.go`) after the committing transaction, when the posted `r/say/m<k>` belongs to a model step whose frozen flag is final. `max_steps` is counted in `pause()` (`engine.go`) after the commit, only for a `react` run and only for the code `max_steps` (not `max_steps_unset`); never in `stopReact`, never when the final step is created, never on the goal path. At most once per commit: a crash between the commit and the count loses one count and never adds one; this is not an exactly-once claim. `robotelos.engine.pause_reports` is counted in `stop()` before its commit (older behaviour, untouched), so the log and the two counters can differ after a crash or a retry.
  NOTE (2026-12-03): resuming a run after a `max_steps` pause pauses it again and counts `max_steps` again (`TestAResumedMaxStepsRunCountsTheStopAgain`): an operator cannot raise the limit in the middle of a run, because the stored steps and the frozen flag decide. The stop report is made once.
  NOTE (2026-12-03): the histogram `robotelos.react.steps` has its top bucket at 50, but a run can have more model operations (the cap of 50 is not enforced in the control plane, `controlplane/agents/agents.go:181`); a count above 50, for example 51 at the cap of 50, lands in the overflow bucket. Bounds are unchanged; documented in `observability.md`.
- [x] **8. Calls that are never sent.** Files: new `ri/toolschema/{toolschema.go,toolschema_test.go}`, new `ri/react/{gate.go,gate_test.go}`; `ri/engine/stepper_invoke.go`; new `ri/scenarios/react_denied_test.go`. Needs: 5. Owner gate: none.
  - [x] red (first failing test) `TestAToolThatIsNotInTheReleaseIsNeverSentAndTheModelIsTold`; then `TestInvalidArgumentsAreRefusedWithTheirPaths`, `TestAnAccountThatMayNotUseMcpIsRefused`
  - [x] red telemetry (`outcome=denied` with `robotelos.reason` `not_linked`, `invalid_arguments`, `not_allowed`; log record without arguments)
  NOTE (2026-12-03), W3: a final step that asks only for tools settles each request as `FAILED(no_tools_in_final_step)` (attempt 0, fixed text, never sent) before `react/next.go` stops with `max_steps`. Text still wins. No model reads the stored text, because the run pauses.
  Evidence of W3 (2026-12-03): `go test ./runtime/dataplane/react ./runtime/dataplane/steps ./internal/architecture -count=1` pass; the react unit tests were red first (5 failures) and green after; `gofmt -l runtime` and `go vet -tags=integration ./runtime/internal/...` clean. `go test -tags=integration -timeout 40m ./runtime/internal/scenarios`: ok (741 s). The same command for `./runtime/dataplane/engine` failed once in an untouched test (`TestAfterDispatchFiresAfterEverySend/plan`: database connection timeout while migrating, under load) and passed whole on a rerun alone (171 s). `make check` was not run in one go for W1 to W3; not claimed.
  NOTE (2026-12-03), two more gaps of W3: no scenario asserts the stored refusal text of `m3/t0`; a final step with two requests is covered only by the react unit test (`TestEveryRequestOfAFinalStepIsSettledBeforeTheStop`).
  NOTE (2026-12-03), known gaps of task 8 (W1 to W3): a real model never reaches `invalid_arguments`, because the models adapter fails the whole step on invalid input (`models/tools.go`, task 29); a refused call with an empty name is replayed as is; an empty `InputSchema` skips validation; a schema outside the profile stops the run with `tool_not_supported`; a non-`ErrNotAuthorized` error from `Authorize` has no test; `invalid_arguments` has no restart test; FAILED `mcp` operations with real attempts are not shown to the model (task 10); model text beside requests is not replayed; Azure and Ollama tool history without offered tools is untested on a real provider; nothing fills `react.Tool.InputSchema`, `Description` or `Spec.MaxSteps` until 12a.
  - [x] green; boundaries, review, commit (2b947bbb W1, 4b3fe8cb W2, W3 this change). Gate: see the evidence note above, no single green `make check`.
- [ ] **9. Crash, restart, UNKNOWN.** Files: new `ri/engine/stepper_unknown.go`, new `ri/suites/scenarios/react_fault_test.go`. Needs: 5. Owner gate: none.
  - [ ] red (first failing test) `TestARestartedRunDoesNotRepeatADispatchedWritingCall`; then `TestAReadOnlyCallIsAskedAgainUnderTheSameKey`, `TestACrashAfterTheIntentSendsOnce`
  NOTE (2026-12-02): `TestARestartedRunDoesNotRepeatADispatchedWritingCall` and `TestACrashAfterTheIntentSendsOnce` already exist (P3a1, green today), and `TestAReadOnlyUnknownCallPausesTheRunToday` pins the read-only case as a pause (no catalog entry for `mcp`, so not RetrySafe; `mcptools.Provider.Lookup` finds no evidence). Task 9 changes that expectation: it replaces that test with `TestAReadOnlyCallIsAskedAgainUnderTheSameKey` (overlap with SP4).
  NOTE (2026-12-02): `TestATakeoverDuringAToolCallDoesNotRepeatTheCall` (P3a2) pins what a takeover leaves; the known gap is described under task 5 (the result that settles an UNKNOWN does not resume the paused run; the call is counted twice). Task 9 should decide whether a late SUCCEEDED resumes the run.
  - [ ] red telemetry (`robotelos.engine.operations.unknown{capability=mcp}`, `robotelos.react.tool.calls{outcome=unknown}`, attempt 2)
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **10. Result mapping, deadline, not sent.** Files: `ri/mcptools/provider.go`; `ri/mcpclient/client.go` (only `ErrNotSent`); new `ri/react/spec.go`; tests in `ri/mcptools/provider_test.go`, `ri/mcpclient/client_test.go`. Needs: 2. Owner gate: none.
  - [ ] red (first failing test) `TestAToolErrorIsAResultTheModelSees`; then `TestASlowToolEndsAtItsDeadline`, `TestARefusedConnectionWasNeverSent`, `TestTheDeadlineIsCappedByThePlatform`
  - [ ] red telemetry (outcome classes `error_result`, `refused`, `unknown`)
  - [ ] green; boundaries, gate, headers, review, commit

SP4 (optional; its box is under "Spikes") runs here, after 9.

- [ ] **Phase B gate:** `make check` green; every existing goal scenario still passes; ledger row added.

## Phase C: release and configuration (11, 13, 14 can start early; 12a after 5, 9, 11)

- [ ] **11. Typed tools, skills, settings from the release.** Files: `ri/dataplane/configprovider/config.go`, `provider_test.go`. Needs: none. Owner gate: none.
  - [x] red (first failing test) `TestParseReadsToolsWithTheirServerAndSkillsWithTheirPermits`; then `TestMaxStepsIsClampedToThePlatformCap`, `TestWithoutMaxStepsTheDefaultIsTen`
  - [x] telemetry: none (pure parse)
  - [x] green; default 10 and cap 50 applied here and nowhere else
  - [x] boundaries, gate, headers, review, commit
  NOTE (2026-12-01): gate, review and commit are done; committed as 6d29c036.
  NOTE (2026-11-30): releases written today carry no skill name or description (`"metadata":{}`), so a missing one is not listed in `Config.Unreadable`. That the compiler will write them into `metadata.name` and `metadata.description` is decided (plan Q3, slice 26); it is not an open decision.
- [x] **11a. Models adapter: tools, final step and tool results.** Files: `ri/models/react.go`, `ri/models/react_test.go`. Needs: 6, 7. Owner gate: none. Blocks 12a (a `react` release cannot run end to end without it), the real-model checks of 8 and 15, and any use of the final step by a real model. Added 2026-12-03 from task 7.
  - [x] red (first failing test) a request with tools offers the tools of the release to the model; a request with `StepRequest.Final` offers none; `StepRequest.ToolResults` are rendered into the messages; tool requests of the model are returned in `StepResult.Requests`
  - [x] red telemetry: none new (`robotelos.model.calls{role=react}` exists)
  - [x] green (2026-12-03, `GOWORK=off`): `go test ./runtime/dataplane/models ./runtime/dataplane/react ./runtime/dataplane/steps ./internal/architecture -count=1`; red-first evidence: `TestANonFinalStepOffersTheToolsOfTheRelease` (tools []), `TestAFinalStepWithToolResultsBuildsAndOffersNone` (roles [system user]), `TestToolResults*` in the engine (Input null, step 0, keys unordered); `TestAFinalStepSendsNoTools` now fails when `NoTools` is left off (a deliberate break, reverted); the ordering, system-frame, error-marking, input-refusal, unvalidated-request, text-and-requests and digest tests each fail under a deliberate break
  - [x] boundaries, gate, headers, review, commit (task 11a, this change). Gate (2026-12-03): `make check` did not run green in one go: `make coverage` stopped at one test of an untouched package (`platformtest` `TestNewAccountSeedsTheFixedEnvironmentCatalog`, under load; the package passes alone, 13.5 s). On the same tree the coverage floors (91.4% total, every shard PASS), `make vet` and `make lint` (0 issues) pass, and the engine and scenarios integration packages (`-tags=integration -timeout 40m`) ran: engine ok; scenarios had one time-limit failure in a run that overlapped with the engine package (`TestAReadOnlyUnknownCallPausesTheRunToday`, passes alone) and the scenarios package ran inside `make coverage` without that failure. Not claimed: a single green `make check`; no real model was tried; license-header script not run.
  NOTE (2026-12-03), done in 11a: `react.Tool` has `InputSchema` and `Description`; `engine.ToolResult` has `Input`, `Step` and `Index` (`toolResultsOf` orders by the numbers of `m<k>/t<i>`, `steps.ParseToolKey`); `ToolModelRequest.NoTools` offers no tool but still checks every spec and replays the history; `ToolModelResponse` may hold text and requests; in `NoTools` mode requests come back unvalidated (`react.Next` decides what a final step with requests means). A result is rendered as `{"text":...}` or `{"is_error":true,"error":...}` in a tool message.
  NOTE (2026-12-03), known limits of 11a: (1) `react.Tool.InputSchema` and `Description` are filled from the release by task 11, until then no release carries them and a tool without a schema refuses the step. (2) A FAILED `mcp` Operation is settled in `react.Next` but dropped by `toolResultsOf` and `settledBefore`, so the model never sees it (task 10). (3) Model text sent with requests is not replayed in the history: only the tool-request parts are rebuilt. (4) Sending tool-call history without offering tools to Azure or an Ollama-compatible server is an assumption the fake server cannot prove: real-model checks of tasks 8 and 15. (5) `inputschema.Check` still limits schemas to the planner profile; a tool outside it refuses the step until task 29 lifts it.
  NOTE (2026-12-03), before 11a: `ri/models/react.go` ignored `StepRequest.Final` and `StepRequest.ToolResults` and returns no tool requests. `TestAFinalStepSendsNoTools` (`ri/models/react_test.go:89`) is vacuous: the adapter never offers tools, so the test passes whatever `Final` is. It must be made to fail first (offer tools on a non-final step, then assert none on a final one).

Rule for 12a and 12b (ADR 0020 decision 6): **a gate is lifted only when the process behind it can run a `react` release end to end.**

- [ ] **12a. Admit `react` in the data plane.** (#470 slice 1, 2026-12-22: the engine side is built behind `WithReact` on `split` and `configprovider`, off by default, not wired in `engine_role` yet (slice 2); the fleet gate stays closed; skills, secretRef, model address, approvals and BYOK remain refused or open; see ADR 0020 update.) Files: `ri/dataplane/split/router.go` (`:122`), `ri/dataplane/configprovider/{config,provider,engine}.go` (`provider.go:84, :94`) and their tests. Needs: 5, 9, 11. Owner gate: none.
  - [ ] red (first failing test) `TestAReactReleaseIsAdmittedForTheEngineWithItsTools`; replace `TestAdmissionRefusesReActUntilItsRuntimeIsWired` by `TestRunTurnStillRefusesReact`; router tests that a `react` release routes
  - [ ] telemetry: none new
  - [ ] green; `fleet/agent.go` is unchanged and still reports `react` as `Blocked`; `go test ./runtime/dataplane/... -count=1`; boundaries, gate, headers, review, commit
  NOTE (2026-12-03), from task 7: `react.Spec.MaxSteps` must be set from `configprovider.Config.MaxSteps` (`configprovider/config.go:144`) when 12a builds `engine.Agent.React`. Today nothing sets it, and a zero limit stops the run as `max_steps_unset`, so every production run would stop at its first step.
  NOTE (2026-11-29), from 4a: the real admitter (`ri/compose` and `ri/dataplane/configprovider`) must fill `engine.Agent.Strategy` and `engine.Agent.React`, and must wrap `engine.ErrRefused` for a permanent refusal ("unsupported strategy", "no active release"): the step executor stops a react run only on `ErrRefused` and retries every other Admit error. Not done in 4a.
  NOTE (2026-11-30), from 11: a `react` release with a non-empty `configprovider.Config.Unreadable` must be refused (with `engine.ErrRefused`). A mistyped field has its default or zero value, so a mistyped `forwardUserToken` or skill tools list would otherwise fail open. Admission criteria of 12a (same as the plan's slice 12a acceptance): (a) a `react` release with a non-empty `Config.Unreadable` is refused, wrapping `engine.ErrRefused`; (b) 12a first lists an absent or null `server.forwardUserToken` in `Unreadable` (`configprovider/config.go`, with a test) and updates the `Config.Unreadable` doc comment; (c) admission refuses an empty `server.name`, an empty skill permit `toolId`, `name` or `server`, and an empty tool `versionId` (they are read without a note); (d) a skill without `metadata.name` is refused with a named error, off until slice 26 ships, guarded by the presence of any skill name; 12a checks `Skill.Name` itself.
- [ ] **12b. Admit `react` in the fleet agent (the last gate; do it after phase H's slice 31; it is not part of the Phase C gate).** Files: `fleet/agent.go` (`:371`, `:420`), `fleet/agent_test.go`, `fleet/agent_candidate_test.go`. Needs: 18, 22, 25 (or the recorded answer of OI8), 28, 31. Owner gate: none.
  - [ ] red (first failing test) `TestAReactReleaseIsActivatedByTheFleetAgent`; then `TestAReactCandidateIsActivatedByTheFleetAgent`
  - [ ] telemetry: none new
  - [ ] green; the end-to-end test of slice 18 is green; a strategy or a release the process cannot run is still `Blocked` with a named reason (R-DYN f); `go test ./fleet/ -count=1`; boundaries, gate, headers, review, commit
- [ ] **13. Connections in the data database.** Files: read `db/AGENTS.md`; new `db/data/migrations/<ts>_serving_connections.sql` (`robotelos db migrate new serving_connections --dir db/data/migrations`), new `db/tests/data/serving-connections.test.sql`, `releasestore/releasestore.go`, tests in `ri/dataplane/releasestore/`. Needs: none. Owner gate: none.
  - [ ] red (first failing test) `TestActivateStoresTheConnectionsOfTheItemAndAnotherAccountCannotReadThem`; pgTAP row-level-security policies
  - [ ] telemetry: none (store)
  - [ ] green; `account_id` on every row; no secret value stored; rows of an unloaded-but-pinned release kept
  - [ ] run the pgTAP suite once and record the exact command in plan Unverified 9
  - [ ] boundaries, gate, headers, review, commit
- [ ] **14. Secret resolver and auth header.** Files: new `ri/mcpconn/{secrets.go,secrets_test.go,auth.go}` (shared connection layer); new `ri/mcpclient/auth.go` (moved `AuthHeaders`); `ri/controlplane/mcpservers/spec.go` (calls it). Needs: 2. Owner gate: none.
  - [ ] red (first failing test) `TestAnApiKeyBindingSendsItsHeaderAndTheValueNeverAppearsInAnError`; then `TestAMissingSecretIsARefusalBeforeAnythingIsSent`, `TestAReferenceCannotLeaveTheSecretsDirectory`, `TestARotatedFileIsReadOnTheNextCall`, `TestAnAddedConnectionAndRotatedSecretAreUsedWithoutARestart` (R-DYN)
  - [ ] red telemetry (no leak; `robotelos.mcp.unavailable{reason=no_secret}`); only test values, never a real key
  - [ ] green; control-plane `mcpservers` tests still pass; boundaries, gate, headers, review, commit
- [ ] **15. Engine role wiring and the lease check.** Files: `ri/dataplane/engine_role.go`, `engine_config_test.go`, `ri/compose/compose.go`. Needs: 5, 6, 12a, 13, 14. Owner gate: none (OI5 answered).
  - [ ] red (first failing test) `TestEngineRoleRefusesReactWhenTheLeaseIsShorterThanTheLongestCall`; then `TestEngineWithoutAnEnvironmentRunsAsBefore`, `TestTheEgressPolicyOfTheEngineIsCheckedAtStart`, `TestAReactReleaseWithoutToolsAnswersThroughTheEngineRole`
  - [ ] red telemetry (the role's run produces `robotelos.react.steps` through the installed SDK)
  - [ ] green; `dataplane` coverage not below 46; boundaries, gate, headers, review, commit
- [ ] **Phase C gate:** `make check` green; ledger row added.

## Phase D: turn path

- [ ] **16. `reactagent.Reply`.** Files: new `ri/reactagent/{agent.go,agent_integration_test.go}`. Needs: 4. Owner gate: none. Parallel with 16a, 17.
  - [ ] red (first failing test) `TestAMessageBecomesAReactRunAndTheTurnIsSilent`; then `TestTheSameMessageTwiceIsOneRun`, `TestTheSixthOpenRunIsRefusedInTheNarratorsWords`
  - [ ] red telemetry (`robotelos.agent.turns`; no message text in spans)
  - [ ] green; boundaries, gate, headers, review, commit
  NOTE (2026-11-30), from task 6: this task fills `engine.Request.History` (`engine.Submit` keeps the last 20 and refuses a role other than `person` and `agent`). Leave out the trigger message. Only the messages of this agent get role `agent`; messages of other agents stay labelled data, never assistant or system turns.
- [ ] **16a. Agent visibility from the control plane to the data plane** (D1 answer, O3; ADR 0023). Files: `api/proto/robotelos/controlplane/v1/platform.proto` (field on the agent; `max_steps` comment; `make generate`, never hand-edit generated code), `ri/controlplane/agents`, `ri/controlplane/platformapi`, `runtime/cmd/robotelos` (manifest key), `ri/mcpapi/agents.go`, desired state and `ri/controlplane/fleetsync`, `fleet/types.go` and the fleet proto, `releasestore/releasestore.go`, `ri/dataplane/configprovider`; new control migration and new data migration with pgTAP tests (read `db/AGENTS.md`). Needs: none (after 13 for the order of data migrations). Owner gate: none (OI16 answered: team and personal agents alike). Parallel with 16.
  - [ ] red (first failing test) `TestTheVisibilityOfAnAgentSurvivesTheControlApiRoundTrip`
  - [ ] red `TestTheMigrationMakesEveryAgentWithAnActiveRolloutPublicAndNoOther` (team and personal; a personal agent keeps its owner rule), `TestANewAgentIsInternalUnlessItSaysPublic`, `TestChangingOnlyTheVisibilityCreatesNoAgentVersion`
  - [ ] red `TestAnInternalAgentIsNotReturnedAsPublicByTheDataPlane`, `TestAFleetItemWithoutTheFieldIsReadAsInternal` (fail closed); pgTAP: row-level security keeps another account's rows out
  - [ ] red: the CLI manifest and the MCP tool carry the field (parity tests)
  - [ ] telemetry: none (store and API); no new metric label
  - [ ] green; `agent_versions.visibility` dropped or commented as unused; `max_steps` column default and proto comment say 10; a change of visibility applies to new conversations without a restart
  - [ ] split into control side and data side if the diff passes about 300 lines; boundaries, gate, headers, review, commit
- [ ] **17. `server.AgentDirectory`.** Files: `protocol/server/{server,commands,participants}.go`, new `protocol/server/directory_test.go`. Needs: 16a. Owner gate: none (D1 answered). Parallel with 16.
  - [ ] red (first failing test) `TestAConversationCanNameAnAgentTheDirectoryKnows`; then `TestAnAgentTheDirectoryDoesNotKnowIsAnUnknownTarget`, `TestAStaticAgentWinsOverTheDirectory`, `TestAnAgentOfAnotherAccountIsUnknownNotForbidden`, `TestAnInternalAgentIsNotAddressableByAClient`, `TestAPersonalAgentIsAddressableByItsOwnerOnly` (principal and account come from the token, never from the request)
  - [ ] telemetry: existing turn metrics; assert no new attribute key
  - [ ] green; `Spec` does no I/O (called inside a store transaction); protocol conformance suite green
  - [ ] boundaries, gate, headers, review, commit
- [ ] **18. Gateway: agents from releases.** Files: new `ri/gateway/{directory.go,directory_test.go}`; `ri/gateway/{agents,config,gateway}.go`; `ri/models/modelstest/modelstest.go` (tool-call branch); new `ri/dataplane/react_path_integration_test.go`. Needs: 15, 16, 16a, 17. Owner gate: none (D1 answered).
  - [ ] red (first failing test) `TestAPersonAsksAReactAgentOverTheNetworkAndGetsTheToolsAnswer`
  - [ ] red `TestACanaryReleaseIsChosenOncePerConversationAndKept`, `TestADifferentAccountsTokenCannotReachTheAgent`
  - [ ] red R-DYN: `TestAnAgentDeployedWhileTheGatewayRunsIsReachableWithoutARestart`, `TestAChangedCanaryShareAppliesToNewConversationsAndNotToPinnedOnes`, `TestARollbackAppliesWithoutARestart` (the gateway and engine processes keep running between the steps of each test)
  - [ ] red telemetry (run span linked to the trace of `submit_message`)
  - [ ] green; `gateway` coverage not below 47; boundaries, gate, headers, review, commit
- [ ] **19. `goal_task` releases through the directory (required).** Files: `ri/gateway/directory.go`, `ri/gateway/directory_test.go`, new `ri/dataplane/goal_release_integration_test.go`. Needs: 18. Owner gate: none (OI9 answered).
  - [ ] red (first failing test) `TestAGoalTaskReleaseIsServedByTheGoalAgentUnderItsOwnId`; then `TestAGoalTaskReleaseDeployedWhileTheGatewayRunsIsServedWithoutARestart`
  - [ ] telemetry: existing turn metrics; no new attribute key
  - [ ] green; `go test ./runtime/dataplane/gateway/ -count=1; go test -tags=integration ./runtime/dataplane/ -run TestAGoalTaskRelease -count=1`; boundaries, gate, headers, review, commit
- [ ] **Phase D gate:** `make check` green; ledger row added.

## Phase E: approvals (20 can run parallel with C and D)

- [ ] **20. `Yield`: the engine's wait.** Files: new `ri/react/{fingerprint.go,fingerprint_test.go}`, new `ri/engine/stepper_approval.go`; `ri/engine/approvals.go` (only `expectedFingerprint` asks the strategy); new `ri/suites/scenarios/react_approval_test.go`. Needs: 5. Owner gate: none (D2 answered).
  - [ ] red (first failing test) `TestAToolThatNeedsApprovalIsNotSentUntilThePersonSaysYes`; then reject, expiry, changed fingerprint (`SUPERSEDED`), two approval-needing calls asked in order
  - [ ] red telemetry (`robotelos.waits{kind=approval,state=...}`, `robotelos.react.tool.calls{outcome=rejected}`)
  - [ ] green; existing goal approval scenarios still pass; boundaries, gate, headers, review, commit
  NOTE (2026-11-29, for tasks 20 and 21): the constant `AskApprovalCapability` (`conversation.ask_approval`), earlier listed under slice 3, is added by these tasks, next to `steps.CapSay` in `ri/steps`.
- [ ] **21. `server.RaiseApproval` and `conversation.ask_approval`.** Files: `protocol/server/approvals.go`, new `protocol/server/raise_test.go`, new `ri/goalagent/{asker.go,asker_integration_test.go}`, `ri/compose/compose.go`. Needs: 20. **OWNER GATE: OI7.**
  - [ ] red (first failing test) `TestAskApprovalAppendsOneObligationAndOneSurfaceWhenInvokedTwice` (digest, `operation_ref`, `expires_at` equals the wait's, responders = starter)
  - [ ] red telemetry (`conversation.ask_approval` span; no arguments)
  - [ ] green; no new fixed text in the surface (O12); protocol conformance suite green; boundaries, gate, headers, review, commit
- [ ] **22. The answer path.** Files: new `ri/engine/approval_digest.go`; `ri/reactagent/agent.go` (`Resume`); tests in `ri/reactagent`, `ri/suites/scenarios`. Needs: 16, 21. Owner gate: none.
  - [ ] red (first failing test) `TestAnApproveAnswerOfTheObligationLetsTheToolRunOnce`; then `TestAnAnswerWithAnotherDigestIsRefusedByTheServerAndNothingRuns`, `TestARejectAnswerTellsTheModelAndTheRunGoesOn`, `TestAnAnswerAfterTheWaitExpiredChangesNothing`; settle Unverified 4 and 6 in the first test
  - [ ] red telemetry (`robotelos.engine.commands{kind=approve|reject}`)
  - [ ] green; the answer is the structured obligation answer, no words are read; boundaries, gate, headers, review, commit
- [ ] **23. Approvals and new messages (Q10b).** Files: new `ri/suites/scenarios/react_approval_many_test.go`. Needs: 22. Owner gate: none.
  - [ ] red (first failing test) `TestAnOpenApprovalStaysOpenWhenThePersonWritesAgain`; then `TestTwoRunsEachHoldTheirOwnApproval`; telemetry: two `opened`, none `superseded`
  - [ ] green with no production change (if one is needed, stop and report); boundaries, gate, headers, review, commit
- [ ] **Phase E gate:** `make check` green; ledger row added.

## Phase F: model from the release (Q11)

- [ ] **24. Model name and parameters per request.** Files: `ri/models/{react,tools}.go` and tests. Needs: 6, **SP3**. Owner gate: none.
  - [ ] red (first failing test) `TestTheStepUsesTheModelOfTheRelease`; then `TestWithoutAModelInTheReleaseTheFallbackIsUsed`, `TestAReleaseForAnotherProviderIsRefusedBeforeAnythingIsSent`; telemetry: `gen_ai.request.model` on the span only
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **25. Model key through the resolver.** Files: `ri/models/react.go`, `ri/dataplane/engine_role.go`. Needs: 14, 24, SP3 passed for keys. **OWNER GATE: OI8** if SP3 failed for keys.
  - [ ] red (first failing test) `TestTheKeyOfTheReleaseIsSentAndNeverLogged`
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **Phase F gate:** `make check` green; ledger row added.

## Phase G: skills

- [ ] **26. Skill name and description in the release (Q3).** Files: `ri/controlplane/agents/agents.go` (`readSkills`); tests in `ri/controlplane/agents`, `ri/controlplane/releases`. Needs: none. Owner gate: none. Parallel with everything.
  - [ ] red (first failing test) `TestCompileCarriesTheNameAndDescriptionOfASkillInItsMetadata`; then `TestAnOlderReaderIgnoresTheNewMetadataKeys`
  - [ ] telemetry: none
  - [ ] green; schema version stays 4; reserved keys documented (`docs/architecture/skills-slice.md` says the compiler reads `metadata`; note the two keys there); boundaries, gate, headers, review, commit
- [ ] **27. Skill catalog and `fetch_skill`.** Files: new `ri/react/{skills.go,skills_test.go}`; `ri/prompts/files/react.md`; `ri/engine/stepper_invoke.go`. Needs: 8, 12a, 26. Owner gate: none.
  - [ ] red (first failing test) `TestTheFirstStepShowsSkillNamesAndNoSkillContent`; then the ported table tests of plan 3.9
  - [ ] red telemetry (`robotelos.react.skill.fetches` by outcome; no skill content in spans)
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **28. Strict scope gate (Q4).** Files: `ri/react/{gate.go,gate_test.go}`; `ri/suites/scenarios/react_denied_test.go`. Needs: 27. Owner gate: none.
  - [ ] red (first failing test) `TestWhileASkillWithPermitsIsActiveOnlyItsToolsRun` (table); then `TestSameToolNameOnTwoServersIsNotGuessed`; telemetry: `outcome=denied`, `robotelos.reason=out_of_scope`
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **Phase G gate:** `make check` green; ledger row added.

## Phase H: hardening (parallel after phase B unless stated; 32 before 33)

- [ ] **29. Schema passthrough, naming, flagged requests.** Files: `ri/models/tools.go`, new `ri/react/{naming.go,naming_test.go}`. Needs: 6, 8, **SP1**. Owner gate: none.
  NOTE (2026-11-29): when `fetch_skill` lands, the tool capability check of `Next` (an Operation under a tool key must be `mcp`, else `operation_key_conflict`) must widen for `skill.fetch`; the `flag` member of a model result request is currently ignored.
  - [ ] red (first failing test) `TestANestedSchemaReachesTheModelUnchanged`; then `TestTwoToolsWithTheSameKeyGetDeterministicSuffixes`, `TestAnUnknownToolIsReturnedFlagged`; adapt `tools_test.go:143`
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **30. Unavailable server.** Files: `ri/mcptools/provider.go`, new `ri/suites/scenarios/react_unavailable_test.go`. Needs: 10. Owner gate: none.
  - [ ] red (first failing test) `TestAServerThatIsDownGivesAnErrorResultAndTheRunAnswers`; telemetry `robotelos.mcp.unavailable{reason=unreachable}`
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **31. `forwardUserToken` fails closed (Q7).** Files: `ri/react/gate.go`. Needs: 8. Owner gate: none (the broker is ADR 0025, Proposed; this slice is the fail-closed rule that holds until it exists).
  - [ ] red (first failing test) `TestAToolThatNeedsTheUsersTokenIsNeverCalled` (`needs_live_session`, zero mcpmock calls)
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **32. Progress lines.** Files: `ri/engine/stepper_invoke.go`. Needs: 5. Owner gate: none.
  - [ ] red (first failing test) `TestAListeningClientGetsAProgressFramePerToolCallAndNoneAfterTheAnswer`; stop and ask if a prompt file must change; the line is model-written, no text in Go (O12)
  - [ ] green; boundaries, gate, headers, review, commit
  NOTE (2026-11-29), streaming decision: activity lines first (this slice plus their rendering in the UI). Live token text comes later, as its own step, after a load measurement. No partial events are committed.
- [ ] **33. Cancellation.** Files: `ri/engine/abandon.go` only as the test requires; test in `ri/suites/scenarios/react_fault_test.go`. Needs: 9, 32. Owner gate: none.
  - [ ] red (first failing test) `TestStopDuringASlowToolEndsTheCallAndSaysWhatMayHaveHappened`; telemetry: the shared `robotelos.engine.runs{outcome=cancelled}`; settle Unverified 7
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **34a. Span context per attempt and retry links** (D4-fix). Files: new `db/migrations/<ts>_operation_span_context.sql` (additive, nullable column `span_context text` on `robotelos_engine_operations`), new `db/tests/engine-operation-span.test.sql`, `ri/engine/engine.go` (`dispatch`), `ri/engine/telemetry.go` (`startOperation`), new `ri/suites/scenarios/react_trace_test.go`. Needs: 9; agree the migration order with planning task 2 and A26-T4. Owner gate: none.
  - [ ] red (first failing test) `TestARetryOfAnOperationLinksToTheAttemptBeforeIt`
  - [ ] red (pgTAP) the column exists, is nullable, and a second run of the migration changes nothing
  - [ ] telemetry: the first test; no new metric, no new metric attribute
  - [ ] green; the column holds a `traceparent` string and nothing else; `go test -tags=integration ./runtime/internal/suites/scenarios/ -run TestARetryOfAnOperation -count=1; make test-integration`; boundaries, gate, headers, review, commit
- [ ] **34b. One trace per run** (D4-fix). Files: new `db/migrations/<ts>_run_trace_context.sql`, new `db/tests/engine-run-context.test.sql`, `ri/engine/submit.go`, `ri/engine/telemetry.go` (`startProcess`), `ri/suites/scenarios/react_trace_test.go`, `docs/architecture/observability.md`. Needs: 34a. **OWNER GATE: ADR24-OP4.**
  - [ ] red (first failing test) `TestAllSpansOfARunShareOneTraceAcrossClaimsAndARestart`; then `TestARunWithoutARunContextKeepsTheLinkedTrace`
  - [ ] telemetry: those tests; no tool, server, model or account name on a metric
  - [ ] green; the request trace stays reachable through `traceparent`; existing goal telemetry tests updated here; `go test -tags=integration ./runtime/internal/suites/scenarios/ -run 'TestAllSpansOfARun|TestARunWithoutARunContext|TestARunLeavesSpans' -count=1; make test-integration`; boundaries, gate, headers, review, commit
- [ ] **34. Telemetry end to end.** Files: new `ri/dataplane/react_telemetry_integration_test.go`; `docs/architecture/observability.md` (the catalog of plan 3.13 and 3.14). Needs: 18, 22, 34b. Owner gate: none.
  - [ ] red (first failing test) `TestAReactTurnIsTraceableFromTheCommandToTheAnswer`; then `TestNoReactMetricCarriesAnUnboundedAttribute`; one run trace holds every claim and Operation span
  - [ ] green; doc catalog and the `otelsetup` path corrected; boundaries, gate, headers, review, commit
- [ ] **35. Real-model lane.** Files: new `ri/suites/scenarios/live_react_test.go`. Needs: 5, 6, **SP2**. Owner gate: none.
  - [ ] (first failing test) `TestLiveReactCallsAddAndAnswers`, skipped without `ROBOTELOS_EVAL_OLLAMA_URL`; ledger shape and the sum, never exact text; a gate only if SP2 passed
  - [ ] run it once against Ollama (qwen3:8b); record the result with the run header and as a row of the measurement ledger (`docs/architecture/measurement-design.md`), not in a format of its own
  - [ ] boundaries, gate, headers, review, commit
- [ ] **Phase H gate:** `make check` green; ledger row added.

## Phase I: comparability with `goal_task` (plan 3.14; O2, ADR 0020, ADR 0028)

The ReAct side only. The measurement authority is `docs/architecture/measurement-design.md` (Part B.2: the measures both strategies report under the same name; Part D: the comparison protocol; Part H: its tasks). The goal path's side of counting is planning tasks 1 to 3. "The shared instrument" is one instrument for both strategies: if it does not exist when a task here needs it, the task that builds it (named under "Needs") is done first; it is never built a second time under a ReAct name. Before 36, compare plan 3.14 with the measurement authority again (plan Unverified 17).

- [ ] **36. Tokens of a ReAct model step on the shared instrument** (measure 1). Files: `ri/models/tools.go` (`ToolModelResponse.Usage`), `ri/models/telemetry.go`, `ri/obs/obs.go` (`gen_ai.token.type` in `obs.Allowed`: PI-0's change, in an agreed order with slice 2); tests in `ri/models/react_test.go`, `ri/models/telemetry_test.go`. Needs: 6; planning task 1 (the instrument and `Usage`). Owner gate: none. Parallel with phases B to H. This task, not planning task 1, reads the usage on the tools path.
  - [ ] red (first failing test) `TestAReactStepReportsItsTokensLikeEveryOtherModelCall` (`gen_ai.client.token.usage`, `gen_ai.token.type` input and output, role `react`); then `TestAProviderThatReportsNoUsageRecordsNoTokenPoint` (absent is not zero)
  - [ ] red telemetry: the same test; no model name on the metric
  - [ ] green; same name, unit and attribute keys as the goal path; no second token instrument; boundaries, gate, headers, review, commit
- [ ] **37. Tokens and model calls of a ReAct run in the ledger and in the run-level instruments** (measures 1, 4, 6, 8). Files: `ri/engine/stepper_model.go` (writes the Operation's column `usage`, `{"input_tokens":n,"output_tokens":m}`; nothing is added to `result`), `ri/engine/telemetry.go` or `telemetry_steps.go`, new `ri/suites/scenarios/react_measure_test.go`. Needs: 5, 36; planning task 2 (the column), planning task 3 (measure 4), MT-1 (measure 8; this task asserts it and does not build it). Owner gate: none. Leaves out measure 5 for a ReAct run until plan Unverified 18 is answered.
  - [ ] red (first failing test) `TestTokensAndModelCallsOfAReactRunAreReadFromTheLedgerLikeThoseOfAGoalRun` (one SQL statement, filtered on `kind` and `capability`, serves both strategies)
  - [ ] red telemetry: `robotelos.engine.run.model_calls` has one point per run, recorded once across several claims and a restart; `robotelos.engine.runs` and `robotelos.engine.run.duration` count the run; `robotelos.engine.operation.duration{capability=mcp}` has one point; no strategy attribute
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **38. The same request against both strategies, measured alike.** Files: new `ri/dataplane/compare_strategies_integration_test.go`; the paired fixture on the MCP mock (O14). Needs: 18, 19, 37, stage 2 tasks S2-1 to S2-6. Owner gate: none.
  - [ ] red (first failing test) `TestTheSameRequestIsFulfilledByAGoalTaskAgentAndByAReactAgentWithOneEffectEach` (same request over the conversation protocol, same external system, same effect read-back; per strategy the trial record of the authority's section D.3, read with the same helpers)
  - [ ] red telemetry: every shared instrument of plan 3.14 has points from both runs; no key outside `obs.Allowed`
  - [ ] green; the test asserts equal measurement, never that one strategy is better; tool and capability descriptions come from one source; boundaries, gate, headers, review, commit
- [ ] **39. Call budget of the ReAct scenarios in the count gate.** Files: `ri/suites/scenarios/react_measure_test.go`; the call-budget table of planning task 4 (add rows only). Needs: 5, 7, 8. Owner gate: none. Parallel with phases C to H.
  - [ ] red (first failing test) `TestTheCallBudgetOfTheReactScenariosHolds` (model calls 1, 2, 3, 2 for the model-only, one-tool, step-limit and invalid-arguments runs; zero interpreter, chooser, selector and planner calls)
  - [ ] telemetry: none new
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **40. The evaluation seed on the ReAct model path.** Start only when task MT-7 of the measurement design has added the seed to the model specification (ADR 0028 decision 5); otherwise leave unticked with `NOTE: no seed field`, and a recorded ReAct run says `seed: none`. Files: `ri/models/tools.go`. Needs: 6; MT-7. Owner gate: none.
  - [ ] red (first failing test) `TestAReactStepSendsTheSeedOfAnEvaluationRunAndNoneInProduction`
  - [ ] green; boundaries, gate, headers, review, commit
- [ ] **Phase I gate:** `make check` green; the comparison's numbers are in the run ledger of the measurement authority with their run headers, not in this file; every box of this file ticked or marked BLOCKED with a reason.

No cassette task: the replay lane of the measurement authority covers the planner's held-out set only and needs nothing from the ReAct side (plan 3.14).

## Closing

- [ ] **Z1** Update the plan: status banner, the Unverified list (answers found), a short "built" section; update `ROBOTELOS-AGENT-PROGRESS.md` with a ledger row for this work (the evidence: tests and commands that were run); update the status table of `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`. Needs: every phase gate.
- [ ] **Z2** Final report to the owner: what was built, what was measured for both strategies, what is still open, which neighbouring tracks (plan 7) are affected. Needs: Z1.
