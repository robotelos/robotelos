# Development plan for work, external effects and evidence

> Status: PLAN | 2026-11-25 | Executed: P01 to P07 and V05 of the task list; stages 2 to 5 not started. Translated from German on 2026-11-25 at the same path with the same structure; no technical statement was changed. Verified against the code: the linked files exist, `engine.OutcomeProvider` and `engine.ErrRefused` exist (`runtime/dataplane/engine/types.go`), no provider outcome `PENDING` exists in `runtime/dataplane/engine`, and the engine role still uses the policy `allowAll` (`runtime/dataplane/engine_role.go`). Statements that the code or the progress ledger has overtaken are marked **[STALE]** and listed in "Check against the code". No test was rerun.

**Status when written:** Approved by the owner; implementation is under way. P01 to P07 of the first text and provider slice are done. V05/V06 (real speech input and output over WebRTC) and the follow-up packages O01 to D01 remain open **[STALE 1]**. The basis is Robert Winkler's *Goal Managers, Task Planners and Behavior Trees in LLM-Based Multi-Agent Systems*, Edition 0.7 of 20 November 2026 **[NOTE 5]**. Page numbers refer to the printed numbering of the study. The recommendations are design decisions. The study supplies implementation contracts and test cases for them, not a measured superiority of one planning strategy.

The first deliverable is **one verifiable table reservation over Conversation Sync and voice**. Both channels run the same JSON scenarios with real models. A generic HTTP test provider keeps every booking in its own store. The test reads back from there, independently, whether a reservation was made, with which parameters and how often. Acceptance runs with a synthetic provider. A sandbox run stays a separate option, to check the guarantees of a concrete vendor later.

The [concrete task list](work-and-evidence-implementation-tasks.md) defines provider and speech contracts, dependencies, start files and check commands. It is the work order for implementing in small steps.

## Check against the code (2026-11-25)

| # | Statement in this plan | What the code and the ledger say now |
|---|---|---|
| 1 | V05 is open; voice binaries and local speech services were never started end to end | **Stale.** The task list's note of 2026-11-23 records V05 as done. The ledger (`robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md`, rows E02 to E06) records runs with real speech (Speaches, LiveKit in Docker) on the owner's machine; E06: goal agent on Ollama `qwen3:8b`, voice 12 of 16 specs. V06 is still open: in E06 `reserve-table-en` "could not be made" over voice. |
| 2 | "Local speech adapters are implemented and tested" | **Stale.** `voice/localspeech` and `voice/speechconfig` do not exist; the Speaches provider replaced them (`voice/speaches`, `voice/provider`, `VOICE_PROVIDER=speaches`). |
| 3 | The implementation worktree is based on `7ce002b` | Historical. The work is merged into the branch this document is on. |
| 4 | Goal Manager: activation, criteria evaluation, revisions, events for achievement and abandon | Still true, and `runtime/dataplane/internal/goals/goal.go` now also has `Suspend` and `Resume`. No type named Pursuit, Assessment or Readiness exists in `runtime/dataplane/internal/goals` or `runtime/dataplane/engine` (stage 3 and task G01 are not built). |
| 5 | The cited work | Owner decision of 2026-11-25: the normative source is the owner's book "Building Reliable and Durable AI Agents", subtitle "Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems: Lessons from robotics and game AI". This plan cites Edition 0.7 under the earlier title. OPEN QUESTION: whether the chapter, appendix and page numbers below still match the current edition; not checked. |
| 6 | Scenario ids SC-01 to SC-20, appendix items A.9 no. 1 to 26 | These are ids of the cited work, not of this repository. The repository's scenario ids are S1 to S50 (`runtime/internal/evalkit/catalog`) and A to X (`robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md`). Stage 0 asks for the mapping; no mapping document was found. |
| 7 | A Skill describes a reusable procedure | Owner decision of 2026-11-25 (O4): a Skill is versioned instruction text that may narrow the tools of a run; it is not code and not a capability. Read the sentence in that meaning (glossary, [README.md](README.md) section 2). |

The checkboxes of stages 0 to 5 are all unticked in the German original and are kept so. Which stage items are done is recorded per task id in the task list, not here.

