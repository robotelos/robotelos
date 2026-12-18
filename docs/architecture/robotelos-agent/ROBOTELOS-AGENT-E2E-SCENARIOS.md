# Robotelos-agent end-to-end scenarios

> Status: TARGET | 2026-11-25 | Built: the part 2 rows marked "exists"; of part 1 see the ledger. Verified: in part 2 every row marked "exists" was checked against the test function and its line on that day; nothing was run. Part 1 (scenarios A to R and X) is a specification from 2026-11-21 and was not checked against the code again; which of its scenarios are built is recorded in the ledger (`ROBOTELOS-AGENT-PROGRESS.md`).

Scenario ids come from three schemes; name the scheme when you cite one: S1 to S50 (the scenario catalog `runtime/internal/evalkit/catalog`, section 7 of [`../goal-planner-behavior-plan.md`](../goal-planner-behavior-plan.md)), A to R and X (part 1 of this document) and `DET-…` (part 2). No mapping between S1 to S50 and A to X has been written.

This document has two parts. **Part 1** is the product-level catalog (scenarios A to R and X): what a person does and what must be durably true. **Part 2** (added 2026-11-25) is the list of deterministic scenarios, with a scripted model, that protect the planning mechanisms of the `goal_task` strategy; each names the mechanism of [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) it protects and is referenced from [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md). The scenarios of the `react` strategy are specified in [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) and only listed here.

## Part 1: product scenarios

Status of part 1: implementation specification, 2026-11-21. This catalog is intended to
extend the existing Go `runtime/internal/evalkit/evals.Spec` and `runtime/internal/evalkit/e2e.Run`
contracts in place. It is not a second runner or a replacement corpus. The
first scenarios are acceptance gates for the public Control API and the
platform-owned Goal Manager, Task Planner, Behavior Tree, capability registry,
conversation protocol, and effect authority.

## Fixture and assertion contract

Run deterministic model responses at the model boundary. The fixture supplies
typed interpreter/planner/narrator outputs and records model calls; it does not
fake Goal Manager, planner validation/admission, Behavior Tree progression,
Control API, persistence, conversation delivery, or effect receipts. Reuse the
existing PostgreSQL-backed goal path and capability/provider seams. Extend the
JSON spec schema compatibly (optional fields, existing files still load), keep
the current corpus intact, and add scenarios alongside it.

Each spec declares fixture profile, initial state, utterance/action sequence,
expected events/state, expected capabilities and release pins, external effect
expectations, and injected faults. Assertions wait on named durable barriers:
command receipt, goal/task revision, obligation version, operation/effect
state, provider read-back, or conversation cursor. Replace message-count
completion as the decisive barrier; messages remain a response-quality signal.
Every consequential write is checked both in Robotelos's ledger and through an
independent provider or public API read-back. A tool response alone is not
evidence of success.

Each run isolates its tenant, account, principal, database fixture, effect
namespace and client identities. Fixtures label whether an API is public and
whether an effect is simulated. Real local model lanes use Azure and Ollama;
real voice uses the local WebRTC path with local STT/TTS where configured.
Those lanes supplement the deterministic acceptance suite and report model,
provider, latency and evidence level.

## Scenarios

