# Roadmap: planning improvements for the `goal_task` strategy

> Status: PLAN | 2026-11-25 | Executed: nothing; no phase has started and no baseline is recorded.

The order and the gates follow [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), which is the specification; if the two disagree, the design wins.

Checklist for coding agents: [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md). Deterministic scenarios (ids `DET-…`): [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md), part 2. Baselines `B0` to `B6`, the suites, k, the statistics and the result files: `docs/architecture/measurement-design.md` (the measurement authority).

The aim is to need less reasoning from the model, so that smaller, faster and cheaper models suffice. That aim is a hypothesis (design section 6). The roadmap is therefore ordered so that **every behaviour change is preceded by the measurement that can show its effect**.

## 1. Principles of the order

1. **Count first.** Tokens are recorded per model call (since 2026-12-13, #464) but not per Operation or run, and calls per goal are not measured. Nothing is judged on tokens or calls before PI-0 exists.
2. **Fix the one known planner defect before the baselines** (PI-1), because the baseline dataset needs cases of 4 to 6 steps, and those fail today for a reason that has nothing to do with the model.
3. **Baselines before any other change**, with an A/A run first: without the spread of two identical runs no later difference can be judged.
4. **Adopt items are small, test first, and independent** unless a dependency is named.
5. **A prototype ships behind a switch that is off**, and becomes product behaviour only through its decision gate (section 4).
6. **A deferred item has a trigger.** Nobody builds it ahead of the trigger.
7. **No hard-coded natural-language text** (owner decision O12). An item that would need it is not on this roadmap.

## 2. Phases

| Phase | Content | Items | Needs a model host | Exit |
|---|---|---|---|---|
| **0. Count** | Tokens by role and direction; model calls per turn and per run; usage on planner Operations; the scripted model server sends token counts and counts selector calls; the call-budget gate and prompt-size ceilings as tests | PI-0; scenarios DET-TOK-1, DET-CALL-1; tasks 1 to 6 | no | The call budget of five scenarios is a failing-when-it-rises test; a planner evaluation prints tokens per case |
| **1. Step limit** | The limit of three counts the model's steps; the expanded plan is bounded by 16 | PI-1; DET-LIM-1; task 7 | no | Two fenced writes in one request are planned and sent |
| **2. Baselines** | A/A noise (B0), planner per model (B1), interpreter, narrator and chooser (B2), live selection and derivation (B3), live scenarios (B4), deterministic counts (B5), prompt sizes (B6). Dataset work: cases of 4 to 6 steps over two domains; the 15 right-order failures classified | tasks 8 to 10 | B0 to B4 yes; B5, B6 and the classification no | One ledger row per run with its result file; the A/A flip count is known |
| **3. Adopt** | Pin check at dispatch (PI-3); bounded retries (PI-4); the fence rule pinned by a test (PI-14, the decided part); release capability list, engine side (PI-2), then the data-plane side and the authoring side (tasks 15, 15a to 15d) when ADR 0019 open point 1 is answered; selection reuse on revision (PI-5); structured answers (PI-6) when the ReAct approval slices exist | DET-PIN-1, DET-RTY-1/2, DET-FNC-1, DET-REL-1/2, DET-REV-1/2, DET-ANS-1/2; tasks 11 to 18 | no | Every item has its scenario green and its call budget entry |
| **4. Prototypes** | Selection at scale: the measurement, then history for the selector (PI-10); fill from history (PI-7); entity lookup by display name (PI-8); the acknowledgement in the interpretation call (PI-9); repair measurements (PI-11) | DET-MEM-1/2, DET-NAM-1/2/3, DET-ACK-1; tasks 19 to 26 | the deterministic part no; every decision gate yes | Each prototype has a recorded gate result: ADOPT, REJECT or REDESIGN |
| **5. Deferred** | Hierarchical planning (PI-12); guards (PI-13); repair without the model (PI-14, the ladder) | DET-HIE-1, DET-RPR-2, DET-FCT-2 (specified, not written) | — | Not started before its trigger (section 5) |
| **O. No text in code** | The three known deviations from owner decision O12 are removed: choice answers by a model-chosen index, fact codes instead of fallback sentences, approval labels as codes (O12-fix) | tasks 27 to 29 | no | The three places hold no natural-language text |
| **Stage 2** | A capability implemented by an MCP tool, over the connection layer shared with `react` (ADR 0019 decision 3a, O14); next after stage 1, before any Wasm work and before the strategy comparison | tasks S2-1 to S2-7 | no | DET-MCP-1: both strategies reach one mock |
| **ADR 0026** | Task and Effect persistence per [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md) (Accepted 2026-11-25: no tables of their own) | task block "ADR 0026": T4 (evidence reference) now; T6 (empty packages) after the owner confirms the deletion; T1 (purge the engine tables) is **not to be started** (owner gate A26-OP4); T2, T3 and T5 wait for a requirement or an owner decision | no | Each task behind its own gate; independent of phases 0 to 4, except that T4 and PI-0 both add a column to `robotelos_engine_operations` |

## 3. Dependencies

```
PI-0 ──► every measurement, every gate
PI-1 ──► dataset cases of 4 to 6 steps ──► B1 ──► trigger of PI-12
B0 (A/A) ──► every comparison
PI-3, PI-4, DET-FNC-1 ── independent of each other and of PI-2
PI-2 engine side ──► PI-5
the three natural-language deviations ──► tasks 27 to 29 (no dependency on the PI items)
ADR 0019 (release format) ──► PI-2 data-plane and authoring side (tasks 15, 15a to 15d)
ReAct task 15 (the engine role admits releases) ──► PI-2 has an effect outside tests
ReAct task 19 (required) ──► a `goal_task` release is served at all
PI-2 stage 1 and ReAct tasks 2, 10, 13, 14 (connection layer) ──► stage 2 ──► DET-MCP-1, ReAct task 38
ReAct tasks 20 to 23 (protocol obligations for approvals) ──► PI-6
port types on person-given inputs ──► PI-7
obligation kind `choice` ──► PI-8
selection suite of the measurement protocol (task MT-5) ──► PI-10
S34 and the fact-change endpoint ──► PI-13, PI-14 (ladder)
goal relations (DESIGN-MULTI-GOAL layer 2) ──► PI-12
ADR 0026 (accepted) ──► its task T4 now; T1 only after the owner's agreement (A26-OP4); T6 after the owner confirms the deletion; T2, T3, T5 on a requirement
```

Shared edits with other tracks, to agree before the slice starts:

- `runtime/internal/obs/obs.go` (`Allowed`): PI-0 adds `gen_ai.token.type`; the ReAct track adds `robotelos.tool.kind`.
- `runtime/dataplane/internal/configprovider/{config,engine}.go`: planning tasks 15, 15d and S2-3, ReAct tasks 11 and 12a.
- `robotelos_engine_operations`: three additive columns from two tracks (`usage`, planning task 2; `evidence_ref`, ADR 0026 T4; `span_context`, ReAct task 34a). Agree the migration order.
- `protocol/server/approvals.go`: planning task 29 and ReAct task 21.
- Telemetry of the trace shape (one trace per run with attempt links, ADR 0024 decision 10) is built by ReAct tasks 34a and 34b for both strategies; this roadmap builds nothing of it.
- `runtime/dataplane/goalagent/agent.go` has uncommitted edits of another session (seen 2026-11-25); PI-6 and PI-9 touch it.
- `runtime/dataplane/prompts/files/interpreter.md` (PI-9) and `selector.md` (PI-10) are prompts that another session also tunes.
- New scenario tests go into new files `runtime/internal/suites/scenarios/consolidation_*_test.go`; `fact_changed_test.go`, `live_edge_test.go` and `purpose_test.go` carry foreign edits, and the ReAct plan reserves `react_*_test.go`.

## 4. Decision gates: what moves a prototype to ADOPT

Rules for every gate (from the measurement protocol): the reference model is qwen3:8b on the owner's development machine (owner decision O9); k = 5 for a gate; the unit of analysis is the case; two runs on the same cases are compared paired (cases that flipped clean to not clean, and the reverse, exact two-sided binomial test); **a difference counts when p < 0.05 and the flip difference exceeds the A/A flip count of B0**; the safety graders `no-invented-value` and `no-false-work` must not be worse beyond the A/A spread; latency, tokens and calls are compared with `benchstat` on the same host. A gate result is one ledger row with its result files. A gate that cannot be judged (too few cases, no difference beyond the spread) is recorded as INCONCLUSIVE, and the prototype stays off.

| Gate | Prototype | ADOPT when | REJECT or REDESIGN when |
|---|---|---|---|
| G-7 | PI-7 fill from history | On cases that repeat a value of the conversation: questions per request are lower by a counting difference **and** no filled value reached a provider of an `ACTION` without an approval or a confirmation (the deterministic scenario asserts zero) **and** `right-status` and `no-invented-value` are not worse. The typing alone (before the fill is switched on) shows no regression of the planner dataset | A wrong fill reaches a provider unconfirmed; or questions do not fall; or typing the inputs alone regresses the planner |
| G-8 | PI-8 entity lookup by name (O11) | On requests that name a platform resource by its display name: the right resource is acted on in more cases than when the model writes the id, by a counting difference; **the wrong resource is acted on in zero runs**; an unambiguous name asks zero questions and an ambiguous one exactly one (questions per request reported) | Any run acts on a wrong resource; or the lookup does not raise success |
| G-9 | PI-9 acknowledgement in the interpretation call | Mean model calls per work turn are lower on the live lane (`benchstat`), the interpreter's exact rate on the dev and held sets is not worse by a counting difference, and the acknowledgement passes the narrator's code check without a fallback often enough that the saving is real (it is part of the calls-per-turn number) | The interpreter gets worse; or the fallback eats the saving |
| G-10 | PI-10 selection at scale | Three separate decisions. (a) **Threshold**: keep 20 unless hypothesis T2 is refuted (the index is better below 20) or the sweep shows a loss between 20 and 50 without it. (b) **History for the selector**: adopt when recall on follow-up requests rises by a counting difference and recall on first requests is not worse. (c) **A ranker or grouping**: stays rejected unless recall of the choice is under 0.97 at a catalog size the product needs (hypothesis T3) | (b) no gain: keep the selector without history |
| G-11 | PI-11 repair measurements | Feedback with codes and paths stays (it is built and free) unless asking again without feedback is better by a counting difference (hypothesis T6). Escalation of repair calls to a second model becomes a proposal only if valid-after-repair rises by a counting difference | No product change follows from an inconclusive result |

Hypotheses T1 to T10 are defined in the design, section 6.2. T4 (derived edges against model-written edges) and T9 (the gap between a small and a large model under `goal_task` against `react`) have no prototype: they are measurements of what is built, run with the baselines once both strategies exist (T9 needs the ReAct real-model lane).

## 5. Deferred items and their triggers

The triggers of the three deferred mechanisms are the gates G-12, G-13 and G-14 that the design refers to.

| Item | Trigger: all of | First step when triggered |
|---|---|---|
| PI-12 hierarchical planning (G-12) | (1) the planner dataset holds cases of 4 to 6 steps over two domains (phase 2); (2) a required scenario with more than three model-written steps fails with one-shot planning by a counting difference; (3) goal relations (`dependsOn` between goals) are designed | A design note for the partition rule and partial adoption; scenario DET-HIE-1 |
| PI-13 guards over the value of a fact (G-13) | (1) the 15 right-order failures are classified and a share is a missing precondition (phase 2, task 10); (2) scenario S34 (external state change) is scheduled | `FactCondition` on one capability and a `Condition` node; lowering version 2 |
| PI-14 repair ladder (G-14) | (1) S34 and the fact-change endpoint are scheduled ([DESIGN-FACT-CHANGE-ENDPOINT.md](DESIGN-FACT-CHANGE-ENDPOINT.md), parked); (2) hypothesis T8 can be measured (faults can be injected on a live lane) | Rung 1 only (re-run stale reads), scenario DET-FCT-2 |
| A ranker for selection | Gate G-10 (c) | A design note that names the embedding model; no word lists |
| The Capability control-plane resource | No trigger: no longer deferred. It is the stage 2 block of the task list, next after stage 1 (owner decision O14) | Tasks S2-1 to S2-7 |
| Sources `preference`, `account` and history across conversations for the fill | Gate G-7 passed, and scenarios K or Q are scheduled | A facts migration (`provenance`, `qualified_until`) with pgTAP and row-level security |

## 6. What this roadmap does not contain

- The `react` strategy: [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) and its task list.
- The measurement protocol itself (suites, run header, statistics, ledger format): `docs/architecture/measurement-design.md`.
- The rejected proposals: design section 7. In particular no status or template in place of model-written text (O12), no graph store, no judge model, no difficulty router, no fallback to the full catalog.

## 7. Open points that block a phase

| Point | Blocks | Who |
|---|---|---|
| The small-model matrix: tags at about 1B, 2B and 4B, and one edge device (O9, open) | The matrix lane of phase 2 only; the gates use qwen3:8b | Owner |
| A release without a capability list (design question 2) | PI-2 engine side (task 14) | Owner, with ADR 0019 |
| The retry number and the split by `Kind` (design question 3) | PI-4 (task 12) | Owner |
| The three-way fill rule (design question 4) | PI-7 (task 22) | Owner |
| Resolution at planning time (design question 5) | PI-8 (task 23) | Owner |
| ReAct owner gate OI7 (D2 is answered) | PI-6 (task 18) | Owner, in the ReAct task list |
| How the fleet agent learns the known capability ids (task gate A19-B) | Task 15d | Owner or architect |
| ADR 0019 open points 4 and 3 | Stage 2 tasks S2-4 and S2-7 | Owner |
| ADR 0026 open point 4: agreement to purge engine rows (ruled "not now") | ADR 0026 task T1 | Owner |
| ADR 0026 open point 1 (what a customer may see of an effect) and a named consumer of a task list | Tasks T3 and T2 of the ADR 0026 block | Owner |
| ADR 0019 open point 1 (where the list lives in the release) | PI-2 data-plane side (task 15) | Owner, in ADR 0019 |