## Starting point in Robotelos Go

The implementation worktree is based on `7ce002b` **[STALE 3]** and contains the changes for invalid input and the shared text and voice acceptance. This first delivery adds a real HTTP provider path, a typed provider outcome contract and independent effect checks. The live Conversation Sync run against Ollama `qwen3:8b` passed in three booking trials. Local speech adapters are implemented and tested **[STALE 2]**, but voice binaries and local STT/TTS services have not yet been started end to end in this environment **[STALE 1]**. [Existing goal planner plan](goal-planner-behavior-plan.md) · [Voice test plan](voice-quality-test-plan.md) · [Task list](work-and-evidence-implementation-tasks.md)

| Area | Already usable | Gap for the reservation |
|---|---|---|
| Engine and ledger | Intent before dispatch, stable operation keys, attempt counter, fencing, result and facts in one transaction, lookup on `UNKNOWN`; optional typed `OutcomeProvider` interface for `APPLIED`, `NOT_APPLIED` and `UNKNOWN` | Existing providers run over a narrow compatibility path. `PENDING` with a durable poll or callback wait is still open and belongs to O01. The HTTP lookup for operation keys that contain a slash is secured by a regression test as one encoded segment. [Engine](../../runtime/dataplane/engine/engine.go) · [Provider contract](../../runtime/dataplane/engine/types.go) |
| Goal Manager | Explicit activation, criteria evaluation, revisions and events for achievement and abandon **[NOTE 4]** | The current checker reads values from a fact map. The achievement event records the criteria results. Criteria revision, qualified sources and evidence are not yet a complete, traceable acceptance record in it. [Goal](../../runtime/dataplane/internal/goals/goal.go) · [Criteria](../../runtime/dataplane/internal/goals/criteria.go) |
| Planner and Behavior Tree | Validation, bounded repair, approvals, sequence, fallback and plan revision that keeps effective steps | For an external effect, approval and dispatch must cover the effective arguments, the provider binding and the current validity. A fallback needs an evidenced reason. A change of the user's goal needs a different revision than the exchange of a technical step. [Planner](../../runtime/dataplane/planning/taskplanner/plan.go) · [Behavior Tree](../../runtime/dataplane/internal/planning/behavior/behavior.go) |
| Observations | Provider results become facts. `FactChange` triggers replanning for an affected run. | For the reservation, a path connected to the outside is missing for authenticated, correlated provider observations with source revision, duplicate check, conflicts and late delivery. [FactChange](../../runtime/dataplane/engine/factchange.go) |
| Acceptance | The E2E runner checks new provider effects independently by count and parameters. A PostgreSQL scenario compares the engine receipt id and the actual provider effect id after a restart. Conversation Sync with real Ollama model roles passed the booking spec in 3 of 3 runs. | Voice end to end with real local speech models is not yet accepted **[STALE 1]**. The race variant of the provider stub tests is open because of the Windows `gcc.exe` ACL. A synthetic provider says nothing about a real restaurant system. [Effect check](../../runtime/internal/evalkit/e2e/e2e.go) · [Recovery scenario](../../runtime/internal/scenarios/reservation_provider_test.go) · [Voice test](../../runtime/dataplane/live_voice_integration_test.go) |

## Target model and responsibilities

Chapter 5 of the study (pp. 57 to 75) separates the desired outcome, the accepted responsibility, the chosen work, the execution and qualified knowledge. The following model takes over the distinctions that trigger a different decision in the first scenarios. The entries are domain terms. The physical storage follows their lifecycle.