| ID | Initial state and interaction | Expected durable behavior and checks | Faults / acceptance |
|---|---|---|---|
| A — Deployed agents question | Deployed and undeployed agents exist; ask “Which agents are currently deployed?” | Treat as a lightweight query: select the release-pinned read capability, call public `GetDeploymentStatus(account, agent, environment)`, and report observed status. No Goal, Task plan, or Effect is created. | Include empty result and unauthorized tenant record. API read-back is the oracle; no invented deployment status. |
| B — Create billing support draft | Account has model choices and agent authoring capability; ask to create an agent that answers billing questions. Model is initially unspecified. | Create one Goal and draft Task plan, ask one focused model-selection question, persist an input obligation and yield. On answer, resume the same Goal/run, resolve release-scoped capabilities, validate draft, then call existing public `Agents/CreateAgent` with an idempotency key/atomic receipt. Verify resource identity and draft status with a separate public read. Record receipt, operation and evidence. | Restart while waiting; duplicate answer and duplicate command; lost response after API commit. No duplicate agent. New releases pin Goal/Task when strategy is omitted. |
| C — Missing deployment environment | Agent draft exists; ask “Deploy my new agent” without an environment. | One Goal with an input obligation bound to the deployment action; wait without holding a worker. Answer resumes the same accepted work and pins the chosen release/configuration. | Restart, stale/duplicate answer, changed resource version. Exactly one deployment request or a visible conflict. |
| D — Delete approval | Two similarly named billing agents exist. Ask to delete one. | Clarify exact identity, create versioned approval bound to target, effect fingerprint, policy and expiry; A2UI approval is a projection. Approval/rejection goes through the public command and shared effect authority. | Approve, reject, expire, stale digest/version, duplicate response and concurrent clients. At most one canonical decision; no delete before valid approval. |
| E — Revise an active goal | Start billing-agent creation, then request technical-support agent instead. | Goal Manager recognizes a revision of the same desired outcome. Planner revises only affected tasks; completed actions retain their meaning and are not repeated or retroactively relabeled. | Revision while a write is in flight yields drain/reconciliation before replacement. Verify event history and operation ledger. |
| F — Independent goals | Ask to create a billing agent and investigate a failing support agent. | Two independently addressable Goals progress concurrently where resources permit. Read-only diagnosis does not wait for authoring. | Fail one branch and confirm the other proceeds; shared budget/concurrency constraints remain enforced. |
| G — Conflicting goals | Request deletion of agent X, then update and deploy X. | Detect conflict against accepted work; determine whether the delete is still cancellable. Preserve any applied or uncertain effect, reconcile it, then plan the new outcome. | Inject ambiguous delete outcome; never silently claim rollback or issue update against unknown state. |
| H — External configuration race | Prepare a version-pinned agent update; another administrator changes it first. | Public API conditional write detects version conflict; re-read authoritative state and re-plan only after validating current state. | No blind overwrite. Record conflict receipt, refreshed version and decision. |
| I — Partial execution | Create a resource succeeds; capability configuration fails. | Keep the create effect as succeeded with evidence; retry only eligible operations. Compensation is a separate explicit effect with its own authorization and evidence. | Fail before/after provider commit. Report unresolved state honestly; no implied transactional rollback. |
| J — Unknown write outcome | Provider commits a write but response is dropped. | Operation becomes UNKNOWN; query authoritative provider state by stable idempotency/evidence key before deciding. | Lost acknowledgement and unavailable read-back. No blind retry or success claim; later reconciliation is idempotent. |
| K — Preferences and concerns | Scoped preference favors open-source tools; concern says avoid production changes without approval. Ask to create an agent. | Apply relevant, fresh preferences as planning context; hard policy remains authoritative. Surface conflict or approval need rather than treating preference as grant. | Stale, conflicting, or cross-account facts are ignored or explicitly resolved with provenance. |
| L — Voice/text handoff | Start creation by WebRTC voice; continue in browser text, inspect elsewhere, approve A2UI action, disconnect and reconnect. | Conversation, Goal and Execution identities persist independently from media session. All authorized clients converge by snapshot/replay; one accepted work item. | Disconnect during speech and during durable wait. Resume from cursor without resubmitting work. |
| M — Concurrent approval | Two clients answer the same open approval simultaneously. | Version-checked command receipt elects one canonical answer; both clients replay the same result. | Use real PostgreSQL locking/transactions; one accepted answer, second stale/conflict, one effect at most. |
| N — Worker crash | Terminate worker during a multi-step task. | Restart/reschedule from durable responsibility, stable operation identities and pinned release; resume only work whose preconditions remain valid. | Crash at commit/dispatch/response boundaries. Fence stale worker; reconcile uncertain effects. |
| O — Delegated diagnosis | Main agent delegates diagnosis to a registered specialist agent. | Child responsibility has explicit caller, objective, bounded output, authority, budget, deadline and release pin. Parent consumes verified result/evidence through the same platform API. | Child cancellation, timeout, duplicate result and independent worker restart. No substrate actor identity leaks as execution identity. |
| P — A2UI form | Configuration is incomplete and a generated form is useful. | Produce A2UI surface with schema, obligation/version and plain-text fallback. Submit through normal version-checked public command; server validates and owns state transition. | Malformed, stale and unauthorized field submissions. UI payload cannot authorize a platform write. |
| Q — Long-lived concern | User records “ask before destructive production changes,” then later requests a production deletion in a new conversation. | Reuse scoped concern with provenance and freshness checks, request approval, and retain tenant/principal boundaries. | Changed scope and conflicting hard policy; the concern never grants authority or overrides policy. |
| R — Voice interruption | Interrupt a spoken response and change the request while another accepted Goal is running. | Stop/cancel media generation promptly; interpret the new utterance and route it. Do not cancel unrelated Goal/Execution without an explicit authorized command. | Verify WebRTC session lifecycle separately from durable execution and measure interruption/first-response latency. |
| X — ReAct diagnostics reference | Customer-configured ReAct example is authored with skills, MCP tools and a model pinned in its release; ask it to diagnose a failed execution. | Until the ReAct runtime is wired, admission refuses this release as unsupported and does not run it through Goal/Task. Once wired, it runs as a `react` run with the skills and MCP tools of its release only: a `react` run never sees semantic capabilities or the capability graph (owner decision O2 of 2026-11-25, ADR 0020, ADR 0024). The same task given to a `goal_task` agent is the comparison of the two strategies, an evaluation and not a second path. | Current gate proves unsupported-strategy admission refusal. Later runtime gate covers missing skill/tool pin, permission denial, model/tool error, retry and release change. No tool outside the release, and no fall-through from one strategy into the other. *Corrected 2026-11-25: the earlier text ran this scenario "through the shared public diagnostics capability" with "capability grants"; that shared path is superseded by O2.* |

