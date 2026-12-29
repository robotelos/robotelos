# Design: several goals in one conversation

> Status: TARGET | 2026-11-25 | Built: layer 1, by its own status line and the ledger; verified by existence: migration `20261125100000_waits_per_run.sql`. Not yet run live. Layers 2 and 3 are not designed. Path pinned by that migration. *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md)): goals belong to an owner, not to a conversation, for every agent, and the cap of five goes (decision 6). The text below describes the code of layer 1: goals found per conversation and a cap of five. Until built, the code still does both.*

**Place in the whole design (added 2026-11-25).** This note stays the authority for several goals in one conversation. Seen in the code on 2026-11-25 (not rerun): `engine.OpenWorkItems` (`runtime/dataplane/engine/workitems.go`), the cap `MaxOpenGoals = 5` (`engine/submit.go`), questions and approvals per run (`db/migrations/20261125100000_waits_per_run.sql`), the chooser, and the scenario tests of `runtime/internal/suites/scenarios/multigoal_test.go`. In [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md): layer 1 is part of "what is built" (section 1); layer 2 (`dependsOn` between goals) is a precondition of hierarchical planning (PI-12, deferred); a Goal Manager service with priorities and a shared fact store stay rejected (its section 7, N2 and N3); the chooser pattern (a closed list of refs plus "none") is reused by the prototype PI-8. Still true and against the rule of owner decision O12: `runtime/dataplane/goalagent/bind.go` holds ordinal words in English and German (item 7 of section 6 below says it is not used for this design; whether it is removed is an open question of the new design, question 6).

Status: **layer 1 built (2026-11-25), not yet run live.** Written 2026-11-24 for the scenarios S9 (independent parallel goals), S49 (cancel must not cancel unrelated), and, later, S10, S11, S14, S15. What was built and measured is in the ledger rows E21 to E23 (`ROBOTELOS-AGENT-PROGRESS.md`); section 6 is the review that changed the design. **Open in layer 1:** the answers to open questions and the known values (`ChangeableValues`) are still read for the newest run, a durable pending wish (the reply to "which one?" relies on the conversation history), a cap per account, the live run of the specs S9 and S49. Layers 2 and 3 are not designed further.

## 1. What is true today

Evidence from two read-only reviews (Go code, the earlier version):

- **A conversation already holds several RUNNING runs.** A second request for work starts a second run (`goalagent/agent.go:278-287`, `engine/submit.go:77-80`); nothing replaces or checks the first one. A goal is one to one with a run (`engine/planning.go:220,244`). Both runs progress in parallel (`RunOnce` claims any due run).
- **Everything that acts on "the work" picks the newest running run** (`ORDER BY created_at DESC LIMIT 1`): abandon (`engine/abandon.go:79`), suspend and resume (`engine/suspend.go`), replan (`engine/replan.go:54`), open work, change values, the interpreter's `<open_work>` (one line). With two running goals the older one cannot be stopped, paused or changed unless the newer one ends first.
- **The person cannot name a goal.** The interpreter sees at most one objective and its acts carry no target.
- **Two open questions of different goals can cancel each other.** An open question is unique per `(conversation, task_key)` (`db/migrations/20261123100000_input_obligations.sql:26`), and `task_key` is the plan's step key, not run-scoped. `openInputWait` cancels all open questions of the conversation (`engine/waits.go:160`).
- **Facts are scoped to a goal**; nothing reads another goal's facts (S10 has no support).
- **No decision exists** for several concurrent goals: `DESIGN-TASK-CONTRACT.md:220` leaves "multi-goal conflicts and prioritisation" out; the PRD's Goal Manager is not built.
- **The earlier version has no answer either.** S9 and S49 are the only executable scenarios there; S10, S11, S14, S15 are one-line rows. There is **no code that decides which goal a message is about** (the plan says: rules first, an LLM only when unclear, ABSTAIN asks the person; designed, not built). Goal relations (`dependsOn`, `sharesConstraintWith`, `conflictsWith`, `supersedes`, `derivedFrom`) exist as types and a propagation function but have no creator and no store. Priority never reorders work there (decision G6).