| Term | Meaning and realisation in Go |
|---|---|
| **Goal and criteria revision** | The desired outcome, its conditions and the responsible owner. For the current view, show separately: **Pursuit** (for example activated or suspended), **Assessment** (met, not met, unknown), **Readiness** (for example ready or waiting) and **Achievement Record** (accepted criteria revision, evidence references, evaluation version, time). The public status is derived from these. Historical acceptances are kept when things change. For the first slice an extended Goal event can carry the Achievement Record. |
| **Commitment and Task** | A Commitment is explicitly accepted responsibility with a recipient, a scope and an acceptance criterion. A Task is work with its own result or its own responsibility. Simple local work stays a PlanStep for now. A Task or Commitment of its own follows as soon as a contribution must survive a plan revision or be accepted by an independent agent. |
| **PlanRevision and PlanStep** | The planner proposes a way. Go validates capability, dependencies, alternatives and conditions and lowers the admitted plan to the Behavior Tree. The definition of the desired outcome stays a decision of the Goal owner. A technical change of plan changes the Goal criteria only as far as their technical evaluation changes. A new business requirement needs an authorised criteria revision. |
| **Capability, Tool and Skill** | The Capability pins inputs, result and evidence rules. The Tool binds a concrete provider. A Skill describes a reusable procedure. **[NOTE 7]** Availability, current permission and approval for exactly the effective action are checked separately. |
| **AgentExecution, Operation, Attempt** | The current engine stays the owner of progress. The Operation identifies an admitted action. A repeated delivery attempt uses the same identity and the same key. An intentional second booking gets a new admitted Operation. A voice session or a change of worker does not create a new booking. |
| **External effect, Observation, Evidence and Fact** | The effect is the change at the provider. An Observation is a message from a source. After a check of source, contract version, Operation, effective action and resource it can count as Evidence. A Fact is the statement derived from it for one concrete decision. Several observations can evidence the same effect. Several external booking ids under the same key are a conflict that can be checked. |

### Which provider answer allows which decision

Appendix A.2 to A.7 (pp. 175 to 185) separates dispatch and delivery from the statement about what happened externally. Proposal for Robotelos: the normalised statement is kept with the existing Operation. The change of the state set and of the dispatch contract is agreed with [ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md) before the schema change.

| Evidence | Statement and control |
|---|---|
| **`APPLIED`** | The matching provider evidence confirms the application. It can close the Operation as `SUCCEEDED` and supply a qualified fact. Valid evidence stays valid even with an additional transport error. Whether the current Goal is met is decided separately. |
| **`NOT_APPLIED`** | The provider confirms that the Operation had no effect and can no longer apply. The reason determines the choice: a business refusal can open a fallback, missing authorisation blocks, a temporary refusal allows a bounded retry of the same action only as the contract says. A correction of the input may need a new admission. |
| **`PENDING`** | The provider accepted the request and is processing it. A correlation reference, a poll or callback path and a deadline must exist. The engine waits for reliable evidence. |
| **`UNKNOWN`** | Application remains possible, for example after a timeout, an incomplete answer, an inconclusive lookup or an expired clarification deadline. The original binding and the open effect stay visible. A contradicting observation halts the current decision that depends on it until the contract rule or an authorised clarification decides. |

Provider calls and models run outside database transactions. The engine checks the versions it read at admission and records intent, dispatch and result in short transactions. An old worker cannot admit a new action. Valid late evidence can still clarify the originally admitted action. Existing operation ids are kept across migration and replay. For historical rows without sufficient evidence, no evidence is derived after the fact.

Conversation Sync stays, as in chapter 6 (pp. 76 to 94), the shared contract for acceptance, waiting, inputs, cancellation and result. Text and voice project the same accepted state of work. The narrator receives authorised facts with reasons and references for the current state. It may present an open effect neither as a success nor as a failure. The public interface needs no private plan or tree nodes for this.

### Comparison with the earlier version reference

The earlier version on `codex/runtime-harness-development` (`60cbe6829`) offers concrete comparison cases. `packages/application/src/semantic-observation/effect-reconciliation.ts` checks tenant, effect binding, confirmed observation and the result of the evidence resolver. `observation-change-dispatch.ts` routes observations by the affected subject and deduplicates wake-ups per event and scope. `packages/application/src/testing/effect-ledger-contract.ts` describes tests for lost answers and protected repetition. The Goal tests in `packages/domain/src/goal` supply counter-examples for concurrent changes, blocking and achievement. For Go these behaviour cases are taken over. The state authority stays with the existing PostgreSQL operations ledger as in ADR 0002.

## Implementation plan and task list