## Cross-scenario invariants

- **Note (2026-11-27):** the next invariant describes the `goal_task` version of the assistant, which is a later iteration. The first version is a `react` agent ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)).
- Built-in Robotelos assistant routes through the platform Goal Manager, Task
  Planner and Behavior Tree. Its semantic capabilities are release-scoped
  (TARGET: the release names capability ids, owner decision O8 and ADR 0019;
  not built: today every agent of an engine process sees the whole catalog).
  The capability contracts and their typed ports are Go code; the typed
  relationships are computed from them when a plan is made. *Corrected
  2026-11-25: the earlier text said they "live in a versioned PostgreSQL
  graph"; no such graph exists and none is planned (ADR 0019 decision 6).*
  No hidden privileged planner or private administration shortcut.
- Capability discovery, applicability, authorization, approval and execution
  are separate checks. Effect identity, idempotency and reconciliation use the
  shared public effect authority regardless of which agent initiated the work.
- Durable input/approval waits are bound to the authenticated broker subject
  and tenant/account scope. On replay, re-check the subject's current
  permission before exposing or accepting the answer; an old authorization
  decision is not a durable grant.
- Active work pins an immutable release/configuration once admitted. Every new
  release uses the current schema and pins an effective strategy.
- A2UI is the interactive UI protocol. It renders obligations and validated
  actions; it is not an authorization or persistence boundary.
- Conditions and evidence distinguish FALSE from UNKNOWN. External effects
  have explicit `PLANNED`, `DISPATCHED`, `SUCCEEDED`, `FAILED`, `UNKNOWN` and
  reconciliation semantics as applicable.

## Evaluation lanes and completion

1. Deterministic lane: all supported cases run through the real PostgreSQL,
   Control API, protocol and execution composition with model-boundary scripts.
2. Provider lane: Azure and Ollama real-model runs measure selection and plan
   quality against separate baselines; results do not replace deterministic
   correctness gates.
3. Voice lane: real local WebRTC media and local speech services exercise L,
   R and selected B/C/D turns. Media reconnect and execution recovery are
   reported independently.

Record goal/task/effect correctness, capability choice, authorization denials,
duplicates, UNKNOWN resolution, API verification, protocol convergence,
model calls/tokens, time to first response, voice latency and execution
overhead. A scenario passes only when its named state barriers and independent
effect/API evidence pass; transcript similarity alone is insufficient.

## Part 2: deterministic scenarios that protect the planning mechanisms (`goal_task`)

Added 2026-11-25. These scenarios make "less dependence on the model" a set of counts that cannot drift. Each one runs with a **scripted model** (the answers are written in the test), **real PostgreSQL**, the real engine, planner, tree and goal agent, and asserts on ledger rows, facts, waits, telemetry and the number of model calls. None asserts on the wording of a message.

### Fixture