> 2026-12-22 (robotelos/robotelos#855): the person can also ask how one of the goals is going, or all of them, and change one while another waits for a value. The interpreter is told all the work that can be changed, not only the newest. See [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md), 3.31.

## 2. Proposal: three layers, built in this order

### Layer 1: name the goal (this slice: S9, S49, and the repair of what pause, resume, abandon and change do)

1. **Every open run is a candidate with a short id.** A function `engine.OpenGoals(account, conversation)` returns all runs that are RUNNING with a goal that is ACTIVE or SUSPENDED: `{run id, ref, objective, status}`. `ref` is a short stable label made from the order of creation in the conversation (`g1`, `g2`), shown to the interpreter, never to the person.
2. **The interpreter is told the list** (`<open_work ref="g1" status="active">…</open_work>`, `<paused_work ref=…>`), and the acts that are about one piece of work (`CANCEL_WORK`, `SUSPEND_WORK`, `RESUME_WORK`, `AMEND_WORK`) carry an optional `target`: the ref. The model copies a ref, it does not name anything in words, so no word of any language is in the code.
3. **Resolution in code, from the acts only** (`interaction.Decide` and the agent):
   - one candidate: the act is about it, with or without a target;
   - several candidates and a target that is one of them: that one;
   - several candidates and no valid target: **the person is asked which** (a new narrator fact `work.which`, listing the objectives in the person's words). The wish is not recorded until they answer. This is the ABSTAIN rule of the TypeScript plan.
4. **The engine takes the run id.** `RequestAbandon`, `RequestSuspend/Resume`, `RequestReplan` get an optional run id; without it the old rule ("the only candidate") stands and more than one is `ErrAmbiguous`.
5. **Repair what collides.** Open questions unique per `(conversation, run, task_key)`; `openInputWait` and the supersede of open questions only within the run; the approval index per run. A migration and pgTAP tests.
6. **Isolation test (S49):** two goals, abandon one by its ref, the other is ACTIVE, unchanged, and finishes.
7. **Parallel test (S9):** two goals progress independently; finishing one leaves the other ACTIVE.

What stays out of layer 1: priority (decision G6: it orders tasks only; nothing orders work here), relations, shared facts.

### Layer 2: relations between goals (S11, S15), later

Only `dependsOn` first (a goal does not start its steps until the goal it depends on is achieved; if that goal changes, the dependent is put in question, as a fact change does today). Created by the Goal Manager or by the person's words; a table `robotelos_goal_relations` with a cycle check. Decision O2 (delete `parentOf`, `partOf`, `contributesTo` between goals) is followed: they are not built.

### Layer 3: shared facts and region invalidation (S10, S14), later

A fact with a scope wider than one goal (`account` or `conversation`), readable by another goal only after a person confirmed a derived constraint (S10). Invalidation by region (S14) rests on layer 2.

## 3. Risks and how to measure

- **Interpreter:** new `target` member and changed context; the interpreter evaluation must be run again on the dev and held sets (qwen3:8b) and the older cases must not get worse; new cases with two open works (naming, ambiguity, no target). The known regression `ans-h4` (held) is not to be made worse.
- **A second request while one runs is not always a second goal.** Today it always is. "Also remind me tomorrow" is a second goal (correct); "make it eight people" is an amendment of the first (the interpreter decides). Nothing changes there.
- **Concurrency limit:** none today. A cap (for example five open goals per conversation, then a refusal that tells the person) is proposed so that a prompt injection cannot start hundreds of runs. *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): no cap is wanted; admission is limited by rate per turn and per owner instead.*
- **Pause and resume of the earlier slice** (`PausedWork`, `OpenWork`) become lists; their tests are extended, not replaced.

## 4. Changes (layer 1)

| Where | Change |
|---|---|
| `engine` | `OpenGoals`; run id on the Request functions; `ErrAmbiguous`; `ErrTooManyGoals` |
| `db/migrations` | question and approval uniqueness per run; pgTAP |
| `interaction` | `target` on four acts, validated against the open refs; render of `<open_work ref=…>`; `Decide` outcome carries the target; context violation for a ref that does not exist |
| `goalagent` | resolution, `work.which` fact, calls with the run id |
| `narrator` | `work.which` (kind, assertion, fallback, prompt rule) |
| `prompts/interpreter.md` | the target rule |
| `evalkit` | cases with two open works; `OpenWork` becomes entries with refs |
| scenarios and specs | S9, S49 in process and as e2e specs (a conversation with two requests) |

## 5. Questions for the owner

1. **Ambiguity:** when the person says "forget it" and two goals are open, ask which (proposed), or take the newest as today, or stop both?
2. **Is a second request always a second goal** (as today), or should a request that clearly belongs to the first goal join it? (Proposed: unchanged; the interpreter's AMEND_WORK already covers "change that".)
3. **Cap:** is five open goals per conversation right? *Note (2026-12-29, [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6): answered. There is no cap of open goals.*
4. **Order:** layer 1 now, layers 2 and 3 as separate designs after the interpreter measurement?

## 6. Review of 2026-11-25 (an independent reviewer, read-only, verdict GO WITH CHANGES) and what changes in layer 1

Layer 1 as written in section 2 does not make S49 true. The changes, each checked in the code by the reviewer (file:line in the review notes of the session):

1. **Candidates are open work items, not only active goals.** Runs still planning (no goal yet), PAUSED runs, and the open question of a request that has no plan yet (a planless question: its run has ended and the answer is a new run) are work the person can drop. `OpenGoals` becomes `OpenWorkItems`.
2. **More places pick the newest, or cancel across goals**, and are in scope: the stop in `goalagent` also cancels the open planless question whatever it belongs to; a new request cancels it too; a planless question's supersede cancels the step questions of other goals (`engine/waits.go:161`); a yes or no picks the newest approval and `openApproval` supersedes all approvals of the conversation; an answer fills every goal whose step and field have the same name (`fieldKey` is not run-scoped); `ChangeValues` and `ChangeableValues` take the newest run and `ChangeValues` has no starter check. ANSWER_INPUT, APPROVE and REJECT need run scoping, not only the four acts listed.
3. **Command ids contain the run id** (today kind, account, conversation and trigger only), so "cancel both" is two commands, not one.
4. **`Decide` carries targets per act**; "cancel wins over amend or suspend" becomes per target.
5. **Refs are stable:** numbered over all runs of the conversation (tie-break on run id) and never reused.
6. **The ref list conflicts with an earlier measurement** (a small model scored 4 of 16 with both open work and open values shown; the agent hides `<open_work>` while questions are open; a strict-schema model fills every member of an act). **Mechanism changed:** the main interpreter stays as it is. Only when a targeted act meets more than one candidate, a second small inference chooses among a per-request enum of refs plus "none" (the selector pattern measured at 42 of 42 for H4). "None" asks the person.
7. **The pending wish is durable:** a pending command or wait of a kind "which", with the candidates and a time to live, so a restart or a redelivery does not lose it; any other act in the next turn drops it. The existing `bindChoice` is not used (it binds only an exact option).
8. **The cap** is checked inside the `submit` transaction under a conversation lock, counts runs that are still planning, exempts `SubmitAnswer`, also caps per account, and the refusal is a narrator fact.
9. **The inspection counts goals by status for the whole conversation**, so a spec cannot tell which goal is active: add `goals: [{ordinal, status}]` (or counts per ref), and let the lint accept a required branch on the new key.
10. **Priority (S12) is out for good** (nothing orders work: `RunOnce` orders by `wake_at`; in the earlier version priority orders tasks only). **S13's approval recheck on resume is out of scope** (approvals keep lapsing while suspended; re-asking on resume is not built).
11. **Do not build:** a relations table, priority, shared facts, a model router for every turn, refs shown to the person.

Scenario cases the work must include beyond S9 and S49: cancel while the other goal is still planning; cancel while the other goal's planless question is open; a yes with two approvals open; the same step and field open in both goals; "cancel both"; the "which" answer arriving after one goal finished; a person who did not start the work naming a goal; a redelivered message; German and mixed-language naming; voice (ordinal answers); the sixth request; "forget the taxi" as a step of g1 (a change with a target, not a stop).

**Specs.** S9: table (asks for the party size); on `waits_input_open >= 1` say "Also book a taxi for 18:30 today"; when the taxi is booked say "four people"; expect `goals_achieved = 2` and exactly one table and one taxi. S49: the same start; second request, then "Forget the taxi request"; expect `goals_abandoned = 1`, `goals_achieved = 1`, one table, no taxi (the taxi must be approval-gated or slow so the stop can land). Run serially and alone on the stack.

**Order.** (b) the five stale tests: already corrected at HEAD by `b9e7eff6` (expectations carry the day; not rerun, Docker was off); then layer 1; then the silent fact upsert together with S34 (it is a design gap, not a defect today: invalidation exists only through FACT_CHANGED, and a re-check step does not exist yet).

**Amended steps for layer 1:** (1) rerun the five tests; (2) this design update; (3) red tests in `scenarios`: `TestAbandoningOneGoalLeavesTheOtherActiveAndItFinishes`, `TestTwoGoalsProgressAndFinishingOneLeavesTheOtherActive`, `TestAQuestionOfOneRequestDoesNotCloseTheQuestionsOfAnother`, `TestAYesWithTwoApprovalsOpenApprovesNothingUntilThePersonSaysWhich`, `TestOneAnswerFillsOnlyTheGoalItIsFor`, `TestOneMessageCanStopTwoGoals`, `TestAStopWhileAnotherRequestIsStillPlannedStopsOnlyTheNamedOne`; (4) migration and pgTAP: input uniqueness `(run_id, task_key)`, approvals `(run_id, node_key)`; (5) engine: run-scoped supersedes, `OpenWorkItems`, run id on every Request function and on `ChangeValues`/`ChangeableValues` (with a starter check), run id in command ids, `ErrAmbiguous`; (6) the cap inside `submit` (`TestTheSixthRequestIsRefusedAndToldAndStartsNoRun`); (7) `interaction`: per-act targets in `Outcome`, the selector with an enum schema; (8) `goalagent`: resolution, the durable pending wish, `work.which`, run-qualified field keys; (9) narrator: `work.which` and the refusal fact; (10) measure: the interpreter dev and held sets unchanged (no regression, including `ans-h4`) and a new selector dataset (two or three works, English and German, none and ambiguous); (11) inspection per goal and lint, e2e specs for S9 and S49, controls run; (12) telemetry (an open-goals gauge and a resolution counter: single, by ref, asked, none; no run ids as labels), ledger row, `make check`.

**Open questions (owner):** (1) does a second request while a planless question is open cancel that question or leave it (today: cancels it)? (2) is the cap per conversation, per account, or both (proposed: both)? (3) may a "which" question stay open across unrelated turns (proposed: no, any other act drops it)? (4) the engine's role for the cross-run supersede: RLS applies to the application role; the engine role is trusted. To check.