For every slice the implementation starts with the smallest reproducible failure case. Pure reducers and targeted fault and PostgreSQL integration tests may use scripts. The business E2E acceptance uses real models over Conversation Sync and voice with the same scenario, eval and runner SDK. The study states the test of the runtime contract in A.9 and the measurement of the strategy in chapter 11 separately. Both proofs belong to the plan.

### Stage 0 – Define the baseline and the executable acceptance

- [ ] Reconcile the local changes to the shared runner with the chosen Go baseline. Map the existing S cases, X cases and the study cases SC-01 to SC-20 into the existing catalog and update the status by evidence. Do not create a second scenario database. **[NOTE 6]**
- [ ] Run the live voice preflight completely with local LiveKit, real local speech-to-text and text-to-speech models and Ollama. Azure can be compared in addition as a speech model. Keep both reports. Keep classifying the existing local voice chain as transport integration.
- [ ] Fix a concrete reservation contract and the test limits. These include tenant, restaurant, time and time zone, party size, expected confirmation, allowed approval, idempotency duration, lookup semantics, callback or polling contract, and the wait and retry budget. A local contract may be explicitly synthetic. A sandbox vendor is chosen only when its API contract can be evidenced.

**Acceptance.** Both channels run the same reminder spec with real models and check the same business effect. The first red reservation case is: a confirmed request that is still being processed must not yet produce a booking confirmation or an achieved Goal. A.9 no. 7 and 23.

### Stage 1 – One reservation with independent proof of the effect

- [ ] Set up a stand-alone HTTP test provider with a separate store for `reserve` and `lookup`. Minimum cases: confirmed booking, booking refused on business grounds, and stored booking with a lost answer. Admin and control access stays in the isolated test network.
- [ ] Implement a small Go adapter behind the existing capability boundary. Record the provider binding, the relevant contract version, the effective inputs and the protection duration. For bookings, require the bound approval and a current grant limited to account and capability before sending. Today's `allowAll` of the test setup is not enough for that. Implement the result reducer first for direct `APPLIED`, evidenced `NOT_APPLIED` and `UNKNOWN`. Processing is treated safely as open until the asynchronous stage.
- [ ] Check with PostgreSQL that a repeated delivery of the same action returns its receipt, that a different meaning under the same id produces a conflict, and that an old worker cannot admit a new dispatch. Secure existing contracts for the reminder and for old plan revisions as regressions. An incompatible replay pauses or follows an explicit migration.
- [ ] Add an independent check of the world through a test runner extension. The checker queries the provider store or the sandbox over a read path of its own. Derive the expectation from the spec. Reconcile effect id, correct parameters and count with the ledger and the Goal. Missing evidence is a failure in the required profile. Control cases: an additional second effect, a wrong receipt id and a plausible closing message without a provider booking must turn red.
- [ ] Run scenarios with real speech and real models over both channels. The provider stays synthetic for the controlled runs, but the complete adapter and HTTP path is used. Keep the live run against an external sandbox as an evidence level of its own.

**Acceptance.** Exactly one reservation for the agreed time and party size exists at the test provider. With a lost reply the effect first stays open, the engine finds it by lookup under the same key and sends no second write. Matching evidence together with a transport error counts. An unusable answer triggers neither success nor a replacement booking. See SC-09 and A.9 no. 1 to 3, 5 to 8, 18 to 22 and 25.

### Stage 2 – Asynchronous observations and resumption

- [ ] Build a bound observation entry point for the first capability. Authenticate the source, resolve the account and the original Operation from the mapping, and record event id, body digest, provider or resource reference, source version, and observation and receive time. The same event with different content is a conflict.
- [ ] Add `PENDING` with a durable poll or callback mapping, a reconciliation deadline and a wake-up. Record observation, projection into facts and wake-up atomically. Late matching evidence clarifies the original Operation even after the deadline or a cancellation. The evidence is credited to the current plan revision only when the binding matches.
- [ ] Make time-controlled provider events possible in the shared runner. A declared test action waits for the matching provider phase and has the test application deliver a regular provider event. Plan, facts and ledger are changed only through the normal entry points. Cover crash, expired deadline and a new observation during a slow decision additionally with PostgreSQL integration tests.