- The `world` fixture of `runtime/internal/scenarios/scenario_test.go` (build tag `integration`, package `scenarios`): PostgreSQL from Testcontainers or `ROBOTELOS_TEST_DATABASE_URL`, the scripted interpreter, planner, narrator and chooser of `runtime/internal/scenarios/fakes.go` (each counts its calls), `obstest` for telemetry, and the engine oracle (`engine_oracle_test.go`) after every run.
- Catalogs that exist: `thingCatalog` (`thing.get` with a typed output, `thing.update` with a typed input) and `bigCatalog` (26 capabilities), both in `runtime/internal/scenarios/bindings_test.go`.
- **New tests go into new files `runtime/internal/scenarios/consolidation_*_test.go`.** `fact_changed_test.go`, `live_edge_test.go` and `purpose_test.go` carry uncommitted edits of another session (seen 2026-11-25), and the ReAct plan reserves `react_*_test.go`.
- **"Real MCP mock."** No scenario of the goal path uses `runtime/internal/mcpmock` today: the providers are in-process fakes. What makes it possible is a capability implemented by an MCP tool (ADR 0019 stage 2, owner decision O14) over the connection layer shared with `react` (`ri/mcpconn`). DET-MCP-1 is written by stage 2 task S2-6; until then the scenarios below run with the in-process providers and say so.
- Run one: `go test -tags=integration ./runtime/internal/scenarios/ -run '<Test>' -count=1` (PowerShell, repository root, once per shell `$env:DOCKER_HOST='npipe:////./pipe/docker_engine'`).

Status values: **exists** (test name and line given), **new** (specified here, written by the named task of [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md)), **deferred** (specified, not written before its trigger), **ReAct** (owned by the ReAct plan). The column "E" gives the id the scenario had in the measurement study of the consolidation, where it had one.

### Derivation and typed ports (built; ADR 0027)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-DRV-1 | D-1 | Derived steps and bindings | exists: `TestTheWriteIsSentWithTheVersionTheReadRecorded`, `bindings_test.go:86` | `thingCatalog` | Planner: one step `thing.update` without the version | One read, one write sent with the version the read recorded; the stored plan holds the binding and not the value |
| DET-DRV-2 | D-2 | Derived steps cost no model call (PI-0) | new: task 3 | As DET-DRV-1 | As DET-DRV-1 | Exactly one `kind='model'` Operation; `robotelos.plan.adopted_steps` 1 for `derived` and 1 for `model`; the structure digest is equal over 5 repeats |
| DET-DRV-3 | D-3 | A made-up value of a system fact is dropped and derived | unit exists: `TestAVersionTheModelMadeUpIsDroppedAndDerived`, `taskplanner/derive_test.go:288`; scenario new: task 3 | As DET-DRV-1 | Planner writes a version with source `inferred` | The write is sent with the version of the read, not the model's |
| DET-LIM-1 | — | The step limit counts the model's steps (PI-1) | new: task 7 | `thingCatalog`, two things | Planner: two `thing.update` steps without versions | One planning Operation; two reads and two writes sent; no repair call; `robotelos.plan.rejected` 0 |
| DET-FNC-1 | — | A refused fenced write is not read again and sent again (PI-14, decided part) | new: task 13 | `thingCatalog`; the write's provider refuses (`engine.ErrRefused`) | As DET-DRV-1 | One read Operation, one write Operation `FAILED`, no planner Operation after `m1`, no second approval, one stop report |

