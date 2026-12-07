# Diagnosis: the 16 older e2e specs on the live stack

> Status: PLAN | 2026-11-26 | Findings and open fixes; nothing here is fixed. Proof: the runs named below.

**Runs.** qwen3:8b for interpreter, narrator and planner; own dev stack with `ROBOTELOS_ENGINE_TEST_CAPABILITIES=true`; `robotelos-e2e --profile live --k 1 --quiet 15s --specs runtime/internal/evalkit/e2e/testdata/specs`. One run per spec, so these are findings, not pass rates.

**Result: 5 of 16 pass, 11 fail.** The same 5 pass and the same 11 fail with a binary built from `69015b01` (before the goal work: suspend and resume, several goals, the live fixes). **The goal work did not cause any of the 11.** When they started failing is not established; `E06` (2026-11-23) reports 13 of 16, on an older build with other settings.

The German specs (`work-reminder-de`, `clarify-then-answer-de`, `question-needs-time-de`) were removed on 2026-11-26: e2e scenarios and tests use English.

## Product defects

| # | Specs | What happens | Evidence | Where to fix |
|---|---|---|---|---|
| 1 | `clarify-then-answer-en`, `-de` | The person answers "tomorrow at 9" ("morgen um 9 Uhr"). The answer command is `REJECTED / ANSWER_INVALID` with the value `"at": "tomorrow at 9"`; the same question is asked again, with no word about why | engine commands and waits in the dev database | The field `at` is a date and time. The interpreter is told to write numbers and times of day in a normal form, but not a date with a time: either it is given the calendar and writes the value, or the answer goes through the planner |
| 2 | `clarify-loop-guard` | "hmm, not sure" fails the turn: the interpreter wrote `ANSWER_INPUT` with a disposition other than RESPOND | gateway log: "an answer needs disposition RESPOND" | `interaction` normalization, as done for waiting and going on |
| 3 | `approval-yes`, `approval-no-fallback`, `replan-while-waiting` | The run pauses before any approval: "the planner made the same fault twice". The plan chains `taxi.book`, `test.walk`, `taxi.book` by `dependsOn` instead of an alternative | planner results in the database. **The exact fault text was not read** | Planner: express "X, or Y if X is not possible". The specs also expect `test.ride` (a ride that needs a yes), but the sandbox now registers `taxi.book`, which needs none: the planner takes it, so these specs cannot pass as written |
| 4 | `cancel-while-running` | The reminder exists before "Forget it" arrives: the plan has no `dependsOn` between the wait and the reminder, and a second wait step | planner result | Planner: order "wait, then remind" |
| 5 | seen inside 3 | After "No, I do not want a taxi" (read as a new request) the question could not be written: the narrator model asserted CANCELLED for a `plan.needs_input` fact, five tries, **the run paused and the person never got the question** | failed `conversation.post` operation | A question needs a fallback sentence when the model cannot write it, or another try with the feedback |
| 6 | `work-reminder-de` | The acknowledgement is in English | transcript | Narrator model; no cause established |

## Specs that are probably outdated

| Specs | Why |
|---|---|
| `question-needs-time`, `-de` | They expect no goal while a value is missing. A plan is now adopted with open values, so a goal exists (`DESIGN-EARLY-GOAL.md`, removed 2026-11-27, is superseded by `DESIGN-TASK-CONTRACT.md`) |
| `unsupported-mail` | They require that the first message does not contain "send" or "mail". The only message seen is the refusal itself. **Why no acknowledgement came first was not established** |

**Note, 2026-11-29.** `question-needs-time` and `unsupported-mail` were updated (version 2 of each). `question-needs-time` now allows the goal of an open question and checks that nothing was authorized, sent, achieved or claimed. `unsupported-mail` now rejects claims of sending instead of the words "send" and "mail". The removed German twin is not affected. A later live run on 2026-11-29 (text channel, qwen3:8b, test capabilities on, k=3) passed both: `question-needs-time` 3/3 (3 criteria not applicable, the scripted-only ones) and `unsupported-mail` 3/3. On 2026-11-30 both also passed 3/3 over voice (local Speaches, English, the same model; mean word error rate 0 over 6 utterances; time to first audio P50 7.7 s, P95 19.8 s, above the 16 s of `voice/scripts/budgets.json`, which the run did not apply). `question-needs-time` does not count completed runs: a question with no plan completes its run (`engine/planning.go`, `finishPlanless`).

## Order proposed

1 (the most basic follow-up a person can give), 5 (a lost question and a paused run), 2, then the planner items 3 and 4, then the specs. Each with a failing test or dataset case first and, where a prompt changes, a measurement.