**Acceptance.** An accepted booking stays open until poll or callback confirms. A duplicate, a foreign tenant, a wrong resource binding, an old source version and contradicting evidence trigger no new booking. A deadline without a conclusion produces `UNKNOWN`. A.9 no. 4, 7, 10, 17 and 23 to 25.

### Stage 3 – Goal change, partial progress and compensation

- [ ] Derive Pursuit, Assessment and Readiness first as a typed view of the Goal itself and its Operations. Journal the Achievement immutably with the criteria revision and evidence references. For the first case, AND criteria and explicit reasons for `UNKNOWN` are enough.
- [ ] Separate an authorised change with `expected_revision` and an idempotent receipt from the technical plan revision. Before the replan, check the read set of relevant facts and versions. Unaffected steps and bookings already made stay identifiable.
- [ ] On the restaurant and taxi example, distinguish between stopping future work and a cancellation at the provider. A cancellation is a bound Operation of its own with its own approval, fee and evidence. A reactive switch halts competing writes as long as the effect of the old path is unclear.
- [ ] Check the approval before dispatch against the effective action, binding and deadline. Add scenarios for browser and voice on the same Goal. Both views see the same canonical decision and traceable partial progress.

**Acceptance.** "German instead of Italian" before and after the booking gives different results. The old effect stays traceable. An unconfirmed cancellation is shown as open. In a race of two answers exactly one holds. A late old booking receipt does not meet incompatible new criteria. See SC-02/03, SC-05 to 08, SC-15/16 and SC-19/20, and A.9 no. 9, 11 to 14 and 26.

### Stage 4 – Qualified facts and reactive conditions

- [ ] For an expiring offer or a blocking reservation, first add a typed, local view with source, validity, version and support reference. Distinguish `supported`, `refuted`, `conflicted` and `undetermined` by declared rules. Bind important evaluation versions to the decision.
- [ ] Implement a hard precondition that fires only with valid evidence and current admission. For a statement from an empty authoritative query, also check the scope and the population version. Expiry can require a new check without a new event.
- [ ] Take exactly one reactive precondition case through planner, engine and tree. The engine processes durable wake-ups and decides between check, partial revision and waiting. The projection can be rebuilt from its sources without running writes again.

**Acceptance.** A new matching object during planning also makes a previously empty query stale. Expired, missing and contradicting data open no write path. A missing capability stays recognisable as unsupported in the complete catalog. See SC-10/12/13/18 and A.11 to A.13.

### Stage 5 – Independent responsibility and comparison of the strategies

- [ ] Introduce a Task and a Commitment only for a scenario with its own result acceptance and an independent recipient. Bind offer, acceptance and result to the logical recipient, revision, scope and budget. Clarify a lost acceptance with the same recipient. Reconcile effects already triggered before a competing replacement assignment.
- [ ] Compare a simple protected tool path and today's flat plan with a Behavior Tree under the same capability, admission, recovery and evidence rules. Add reusable methods, more complex search and parallelism only for a concrete use case or a measured limit of the flow.
- [ ] For an additional knowledge representation, show a recurring need for queries or derivation. Compare a typed PostgreSQL view and an optional graph on identical sources. Take into account the cost of updating, repair and stale decisions.

**Acceptance.** The parent Goal assesses the contributions together. The overall goal is achieved only when all agreed criteria are evidenced. A lost acceptance must not trigger a double delegation or a second booking. See SC-17 and A.9 no. 12 and 15/16. The decision on additional mechanisms is taken from the results of chapter 11.

## Approval and measurement

The first reservation contract is fixed in the task list as a local test contract. Before the first run, the concrete speech models, their versions and the execution host are documented. For a later sandbox run, contract, approval, protection duration, retry and deadlines must be determined again from the concrete provider.

The reports shall state per channel, provider, model and scenario: business success with evidence, number of unexpected effects, false success or failure messages, open outcomes and the time to clarification. For voice, add the content of the recognised key data and the time to the audible answer. Repeated runs and technical errors count in the evaluation. A scenario counts as passed only for the evidence level that was actually run. Before the next slice begins, acceptance results, open cases and the catalog are updated.