### Capability selection and release scope (PI-2, PI-5, PI-10)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-SEL-1 | S-1 | Selection from the index | exists: `TestAPlannerThatChoosesFromTheIndexPlansWithTheContractsOfWhatItChose`, `bindings_test.go:140` | `bigCatalog` | Selector picks `thing.update`; then the plan | The model is asked `select` then `plan`; the planning call holds only `thing.get` and `thing.update` |
| DET-SEL-2 | S-2 | Selection stays bounded at 200 capabilities | new: task 4 | 200 fillers and the two things | As DET-SEL-1 | The planning request is under a fixed ceiling and equal in size to DET-SEL-1's; Operations `s1` then `m1`; two model Operations |
| DET-SEL-3 | S-3 | A choice that misses is **not** repaired by showing everything | new: task 4 | `bigCatalog` | Selector picks a filler; planner answers `UNSUPPORTED` | No provider call; the run ends with the unsupported report; no planning call ever held the full catalog; no third model Operation |
| DET-SEL-4 | S-4 | An unusable choice stops the run | new: task 4 | `bigCatalog` | Selector returns an id outside the catalog | The run is stopped with reason `selection_unusable`; zero capability Operations; one stop report |
| DET-SEL-5 | — | A small catalog plans in one call | exists: `TestASmallCatalogIsPlannedInOneCallAsBefore`, `bindings_test.go:183` | `thingCatalog` | Plan only | No Operation `s1` |
| DET-REL-1 | — | An agent sees only the capabilities of its release (PI-2) | new: task 14 | `bigCatalog`; a scripted admitter returns a release that names two capabilities | Planner names a capability outside the list | The planning request holds only the listed contracts; the plan is not admitted; no provider call; the same for a `semantic-v1` answer |
| DET-REL-2 | — | A narrow release pays no selection call; the list is frozen (PI-2) | new: task 14 | As DET-REL-1 | One-step plan | No Operation `s1`, one model Operation; a release without a list sees the whole catalog; an empty list plans nothing; a list that changes after `m1` does not change the decision |
| DET-REV-1 | — | A revision reuses the frozen choice (PI-5) | new: task 16 | `bigCatalog`, a plan with an approval that waits | Selector, plan, then one revised plan | The planning request of `mr1/1` holds only the chosen and the kept capabilities; no selection Operation is added |
| DET-REV-2 | — | A revision selects once more when the narrow catalog cannot serve the change (PI-5) | new: task 17 | As DET-REV-1 | `mr1/1` unsupported; `sr1` picks another capability; `mr1b/1` plans | The revision is applied once; at most one `sr1`; a second unsupported answer refuses the change and tells the person once |
| DET-HIE-1 | B-1 | Plan to the next boundary (PI-12) | deferred: gate G-12 | Two domains, each with its own index | Scripted per domain | The first planning call holds only the first domain's contracts; the second domain is planned after the first's facts exist; no call holds both. The exact shape waits for the design note |

### Validation, admission and dispatch (PI-3, PI-4)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-RPR-1 | R-1 | Repair from codes and paths; the bound of three calls | exists: `TestAFaultyPlanIsRepairedFromCodesAndPathsOnly` (`planner_test.go:67`), `TestThePlannerGivesUpAfterTheLimitAndThePausedRunDoesNothing` (`:120`), `TestACrashDuringTheRepairCallAsksTheSameQuestionAgain` (`:149`) | Restaurant catalog | A faulty plan, then a good one | The second request carries codes and paths only; give-up after three calls |
| DET-RPR-2 | R-2 | Repair of a plan fault by code, without a second model call | deferred: no fault class that code can fix is adopted; written when one is named | One such fault class | One faulty answer, no second answer scripted | The plan is adopted with one model Operation |
| DET-PIN-1 | — | A contract that changed after admission is not used (PI-3) | new: task 11 | A step that needs approval; a test catalog whose version can be raised | One-step plan | After the version is raised and the person approves: zero provider calls; the run is stopped with `contract_changed`; one stop report |
| DET-RTY-1 | — | A read without evidence is given up after its limit (PI-4) | new: task 12 | A retry-safe `QUERY` whose provider always errors and has no record | One-step plan, or a set of two alternatives | Three attempts; the Operation is `FAILED`; the next branch runs when there is one |
| DET-RTY-2 | — | An effect without evidence stops as uncertain and never hands over (PI-4) | new: task 12 | A retry-safe `ACTION` in a set of alternatives, same provider | The set | Three attempts; state `UNKNOWN`; the second branch has no Operation; the run is stopped as uncertain |
| DET-ALT-1 | — | A refusal hands over, an unknown outcome does not | exists: `TestARefusedBranchHandsOverToTheNextAndTheGoalIsAchieved` (`alternatives_test.go:82`), `TestAnUnknownOutcomeNeverHandsOverToTheNextBranch` (`:157`) | Two means of transport | A set of alternatives | As the names say |
| DET-APR-1 | — | An approval is for exactly one step, input and contract version | exists: `TestAYesForAnotherFingerprintIsNotAYesForThisStep` (`approval_test.go:285`) | A step that needs approval | One-step plan | A yes for another fingerprint approves nothing |

### Replanning and fact changes (PI-14)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-RPL-1 | R-3 | A revision keeps what took effect | exists: `TestWhatTookEffectBeforeTheChangeStaysAndIsNotSentAgain` (`replan_test.go:111`), `TestARevisionIsMadeOnceWhateverHappensToTheProcess` (`:211`) | — | — | Done steps are not sent again; one revision whatever happens to the process |
| DET-FCT-1 | F-1 | A fact change revises the plan (with the model) | exists: `fact_changed_test.go:45`, `:100`, `:133`, `:160` (the file has foreign edits) | Table, then taxi | A plan, then a second **model** answer | Same run and goal, plan revision 2, the taxi never sent, `robotelos.engine.replans` 1 for `fact_changed` |
| DET-FCT-2 | F-2 | A stale read is run again by code, without the model (PI-14 ladder) | deferred: gate G-14 | A derived read whose fact changed, the write not yet sent | Only the first plan | The read is sent again, the write goes out with the new version, no `mr…` Operation, the planner's call count unchanged |

### State and memory (PI-7, PI-8)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-MEM-1 | M-1 | A value given earlier in the conversation is not asked again (PI-7, prototype) | new: task 22 | A first request books with a value; a second request of the same conversation and principal | Planner leaves the value out, labelled as missing | No input wait is opened; the provider receives the stored value; the step's provenance is `history` with the first run as reference; no extra model call |
| DET-MEM-2 | M-1 | Isolation and determinism of the fill (PI-7) | new: task 22 | As DET-MEM-1 with another principal, another conversation, another account | As DET-MEM-1 | Each of them is asked instead; a crash after `m1` and a new earlier value give the same decision (the known values are frozen with the planning call) |
| DET-MEM-3 | M-1 | "The same as last time" across conversations | deferred: needs facts of scope `principal` with provenance (design section 5.3) | Two conversations of one principal | — | The value comes from a fact with provenance, not from model text |
| DET-RST-1 | M-2 | State is read from committed rows after a restart | exists: `TestS1_CrashAfterIntentCommit` (`scenario_test.go:291`), `TestS1_CrashAfterDispatchResolvedByEvidence` (`:330`), `TestS1_CrashDuringPlanningAsksTheModelAgain` (`:371`), `TestACrashAfterTheFilledStepWasSentStillGivesOneEffect` (`openslots_test.go:278`) | Crash hooks | — | One effect; the same question asked again; no decision from memory |
| DET-NAM-1 | — | A resource named by its display name is looked up (PI-8, O11) | new: task 23b | A resolver that returns one item | Planner writes the name into the id field, labelled as the person's with the quote | One lookup Operation `q/…`; the id is filled with source `lookup`; the derived read and the write use the id; no question |
| DET-NAM-2 | — | An ambiguous name is asked about; the first is never taken (PI-8) | new: task 23c | A resolver that returns two items | As DET-NAM-1; the chooser picks the second | An input wait of kind `choice` with two candidates; nothing is sent until the answer; the write goes to the chosen id |
| DET-NAM-3 | — | A name that matches nothing is asked for (PI-8) | new: task 23c | A resolver that returns no item | As DET-NAM-1 | An ordinary input wait; nothing is sent; an answer of "none" to a choice leaves the question open |

### Calls and tokens (PI-0, PI-6, PI-9)

| Id | E | Protects | Status | Setup | Scripted answers | Assertions |
|---|---|---|---|---|---|---|
| DET-CALL-1 | C-1 | **The call budget per scenario** | new: task 4 | The setups of `TestS1_RequestBecomesAnAchievedGoal`, DET-DRV-1, DET-SEL-1, DET-RPR-1 and a change of mind | As theirs | A table of expected calls by role (interpreter, chooser, selector, planner, narrator) and of model Operations per scenario; the test fails when a number rises; a change that lowers a number lowers the table in the same commit |
| DET-TOK-1 | C-2 | Token accounting | new: task 2 | The scripted model sends fixed token counts | Any | The token histogram sums equal the scripted numbers per role; the planner Operation's row holds its usage; a model without usage leaves it empty, never zero; nothing unbounded, no leak |
| DET-ANS-1 | — | An approval answered as data needs no interpreter call (PI-6) | new: task 18 | A step that needs approval | One-step plan; no interpreter answer scripted for the approval turn | The step runs once after approve and never after reject; the interpreter's call count is unchanged by that turn |
| DET-ANS-2 | — | A value answered as data fills the step (PI-6) | new: task 18 | A plan with an open value | The plan | The step is sent with the value; an answer for an old version or of another principal changes nothing; no interpreter call |
| DET-ACK-1 | — | The acknowledgement comes from the interpretation call (PI-9, prototype) | new: task 24 | A work turn, the switch on | Interpreter answer with the acknowledgement member | The narrator is not called for the acknowledgement; an acknowledgement that claims something falls back to the narrator; with the switch off the narrator is called as before |
| DET-MCP-1 | G-1 | The goal path over a real MCP mock | new: stage 2 task S2-6 | One capability implemented by the mock's `echo` tool (read-only) and one by its `slow` tool (not read-only), through one connection row | One-step plan | One counted call at the mock under the engine's idempotency key; Operation and fact rows; the same connection and secret reference serve a `react` tool with its own Operation capability and policy question; a crash after dispatch of the `slow` capability gives no second call |

### Scenarios of the `react` strategy (listed only)

Owned by [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) and [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md): a model-only run (their task 4), one tool call over the MCP mock (task 5), invalid tool arguments (task 8), an unknown outcome of a writing tool (task 9 and spike SP4). They share the fixture and nothing else; none of the scenarios above applies to a `react` run.

### How part 2 relates to the gates

- DET-CALL-1, DET-TOK-1, the prompt-size ceilings and every "exists" row run with `make check` (integration tag): they are **count gates** and fail the build.
- A prototype's scenario (DET-MEM, DET-NAM, DET-ACK) proves the mechanism does what it says with the switch on. Whether it becomes product behaviour is decided by its measured gate with a real model ([PLANNING-IMPROVEMENTS-ROADMAP.md](PLANNING-IMPROVEMENTS-ROADMAP.md), section 4), never by the scripted scenario alone.

## Part 3: goals that are achieved over time (epic robotelos/robotelos#592)

Status: PLAN (2026-12-18), under review. Milestone 0 is built; the rest is not.

### 3.1 Design in one paragraph

There is no proactive feature. A Goal is achieved by a plan, and a plan step may **wait** (for a time) or **watch** (read a source every period until a typed condition holds, or the horizon passes). The engine derives each watch leaf from the Operation ledger and the database clock; between two reads the run sleeps on a durable `TIMER` wait. A goal that never ends is a Goal of kind MAINTAIN that spawns one finite ACHIEVE goal per slot. Observations are typed facts with provenance; a plan declares what it reads and intake wakes only the runs that read the key. When the work finishes or needs the person while nobody is connected, `notify` tells them on a channel, with no text in the payload. Built: the wait/watch step (W1-W5), delivery with evidence (N1-N9, G1-G2). Everything below is not built.

### 3.2 How a scenario is written (the SDK)

Each scenario has two parts, and a behaviour is tested at the lowest layer that can show it (test-pyramid.md):

1. **A spec** in `runtime/internal/scenarios/testdata/specs/proactive/<id>.json`, in the format of `evals.Spec`, played by the in-process runner on the real composition (protocol server, PostgreSQL, engine) with scripted edges. It states what a person sees: what they said, what the agent said and when, which effects exist at the provider (`expected_effects`), and which durable state holds (`state_equals`). The same file can later run against a deployed target with `robotelos-e2e`.
2. **A Go integration test** only for what no conversation can show: a crash between two commits, two engines at once, a clock, a tenant boundary. The scenarios package already injects crashes through engine hooks, which no deployed system allows.

What the SDK lacks for a goal that is achieved over time, added in milestone 0 with unit tests in `evals` first:

| Gap | Addition | Why |
|---|---|---|
| "told once" cannot be said | criterion `agent_said_times` (`value`, `n`: exactly n agent messages contain it) | a duplicate notification is the main failure |
| "the agent spoke on its own" cannot be said | criterion `agent_said_after_ms` (`value`, `n`: the first message containing it came at least n ms after the last user message) | proves the work was not an answer to a turn |
| the runner waits for every run to finish, so a parked watch times out | the runner ends at `end: on_goal`, and quiet means "no open turn and no run that can be claimed now" | a watch is parked by design |
| the stop reason is only in telemetry | the stop code is in the data of the stop report, and the runner exposes it as state `stop_code` | a spec must tell "horizon passed" from "source unreadable" |
| a scenario needs its own catalog, providers and plan | a Go table `profiles[spec.ID]` next to the runner; the spec stays plain data | the spec format is shared with the deployed runner and stays unchanged |

### 3.3 Milestones

Each milestone: failing scenario first, smallest change, review of the diff, then the next. A milestone is done when its acceptance holds and its verification commands pass.

| M | Scenarios (from the catalogue in 3.4) | Engine or platform change they force | Acceptance |
|---|---|---|---|
| M0 | W1-W5 as specs | SDK additions in 3.2; stop code in the report | W1-W5 pass as specs; mutation: remove the TIMER wake and W2 fails |
| M1 | T1 late wake-up, T2 clock skew, T4 horizon tie, T6 slow read | a step says what a late wake-up means (`onMiss`: act, skip, ask; `lateAfterSeconds`); no overlapping cycles for one watch | a run woken after its window skips or asks as declared and says so once; a skewed process clock changes nothing |
| M2 | O1 flapping, O2 garbage reading, O3 frozen source, O4 drift, O5 injection | bounds on the watched field; a consecutive-reads rule; "unchanged for n reads" ends as its own reason | a reading outside its bounds never achieves a goal; page text never reaches a model or a step |
| M3 | M1 overlap, M2 slot exactly once, M3 re-arm with cooldown, M4 budget, M7 catch-up | Goal `kind` (ACHIEVE, MAINTAIN) and `parent_goal_id`; a schedule row with `next_fire_at`; spawn keyed by `(goal, slot)` | two engines and a crash between spawn and advance give one child per slot; a skipped slot is told |
| M4 | E1 webhook wakes only the runs that read the key, E2 duplicates and old versions, E3 finished run, E4 forged, E6 poll and webhook | observations as facts with provenance and version; the watch set derived from the plan; wake by key | an event wakes exactly the runs whose watch set holds the key; a stale version changes nothing; a foreign account changes nothing |
| M5 | S1 write under a pre-approved scope, S2 price above the cap, S3 capability changed, S4 suspended account, S6 pause | authority revalidated when the step fires; scope and expiry on the approval | an out-of-scope price asks again and sends nothing; a stop beats a read in flight |
| M6 | D1 quiet hours, D3 channel fallback, D4 fatigue limit and digest, D5 reply routing, D7 consent revoked | a gate before delivery (DB clock); reply correlation | no send after the revocation commits; at most n per period |
| M7 | R1 herd, R2 coalescing, R3 poison watch, R7 compaction | jitter, per-account and per-source limits, one shared read per window, quarantine, compaction of old cycle Operations | 1,000 watches of one product cause one read per window; a watch that crashes the engine n times is parked and reported |
| M8 | R6 mixed versions, R4 failover | a plan-format version on the claim | an engine that does not know the Observe leaf does not claim the run |

Order inside a milestone follows the ★ marks of the catalogue. Not planned: W7 voice, D2 real WhatsApp templates (needs the provider's sandbox).

### 3.4 Catalogue

W1-W5 are built (wait then act, price watch, horizon, unobservable source, restart). N1-N9 and G1-G2 are built (notification and the two reports of work that ended while nobody was connected). The rows of 3.3 refer to the scenario names of the proposal list in the epic; each gets a spec id `proactive-<name>` and an acceptance line when its milestone starts.

### 3.5 Verification, per milestone

```
gofmt -l runtime
go vet -tags=integration ./runtime/...
ROBOTELOS_TEST_DATABASE_URL=... go test -tags=integration ./runtime/internal/scenarios/ -run 'TestProactive|TestW|TestSpec' -count=1
ROBOTELOS_TEST_DATABASE_URL=... go test -tags=integration ./runtime/dataplane/... ./runtime/internal/evalkit/... -count=1
go test ./runtime/internal/evalkit/evals/ -count=1          # SDK additions, no database
```

Plus a mutation check per milestone: remove the behaviour and show the scenario fails. `make check` and pgTAP run in CI; a local run is claimed only if it was run.

### 3.6 Risks and open decisions

- **Reopen or successor** when a goal is achieved and the person changes their mind (#294, FR-104). This plan builds the successor (`parent_goal_id`); reopening needs the owner's decision.
- **Standing goals and the cap of five open goals**: undecided; M3 assumes they do not count and says so in the test.
- **Minimum polling period** is a product decision; the code bound is `MinWatchEvery` (one second) for tests.
- **New tables need RLS and a pgTAP test** (`db/AGENTS.md`). pgTAP cannot run in this environment, so those tests are written and reviewed but not run here; CI is the evidence.
- **Real providers** (WhatsApp window and templates, idempotency keys of the channel libraries) are unverified until their adapters and sandboxes exist.
