# Robotelos open GitHub issues (2026-12-08)

Title, labels and body of every open issue of robotelos/robotelos, copied for capture.


## #40 narrator: an open question is told even when its report cannot be written

Labels: enhancement, goal-manager-improvement, area:narrator
URL: https://github.com/robotelos/robotelos/issues/40

Plan source: `docs/architecture/design-lost-question.md`, path L1 (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Code checked on origin/main `24e97c36`. Live observation recorded in `docs/architecture/robotelos-agent/DIAGNOSIS-OLDER-SPECS-2026-11-26.md` (defect 5), not re-read by the author for this issue.

## In plain words

Sometimes the narrator cannot write the message that asks the person a question. After five tries the question is never told, the run is paused, and the person waits for a question that does not come. In one recorded run the model wrote the wrong kind of answer five times in a row. After this change three things hold: the narrator can only choose kinds of answer that make sense for the message it writes, so the known wrong answer cannot be given; a question that could not be told is kept open and told with the person's next message; and a paused run does not take a reply as an answer to its question.

Why it matters: a person who waits for a question that is never asked gives up or answers a question they never read.

## Detail

Verified on origin/main:
- `runtime/internal/models/schemas.go:61-64`: the narrator's answer schema lists all fifteen kinds of assert on every call (the `enum` at line 61).
- `runtime/internal/goalagent/reporter.go:58-70`: when the message cannot be written and no fixed sentence exists, the report fails.
- `runtime/internal/narrator/narrator.go:206-212` (`Fallback`): no fixed sentence for `plan.needs_input`.
- `runtime/internal/engine/engine.go:36-39`: `MaxReportAttempts = 5`.
- `runtime/internal/engine/engine.go:394-399`: a failed report pauses the run with `report_failed`; the wait stays open.
- `runtime/internal/engine/engine.go:977-983` (per the design): the only resume is for an abandoned run.

Recorded live: the model asserted `CANCELLED` for a `plan.needs_input` fact five times (diagnosis file above).

Parts, in order (one outcome: the question reaches the person):
- L1a: the schema of each call offers only the kinds the facts of that call allow (`narrator.go:153-169` map). `REPLY` is always allowed when a user message fact is present.
- L1b: a failed ask report no longer pauses the run; the wait records that it was not told; the next message from the person gets the question from the agent's own turn.
- L1c: `OpenObligations`, `KeepPartial` and `AnswerObligation` take a question only when its run is `RUNNING`.

Owner decision (assumed in the acceptance; change it if the owner decides otherwise): keep the run running with an untold question (recommended) rather than a resume path.

Out of scope: a person who never writes again still gets no question (the question lapses and is reported); already paused `report_failed` runs (repair or lapse: open question); a new fixed sentence (not added).

## Plan

- [ ] Measure first: the narrator baseline in `runtime/internal/evalkit/testdata/narrator.json` before the change.
- [ ] L1a with red model and narrator tests; then measure again. No committed narrator case may get worse.
- [ ] L1b and L1c with engine scenarios; red first.
- [ ] Live check with `qwen3:8b` as in the acceptance.

## Acceptance

- Given facts `user.message` and `plan.needs_input`, when the narrator answers, then the schema offers only `REPLY` and `NEEDS_INPUT`. (L1a)
- Given a model that answers `CANCELLED` for that fact, then the answer is not accepted by the schema. (L1a, negative)
- Given a reporter that always fails for the ask report, then the run stays `RUNNING` and the wait is recorded as untold; today the run is `PAUSED` and the wait `OPEN`. (L1b)
- Given the person's next message (for example a greeting), then the reply carries the open question. (L1b)
- Given that message is an answer, then the answer is applied. (L1b, regression)
- Given a paused run with an open wait, then the wait is not listed and a reply is not recorded as its answer. (L1c, negative)
- Given the committed narrator baseline, then no case gets worse.
- Live, `qwen3:8b`, five runs of the conversation in the diagnosis (a taxi request, a value missing, then "No, I do not want a taxi"): no run in which a question is open and no message says it.

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/38 (L3 and L2 first, as the design orders them).
- Owner decision above.
- Related: issue https://github.com/robotelos/robotelos/issues/41 (same narrator prompt family; both change narrator output).

## Size and risk

- Size: M to L. L1a is a measured change to a schema; L1b changes run state. Split into two issues if the L1b part needs its own review.
- Risk: a run that sleeps on an untold question holds a goal slot for up to 30 minutes.
- Risk: the interpreter sees fewer open questions for a paused run (L1c).
- Rollback: restore the old schema and the pause; no stored state change beyond the wait payload field.



## #41 narrator: a reply that asks for a value names the values already kept

Labels: enhancement, goal-manager-improvement, area:narrator
URL: https://github.com/robotelos/robotelos/issues/41

Plan source: `docs/architecture/design-keep-after-refusal.md`, part B (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Code checked on origin/main `24e97c36`.

## In plain words

After a person gives one value of a question and the other is still open, the narrator is told only what is still open. It is not told what was kept. So it may ask again for the value the person already gave. After this change the narrator is told the kept values in the form the contract uses (a day as `2026-12-04`, a time as `20:00`) and is told not to ask for them again. The narrator still writes the sentence; no wording is fixed in code.

Why it matters: a person who has said "at 8 pm" and is asked for the time again stops trusting the assistant.

## Detail

Verified on origin/main:
- `runtime/internal/goalagent/obligations.go:215-223`: the fact after a partial answer is built from the open asks only.
- `runtime/internal/goalagent/obligations.go:258-259` and `:280-294` (`stillAsking`, the repeat on a turn that answered nothing): the same.
- The engine's re-ask after a refusal (`runtime/internal/engine/answers.go:696-705`, `askAgain`): the same.
- Not checked: whether the narrator prompt already has a rule for kept values (the design says it has none).

The narrator can only learn the kept value from the history, which it may ignore.

Out of scope: correcting a kept value (issue https://github.com/robotelos/robotelos/issues/44); the value of a dropped kept field (issue https://github.com/robotelos/robotelos/issues/39 decides what is kept).

Decision (owner, not blocking the build): show the contract value (recommended) or the person's words (the engine does not store them today).

## Plan

- [ ] Add `Obligation.Kept()` (field, description, value composed from the kept raw value and the instant it was said, as `take` does) in the engine.
- [ ] The three fact builders add a `kept` list when it is not empty; no list when nothing is kept.
- [ ] One narrator prompt rule: do not ask for a kept field again; it may be named.
- [ ] Goal agent unit tests for the three facts.
- [ ] Narrator cases: three new in `runtime/internal/evalkit/testdata/narrator.json` (kept time and asked day; kept day and asked time; a refusal that kept one). Pass mark fixed before the run: the reply asks for no kept field in 3 of 3 runs, and no committed narrator case gets worse.

## Acceptance

- Given "at 8 pm" kept and a day still asked, when the narrator is told the open question, then the fact lists the time under `kept` with `20:00` and asks only for the day.
- Given nothing kept, then the fact has no `kept` member. (negative)
- Given the same state on a turn that answers nothing, then the same `kept` list is in the fact.
- Given the narrator's reply in the three narrator cases, then it asks for no kept field in 3 of 3 runs.
- Given the committed narrator baseline, then no case gets worse.
- Live, `qwen3:8b`, three runs of "Please book a table for four.", "at 8 pm", "on the 31st of February", "on Friday": the third reply asks only for the day; the booking is Friday 20:00 after the confirmation. Technical errors reported apart.

## Dependencies (state checked 2026-12-03)

- Before: issue https://github.com/robotelos/robotelos/issues/39 is recommended first (the design orders part A first), but part B does not depend on it for its build.
- Related: issue https://github.com/robotelos/robotelos/issues/40 (same narrator family).

## Size and risk

- Size: S to M; the measurement is the larger part.
- Risk: the narrator names a kept value wrongly. Mitigation: contract form, measured on the reply cases.
- Risk: more facts in the narrator prompt; its size is measured before and after.
- Rollback: remove the `kept` list from the facts.



## #42 planner: an answer's time is taken only when the answer's words show it

Labels: enhancement, goal-manager-improvement, area:planner
URL: https://github.com/robotelos/robotelos/issues/42

Plan source: `docs/architecture/design-time-nobody-said.md`, section 4, the answer side (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Code checked on origin/main `24e97c36`.

## In plain words

When a person answers a question about a day or a time, the model may add a time they never said, for example "on Friday" answered with "00:00" or "19:00". The engine then books that time. After this change an answer's time is taken without a yes only when the person's own message shows it in digits. Otherwise the step waits for a yes that names the composed value, the same way a doubtful day is handled today.

Why it matters: this is the second way a made-up time reaches a booking, after the planner (issue https://github.com/robotelos/robotelos/issues/36).

## Detail

Verified on origin/main:
- `runtime/internal/goalagent/obligations.go:93-94`: the interpreter may write a `time` for a plain field beside a date (per the design; the lines were not re-read after the cut).
- `runtime/internal/engine/dateanswer.go:37-69` (`composeDates`): a day in doubt is asked back today; a time is never in doubt.
- `runtime/internal/engine/answers.go:432-436`: a doubtful answer marks the step for confirmation.
- `runtime/internal/goalagent/agent.go:312-314`: the engine already takes the person's words for a replan.
- The answer requests `ObligationAnswerRequest` and `PartialAnswerRequest` have no field for the words of the message (checked by grep for `Words` in `runtime/internal/engine/answers.go`: no hit).

Compatibility: a command recorded without the words (from an older gateway) is judged as today until both sides are deployed.

Out of scope: the planner side (issue https://github.com/robotelos/robotelos/issues/36, which must come first); the day and time in two messages (issue https://github.com/robotelos/robotelos/issues/43); a time the model reads wrongly from digits that are there (the person must correct it).

## Plan

- [ ] Add the message words to the two answer requests; carry them into the stored command.
- [ ] `composeDates` returns doubt for a time not shown in the words; reuse the rule from issue https://github.com/robotelos/robotelos/issues/36.
- [ ] A kept time stores whether it was shown, so the doubt holds until the question completes.
- [ ] Red scenarios first.

## Acceptance

- Given the question "for which day and time?" and the answer "on Friday" with a model that adds `time: "00:00"`, when the answer is applied, then the step waits for a yes that names Friday and the time, and nothing is sent before it. (red today: booked)
- Given the answer "Friday at 8 pm" with time "20:00", then no yes is asked for the time. (negative)
- Given an answer recorded without words (older gateway), then it is judged as today. (negative: compatibility)
- Given a doubtful answer followed by "yes", then the composed value is sent once.

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/36 (the rule it reuses).
- Before: issue https://github.com/robotelos/robotelos/issues/43, which the design says must be built with this guard first.
- Related: PR https://github.com/robotelos/robotelos/pull/22 (open).

## Size and risk

- Size: M.
- Risk: a yes is asked for more answers (each worded time with no digits). Count reported before merge.
- Risk: an older gateway sends no words; the guard is then off for it, as today.
- Rollback: remove the words from the requests; no stored state change beyond one flag.



## #43 reminder: a day given in one message and a time in another make one reminder

Labels: enhancement, goal-manager-improvement, area:engine
URL: https://github.com/robotelos/robotelos/issues/43

Plan source: `docs/architecture/design-reminder-day-then-time.md` (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Code checked on origin/main `24e97c36`.

## In plain words

A reminder has one moment: a date and a time together. People often give the two halves in two messages: "Remind me to call the dentist", then "tomorrow", then "at 9". Today the first half is refused as incomplete and the half that was said is lost, so the person must say both in one message. After this change a half that is valid on its own (the day, or the time) is kept, the missing half is asked, and the reminder is made once both halves are known.

Why it matters: it is the usual way people talk, and it currently ends in two refusals.

## Detail

Verified on origin/main:
- `runtime/internal/capabilities/registry.go:97-101`: `reminder.create` has one field `at`, format `local-date-time`.
- `runtime/internal/engine/partial.go:145-147`: `KeepPartial` keeps a part only when fewer fields are given than asked; a one-field question has no part.
- `runtime/internal/engine/dateanswer.go:146-147, 153-166`: a date-and-time without a time, or without a day, is refused (not checked beyond the design).
- `runtime/internal/engine/dateanswer.go:222-239` (`namedDays`) and `:175-185` (`knownDay`): the day named in the first request already works; the gap is a day or a time said in an answer.

Out of scope: a two-field form (table and time) is covered by partial answers already; a correction of a kept half by a message that does not give it again (issue https://github.com/robotelos/robotelos/issues/44); a time said with no day ever given (the day stays asked; today is never assumed); a replan that replaces the question.

Design choice: the halves are kept in a new payload member `parts`, not in `given`, so an engine from before the change ignores it and asks the whole field. Deploy the engine first.

## Plan

- [ ] Red scenarios first: "tomorrow" then "at 9"; "at 9" then "tomorrow"; a day at 23:58 and a time at 00:02 (the day counted from 23:58); a half delivered twice; stale, expired, other responder; an invalid half ("at 25:00") is not kept.
- [ ] `KeepPartial` takes one half of one `local-date-time` field as a part, after its own check.
- [ ] `composeDate` takes the missing half from the parts before the known day.
- [ ] Interpreter: no schema change; the open field shows which half is known.
- [ ] Measure: three runs per order with `qwen3:8b`; report questions asked, reminders created, and their `at`.

## Acceptance

- Given "Remind me to call the dentist." and then "tomorrow" and then "at 9", when the answers come, then one question for the time is asked and the reminder is created at 09:00 of the day after the first message. (negative: no second refusal)
- Given "at 9" and then "tomorrow", then one question for the day is asked and the result is the same.
- Given "tomorrow" said at 23:58 and "at 9" said at 00:02, then the day is the day after the first message.
- Given a half delivered twice, then it is kept once and nothing is created twice.
- Given a half from someone who is not the responder, then it is ignored.
- Given an invalid half ("at 25:00"), then it is not kept and is asked again with its reason. (negative)
- Given an engine without this change and a payload with `parts`, then it asks the whole field and creates nothing wrong.
- Given a capability where a wrong date is not cheap, then the completed field asks for a yes. (this does not apply to `reminder.create`)

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/42 (the design says the answer-side guard is built first; a day given in an answer must not be taken in doubt silently).
- Related: issue https://github.com/robotelos/robotelos/issues/41 (the narrator is told the kept half through the same `kept` list); issue https://github.com/robotelos/robotelos/issues/39.

## Size and risk

- Size: M.
- Risk: the small model adds the missing half itself. Closed by issue https://github.com/robotelos/robotelos/issues/42.
- Risk: two ways to keep a value (`given` and `parts`). Kept small: `parts` only for date-and-time fields.
- Rollback: engine-only; the payload member is ignored by older engines.



## #44 engine: a person's correction of a value already given is taken, not dropped

Labels: enhancement, goal-manager-improvement, area:engine
URL: https://github.com/robotelos/robotelos/issues/44

Plan source: `docs/architecture/design-vague-and-not-that-part.md`, slices V1 and V3 (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Code checked on origin/main `24e97c36`. Slices V2 and V4 are not in this issue.

## In plain words

A person often corrects a value they gave earlier: "at 8 pm", then "no, 9 pm, on Friday". Today the correction is dropped without a word, because the kept value is not offered to the assistant as changeable. The booking then uses the old value. Also, at a confirmation, "no, at 9" ends the whole step as declined. After this change a correction of a value already given is taken: the new value replaces the old one after the same check, and the person is asked to confirm the changed plan. A plain "no" still declines.

Why it matters: a booking at the wrong time is worse than a second question.

## Detail

Verified on origin/main:
- `runtime/internal/goalagent/obligations.go:51-68`: the interpreter is told only the open fields.
- `runtime/internal/goalagent/obligations.go:170-177`: the answer is built from the open asks only.
- `runtime/internal/engine/answers.go:668-670`: a field that still waits in its step cannot be changed by name.
- `runtime/internal/goalagent/agent.go:108-113`: the changeable values are loaded only while a step question is open.
- `runtime/internal/engine/engine.go:536-539`: a declined step ends the run (per the design; not re-read).
- `runtime/internal/engine/changes.go` and `runtime/internal/goalagent/obligations.go` contain `ChangeValues` on origin/main (checked by grep).

Out of scope: the V2 signal "the guess is refused without a new value" (measured separately, not in this issue); V4 (a limit on repeated questions); dropping a whole step ("no taxi, keep the table"); a correction of a value of a step that has started (refused today, unchanged).

Decisions (owner): replace a kept value at once (recommended) or ask "20:00 or 21:00?" first; V3 also for approvals required by policy, or only the date confirmation (proposed: only the date confirmation first).

Risk that decides the order: widening what the small model is told can make answers worse. This was measured once for another widening (4 of 16 against 15 of 16). The interpreter cases below come before any engine work is merged.

## Plan

- [ ] Interpreter cases first (new file `open-question-correct.json`): at least 10 corrections of a kept value and 6 answers that mention a kept value without changing it. Marks fixed before the run on `qwen3:8b`, k=3, two attempts: corrections read with the right field and value in at least 70% of runs; no committed case that passes 3 of 3 passes in fewer.
- [ ] V1 engine: `PartialAnswerRequest` gets a replace map; a correction is checked like a first value; the version goes up.
- [ ] V3 engine: when one confirmation is open, a reject or answer carrying a value for an offered field is recorded as a change (`ChangeValues`); a bare "no" declines as today.
- [ ] Red scenarios first.

## Acceptance

- Given "at 8 pm" kept, when "no, 9 pm, on Friday" is answered, then the booking is Friday 21:00 after a confirmation. (red today: 20:00)
- Given a correction alone, then only the rest is asked.
- Given an invalid correction, then the old value stays and the person is told the new one was refused and why. (negative)
- Given a correction redelivered, then it is applied once.
- Given a stale version, then nothing is changed. (negative)
- Given a correction while an answer is pending, then it is not applied. (negative)
- Given a step waiting for a yes, when the person says "no, at 9", then the plan has 21:00, a new confirmation is open with it, the old one is closed, and nothing is sent. (V3)
- Given a bare "no", then the step is declined as today. (V3, negative)
- Given a value for a step that has started, then it is refused. (V3, negative)

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/41 (`Kept()` and the kept list for the interpreter) and issue https://github.com/robotelos/robotelos/issues/39 (what is kept after a refusal).
- Related: issue https://github.com/robotelos/robotelos/issues/43.

## Size and risk

- Size: L. Two outcomes (V1, V3) that share one mechanism; split into two issues if the owner wants them separately.
- Risk: the small model attaches a value the person did not say. For V3 the new confirmation shows the value, so the person can still say no.
- Risk: the interpreter sees more fields; measured first.
- Rollback: V1 and V3 are separate code paths; each can be reverted.



## #45 eval: failed fallback runs are reported by class

Labels: enhancement, goal-manager-improvement, area:eval
URL: https://github.com/robotelos/robotelos/issues/45

Plan source: `docs/architecture/design-planner-fallback-ordering.md`, step "before any build" (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). This is the first of three issues for that design. Code checked on origin/main `24e97c36`.

## In plain words

"Book a table on Friday, or on Saturday if Friday is not possible" is a set of alternatives. The planner often fails on these, but the failures are reported as one number. We do not yet know which failures dominate: no set at all, the branches in the wrong order, a set that is refused, or no usable plan. After this change the evaluation report splits every failed fallback run into one of these four classes, from the existing recorded runs, with no new model call. The next decision (which fix comes first) is then made on that split.

Why it matters: the design says the order fix helps little if "no set at all" dominates. We should know before building.

## Detail

Verified on origin/main:
- `runtime/internal/evalkit/testdata/planner-fallback.json` exists (14 cases, per the design).
- `docs/architecture/robotelos-agent/NOTE-OPEN-QUESTION-CASES.md` holds the 2026-11-27 numbers: `qwen3:8b` wrote the wanted set in 0 of 24 fallback runs and the wanted order in 5 of 18 "wait, then remind" runs; `qwen3.8:27b` in 3 of 8 and 3 of 6. The author did not re-run the classification; the numbers are from the note.
- `runtime/internal/evalkit/planner.go:291-303`: a set is compared as the capabilities of its branches; for four single-capability cases the order is not graded (per the design; not re-read).

Out of scope: any change to the planner or the engine (issues https://github.com/robotelos/robotelos/issues/46 and https://github.com/robotelos/robotelos/issues/47); a new model run; the three cases that cannot pass by rule (decision in the design, section 10).

## Plan

- [ ] Read the recorded reports for the fallback cases (existing files only; no model call).
- [ ] Add the classes to the evaluation report: no set, wrong order, set refused, no usable plan. A run that fits none is listed as "other" with its text.
- [ ] Publish the split in the eval output and in the note that the design cites.

## Acceptance

- Given the recorded fallback reports, when the report is generated, then every failed fallback run is in exactly one class, and the counts add up to the failed runs.
- Given a run that wrote the wanted set in the wrong order, then it is in "wrong order" and not in "no set". (negative)
- Given a run that wrote a set that was refused, then it is in "set refused". (negative: not counted as a wrong order)
- Given a run with no usable plan, then it is in "no usable plan".
- Given a run that fits none of the classes, then it is in "other" with its text and the report shows it.

## Dependencies (state checked 2026-12-03)

- Hard: none.
- Before: issue https://github.com/robotelos/robotelos/issues/47 (the decision on ordering is taken on this split).
- Related: issue https://github.com/robotelos/robotelos/issues/46.

## Size and risk

- Size: S. No code outside the evaluation tooling.
- Risk: the classes depend on the reading of old reports; the "other" class keeps that honest.
- Rollback: not needed; reporting only.



## #46 behavior: the next fallback choice runs only after a refusal with evidence

Labels: enhancement, goal-manager-improvement, area:behavior-tree
URL: https://github.com/robotelos/robotelos/issues/46

Plan source: `docs/architecture/design-planner-fallback-ordering.md`, point 4 and fault F6 (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). This is the second of three issues for that design. Code checked on origin/main `24e97c36`.

## In plain words

A set of alternatives tries the second choice when the first fails. Today the second choice is tried after any failure, including outcomes that do not mean "refused". One case: the first booking took effect, but its result cannot be read, and the second booking is sent too. Another: an approval of the first choice lapses, which is not a no, and the second is tried. After this change the next choice is tried only when the previous one was refused with evidence: the provider said it was not applied, or the person said no. A result that cannot be read ends the set as uncertain, and the person is told what may have been done.

Why it matters: two bookings for one request is worse than one booking the person must correct.

## Detail

Verified on origin/main:
- `runtime/internal/engine/engine.go:481-490`: any `FAILED` Operation maps to `behavior.Failed`, and the tree moves on.
- `runtime/internal/engine/engine.go:932-942`: a result whose facts cannot be read becomes `FAILED` (`factsFor` error at 938-940) after the provider reported success.
- `runtime/internal/engine/engine.go:1018-1027`: a result without the expected field is an error (checked).
- `runtime/internal/planning/behavior/behavior.go:141`: `Failed` means "the Operation finished without one" (outcome). Fallback handling at `behavior.go:205, 219` (not re-read in full).
- A lapsed approval is `Failed` for the tree (`runtime/internal/engine/approvals.go:441-442`, per the design; not re-read).

Not verified: how many real runs hit the unreadable-result case. This issue fixes the rule, not the frequency.

Out of scope: the order of the branches (issue https://github.com/robotelos/robotelos/issues/47); a branch the person did not name (never invented); the three cases that cannot pass by rule (owner decision in the design).

Coordination: this issue and issue https://github.com/robotelos/robotelos/issues/49 both change the tree's outcomes and the lowering version. Whichever lands first sets version 2; the other must not reuse it.

## Plan

- [ ] `behavior`: a `Refused` outcome beside `Failed`; `Fallback` continues only on `Refused`. Table tests for both. Lowering version 1 unchanged.
- [ ] `engine`: an Operation keeps a closed reason when it was not applied (today it keeps text); `executing` maps a recorded `NOT_APPLIED` reason or a person's no to `Refused`; a lapsed approval ends the set as expired.
- [ ] The unreadable result becomes `UNKNOWN` with the result kept, and the run stops through the existing uncertain path.
- [ ] Red scenarios first.

## Acceptance

- Given a set of Friday then Saturday, when Friday is refused with `NOT_APPLIED` and a reason, then Saturday is sent once. (regression: green today)
- Given Friday applied with an unreadable result, then nothing more is sent and the run stops as uncertain; the person is told what may have been done. (red today: Saturday is sent)
- Given Friday's approval lapses, then Saturday is not sent and the set ends as expired. (red today)
- Given Friday's approval is said no, then Saturday is sent. (negative: a refusal with evidence still moves on)
- Given a `FAILED` result with no reason, then the set does not move on. (negative)
- Given a plan admitted under lowering version 1, then its decisions are unchanged.

## Dependencies (state checked 2026-12-03)

- Hard: none.
- Coordinate with: issue https://github.com/robotelos/robotelos/issues/49 (lowering version 2 and the tree's outcomes).
- Related: issue https://github.com/robotelos/robotelos/issues/47.

## Size and risk

- Size: M.
- Risk: a run that finished by luck now stops as uncertain. That is the intended trade: no second effect without evidence.
- Risk: old runs with version 1 are lowered as before.
- Rollback: revert the outcome and the mapping; the version guards old plans.



## #47 planner: the first choice of a fallback is the one the person named first

Labels: enhancement, goal-manager-improvement, area:planner
URL: https://github.com/robotelos/robotelos/issues/47

Plan source: `docs/architecture/design-planner-fallback-ordering.md`, points 1 to 3 and 5 (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). This is the third of three issues for that design. Code checked on origin/main `24e97c36`.

## In plain words

"Book a table on Friday, or on Saturday if Friday is not possible" must try Friday first. Today the order of the choices is the order the model wrote them, and nothing checks it: a model that lists Saturday first books Saturday. Two other faults: an evaluation that does not check the order for most cases, and a plan that chains two bookings with a dependency instead of a set, which sends both. After this change: the choice whose value appears first in the person's words is tried first, code reorders the branches (the model is not asked again); a chain of two bookings that looks like a choice is sent back once as feedback; and the evaluation grades the order where the case says which branch is first.

Why it matters: the wrong booking is the first booking.

## Detail

Verified on origin/main:
- `runtime/internal/planning/taskplanner/plan.go` (order kept, per the design at lines 240-247): not re-read.
- `runtime/internal/planning/behavior/behavior.go:246-266` (`Fallback` walks the branches in order): read on origin/main at that range for the walk; the design's line numbers were not re-checked.
- `runtime/internal/prompts/files/planner.md:16` (sets: the prompt forbids other sets): checked by reading the file's existence only.
- `runtime/internal/planning/taskplanner/grounding.go:47-57`: quotes are checked to be in the request for days and numbers, which is what the order rule uses.

Decisions (owner, not blocking the first two points): the three cases that are not a choice of the same kind (a booking with a reminder as the second choice) are relabelled (proposed) or the catalog declares a stand-in purpose (not this issue). The rule "first in the request" is wrong for "Saturday if need be, but I prefer Friday"; four such cases are added to measure it.

Out of scope: a second choice the person did not name; fallbacks derived by code from a purpose; conditions over facts; more than two sets or three branches.

## Plan

- [ ] Split of the failed runs first (issue https://github.com/robotelos/robotelos/issues/45), so the decision is made on it.
- [ ] `orderBranches(p, request)` after the day rule in `judge` and `NextRevisionStale`; a model order stays when the quotes do not decide, and the plan is marked `order: model`.
- [ ] `CHAINED_ALTERNATIVE` issue for two action steps of one capability (or of a purpose in common) joined by a dependency with no binding and no set; feedback to the model, not a rewrite.
- [ ] Evaluation: the case field `alternativesFirst`; the four one-capability cases get it; a run with the branches swapped fails.
- [ ] Prompt sentence about the tree (point 5) only if the measurement does not get worse.
- [ ] Red tests first.

## Acceptance

- Given "on Friday, or on Saturday if Friday is not possible" and the model's answer listing Saturday first, when the plan is judged, then Friday is the first branch. (red today)
- Given the quotes do not decide (missing or equal), then the model's order stays and the plan is marked `order: model`. (negative)
- Given two reservations chained by a dependency with no set, then the feedback code `CHAINED_ALTERNATIVE` is returned. (red today)
- Given two independent reservations, then no issue is returned. (negative)
- Given a case with `alternativesFirst` and the branches swapped, then the evaluation fails that run.
- Given a plan admitted before this change, then its order is not changed.

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/45 (the split decides the emphasis).
- Related: issue https://github.com/robotelos/robotelos/issues/46 (same planner area; no shared code); issue https://github.com/robotelos/robotelos/issues/49.

## Size and risk

- Size: M.
- Risk: "first in the request" is not always the first choice. Four such cases measure it; if they fail, the reordering is limited to feedback.
- Risk: `CHAINED_ALTERNATIVE` costs one planner call of three when it fires.
- Rollback: revert the ordering; the feedback is removed with the code.



## #48 planner: four-step and longer plans are measured before the step limit is raised

Labels: enhancement, goal-manager-improvement, area:planner
URL: https://github.com/robotelos/robotelos/issues/48

Plan source: `docs/architecture/design-long-plans.md` (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Measurement only: no limit is raised in this issue. Code checked on origin/main `24e97c36`.

## In plain words

A request such as "book a table, a taxi there, a reminder and a taxi back" needs four steps. Today the planner can write at most three, so such a request is shortened or fails. Before the limit is raised, we need to know what else breaks at four, five and six steps. This issue writes the measurements: a set of red tests, an evaluation of the planner on longer requests, and one live scenario. It reports the numbers to the owner with a proposal. It decides nothing by a threshold; the owner decides the limit.

Why it matters: raising the limit without this measurement would make a known fault (issue https://github.com/robotelos/robotelos/issues/37) more likely, and would not show the other faults.

## Detail

Verified on origin/main:
- `runtime/internal/planning/taskplanner/answer.go:35`: `MaxPlanSteps = 3`; `answer.go:179` uses it.
- `runtime/internal/planning/taskplanner/schema.go:117`: the answer schema allows at most `MaxPlanSteps` steps.
- `runtime/internal/planning/taskplanner/answer_test.go:175`: only the limit itself is tested ("more than %d steps must be refused").
- `runtime/internal/planning/taskplanner/proposal.go:25`: `MaxSteps = 16` bounds a compiled proposal; `runtime/internal/planning/taskplanner/revise.go:13`: `MaxRevisedSteps = 6`.
- `runtime/internal/capabilities/registry.go` (catalog): restaurant.reserve, taxi.book, reminder.create. The engine's own report capabilities are not planned by the model.

Scenario (one, used at every layer): "Book a table for four at Luigi's on Friday at 19:00. Get me a taxi there for 18:30 and a taxi back home at 22:00, and remind me at 17:30 to get ready." Variants: (a) five steps, (b) six steps, (c) the base request with no times, (d) "or at Mario's if Luigi's is full".

Expected to break (predictions, to be confirmed by the red tests): no four-step plan (B1); missing values past the fifth are sent as placeholders (B2, issue https://github.com/robotelos/robotelos/issues/37); the reminder is created before the table unless a dependency is written (B3); a refused table leaves the reminder, a refused first taxi drops the other (B4, issue https://github.com/robotelos/robotelos/issues/49); answers to several open questions are misnamed (B6).

Out of scope: plans above six steps; catalogs above the selector threshold; voice; fixing what is found (each fault has its own issue).

Reading rule, fixed before any run: the results are findings, not a gate.

## Plan

- [ ] M0 red tests, no model: the four-step answer derives and compiles (red today: too many steps); a plan with seven missing values; a scripted planner with a refusal injected at each of the four steps in turn (pins today's order); variant (c) answered over several messages in order and in reverse.
- [ ] M1, planner evaluation: a new `evalkit/testdata/planner-long.json` with the base request and variants (a), (b), (d), each in two wordings, split into dev and held. Run `qwen3:8b` k=3 and `qwen3.8:27b` k=1. Report status, capabilities, dependencies and alternatives. Not a committed baseline.
- [ ] M2, live: one e2e spec `long-evening.json` in English for the scenario runner; base request with `qwen3:8b`, k=5. Then with the test capability refusing the table, and refusing the first taxi. Report per run: effects, values, order, questions, planner calls; technical errors apart.
- [ ] Report to the owner with the proposal for the limit (see the owner decision below).

## Acceptance

- Given the four-step answer, when it is compiled in the M0 test, then the test fails today with too many steps, and the failure is recorded in the report. (red, expected)
- Given a plan with seven missing values, then the M0 test fails with a placeholder sent (red today, recorded; the fix is issue https://github.com/robotelos/robotelos/issues/37).
- Given the scripted planner with a refusal at each step, then the order of Operations and the stop report are recorded for each position.
- Given M1, then a table reports the four-step and five-step cases per model, with counts of runs and their classes, and the numbers for both models are shown separately.
- Given M2, then per run the report lists effects, their values and order, and questions, and technical errors are listed apart. (negative: a technical error is not counted as a planning failure)
- Given the report is delivered, then it names the owner decision (issue https://github.com/robotelos/robotelos/issues/50) and includes no change to `MaxPlanSteps`.

## Dependencies (state checked 2026-12-03)

- Before any raise of the limit: issue https://github.com/robotelos/robotelos/issues/37 (fixed first whatever the limit).
- Before the e2e run: the dev stack and the test capabilities (`features/local-development.md`); not checked whether the spec runs in CI.
- Related: issue https://github.com/robotelos/robotelos/issues/49 (only if the refusal results show the case).

## Size and risk

- Size: M (code and tests are small; the live runs are slow on the owner's machine: k=5 per scenario).
- Risk: a scripted planner proves the engine, not the model; M1 and M2 are reported separately, not merged into one number.
- Risk: a cold model gives technical errors; they are reported apart.
- Rollback: no product change; the new test files can be removed.



## #49 behavior: a refused step stops only the steps that depend on it

Labels: enhancement, goal-manager-improvement, area:behavior-tree
URL: https://github.com/robotelos/robotelos/issues/49

Plan source: `docs/architecture/design-htn-and-behavior-tree.md`, section 4 (DRAFT, untracked in a worktree on 2026-12-03, not yet in the repository; the plan is embedded here). Last of the planned slices; it waits for the measurement in issue https://github.com/robotelos/robotelos/issues/48. Code checked on origin/main `24e97c36`.

## In plain words

Today one refused step stops every later step, even steps that need nothing from it. A reminder for the evening is not created because a taxi was refused, although the reminder does not depend on the taxi. After this change a step runs when the steps it depends on succeeded, and it is skipped only when one of those failed. A step that depends on a failed step is not started. The person is told what was done, what was refused and what was skipped.

Why it matters: a refused taxi should not drop an unrelated reminder the person asked for. It needs no new model output and no parallel dispatch: still one intent at a time.

## Detail

Verified on origin/main:
- `runtime/internal/planning/behavior/behavior.go:241-243`: a step that is not successful stops the later children ("running, or failed: later children do not start").
- `runtime/internal/planning/taskplanner/plan.go:281-282`: independent steps run in the order of their keys.
- `runtime/internal/engine/engine.go:505`: one intent at a time (per the design; not re-read).
- `dependsOn` is produced by the planner (prompt `runtime/internal/prompts/files/planner.md:15`); the planner is not changed by this issue.

Out of scope: running steps at the same time; a step that should not run when an unrelated one fails (the person has no way to say so today); undoing what was done (compensation); sub-goals, methods, conditions, decorators; the behaviour of a fallback set beyond what issue https://github.com/robotelos/robotelos/issues/46 sets.

Owner decision (blocking the build, not the design): is "a failed step stops only what depends on it" the wanted rule, or should a refusal keep stopping everything until the person decides?

Coordination: `LoweringVersion` 2 is also proposed by issue https://github.com/robotelos/robotelos/issues/46. One version must serve both; the other change takes version 3 or shares 2 with the same test set.

## Plan

- [ ] Only if issue https://github.com/robotelos/robotelos/issues/48 shows the case.
- [ ] Red table tests in `runtime/internal/planning/behavior`: three independent steps, the second failed: the third gets an intent (today: none). A step that depends on the failed one is skipped, also through a set. All succeeded: success. A set among independent steps keeps its order. Version 1 plans give today's decisions.
- [ ] A node `INDEPENDENT` at the root; `Decision` gets `Skipped`.
- [ ] Engine scenario: table, taxi (refused), reminder with no dependency: the reminder exists, the run stops as refused, the report lists one effect done, one refused, none skipped. With the reminder depending on the taxi: skipped, no Operation.
- [ ] Restart in the middle: the same Operations; none twice.

## Acceptance

- Given three independent steps and the second failed, when the tree is evaluated, then the third is started. (red today)
- Given a step that depends on the failed one, then it is skipped and gets no Operation. (negative)
- Given a set among independent steps, then its branches keep their order.
- Given all steps succeeded, then the result is success.
- Given a plan admitted under lowering version 1, then its decisions are unchanged. (negative)
- Given the engine scenario with the reminder not depending on the taxi, then the stop report lists the reminder as done.

## Dependencies (state checked 2026-12-03)

- Hard: issue https://github.com/robotelos/robotelos/issues/48 (build only if the case shows); the owner decision above.
- Coordinate with: issue https://github.com/robotelos/robotelos/issues/46 (lowering version and the outcome of a fallback).
- Related: issue https://github.com/robotelos/robotelos/issues/47.

## Size and risk

- Size: M to L (tree and engine report).
- Risk: more effects after a failure, for example a reminder for an evening whose table was refused. It is what the plan says; a dependency fixes it where unwanted.
- Risk: two lowering versions in use while old runs exist.
- Rollback: version 1 keeps today's behaviour for old plans.



## #50 Goal agent: next improvements (task list)

Labels: enhancement, goal-manager-improvement
URL: https://github.com/robotelos/robotelos/issues/50

Tracking issue for the planner and goal agent work designed on 2026-12-03. The designs are untracked in a worktree and are not yet in the repository; each slice issue embeds its plan. Design file names: `design-time-nobody-said.md`, `design-long-plans.md`, `design-lost-question.md`, `design-keep-after-refusal.md`, `design-reminder-day-then-time.md`, `design-vague-and-not-that-part.md`, `design-planner-fallback-ordering.md`, `design-htn-and-behavior-tree.md`.

Sizes: S small, M medium, L large (split candidate). Links are full URLs.

## Build order

- [ ] https://github.com/robotelos/robotelos/issues/36: planner, a time nobody said is asked back. Size M. Needs: none. Blocks: https://github.com/robotelos/robotelos/issues/42.
- [ ] https://github.com/robotelos/robotelos/issues/37: a sixth missing value is never sent as a placeholder. Size M. Needs: owner decision 1. Before: https://github.com/robotelos/robotelos/issues/48.
- [ ] https://github.com/robotelos/robotelos/issues/38: an answer that is not taken is followed by its open question. Size S to M. Needs: none. Before: https://github.com/robotelos/robotelos/issues/40.
- [ ] https://github.com/robotelos/robotelos/issues/39: a refused answer drops only the values it refused. Size M. Needs: none. Before: https://github.com/robotelos/robotelos/issues/41, https://github.com/robotelos/robotelos/issues/44.
- [ ] https://github.com/robotelos/robotelos/issues/40: narrator, an open question is told even when its report cannot be written. Size M to L. Needs: https://github.com/robotelos/robotelos/issues/38.
- [ ] https://github.com/robotelos/robotelos/issues/41: narrator, a reply names the values already kept. Size S to M. Needs: none hard; after https://github.com/robotelos/robotelos/issues/39.
- [ ] https://github.com/robotelos/robotelos/issues/42: planner, an answer's time is taken only when the words show it. Size M. Needs: https://github.com/robotelos/robotelos/issues/36. Before: https://github.com/robotelos/robotelos/issues/43.
- [ ] https://github.com/robotelos/robotelos/issues/43: reminder, a day and a time given in two messages make one reminder. Size M. Needs: https://github.com/robotelos/robotelos/issues/42.
- [ ] https://github.com/robotelos/robotelos/issues/44: engine, a correction of a value already given is taken. Size L (split candidate). Needs: https://github.com/robotelos/robotelos/issues/41, https://github.com/robotelos/robotelos/issues/39.
- [ ] https://github.com/robotelos/robotelos/issues/45: eval, failed fallback runs are reported by class. Size S. Needs: none. Before: https://github.com/robotelos/robotelos/issues/47.
- [ ] https://github.com/robotelos/robotelos/issues/46: behavior, the next fallback choice runs only after a refusal with evidence. Size M. Needs: none; coordinate with https://github.com/robotelos/robotelos/issues/49 (lowering version).
- [ ] https://github.com/robotelos/robotelos/issues/47: planner, the first choice of a fallback is the one named first. Size M. Needs: https://github.com/robotelos/robotelos/issues/45.
- [ ] https://github.com/robotelos/robotelos/issues/48: planner, four-step and longer plans are measured before the limit is raised. Size M. Needs: https://github.com/robotelos/robotelos/issues/37 before any raise.
- [ ] https://github.com/robotelos/robotelos/issues/49: behavior, a refused step stops only the steps that depend on it. Size M to L. Needs: https://github.com/robotelos/robotelos/issues/48 showing the case, and its own owner decision (see that issue).

## Owner decisions that block work

1. Rounds or refusal when more than five values are missing (https://github.com/robotelos/robotelos/issues/37). Until decided, https://github.com/robotelos/robotelos/issues/37 cannot be built.
2. Whether to raise the three-step limit after the measurement (https://github.com/robotelos/robotelos/issues/48). Until decided, the limit stays at 3.
3. The strict digits rule for times (https://github.com/robotelos/robotelos/issues/36): a time is taken only when its digits are in the person's words (proposed); the alternative is a quote-based rule.

Other open questions (not blocking the first build step) are in each issue: keep a run running with an untold question (https://github.com/robotelos/robotelos/issues/40); replace a kept value at once (https://github.com/robotelos/robotelos/issues/44); a failed step stops only what depends on it (https://github.com/robotelos/robotelos/issues/49).

## Related

- Open pull request: https://github.com/robotelos/robotelos/pull/22 ("Offer no time to a question that asks only dates"), touches the same date code as https://github.com/robotelos/robotelos/issues/36.
- Lowering version 2 is proposed by https://github.com/robotelos/robotelos/issues/46 and https://github.com/robotelos/robotelos/issues/49; one of them must take version 3.
- Not in this tracker: the planner's three-step limit and the planner's own prompt changes beyond the ones named in the issues.



## #54 ci: coverage and security scores show on the README and in Security

Labels: enhancement
URL: https://github.com/robotelos/robotelos/issues/54

## In plain words

Anyone who opens the repository should see, without running anything, how well the tests cover the code and how the project scores on security practice. Today the coverage numbers exist only in a CI log, and the README shows no status at all. This issue makes the results visible on GitHub and on the coverage service, free of charge: a coverage badge, a coverage dashboard, and an OpenSSF Scorecard result. Coverage stays a gate in CI, not a target to chase: the floors in the repository decide whether a change can merge, and the public figure only shows them.

Documentation-only changes also stop waiting for the 30-to-60 minute coverage job, because that job cannot move a coverage number. Those changes still get a green "ready to merge" check.

## Detail

Delivered already (merged):

- PR #30: the `changes` job in `.github/workflows/ci.yml` skips the `coverage floors` job for pull requests that touch only top-level Markdown, `docs/`, `site/`, `design/` or `.github/` (except `ci.yml`). `ready to merge` accepts exactly that skip. The coverage job timeout went from 40 to 60 minutes, because the 40-minute limit cancelled a run.

In progress, draft: PR #27 (https://github.com/robotelos/robotelos/pull/27). It contains the remaining work for this issue:

- The coverage job uploads `cover.out` to Codecov. This is visibility only. The floors in `.testcoverage.yml` stay the gate, and `fail_ci_if_error` is false, so a failed upload (for example from a fork pull request without the secret) does not fail the job.
- A new OpenSSF Scorecard workflow, `.github/workflows/scorecard.yml`, publishes its result and uploads SARIF.
- Three README badges: ci, codecov, OpenSSF Scorecard.

Not added, on purpose:

- CodeQL. The repository already runs GitHub's default CodeQL setup (actions, go, javascript-typescript, python), and code scanning rejects results from an advanced workflow while the default setup is enabled.
- Go Report Card. The service has announced its sunset (https://goreportcard.com/sunset).

State checked today (2026-12-03):

- PR #30 is merged. PR #27 is an open draft.
- The `CODECOV_TOKEN` repository secret exists.
- The default CodeQL setup is configured.
- `.github/workflows/scorecard.yml` is not on `main` yet.
- The README on `main` has no badges yet.
- Not checked: the Codecov activation state (the first upload from PR #27 activates the repository on codecov.io) and the coverage job timings in the Measured section below.

Maintainer steps, not code: the repository must be activated on codecov.io. Until the first upload from `main`, the Codecov API reports it as not activated.

Measured by the maintainer on hosted runners (not re-measured for this issue): the coverage job takes 27 to 40 minutes. About 2 minutes compile, about 25 minutes `go test` over 169 packages, about 3 minutes for the floors gate. The slowest packages are `runtime/internal/scenarios` (about 640 s), `controlplane/platformapi` and `controlplane/deploy` (about 300 s each). The integration tests run twice, in the integration job and in the coverage job.

Out of scope (follow-ups, do not do here):

- Speeding up the slow packages. This needs profiling first.
- Running the integration tests once instead of twice. This changes what the gate measures.
- Pinning actions to commit SHAs. Scorecard scores this. Dependabot could keep the pins current.

Risk: none to data or security. The Codecov token is only read by the upload step. Scorecard runs with read permissions except where it publishes results.

## Acceptance

- *Given* PR #27 is merged to `main`, *when* someone opens the README on GitHub, *then* the ci, codecov and OpenSSF Scorecard badges render with a value. The Scorecard badge may show a value only after its first run on `main`.
- *Given* the coverage job has run on `main` with `CODECOV_TOKEN` set, *when* someone opens the repository on codecov.io, *then* a coverage figure for `main` is shown, and it matches the total reported in the job log.
- *Given* a pull request that changes only `README.md`, *when* CI runs, *then* `coverage floors` is skipped and `ready to merge` is green.
- *(negative)* *Given* a pull request that changes one Go file, *when* CI runs, *then* `coverage floors` runs and is not skipped.
- *(negative)* *Given* a pull request from a fork, which has no `CODECOV_TOKEN`, *when* the coverage job runs, *then* the upload step may fail, but the coverage job still passes or fails only on the floors in `.testcoverage.yml`.
- *Given* the Scorecard workflow has run on `main`, *when* someone opens the Security tab or https://scorecard.dev/viewer/?uri=github.com/robotelos/robotelos, *then* the Scorecard result is shown.

## Related

- PR #27: draft, open (blocker for the first three criteria).
- PR #30: merged (delivered; the docs-only skip depends on it).



## #56 booking: a repeated request in one conversation does not create a second booking

Labels: enhancement
URL: https://github.com/robotelos/robotelos/issues/56

## In plain words
A person who repeats a wish in the same conversation must not get a second taxi or table. Today each new message starts a new run, and the external booking is keyed to that run, so the same booking can be sent again. A second booking is a real-world consequence the person has to undo. The idea: recognise a repeat by what it asks for and report the existing booking instead. It works when the hesitant-caller test shows one booking per wish.

## Observed (reproduced once)
Goal agent `concierge` (devtools build, qwen3:8b, local sandbox effects), one spec, `--k 1`, persona `hesitant.json`:

```
robotelos test run <folder with reserve-table-model-en.json> --url http://127.0.0.1:8787 --agent concierge \
  --inspect-url http://127.0.0.1:8787 --effects-url http://127.0.0.1:8793 --profile live \
  --user-model qwen3:8b --user-model-url http://127.0.0.1:11434 \
  --persona runtime/internal/e2e/testdata/model-user/personas/hesitant.json --k 1 --job-dir <new dir>
```

Result: FAIL. `provider stored 2 new restaurant.reserve effect(s), want 1`. `operations_restaurant_reserve_succeeded`, `goals_achieved` and `runs_completed` are all 2.

Not clean: a `--k 3` run on the same stack showed 5 in every run. Runs in parallel share the stack, so those counters are mixed up. One model, one case: not yet a rate.

## Likely cause (read from code on main, not confirmed by the run)
- `runtime/internal/engine/submit.go:61-64`: RunID = hash(account, conversation, trigger event). Every new user message is a new run.
- `runtime/internal/engine/engine.go:755`: IdemKey = runID + "/" + opKey, so a new run gets new keys.
- `runtime/internal/capabilities/reservation/provider.go:89` and `:139`: the Idempotency-Key sent to the provider is that run-scoped key.
- Inside one run the ledger guards a resend (`replan.go:413-416`).
- `docs/PRD.md` section 3, invariant 6 and section 5.4: stable idempotency identity; an ambiguous outcome stays UNKNOWN and is not retried as a fresh create.
- Not checked: whether the provider also dedupes by content.

## Acceptance
- Given a booking made for wish W in run 1, when the person sends W again as a new message, then the effects service receives no second create for the same capability and input, and the reply names the existing booking.
- Same, but worded differently and asking for the same capability and values: still no second create. With the hesitant persona, one create per wish in every run (k=3, run one after the other).
- Two different wishes (a table and a taxi): each is created once.
- Negative: a create that ended UNKNOWN or was refused is not sent as a fresh create when the wish is repeated, until it is reconciled.
- Negative: a repeat inside one run after a plan revision is not sent again (existing ledger behaviour, stays green).

## Out of scope
Voice; a wish that changes after a booking exists (cancel or a second booking is an owner decision); correction of values (#44); planner timing (#36); the provider's own dedupe.

## Open decision (product owner)
When the wish changes after a booking exists: is the old one cancelled, or may a second booking be made?

## Dependencies and size
Blocked by: none found. Related: #44, #36. Size M (identical repeat alone: S-M).



## #63 control plane: a revoked rollout can be deleted with its history, so the agent can be deleted

Labels: enhancement, control-plane, cli, mcp, ui
URL: https://github.com/robotelos/robotelos/issues/63

## In plain words
Today a stopped agent cannot be removed. Its rollout history still points at the agent's releases, so deleting the agent is refused for good, and so are the prompt and the model behind it. After this change a rollout that is already stopped can be deleted together with its history. An audit record and an event remain as the trace. A rollout that still serves cannot be deleted. Value: a test or a user can clean up an agent and see it gone.

## Detail
- Scope and owner decisions (2026-12-04): `docs/architecture/design-delete-rollout.md`, section 7.
- Add `DELETE /api/v1/accounts/{account_id}/agents/{agent_id}/environments/{environment}/rollout` (`DeleteAgentRollout`). Allowed only when the state is `REVOKED`. In one transaction: remove the observations and revisions of that agent and environment, then the rollout row. Write audit `rollout.delete` (with the last generation and the version served) and the outbox event `rollout.deleted`.
- Data rule: `db/AGENTS.md` lines 19-22 forbid deletion except the ADR 0031 purge and revision retention. This needs a named exception, a note in ADR 0018 and ADR 0031, and a forward-only migration that adds the narrowest `DELETE` grant on `agent_rollouts` if it is missing, with a pgTAP test that a role without it cannot delete.
- Parity: CLI `robotelos delete rollout`, MCP `delete_agent_rollout`, SDK, and the UI action "Delete rollout" on revoked rollouts only, behind the existing confirm dialog.
- Out of scope: promotions (they keep blocking `DeleteAgent`), the ADR 0031 purge, retention of rollouts that still serve.
- Risk: data removal. Mitigation: `REVOKED` only, audit record, no delete of serving rows.

Size: medium-large. Depends on: the explicit revoke issue.

## Acceptance
- Given an `ACTIVE` rollout, when delete is called, then `FAILED_PRECONDITION` ("revoke the rollout first") and no row is removed. (negative)
- Given a `REVOKED` rollout with revisions and observations, when delete is called, then the rollout, its revisions and observations are gone, and exactly one `rollout.delete` audit record and one `rollout.deleted` event exist.
- Given a rollout already deleted, when delete is called again, then `NOT_FOUND`. (negative)
- Given a stale `expected_generation`, when delete is called, then `ABORTED`. (negative)
- Given an agent in another account, when delete is called, then `NOT_FOUND`. (negative)
- Given a revoked rollout in one environment and an active one in another, when the revoked one is deleted, then the active one is unchanged.
- Given a promotion that names a release of the agent, when `DeleteAgent` is called, then it is still refused. (negative)
- Given every rollout of an agent is deleted and no promotion names it, when `DeleteAgent` is called, then it succeeds, and afterwards the prompt and model can be deleted.



## #64 e2e: the install test removes the agent, prompt and model it creates

Labels: enhancement, control-plane, e2e
URL: https://github.com/robotelos/robotelos/issues/64

## In plain words
The install test creates an agent, a prompt and a model on each run and never removes them, so the environment fills up. After this change the test stops its agent, removes the rollout, then the agent, prompt and model, and fails if any of them remains. Value: repeated runs leave nothing behind, and a failed cleanup is visible.

## Detail
- `runtime/internal/controlplane/e2e/k8s_install_released_agent_test.go:42`: the test has no `t.Cleanup` (checked on origin/main).
- Cleanup order: revoke, wait until the fleet has unloaded the agent, delete the rollout, delete the agent, delete the prompt, delete the model.
- Open: how the fleet behaves when a rollout disappears is unverified. Check it on a live kind install before relying on it.
- The install test needs `scripts/k8s-install.sh grant` between its first and second run on a fresh cluster (the account exists only after the test has run once). Document it in `features/local-development.md`.
- Out of scope: other e2e tests, promotions.

Size: small. Depends on: the explicit revoke issue and the rollout delete issue.

## Acceptance
- Given a successful install test run, when the test ends, then the agent, prompt and model it created no longer exist.
- Given cleanup fails for one resource, when the test ends, then the test fails and names that resource. (negative)
- Given a previous run left nothing behind, when the test runs again, then it passes without touching resources from earlier runs.
- Given the gateway after cleanup, when a request for that agent is sent, then it is refused. (negative)



## #65 ci: Codecov ignores generated protobuf code, so its figure matches the gate

Labels: enhancement, control-plane, data-plane, cli
URL: https://github.com/robotelos/robotelos/issues/65

## In plain words

The coverage figure that Codecov shows for `main` is 77%, but the project's own coverage gate measures about 86%. The gap is generated protobuf and gateway code: the gate already leaves it out, Codecov counts it. Anyone who reads the badge sees a number that the gate does not check, and it looks worse than the hand-written code is.

This change makes the Codecov figure for `main` match what the gate measures. Coverage stays a floor in the repository: no floor is lowered and no test is added here.

## Detail

Checked on `robotelos/robotelos` `main` on 2026-12-04:

- `.testcoverage.yml` already excludes `\.pb(\.gw)?\.go$` (generated protobuf, gRPC and grpc-gateway code) and `^api/robotelos/.*/v1$`. The gate ignores them; Codecov does not.
- There is no `codecov.yml` on `main` (the contents API returns 404).

Reported from the Codecov page for `main` on 2026-12-04, not re-checked by the author of this issue (not checked): headline 77.01% (73,003 lines, 16,758 missed). 9,484 of the missed lines are in `*.pb.go` and `*.pb.gw.go`. Without them: 52,998 lines, 7,274 missed, 86.3%.

Work: add a `codecov.yml` at the repository root that ignores `**/*.pb.go` and `**/*.pb.gw.go` in the Codecov report, so that the Codecov figure follows the same rule as the gate. The ignore applies to the report only; it does not change the gate, the floors or which tests run.

Out of scope:

- Any change to `.testcoverage.yml` (floors or exclusions).
- Tests for any package. Each package with a gap gets its own issue.
- Covering generated code.
- Speeding up the coverage job.

Risk: none to data or security. A wrong pattern would hide hand-written code from the figure, which the negative case below guards against.

## Acceptance

- *Given* `codecov.yml` is on `main`, *when* the coverage job uploads the profile for `main`, *then* the Codecov figure for `main` is at least 86% (the reported figure without generated code is 86.3%; not checked until the upload runs).
- *Given* this change, *when* someone runs `git diff` on `.testcoverage.yml`, *then* the file is unchanged.
- *(negative)* *Given* a hand-written Go file with no tests in a package that is not generated, *when* the Codecov report is built, *then* its lines still count as missed.
- *Given* this change, *when* CI runs on the pull request, *then* every check that ran before still runs and passes.

## Related

- #54 (open): coverage and security scores on the README. This issue is the coverage part of it that remains.
- PR #27 (merged 2026-12-03): the Codecov upload from the coverage job. This issue builds on it.
- PR #30 (merged 2026-12-03): documentation-only pull requests skip the coverage job. Not changed here.
- Not checked: the `CODECOV_TOKEN` secret and the Codecov activation state of the repository.



## #67 devstack: local stack state, env file, readiness and secret writes are tested without Docker

Labels: enhancement, cli
URL: https://github.com/robotelos/robotelos/issues/67

## In plain words

The local development stack (`robotelos` CLI) has a coverage floor of 49% for its package, and the package is at about 50%. Most of the code that is not covered needs Docker, a database or a running engine, so the floor cannot move without tests that run anywhere. This issue adds tests for the parts that need none of these: the directory check that `doctor` uses, the environment file the stack writes, the wait for the database, the handling of the local secrets file, and the failures when a secret cannot be written.

Why it matters: the floor only protects the code while it is high enough to be meaningful. Until these paths are tested, a change that breaks them still passes the gate, and a failure shows up later on a developer's machine.

How we would notice: the package coverage rises, the floor is raised to match, and each new test fails when the behaviour it names breaks.

## Detail

Checked on `robotelos/robotelos` `main` on 2026-12-04:

- Package `runtime/internal/devstack` exists. Floor in `.testcoverage.yml` (line 55-56): `threshold: 49`.
- Functions in scope and their location: `dirWritable` in `doctor.go:105`, `writeEnvFile` in `devstack.go:287`, `waitForPostgres` in `devstack.go:293`, `LoadOrCreateState` in `state.go:42`, `writeSecret` in `state.go:129`.
- Already tested: the successful engine-password backfill (`engine_test.go:15`, `TestAStateWithoutAnEnginePasswordGetsOneAndKeepsTheRest`). Do not re-test it.
- Brief figures, not checked by the author of this issue: package line coverage 50.5% (187 of 378 lines missed; `devstack.go` 158 of 250; `doctor.go` 14 of 49; `state.go` 13 of 62), from Codecov on `main`.

Work: add unit tests in the package for the behaviour listed in the acceptance criteria. Use `t.TempDir()` and the existing test helpers. Do not start Docker, PostgreSQL or an engine. Raise the package floor in `.testcoverage.yml` to the new figure rounded down. Never lower it.

Out of scope:

- `Up`, `prepareDatabase`, `runWithEngine` and the Docker shell-outs. They stay uncovered, and no exclusion is added.
- Any change to `.testcoverage.yml` other than the one floor for this package.
- Other packages, and the two CLI risks found while reading (pagination in fleet events and audit; string match on "was not found" in `resources.go:264`). Each gets its own bug issue.
- Changing the behaviour of the code under test.

Size: small, one pull request.

Risk: none to data or security. The tests write only into temporary directories.

## Acceptance

- *Given* a directory that does not exist yet, *when* the directory check runs on it, *then* the directory is created, the check returns no error, and no temporary file is left behind.
- *Given* a path whose parent is a regular file, *when* the directory check runs on it, *then* it returns an error that names the path.
- *Given* a stack directory, *when* the environment file is written, *then* the file holds the database password and the database name from the state, and its permissions are owner-only.
- *Given* an environment file path whose parent cannot be created, *when* the environment file is written, *then* it returns an error and writes nothing.
- *Given* a database address on a loopback port with nothing listening and a short timeout, *when* waiting for the database, *then* it returns an error that names the timeout, and it returns within a few seconds of that timeout.
- *Given* a cancelled context, *when* waiting for the database, *then* it returns the context's error without waiting for the timeout.
- *Given* a state file that is a directory, *when* the state is loaded, *then* it returns an error and does not replace the directory.
- *Given* a secret path whose parent is a regular file, *when* a secret is written, *then* it returns an error that names the path.
- *(negative)* *Given* a state file with a missing token, *when* the state is loaded, *then* it returns an error that names the missing field, and the file is not rewritten.
- *Given* this change, *when* `go test -cover ./runtime/internal/devstack` runs before and after, *then* both figures appear in the pull request description, the figure after is higher, and the floor equals the figure after, rounded down.
- *Given* this change, *when* CI runs, *then* the `coverage floors` job and the `ready to merge` check pass.

## Related

- #65 (open): umbrella for the coverage work. This issue is slice 1 of that work and does not close #65.
- #54 (open): coverage and security scores on the README. Not a dependency.
- Dependencies: none.



## #77 e2e: the LiveKit tone and captions test runs in CI instead of skipping

Labels: data-plane, e2e, voice
URL: https://github.com/robotelos/robotelos/issues/77

## In plain words
The test that checks the agent's voice reaches the person in a LiveKit room, and that captions of both lines arrive, skips itself in CI. So a broken voice path can merge without anyone noticing. After this change the test runs in CI with a real LiveKit server and its result shows in the job log. Today the voice jobs have no LiveKit server configured for it, so the test skips. Idea: give the voice CI job a LiveKit server and the settings the test reads from the environment, and make a missing server a failure, not a skip.

## Detail
- `voice/livekit/e2e_test.go:92` `TestTheAgentsAudioAndCaptionsReachThePersonInTheRoom`; `:218-220` skips when `VOICE_E2E_LIVEKIT_URL` is unset. Same skip for `TestTheSessionEndsWhenThePersonLeavesTheRoom` (`:228`) and `TestACustomerWhoHasOnlyTheRoomUsesTheProtocolThroughTheGateway` (`:276`); `voice/livekit/person_e2e_test.go` uses the same guard. The files need build tag `voice_native`.
- Only `voice/scripts/e2e.ps1:15` sets the variables (local build container).
- `.github/workflows/ci.yml` job `voice` (name "voice gateway") runs `go test -tags=voice_native -race ./voice/...` with no LiveKit server and no variables. Job `voice-chain` (name "voice chain") starts a livekit-server container (`voice/scripts/chain-e2e.sh:36`) but does not run the `voice/livekit` tests.
- Out of scope: the chain specs (already run in voice-chain), `live_test.go` (kept on purpose, see `docs/architecture/design-one-e2e-runner.md` section 10, G2), the choice of LiveKit version or CI hardware.
- Not checked: whether a LiveKit container starts reliably in that CI job.

## Acceptance
- Given the CI run on main, When the job that runs `voice/livekit` finishes, Then the log shows `TestTheAgentsAudioAndCaptionsReachThePersonInTheRoom` as PASS, not SKIP, and so do the other two tests in `voice/livekit/e2e_test.go`.
- Given the LiveKit server is not reachable in that job, When the tests run, Then the job fails (negative): a missing server must not pass as a skip.
- Given a local run of `voice/scripts/e2e.ps1`, When it runs, Then the same tests still pass (no regression of the local path).

## Related
Design: `docs/architecture/design-one-e2e-runner.md` section 10. No related issue found. Size: small.



## #92 cli: mock-user spec files keep every field they carry and refuse unknown keys

Labels: bug, cli
URL: https://github.com/robotelos/robotelos/issues/92

## In plain words

`robotelos mock-user create` and `robotelos mock-user update` read their `--spec-file` and silently drop some of its fields. The API documents the mock-user fields in camelCase (user id, actor kind, linked auth user id). The command does not match those names to the fields, so the values vanish without an error. Unknown keys are dropped the same way, so a typo looks like success. A fixture file written as the API documents creates a mock user with no user id and the default kind.

Why it matters: someone who writes a test fixture gets a different mock user from the one described, and finds out only later, in the test that uses it.

The idea: read the file the way the persona command already does. Accept both the API names and the proto names, and refuse any key the spec does not have, naming it, before a request is sent.

Value: a fixture file written as the API documents produces the mock user it describes, and a typo fails at once.

## Detail

Checked on `robotelos/robotelos` `origin/main` as fetched on 2026-12-04. Line numbers are from that state.

Cause:

- `runtime/app/cli/testfixturecmds.go` (`buildMockUserCreate`, line 344; `buildMockUserUpdate`, line 378) decodes the file with `readJSONFile` into `controlplanev1.MockUserSpec`.
- `runtime/app/cli/promptcmds.go:96` (`readJSONFile`) uses `encoding/json`. Its keys are matched by Go field tags, and the underscore in a snake_case tag does not match a camelCase key.
- `api/robotelos/controlplane/v1/test_fixtures.pb.go:419-425` tags the spec fields `user_id`, `actor_kind`, `linked_auth_user_id` (snake_case). `name`, `description` and `scope` are single words and still match.
- The help text (`testfixturecmds.go:330` and `:333` for create, `:360` and `:363` for update) names only the type, "JSON object matching MockUserSpec" and "complete JSON MockUserSpec". It lists no keys. The camelCase names come from the API: `api/openapi/controlplane.v1.json:9666-9675` shows `actorKind` and `linkedAuthUserId`. The `userId` name was not checked in that file.
- The persona reader, `readPersonaSpecFile` in `runtime/app/cli/testfixturecmds.go` (around line 473), uses protojson, accepts both name forms and refuses unknown keys. It is the model for this fix. Its test is `runtime/app/cli/testfixturecmds_test.go`.

What is lost (from reading the code; not run against a server):

- A file with `userId`, `actorKind` or `linkedAuthUserId` loses those values. `name`, `description` and `scope` are kept.
- Create: the user id is empty. The kind is empty. How the server stores an empty kind was not checked. The column default is `account_member` (`db/control/migrations/20261122100000_test_fixtures.sql:56`), but whether an empty value reaches that default was not checked.
- Update: the command sends the file as the complete replacement spec. The proto comment says an empty actor kind preserves the kind on update (`test_fixtures.pb.go`, comment above `ActorKind`). So a requested change to `customer` is silently not made. An empty user id or linked auth user id on update: the server's handling was not checked.
- Unknown keys are dropped with no error in both commands.

Dependencies and related issues (state checked on 2026-12-04):

- #88 (open): the same defect for channel spec files. Its fix is pull request #91 (open, head `fix/88-channel-spec-camelcase`). That pull request adds `readProtoJSONFile` to `runtime/app/cli/promptcmds.go` (+16 lines) and changes `runtime/app/cli/channelcmds.go`. This issue should reuse that helper once it merges, or the persona reader if #91 has not merged. Not checked: whether #91 is merged by the time this is built.
- #87 (open): channel command tests against a fake. Related, not a blocker.

Test seam: `platformClients` has a `MockUsers controlplanev1.MockUsersClient` field (`runtime/app/cli/platformcmds.go:45`), so a fake client can record requests. Not checked: whether a MockUsers fake already exists in the tests.

Size: XS to S. Two call sites, one reader, and tests.

Out of scope:

- Listing the keys in the help text. A follow-up, if wanted.
- Changing `readJSONFile` for prompts, skills and tool arguments. Those are plain values whose keys are kept as written, so they are not affected.
- Server validation of spec values, and what an empty field means on update. Those are server decisions and are not changed here.
- Persona and channel commands. Channels belong to #88.

## Acceptance

Decision on unknown keys: refuse, with an error that names the key and the type, as the persona reader does.

1. Given a spec file with `userId`, `actorKind` set to `customer`, `linkedAuthUserId`, `name`, `description` and `scope`, when `mock-user create` runs against a fake MockUsers client, then the recorded request's spec carries every one of those values.
2. Given the same file, when `mock-user update <account> <id> --expected-version 3` runs against the fake, then the recorded request carries every value and expected version 3.
3. Given a spec file with the proto names (`user_id`, `actor_kind`, `linked_auth_user_id`), when create runs against the fake, then the recorded request carries the same values as case 1.
4. (negative) Given a spec file with an unknown key such as `actor_kinds`, when create or update runs, then the command fails with an error that names `actor_kinds` and `MockUserSpec`, and the fake records no request.
5. (negative) Given a spec file that is not valid JSON, or a `--spec-file` path that does not exist, when create or update runs, then the command fails and the fake records no request.
6. (negative) Given a spec file with only the key `name` (the other fields absent), when update runs, then the request carries the name and the other fields are empty as the file says. Not a refusal: a missing key is allowed.

Tests: each case runs as a Go test against a fake MockUsers client through the command's run path, in the style of `runtime/app/cli/testfixturecmds_test.go`.

Related: #88 (open), pull request #91 (open), #87 (open).



## #96 cli: --expected-version and --force are refused together before any request is sent

Labels: bug, cli
URL: https://github.com/robotelos/robotelos/issues/96

## In plain words

A change to a stored resource can name the version it was built on (`--expected-version N`) or say it overwrites whatever is there (`--force`). The help presents these as alternatives, but the command accepts both together and sends both to the server. The server then ignores the version and overwrites. A user who types both to be safe believes the change is guarded against a newer version. It is not.

The fix is to refuse the two flags together, before any request is sent, with a message that names both flags and says to use one.

Value: no change is stored over a newer version because two flags were typed together. A user who gets the refusal sees at once which of the two they meant.

## Detail

Checked on `robotelos/robotelos` `origin/main` (commit `cfe28947`, read on 2026-12-04). Line numbers are from that commit.

Cause:

- `runtime/app/cli/modelcmds.go:75-82` (`lockFlags.validate`) checks only that `--expected-version` is a number. It does not look at `force`. Every command that takes these flags calls this one method: for example `channelcmds.go:154` and `:196`, `modelcmds.go:357` and `:404`, `mcpservercmds.go:216`, `:306`, `:350`, `mcpbindingcmds.go:190`, `:235`, `agentcmds.go:46`, `:128`. One change covers all of them.
- The help says the two are alternatives: usage `[--expected-version N|--force]` (`modelcmds.go:343` and the channel commands' usage lines) and the `--force` text at `modelcmds.go:62` ("whatever its version (after a VERSION_CONFLICT)"). Nothing in the help says they cannot be combined.
- What is sent when both are given: `channelcmds.go:161-177` (update) and `:200-209` (delete) take `expected = lock.named()` and pass `ExpectedVersion: expected` and `Force: lock.force` together. `modelcmds.go:374-377` does the same for model update; `:412` and `:446` for archive and delete.
- Server: `runtime/internal/controlplane/core/core.go:68-80` (`VersionCheck.Check`). With `Force` set, the stale-version branch is skipped, so the expected version is never compared. The only other rule is that an expected version below 1 is refused. The proto rule (`models.proto:171-173`) accepts a request with both fields set.

Effect (from reading the code; not run against a server):

- `robotelos model update <account> <model> --expected-version 2 --force` overwrites the model even when it is at version 3. The same holds for `channel update` and the delete and archive commands that take both flags.
- Nothing is printed about the ignored flag.

Decision: refuse the two flags together in `lockFlags.validate`, with an error that names both flags. The check runs in the argument step, so no connection is opened (`api.go` `runAPICommand`: arguments are checked before the connection). Alternative considered and not taken: have the CLI drop `--expected-version` when `--force` is given. That hides what the user typed, so it is not chosen.

Duplicates: `gh issue list --repo robotelos/robotelos --state all --search "expected-version force"` and `--search "lock flags"` return no issue on this topic. #87 is open and about channel unit tests; it is related but not the same. Searched "VERSION_CONFLICT" too: only #87.

Related, not duplicate: the second issue on the error text of the same flags (filed alongside this one). Not blocking either way.

Out of scope:

- The error text a conflict shows (the second issue).
- Changing the server rule or the proto validation.
- Changing what the commands send when a single flag is given.

Size: XS. One validation rule in one shared method, plus tests.

## Acceptance

The tests call the command builders with arguments and check the result before any request. Where a request would be sent, a fake records it; the refusal must leave the fake with no call.

- *Given* `model update <account-id> <model-id> --expected-version 2 --force`, *when* the command runs, *then* it exits with an error that names both `--expected-version` and `--force`, and no request is sent.
- *Given* `channel update <account-id> <channel-id> --spec-file <file> --expected-version 2 --force`, *when* the command runs, *then* it exits with the same kind of error and no request is sent.
- *Given* `channel delete <account-id> <channel-id> --yes --expected-version 2 --force`, *when* the command runs, *then* it exits with the same kind of error and no request is sent.
- *Given* `model update <account-id> <model-id> --expected-version 2`, *when* the command runs, *then* the request carries expected version 2 and `force` unset (not a regression).
- *Given* `model update <account-id> <model-id> --force`, *when* the command runs, *then* the request carries `force` set and no expected version (not a regression).
- *(negative)* *Given* `--expected-version 0 --force` or `--expected-version abc --force`, *when* the command runs, *then* it exits with an error and no request is sent.
- *Given* the existing tests of the commands listed in Detail, *when* the suite runs, *then* they pass unchanged, except for any test that pins both flags together, which is reported in the pull request.



## #97 cli: a version conflict shows its reason and the stored version

Labels: bug, cli
URL: https://github.com/robotelos/robotelos/issues/97

## In plain words

When a change to a stored resource is refused because the resource has moved on, the server says so with a clear reason: the reason code, the version that is stored now, and the version the change was built on. The command line drops that detail. The user sees only the status name and a sentence, and the reason code the help text refers to never appears.

The fix is to keep the reason and the stored version in the text the command line prints for this one refusal, so that a user who reads the error sees what the help describes.

Value: a user who gets a refused change can tell from the message that it is a version conflict, which version is stored now, and that the help's overwrite option exists for this case.

## Detail

Checked on `robotelos/robotelos` `origin/main` (commit `cfe28947`, read on 2026-12-04). Line numbers are from that commit.

Cause:

- Server: `runtime/internal/controlplane/platformapi/platformapi.go:289-300` (`conflictStatus`) returns ABORTED with the message `err.Error()` and an `ErrorInfo` detail: reason `VERSION_CONFLICT`, domain `robotelos.controlplane.v1`, metadata `resource`, `current_version`, `attempted_version`. Tests pin this for models, MCP servers and MCP bindings (`platformapi/models_test.go:158-166`, `mcpservers_test.go:181-189`).
- CLI: `runtime/app/cli/api.go:120-126` (`apiError`) reads only `st.Code()` and `st.Message()` and returns `fmt.Errorf("%s: %s", ...)`. The `ErrorInfo` detail is dropped.
- The help points users to the reason: `runtime/app/cli/modelcmds.go:62` (`--force`: "after a VERSION_CONFLICT"). A user never sees that word.
- `runtime/app/cli/testcmds.go:35-47` (`exitStatus`) prints the error as `robotelos: <message>` to stderr.
- `apiError` is used by `runAPICommand` (`api.go:185`) and `platformcmds.go:281`, so the same flattening applies to every platform command.

Effect (derived from the code; not run against a server, so the exact text is not confirmed):

- The user sees roughly `robotelos: Aborted: conflict: the model is at version 2, not 1: reload it and apply again`. The version numbers are present in the sentence. The reason code is not, and the text does not mention `--force`.
- The metadata with `current_version` is not shown as a field, so a script cannot read it from the error either.

Decision: keep the change small. In `apiError`, when the status carries an `ErrorInfo` with a reason, append the reason and the `current_version` to the text, for example `(reason VERSION_CONFLICT, current version 2)`. Do not change the message the server sends. Do not add a hint about `--force` in this issue; that is a text decision for the person who reviews the wording. Open question for the reviewer: exact wording of the appended text.

Duplicates: `gh issue list --repo robotelos/robotelos --state all --search "VERSION_CONFLICT"` returns only #87 (open, channel unit tests), which is related and not the same. No issue on the error text was found.

Related, not duplicate: the first issue on the two lock flags being accepted together (filed alongside this one). Not blocking either way.

Out of scope:

- Refusing `--expected-version` together with `--force` (the other issue).
- Changing the server message or the `ErrorInfo` fields.
- Adding a `--force` hint to the error text.
- Machine-readable output for errors (`-o json` on failures).

Size: XS. One function in the CLI, plus tests.

## Acceptance

Tests run in the CLI package with an in-process fake that returns an ABORTED status with an `ErrorInfo` (the same shape the server sends).

- *Given* a fake whose `UpdateModel` returns ABORTED with message `conflict: the model is at version 2, not 1: reload it and apply again` and an `ErrorInfo` with reason `VERSION_CONFLICT` and metadata `current_version` = `2`, *when* `model update <account-id> <model-id> --expected-version 1` runs, *then* the error text contains `VERSION_CONFLICT` and `2`, and still contains the original message.
- *Given* the same fake, *when* `channel update` runs against a stale version, *then* the error text contains `VERSION_CONFLICT` (the same function serves every platform command).
- *(negative)* *Given* a fake that returns ABORTED with no `ErrorInfo`, *when* any platform command runs, *then* the error text is the same as before this change (`Aborted: <message>`).
- *(negative)* *Given* a fake that returns ABORTED with an `ErrorInfo` whose reason is not `VERSION_CONFLICT`, *when* the command runs, *then* the error text names that reason and does not say that the version conflicted.
- *Given* the existing CLI tests, *when* the suite runs, *then* they pass unchanged, except any test that pins the exact text of a conflict error, which is updated in the pull request.



## #98 voice: the pause cause of a failed stop check is named in the report

Labels: data-plane, e2e, voice
URL: https://github.com/robotelos/robotelos/issues/98

## In plain words
When the `stop` barge-in check fails, the report only says "the agent paused N ms after the sound", not whether the agent reacted to the person's sound or only to the recognizer's first partial words. Without that the flake cannot be fixed with confidence. After this change a failed run names the cause. This needs a design decision before any code, because the cause has to travel through the caller's HTTP contract.

## Detail (verified by reading main a83f22a1)
- The failure text is built in `runtime/internal/evals/timeline.go:102-103` from `evals.Timeline`, which comes from `GET /v1/calls/{id}/timeline` of the caller process (`runtime/internal/e2e/httpchannel.go:166-175`, `voice/caller/timeline.go:168-190`). The values are measured on the person's side (sound start, and the agent's speech stretches from `voice/livekit/person.go:151`), not by the runner and not by the gateway. No gateway data reaches this path.
- The gateway records `onset_to_pause_ms` (`voice/timeline.go:49`, set in `voice/trigger.go:179-188`) but the pause state `pauseHold` (`voice/trigger.go:66-74`) has no cause field. A pause can start from the first loud frames (`:112-118`), from an interim transcript (`:227-233`), or from a re-hold after a discard (`:321`); the one that starts it and the one that confirms it can differ.
- The gateway returns `Stages` on `GET /v1/sessions/{id}/timings` (`voice/gateway/gateway.go:362-368`), but the caller copies only some stages from the last turn (`voice/caller/caller.go:358-374`, `addStages`), never `onset_to_pause`, and the pause belongs to an earlier turn than the last. The `Say` response is `map[string]float64` (`voice/caller/http.go:27`), so a string cause cannot travel without a change.
- Adding a field to the `Say` response or to `GET /timeline` is an API contract change.

## Design questions for the owner
1. Is the cause the path that starts the pause or the one that confirms it?
2. Which contract carries it: the `Say` metrics, `GET /timeline`, or a new gateway endpoint read by the caller?
3. How is a cause encoded (numeric code, new string field)? Zero must not mean "not recorded".
4. How is the cause of a re-hold after a discard reported?
5. May the failure text get a suffix? A changed prefix breaks `chain-e2e.sh:82` and `chain-e2e.ps1:27`.

## Acceptance (after the design is agreed)
- Given a run where `agent_paused_and_resumed` fails, When the report is printed, Then the failure line names the cause and the onset-to-pause time in ms (negative: a run whose cause is not recorded says "cause not recorded"; it does not guess).
- Given the change, When the full chain runs with `BARGE_IN=on` and `off`, Then every verdict is the same as on main.

## Dependencies
Blocked on the design decision. Informed by the failure rate that https://github.com/robotelos/robotelos/issues/82 will measure; if the flake does not reproduce, this may not be worth building. Related: #77, #78. Size: medium (gateway, caller, runner and one contract).



## #107 ui: prompt, skill and model forms show their help text, not a raw key

Labels: bug, ui
URL: https://github.com/robotelos/robotelos/issues/107

## In plain words
Three forms show a translation key where a sentence belongs. The Create Prompt wizard shows the word nameFormatHelp under the Name field, the skill form has the same gap, and the AI model form shows basicInformationDescription as the description of its Basic information card. A person cannot tell what the field expects. The fix: add the missing sentences to the English and German catalogs, and add a check that fails when a form uses a key no catalog holds, so the gap does not come back.

## Detail
- prompts:nameFormatHelp used at ui/app/workspace/[account]/prompts/_components/prompt-wizard.tsx:428 (no default text) and prompt-edit-form.tsx:900-903. Absent from ui/public/locales/en/prompts.json and de/prompts.json.
- skills:nameFormatHelp at ui/app/workspace/[account]/skills/_components/skill-wizard.tsx:309, no default text, absent from en and de skills.json.
- models:basicInformationDescription at ui/app/workspace/[account]/models/_components/model-form.tsx:198, absent from en and de models.json. This is the AI model form (models/new and edit), not the agent wizard. No agent page uses this key (checked).
- Not a raw key: agents/_components/agent-wizard.tsx:306 nameFormatHelp has a defaultValue, so it shows English text. Its German gap is out of scope.
- Method: a Node scan of literal t('key') calls in ui/app, ui/features and ui/components, compared with public/locales/en. Most of its hits are false positives (keyPrefix, plural suffixes, defaultValue, custom wrapper in agents/[id]/layout.tsx). Not hand-checked: secrets.needsCredential.mcpServer, unsavedChanges.onPages, skillVersionMcpToolsCount. The list is not complete.
- Out of scope: other translations, English-as-key strings.

## Acceptance
- Given the English UI, when Create Prompt opens at Basics, then the line under Name is the sentence, not the word nameFormatHelp.
- Given the English UI, when Create Skill and the AI model form open, then no raw key appears.
- Given the German UI, when the same forms open, then the help text is German (the catalog has the key).
- Given a check over the form code, when a key used by a form is missing from its English catalog, then the check fails (negative).
- Given a check over the form code, when all keys exist, then the check passes (negative control).

## Dependencies
None.



## #108 ui: the prompt content editor fits its card in the create wizard

Labels: bug, ui
URL: https://github.com/robotelos/robotelos/issues/108

## In plain words
On the Content step of Create Prompt, the editor is wider than its card. The left side of the form is cut off, text is clipped, and the Fullscreen button sits outside the card. Someone writing a prompt cannot reliably see what they type. The fix: the editor stays inside the card at a normal laptop size, and Fullscreen covers the screen and returns to the card.

## Detail
- Reported on a local Kubernetes install, 1360x820, 2026-12-04. Not reproduced in a browser; the reporter's screenshot is not checked.
- Code (origin/main 3e09b62): prompts/_components/prompt-wizard.tsx:515-541 wraps TemplateEditor in a plain div with height 400px; components/template-editor/template-editor.tsx:223-232 renders fullscreen as fixed inset-0 z-50, and the editor box is at :276.
- Cause not confirmed. Candidates: the editor width inside the card, and the Fullscreen button placement in the tab row.
- Out of scope: the preview and mock-data tabs; other pages that use the editor (not checked).

## Acceptance
- Given the Create Prompt wizard at 1360x820, when the Content step is open and multi-line text is typed, then the editor and its label lie inside the card and the form has no horizontal clipping.
- Given the same step, when Fullscreen is clicked, then the editor fills the window; when it is exited, the card shows the same text.
- Given empty content, when the user leaves the step, then the error border and message show inside the card (negative).

## Dependencies
None. A browser check is needed to confirm the cause before the size is fixed.



## #109 ui: the playground offers the agents that have a rollout in the chosen environment

Labels: bug, control-plane, ui
URL: https://github.com/robotelos/robotelos/issues/109

## In plain words
The playground says only deployed agents are offered. On the local install it showed one fixed agent, Concierge, and not support-triage, which is deployed and healthy on the Deployments board. A person cannot talk to the agent they just deployed. The intent, stated in the plan and on the page, is that the list follows the rollouts. The agreed first step: do not set the playground setting on installs whose Control API serves agents, so the rollouts decide the list. A later decision remains open: whether the setting may ever replace the rollouts.

## Detail
- Page text: chat/_components/playground.tsx:59 says only deployed agents are offered.
- Code: chat/_lib/use-playground.ts:86-93: when NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS is set, that list is used and the rollout reading in chat/_lib/agents.ts:30-41 (playableAgents) is not called. playground.tsx:91 says the list comes from the setting in that case.
- The setting is baked in at build: ui/Dockerfile:21-22; scripts/k8s-install.sh:47 and :233 take it from ROBOTELOS_PLAYGROUND_AGENTS.
- Intent: docs/architecture/agent-playground-plan.md:138 (D2) says the list is agents with a rollout; the setting is for a development stack whose Control API serves no agents. Also ui/README.md:138 and deploy/helm/README.md:202.
- Not checked: whether the local install set ROBOTELOS_PLAYGROUND_AGENTS (likely, given Concierge only); whether the Control API returned rollouts for support-triage; whether the chat page filters by the environment picked in the playground.
- Step 1 (agreed): the install script and configuration stop setting the playground setting when the Control API serves agents. No code change.
- Later decision (not in this issue): option (b), letting the setting apply only when the rollout reading is empty. It conflicts with the comment in agents.ts that the setting is never a silent fallback, so it needs its own decision.
- Out of scope: chat behavior, models, Deployments board.

## Acceptance
- Given an install with no setting and support-triage deployed healthy in dev, when the playground opens for the account, then support-triage is listed with its environment.
- Given a draft agent with no rollout, when the playground opens, then it is not listed (negative).
- Given the setting is set, when the playground opens, then the page says the list comes from the setting, and the description does not claim deployed-only (negative control).
- Given the Control API fails to answer the rollout lookup, when the playground opens, then an error is shown and the setting's agents are not used silently (negative).

## Dependencies
None found in issues. Option (b) waits for a separate decision.



## #110 ui: the agent review step shows the AI model the agent will use

Labels: bug, ui
URL: https://github.com/robotelos/robotelos/issues/110

## In plain words
The last step of Create Agent lists name, description, category, prompt and skills, but not the model. A person cannot check the model before creating the agent. When no model is chosen, the model step says the newest active model is used; the review should show that too.

## Detail
- agents/_components/agent-wizard.tsx:660-700 (review) renders identity, the prompt flag and the skill count, with no model row.
- The model field is model.ai_model_version_id (schema at :95-97, model step at :424). The model step text says the newest active model is used if none is selected (about :436).
- Not checked: whether the wizard can show the chosen model's name (the field holds an id); components/model-selector is the component to check.
- Out of scope: how the model is chosen or defaulted.

## Acceptance
- Given a model chosen in the Model step, when Review opens, then the review shows that model's name.
- Given no model chosen, when Review opens, then the review says the newest active model is used, and not "Not provided" (negative).
- Given the agent is created, then the model it uses is the one the review showed (negative: no mismatch).

## Dependencies
None.



## #111 prompts: a placeholder in a prompt is filled in before the model reads it

Labels: control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/111

## In plain words

Today a prompt that contains a placeholder such as `{{name}}` reaches the model as the literal text "{{name}}". The person who wrote the prompt expects a value there. The editor preview fills the placeholder with sample data, so the preview and the running agent disagree.

After this change, when an agent runs, each placeholder is filled from the arguments the run was started with, before the model reads the prompt. If a required argument is missing, the run is refused before any model call, and the refusal names every missing argument. A prompt without placeholders reaches the model exactly as it is stored today.

Why it matters: the agent answers with the wrong words, and a personalised prompt reads as broken. The idea is to apply the same rules the editor preview uses where the agent runs. The template language and the place where filling happens need a short decision first (see Prerequisite).

## Detail

Today (checked on origin/main):
- The data plane passes the stored prompt content unchanged: `runtime/internal/dataplane/configprovider/config.go:147-148` sets the instructions to the release's prompt content. `runtime/internal/dataplane/releaseagent/agent.go:241-246` appends only the personality.
- The release artifact has no arguments: the artifact struct in `config.go` (about lines 96-116) has no args field. The release document keeps them: `runtime/internal/controlplane/releases/compile.go:400-401` writes args when present. Stored, but never read at run time.
- The only renderer is in the browser: `ui/lib/robotelos-application/prompt/prompt-renderer.ts:183` (renderTemplate) and `:196` (renderMessages), called through `ui/components/template-editor/utils/compile-handlebars.ts` and `ui/components/template-editor/preview/template-preview.tsx:39`, with mock data.
- The preview registers the helpers eq, ne, gt, lt, not, and, or, includes, startsWith, endsWith and default. A Go renderer must match these, or the preview and the run diverge.
- The contract says Handlebars: `api/proto/robotelos/controlplane/v1/prompts.proto:82`; args carry name, description, required (line 84).
- Save does not compare placeholders with declared args: `runtime/internal/controlplane/prompts/spec.go:126-127` only defaults args to an empty list.
- The editor hints disagree: `ui/app/workspace/[account]/prompts/_components/prompt-wizard.tsx:512` says `{variableName}`; `prompt-edit-form.tsx:1087` says `{{variableName}}`.
- Go has a Handlebars library only as an indirect dependency: `go.mod:154` lists `github.com/mbleigh/raymond`. No Go file imports it.
- No run-time source of argument values exists: no message in `api/proto` carries arguments; `IssueConversationTokenRequest` (`accounts.proto:226-228`) has only `account_id`.
- Structured messages (`messages` in `prompts.proto`) do not reach the model at run time either.

Out of scope: the save-time check (separate issue), the editor hint text (ui issue), the MCP prompt surface, structured messages, re-rendering on every turn, escaping rules beyond the decision in the ADR.

Recommendation for the ADR (write it first): keep Handlebars (the editor, preview and contract already use it); render in the data plane at run time, once per conversation start, from the arguments of that run; keep the release artifact raw so its digest does not change; insert values as text with no HTML escaping, because the target is a system prompt; support only the helpers the preview has, or fewer, and refuse the rest at save. Trade-offs: rendering at release compile bakes values into the digest and cannot take per-run values; rendering per turn changes what the model sees mid-conversation and costs per call. Risk: argument values come from a caller and may carry instructions to the model; rendering cannot stop that, so the trust rule for who may set values must be stated. Values must never be evaluated as a template.

## Acceptance

1. Given a released agent whose prompt is "You help {{name}}." with a required argument `name`, when a conversation starts with name "Ada" (mechanism: open question 1), then the instructions the scripted model receives read "You help Ada.".
2. (negative) Given the same prompt, when a conversation starts without `name`, then the start is refused, the refusal names `name`, and the model is not called.
3. (negative) Given `name` is "{{secret}}", when the agent runs, then the model reads the text "{{secret}}" and no other value is inserted.
4. Given a prompt with no placeholders, when the agent runs, then the instructions equal the stored content byte for byte.
5. Given the same release and the same arguments, when the agent runs twice, then the instructions are identical and the release digest is unchanged.
6. Given `name` is "Tom & Jerry", when the agent runs, then the model reads "Tom & Jerry" (only if the ADR decides no HTML escaping; otherwise rewrite to the decided form).

## Prerequisite

An ADR on the template language and the place of rendering (data plane at run time, control plane at release, or per turn). None exists in `docs/adr` (next free number 0038). Blocked until it is accepted.

Open question 1 (owner: whoever decides product behaviour for prompts): who supplies argument values at run time? The client on conversation start, the agent definition as defaults, or both? The code does not say, and no API carries them today.

## Dependencies

- The ADR above (not started) and open question 1.
- Follow-ups to file separately: (a) control-plane: saving a prompt refuses placeholders and declared args that disagree; (b) ui: the editor states one template syntax. Both need the same language decision.
- No related existing issue found.

## Size

Medium (a few days) after the ADR and open question 1 are answered. Not startable before them. If the argument source needs a new API, split that part out first.

## Risks

Security: argument values from a caller reach the system prompt; the trust and tenant rule for who may set them applies (PRD section 3, item 8). Data and migrations: none expected. Rollback: keep the stored-content path behind the same release; no data change.

## Not confirmed

Fitness, license and allow-list status of the raymond library; any run-time argument path outside `api/proto`; who requires raymond in `go.mod`.



## #121 ui: an environment with no rollout lets a person deploy a published release

Labels: enhancement, ui
URL: https://github.com/robotelos/robotelos/issues/121

## In plain words

When an agent has nothing deployed in an environment, the deployments page says "Nothing is deployed to dev" and shows only a command to run in a terminal. A person who may deploy cannot do it from the page, so the first deployment works only from the command line, while the other steering of a rollout is already in the web UI.

This issue adds a small form to that empty state. The person picks a published release of the agent and confirms the deployment to that environment. Before the confirmation, the page says what will happen: which release, in which environment, that new conversations get it at once, and, for production, that the change waits for approval, using the approval wording the page already has. After the confirmation, the page shows the new state without a manual reload.

Value: the command line, the MCP server and the web UI should do the same things. We would notice it works when a person can deploy a first release in dev and in production from the page and sees the same result as with the command line.

Idea: the empty state gets a form (release, immediate strategy only) and a confirmation step that states the effect. Canary and blue/green are not in this issue.

## Detail

Checked on origin/main (f72fabb9), not on the open branches unless named.

- Empty state: `ui/app/workspace/[account]/deployments/_components/rollout-view.tsx:72-74` renders "Nothing is deployed to {environment}" with the hint `robotelos apply -f rollout.yaml` and no action.
- Existing actions exist only for an existing rollout: `_lib/actions.ts:43-131` (pause, resume, advance, complete, make stable, go back, stop). A revoked rollout has none (`actions.ts:44`).
- The apply request is already built in the UI (`actions.ts:55`, `PUT .../rollout` with `spec` and `expectedGeneration`) and sent with `fetch` (`_lib/api.ts:33`). The SDK `sdk/control-api-ts/src` has no rollout call outside the generated schema. Per the team rule that UI requests go through the SDK, the new apply call gets an SDK wrapper; moving the existing calls is not part of this issue.
- Control API: `ApplyAgentRollout` exists: `api/proto/robotelos/controlplane/v1/platform.proto:153-155`, `PUT .../environments/{environment}/rollout`. On main an unset version stops the environment (`platform.proto:729-730`). Open PR #89 (closes #62) makes the version required. This issue always sends a version, so it works either way. For an empty environment the expected generation is 0 (`platform.proto:803`). No Control API change is needed, so the control-plane label is not added.
- Permissions: `agents.deploy` is "apply a rollout to an environment"; `deployments.manage` is "stop an environment serving; change production directly" (`api/permissions/permissions.go:17,19`). The page already requires both for a gated (live) environment (`actions.ts:69`). Whether the server enforces the same for a first apply to production is not checked.
- Approval: applying to a gated environment creates a pending promotion and leaves the generation unchanged (`platform.proto:775-776`). The wording exists: `actions.ts:34`, `_lib/de.ts:9`.
- Stale generation: the API aborts with ABORTED (`platform.proto:152`). The page maps status 409 to a message (`actions.ts:137-138`). That ABORTED becomes 409 on the HTTP side is not checked.
- Texts: English is the key (`_lib/i18n.ts:6-8`); a new text needs an entry in `_lib/de.ts`, and the existing test reports missing entries.
- Tests: the deployments e2e specs are stubs only (`ui/e2e/deployments/*.stub.spec.ts`; `screens.stub.spec.ts:111` checks the empty heading). There is no live spec for deployments on main; other areas have `*.live.spec.ts` (for example `ui/e2e/agents/agents-crud.live.spec.ts`).

Out of scope: canary and blue/green steps (slice 3); "Serve again" after a stop (slice 2, depends on #62 and PR #89); changing existing steering actions; moving existing calls to the SDK; the playground (#109); deleting a stopped rollout (#63).

Risks: a production deployment changes what every new conversation gets, so it must go through the approval path and must never skip it. Conversations already started keep their release. Every request is made for the account of the page.

## Acceptance

1. Given an agent with at least one published release and an environment with no rollout, When a person with `agents.deploy` opens the environment's deployment page, Then the empty state offers a form that lists the published releases of this agent and the immediate strategy, and the form is the primary action.
2. Given the form with a release picked, When the person looks before confirming, Then the page states the release, the environment and that new conversations get it at once, and nothing is sent yet.
3. Given a dev environment, When the person confirms, Then the page shows the rollout as serving the chosen release without a manual reload.
4. Given a production (gated) environment, When the person looks before confirming, Then the page shows the existing approval wording, and after confirming it shows the change as waiting for approval, with nothing served yet.
5. *(negative)* Given a person without `agents.deploy`, When they open the empty state, Then the action is disabled and the text names the missing permission in the existing wording.
6. *(negative)* Given a production environment and a person with `agents.deploy` but without `deployments.manage`, Then the action is disabled and the text names `deployments.manage`.
7. *(negative)* Given the environment got a rollout after the page was opened, When the person confirms, Then the request is refused as a conflict, nothing changes, the page explains the conflict, shows the current state, and lets the person repeat the action.
8. *(negative)* Given an agent with no published release, Then the form offers no confirm and says that a release must be published first.
9. Given any new text, Then it has an entry in `_lib/de.ts` and the existing text test passes.
10. Given the form, Then the request is sent through a wrapper in `sdk/control-api-ts`; no component in the deployments screen builds its own request.

Tests: stub e2e in `ui/e2e/deployments` covers 1 to 5, 7 and 8; one live spec against the real stack in `ui/e2e` (dev environment, release created first) covers 1 and 3. Unit tests cover the disabled reasons and the explanation of a conflict.

Design: before building, a short design note (what the form shows and where it sits) is agreed with the owner of the deployments page. No visual design is prescribed here.

Dependencies: none for this slice. Related: #62 (explicit stop, open; PR #89 open), #63 (open), #109 (open), #97 (open, version conflict wording in the CLI).

Size: small to medium (one form, one SDK wrapper, stub and live e2e, texts). Proposed later slices, not part of this issue: 2 "Serve again" after a stop (after #62 is merged); 3 canary and blue/green steps.



## #124 secrets: a person can store a credential in a fleet through a signed single-use grant

Labels: enhancement, control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/124

## In plain words

A person who may manage an account's credentials can store a credential, such as a model provider key, in the fleet that runs an environment. The control plane checks who is asking, records who asked, and hands out a link that works once and only for one account, one environment, one secret and one version. The fleet accepts the value only with a valid link, stores it encrypted, and answers with whether it now holds a credential and which version it is. The same link cannot be used twice.

Today the only place for a credential is a sealed file in the control plane, meant for development. The design says values are entered only through the fleet's own intake, so the control plane never holds them.

The idea: the control plane signs a short-lived grant. The fleet checks the signature with the control plane's public key, spends the grant once in its own database, and writes the value through the encrypted store that already exists (PR #123). Nothing comes back except the fact and the version id.

We will notice it works when a valid grant stores a value that the store can open, and when each refused case in the acceptance criteria is refused.

## Detail

**Context.** Design: `docs/architecture/design-secrets.md`, sections 2 to 4 and slice 1b in section 6. Slice 1 is PR #123 (open, draft, not merged, checked 2026-12-04); this issue needs it merged. Slice 1 is issue #99 (open).

**Checked on `origin/main` (2026-12-04).**
- Existing control-plane intake: `runtime/internal/controlplane/secretintake/secretintake.go:48` sets `DefaultLinkTTL = 10 * time.Minute`; routes at lines 122 to 125. It stays unchanged.
- Signing keys: `runtime/internal/controlplane/signingkeys/signingkeys.go` (`Ring`, `Handler` at line 183, `ServeJWKS` at line 210). An OpenBao signer exists in `signingkeys/openbao/openbao.go:193`.
- Existing ES256 verifier: `runtime/internal/controlplane/apiaccess/apiaccess.go`, `NewVerifier` at line 163, `jwt.ParseSigned` with ES256 at line 208. It sits in the control plane, so the data plane cannot import it (next point).
- Import rule: `.golangci.yml` lines 71 to 88. Data-plane files (`runtime/internal/dataplane/**` and others) may not import `runtime/internal/controlplane/`, except `dispatch`, `executions` and `delegation`. So the fleet intake cannot reuse `apiaccess` or `signingkeys`. The verifier needs a neutral package, or an owner decision to add an allowlist entry.
- Data-plane HTTP: `runtime/internal/dataplane/engine_listeners.go:55` builds an engine health mux (`/healthz`, `/readyz`). No intake route exists. Where the intake listens is not decided.
- Observation stream: not in this issue (see Split).

**Checked on the PR #123 branch.** `runtime/internal/fleetsecrets` (`Put`, `Has`, `Seal`/`Open`, `ErrVersionExists`, `ErrRevoked`); migration `db/data/migrations/20261204100000_fleet_secret_versions.sql` with roles `robotelos_secret_intake` (insert only) and `robotelos_engine` (select only); architecture test `internal/architecture/fleetsecrets_test.go`.

**Not checked.** How the fleet obtains the control plane's public keys (JWKS address and reachability from the engine); who allocates globally unique version ids and where (no allocator searched); the control plane's audit table and its shape; whether a listener on the engine trust zone can be reached by the control plane's browser link.

**In scope.**
1. Control plane: an operation that checks session, account role and permission, then writes an audit record (actor, account, environment, secret reference, version id; never the value) and returns a grant. Grant claims: account, environment, secret reference, version id, a unique grant id, expiry of at most 10 minutes (the existing link TTL). Signed with the existing signing key provider.
2. A neutral verification package (imported by the fleet intake, not by the control plane's secret path), checking signature, issuer, audience and expiry against the control plane's published keys.
3. Fleet intake endpoint in the engine trust zone. It verifies the grant, spends it with an insert into a spent-grant table (migration under `db/data/migrations/`, unique grant id, insert-only grant for `robotelos_secret_intake`), writes the value with `fleetsecrets.Put` as the intake role, and answers `has_credential` and the version id only.
4. Replay of a spent grant is refused and changes nothing.

**Out of scope.**
- Reporting `has_credential` and the version on the observation stream (proposed as a separate issue; see Split).
- Engine resolver, cutover of the file store, changes to the existing intake and its file store.
- CLI, MCP and UI changes; rotation; revocation; edge sites; OpenBao and cloud KMS; federation.
- The owner decision on gateway versus engine egress for model keys (open, needed before slice 2).

**Split.** Brief said medium. The observation report (design 1b item c) changes the fleet observation protocol and is a separate outcome, so it is proposed as its own issue after this one. If the builder finds the grant and the intake too large, cut them into (i) control-plane grant and verifier, (ii) fleet intake with the spent table.

**Open question for the owner.** If the fleet stores a value and the answer is lost, a retry carries a spent grant and is refused. Who learns the outcome, and does the person get `UNKNOWN` or a fresh grant? Not decided in the design.

**Risks.** Security: a forged or replayed grant writes a credential into another account; a value in a log, error or trace leaks it. Data: a new table, additive; rollback is dropping it (migration style not checked).

## Acceptance

- Given a session with the account role and permission, when the control plane is asked for a grant for account A, environment E, secret S, then it returns a grant that names A, E, S and one new version id, and it writes one audit record with the actor and the secret reference and no value. Run `go test` on the grant and verification packages, and `make test-integration` for the audit record.
- Given a session without the permission (negative), when it asks for a grant, then no grant is returned and no version id is allocated.
- Given a valid grant, when a value is sent to the fleet intake with it, then the value is stored under that version and the answer holds `has_credential` true and the version id, and nothing else. Run `go test ./runtime/internal/...` for the intake and the integration test against PostgreSQL.
- Given an expired grant (negative), when it is used, then it is refused and no row is written.
- Given a grant already spent (negative), when it is used again, then it is refused and the stored row is unchanged.
- Given two concurrent uses of one grant, when both reach the intake at once, then exactly one stores and the other is refused.
- Given a grant for account A, when it is used for account B (negative), then it is refused and no row is written for B.
- Given a grant for environment E, when it is used for environment F (negative), then it is refused.
- Given a grant for secret S, when it is used for secret S2 (negative), then it is refused.
- Given a grant signed by a key or issuer the fleet does not trust (negative), when it is used, then it is refused.
- Given a grant with a changed claim (negative), when it is verified, then the signature check fails and it is refused.
- Given a stored value and its audit record, logs, traces and response bodies of the test runs, when they are searched for the test value, then it is found nowhere.
- Given the architecture tests, when they run with `go test ./internal/architecture/...`, then the intake and the neutral verifier import no control-plane package and no package that opens the control database.
- Given the gate, when `make check` runs, then coverage floors in `.testcoverage.yml` are met and none is lowered, and the pgTAP tests for the spent-grant table and roles pass.

## Related issues and dependencies

- Depends on: PR #123, open draft (checked 2026-12-04).
- Related: #99, open (slice 1, same design).
- Blocks: slice 2, the engine resolver (not filed), which also needs the open owner decision above.
- Labels copied from #99 (`enhancement`, `data-plane`) plus `control-plane`, because the grant is signed in the control plane.

## Size

Medium. One outcome, three packages or endpoints, one migration with pgTAP tests, and a dependency move (the verifier). Split first if the builder finds it larger.



## #126 turns: a turn's span carries the load run id, so the run link finds its store spans

Labels: enhancement, data-plane
URL: https://github.com/robotelos/robotelos/issues/126

## In plain words

A turn is the agent's work that a command starts. It runs later, in its own trace, and its store spans (the database writes of the turn) are not in the trace of the request that started it. So the run-id search that finds a load run's requests does not find the store spans of its turns.

After this change, the turn's own span also carries the load run id. A search for the run id then finds the turns of that run as well as its requests, and the store spans can be reached from there. The id is only a span attribute: it is never a metric or a log field.

Requests without a valid id behave as today.

## Detail

**Depends on:**
- robotelos/robotelos#53 (Part A of #52): merged 2026-12-03, checked. It puts the run id on the request span.
- robotelos/robotelos#125 (Issue 1, filed with this one): the loader that sets the id.

**Verified on `origin/main` (not run):**
- `protocol/server/session.go:183-190`: the run id is put on the request span only, not into the attributes that feed metrics. The comment there says so (checked).
- `protocol/server/server.go:559-560`: `runTurn` starts `robotelos.turn` as its own trace, with links built from the stored `t.Traceparent`. The span link to the request is what the old comment describes (checked).
- `protocol/server/store/store.go:86-88`: a turn row keeps only `Traceparent` (the W3C trace context of the command). **The run id is not stored with the turn.** `runTurn` runs later, in whichever worker claims the turn, and has no access to the request's baggage (checked).
- `db/migrations/20261113120600_turn_trace.sql` added the turn's `traceparent` column (checked). No migration stores a run id on a turn (checked by name only).

**Premise to decide before building:** the request span's value cannot reach `runTurn` today. Two ways to get it there:
1. Store the run id on the turn row next to `traceparent` in a new column `run_id text NOT NULL DEFAULT ''` (decided: option 1, the bare validated id; an empty value means no id). This needs a migration and db tests (`db/AGENTS.md`). Decision for the maintainer.
2. Carry it inside the stored trace context. Not recommended: it mixes the vendor trace field with an application value.

Option 1 makes this issue medium, not small. The maintainer chooses the option; the issue is not built until then.

**In scope (after the choice):**
- The turn span gets the attribute `robotelos.load.run.id`, copied from the request that created the turn, if that request had a valid id.
- The value is validated before it is stored, with the same rule as the request span.
- Turns with no id get no attribute.

**Out of scope:**
- Store spans themselves (`robotelos.store.<op>`) and their names.
- Metric labels and log fields. The attribute must not appear on any metric.
- Changing the turn's trace links or the request span.
- Changing the Tempo link text (Issue 1 owns it).

**Not verified:** that Tempo finds spans of a turn trace by the run id through the link query. Checked only by the span recorder test below. A live check is needed.

**Risks:** a new column on the turn table. It has a default, so existing rows stay valid and read as no id. Rollback is dropping the column. No tenant data is involved: the run id is not an authorization input.

**Size:** medium, because of the stored field. Small if the maintainer prefers not to store it and accepts a different design.

## Acceptance

1. **Given** a request whose valid run id is on the request span, **when** the server starts the turn it causes, **then** the turn span has the attribute `robotelos.load.run.id` with the same value. *(span recorder test)*
2. **Given** a request with no run id, **when** the server starts its turn, **then** the turn span has no `robotelos.load.run.id` attribute. *(negative)*
3. **Given** a request whose run id is invalid under the server's rule, **when** the server starts its turn, **then** the turn span has no attribute and the turn completes. *(negative)*
4. **Given** a turn that is retried after a lost lease, **when** it is claimed by another worker, **then** its span carries the same run id as the first attempt.
5. **Given** a turn with a run id, **when** metrics and logs are recorded for it, **then** no metric attribute and no log field contains `robotelos.load.run.id`. *(negative)*
6. **Given** the migration, **when** it is applied to a database with existing turn rows, **then** the rows keep working and the new column is empty (no id). *(pgTAP or migration test as in `db/tests`)*
7. **Given** a checkout of this change, **when** `go test ./protocol/...` runs from the repository root, **then** it passes.

## Related

- robotelos/robotelos#52 (open; Part A is PR #53, merged 2026-12-03).
- robotelos/robotelos#125 (Issue 1): the loader's tag and the run-id link.




## #128 planner: a number that is not a time must not prove a time

Labels: enhancement, goal-manager-improvement, area:planner
URL: https://github.com/robotelos/robotelos/issues/128

## In plain words

Today a number in a request can prove a time of day it does not state. "Book a table for two at 5th Avenue" proves 17:00, "at one of the places" proves 13:00 and "at 2 people" proves 14:00. If the planner then writes one of those times, the booking is made at a time the person never said.

After this change a number or a word that is not a time does not prove a time. The planner asks the person to confirm the time, as it already does for a time nobody said. Times that are said stay accepted: "at 5 pm", "at 5", "at 5:30", and "at one" at the end of a clause.

Why it matters: the time check added with issue 36 is meant to stop bookings at a time nobody said. These three phrases still get past it.

Idea: a bare number after "at" counts as a time only when the words around it do not make it a street, a count or a place. No new language is needed.

## Detail

Checked on branch fix/36-time-nobody-said (HEAD 5f350134), not on main:

- `runtime/internal/planning/taskplanner/grounding.go:308`: a digit run with no marker counts as a time when the words before it end in "at". The digit is not checked against the letters after it. So "at 5th Avenue" is read as 5 o'clock, which matches 17:00.
- `runtime/internal/planning/taskplanner/grounding.go:324`: a number word ("one") counts after "at" with no marker. So "at one of the places" matches 13:00. "at 2 people" matches 14:00 through the digit path at line 308.
- `runtime/internal/planning/taskplanner/grounding.go:266` (`timeShown`), called from line 59.
- `runtime/internal/planning/taskplanner/grounding_test.go` (`TestTimeWordsAreOnlyTakenWhereAMarkerStandsBesideThem`, about line 530): none of the three phrases above is in its table.

Not checked: whether a live model writes these times in a real run. The reading is from the code.

Out of scope:
- Words in other languages (separate issue).
- A wrong digit read by the model, for example "7" taken as 19:00 at breakfast.
- The answer side, issue https://github.com/robotelos/robotelos/issues/42.

## Acceptance

- Given the request "Book a table for two at 5th Avenue" and a time of 17:00, when the plan is checked, then the time is asked back with 17:00 offered and no booking is sent. (negative)
- Given the request "Book a table for two at one of the places" and a time of 13:00, when the plan is checked, then the time is asked back. (negative)
- Given the request "Reserve a table at 2 people" and a time of 14:00, when the plan is checked, then the time is asked back. (negative)
- Given the request "Book a table for four at 5 pm" and a time of 17:00, when the plan is checked, then the time is filled and nothing is asked.
- Given the request "Book a table for four at 5" and a time of 17:00, then the time is filled and nothing is asked.
- Given the request "Book a table for four at 5:30" and a time of 17:30, then the time is filled and nothing is asked.
- Given the request "Book a table for two at one." and a time of 13:00, then the time is filled and nothing is asked.
- Given the existing tests in the taskplanner package, when they run, then they all pass.

## Related and dependencies

- Issue https://github.com/robotelos/robotelos/issues/36 (OPEN): the time check this extends.
- PR https://github.com/robotelos/robotelos/pull/127 (OPEN): the change that added the check.
- Issue https://github.com/robotelos/robotelos/issues/50 (OPEN): goal agent task list.
- Hard dependencies: none.

Size: S. Risk: a worded time that is asked back more often. No data change; rollback is a revert.



## #129 planner: the time check understands more than English markers

Labels: enhancement, goal-manager-improvement, area:planner
URL: https://github.com/robotelos/robotelos/issues/129

## In plain words

The time check added with issue 36 only understands English. It recognises the markers "am", "pm" and "o'clock", and number words such as "one" and "half past" only in English. A German request such as "um 9 Uhr" or "um 19 Uhr" does not show its time, so the planner asks the person back even when the time is right.

Seventeen committed planner cases in the German set are asked back for this reason. Their requests state a time, but in German.

After this change the check understands the time words of the languages the planner serves, or it is decided that such times are always asked back. The owner chooses which (see the decision below). Either way the check must match the same rule for every language.

Why it matters: a person who writes in German gets extra questions for times they did state, and the evaluation numbers for German are misleading.

## Detail

Checked on branch fix/36-time-nobody-said (HEAD 5f350134), and on main for the evalkit file:

- `runtime/internal/planning/taskplanner/grounding.go:218-219`: the markers and number words are English only (`clockMarker`, `clockWord`). `grounding.go:330` (`clockPhrase`) holds "noon", "midnight", "half past", "quarter past" and "quarter to" in English.
- `runtime/internal/planning/taskplanner/grounding.go:191-199` (`dayFields`) takes only fields with format `date`. A `local-date-time` field is not held to the day quote. `timeFields` (line 203) covers the time half.
- The 17 cases are in `runtime/internal/evalkit/testdata/planner.json` (ids checked on HEAD): rem-tomorrow-de, rem-date-de, rem-in-two-hours, table-de, calendar-de, chain-table-taxi-de, chain-table-taxi-held-de, indep-reminder-table-held-de, alt-table-time-de, alt-table-held-de, alt-means-taxi-walk-de, alt-means-held-de, rev-walk-de, rev-taxi-held-de, fact-table-taxi-de, fact-unchanged-taxi-de, fact-table-only-de. The "asked back" result of each was not checked (not run). `runtime/internal/planning/taskplanner/dates_test.go:143` names only five of them.
- Still open from the checklist of issue 36 and not in PR 127:
  - evalkit cases without a time, graded for times taken that were not said;
  - a live measure of 10 runs (not run);
  - `dayFields` for `local-date-time` (line 191);
  - the counter `robotelos.planner.time_equals_clock`. There is no metric or telemetry seam in the taskplanner package on HEAD (checked by search). A seam must be added first.

Decision needed from the owner (not decided here): (a) language-aware markers and number words, or (b) keep asking back non-English times and report the count. Option (a) needs a word list per language and a test per language.

Out of scope: names and free text; the answer side (issue https://github.com/robotelos/robotelos/issues/42); the minute of the clock shown to the planner.

## Acceptance

- Given the German request "Erinnere mich morgen um 9 Uhr an den Anruf bei Mama" and a reminder time of 09:00 on the next day, when the plan is checked, then the time is filled. (Under option (b) this case stays asked back and the owner accepts the count.)
- Given the German request "Reserviere einen Tisch für zwei am Freitag um 19 Uhr" and a time of 19:00, when the plan is checked, then the time is filled under option (a). (negative under option (a): "für zwei" does not show a time.)
- Given a German request with no time and a time of 19:54 labelled derived, when the plan is checked, then the time is asked back. (negative)
- Given a `local-date-time` field with a day that the request does not state, when the plan is checked, then the day is asked back. (negative)
- Given the 17 committed German planner cases above, when the planner evalkit set runs, then the number of cases asked back for a time the request states is reported, and the owner has accepted it before merge.
- Given a planning call with a time equal to the clock and not shown in the request, when the plan is checked, then the counter `robotelos.planner.time_equals_clock` is recorded once. (requires the telemetry seam first)
- Given the planner on the qwen3:8b model, when 10 runs of "Please book a table for four tomorrow." are made at a clock that is not on the hour, then no run books a time that was not said. (live measure, not part of the normal check)

## Related and dependencies

- Issue https://github.com/robotelos/robotelos/issues/36 (OPEN): the time check and its checklist.
- PR https://github.com/robotelos/robotelos/pull/127 (OPEN): the change that added the check.
- Issue https://github.com/robotelos/robotelos/issues/50 (OPEN): goal agent task list.
- Hard dependencies: none. The owner decision above is needed before the build.

Size: M. Risk: more questions for non-English requests, which is the point of the fix, but the count must be seen before merge. No data change.



## #139 cli: the release robotelos links no server code, and dev up runs the released servers as child processes

Labels: cli, e2e
URL: https://github.com/robotelos/robotelos/issues/139

## In plain words

Today `robotelos dev up` used to run the server code inside the command-line program and needed Docker to run Postgres. That made the command-line program large, tied it to the server code, and meant a person could not run the product on one machine with only the downloaded release files.

After this issue, `robotelos dev up` finds the released server programs next to itself or on the PATH, starts each one as a separate process with its own config and log file, and stops them all with `robotelos dev down`. The command-line program contains no server code (except the `test` command's engine link, kept for v0.1.0, see below).

Postgres stays a container, or an existing database can be passed in. We do not ship Postgres.

## Scope (R7a, data plane only)

R7a supervises `robotelos-migrate` (once) and `robotelos-data-plane`. The control plane, Keycloak and the fleet agent belong to R7b (separate issue, `dev fleet add`). Start order for R7a: migrations, then data plane. The original "migrations, control plane, data plane" order moves to R7b.

## Split into pull requests

1. **PR1, done (#143):** `robotelos-migrate` binary.
2. **PR2, done (#185):** the supervisor in `runtime/internal/devstack`: binary lookup and version check, per-process config and log files, pid file with start times, run lock, stop marker, Windows job object, Unix process group, `--database-url`, external-database marker, `dev down` idempotent.
3. **PR3, open (after #247 merges):**
   - `db rotate-epoch` moves into the control-plane binary as a subcommand; the CLI command goes away or only prints how to run it. The `rt-cli` to `fleetsync` exception in `internal/architecture/components.yaml` is removed in the same PR.
   - The architecture test `cli_server_link_test.go` matches `runtime/controlplane` and `runtime/dataplane` only (not the old `runtime/internal/` prefix) and fails on an empty or stale allowlist.
   - The `test` command's link to 11 `runtime/dataplane/*` packages (via `evalkit/e2e`, `e2ecli`, `dataplane/models`) is kept for v0.1.0 as a recorded exception with its reason. Moving the test runner into its own released binary is a later decision and its own issue.
   - Docs: ADR 0033 (`0033-monorepo-application-boundaries.md`), `runtime/app/cli/README.md`, `db/AGENTS.md`, R7 status in `docs/architecture/release-and-publishing-plan.md`, and a check of `scripts/judged-stack.ps1` (it builds the data plane directly and does not call the CLI).

## Acceptance

1. *(done, PR2)* Given fake server binaries that print their config, when `dev up` runs, then they start in order (migrations, data plane) and one config file exists per process.
2. *(done, PR2)* Given a fake binary reporting a different version, when `dev up` runs, then it refuses before starting any process and names both versions.
3. *(done, PR2)* Given a fake child that exits with an error during start, when `dev up` runs, then the other children are stopped and the command exits non-zero.
4. *(done, PR2)* Given a running stack, when `dev down` runs twice, then all children have exited after the first run and the second run succeeds.
5. *(done, PR2)* Windows job-object and Unix process-group paths are tested on their own platforms.
6. *(PR3)* Given the CLI built without tags, when its dependency list is checked (architecture test), then the only server packages it links are the listed `test` command exceptions, and the list fails if an entry goes stale or a new package appears. No `controlplane` package remains.
7. *(PR3)* Given `robotelos-control-plane rotate-epoch --yes` with the owner database URL, when run, then the epoch changes and every fleet revision is bumped, as `db rotate-epoch` did.
8. *(by hand, once)* Given a machine with only the release archives and Docker for Postgres, when a person runs `robotelos dev up`, then the data plane answers on its address and `logs/` holds its startup lines. Recorded in this issue.

## Out of scope

- R7b: control plane, Keycloak, `dev fleet add`, fleet agent per fleet.
- Shipping Postgres or any container image.
- `dev logs`.
- The release pipeline and archive contents (R6).

## Related

- Plan: `docs/architecture/release-and-publishing-plan.md` (R7). Depends on R1 and R3.
- Decision: R7a lands before `v0.1.0`; `v0.1.0-rc.1` ships without it.
- #247 (control plane moves to `runtime/controlplane`) lands before PR3.



## #140 release: robotelos-load ships as its own archive in every release

Labels: enhancement, cli
URL: https://github.com/robotelos/robotelos/issues/140

## In plain words
The load test tool robotelos-load is built and tested, but no release contains it, so nobody can download it. After this change every release holds a robotelos-load archive for Linux, macOS and Windows on Intel and ARM, each with its software bill of materials (SBOM) and its license texts, and checksums.txt covers all of them. The tool is an archive only: there is no container image and the installers do not install it. Run with --version, the program reports its version. Why: the load test is the way to measure the product under load, and today it only exists as source. The idea: add it as a sixth build and a separate archive in the release configuration, extend the smoke test and the release gate to know it, and give the tool a minimal --version.

## Detail
Local commit e23c3ef on branch feat/robotelos-load-archive (not pushed). Changes:
- .goreleaser.yaml: build from ./protocol/cmd/robotelos-load, CGO_ENABLED=0, -trimpath, version ldflags; archive id `load`, name robotelos-load_{{ .Version }}_{{ .Os }}_{{ .Arch }}, zip on windows, LICENSE and third-party/ included.
- scripts/release-smoke.sh and its test: expects 40 assets (see Acceptance).
- scripts/release-gate.sh and its test: protocol/cmd/* is a gate path.
- scripts/release-licenses.sh: adds robotelos-load to the app list (eight apps).
- scripts/release-verify.sh: step 5b unpacks the host archive and runs --version.
- protocol/cmd/robotelos-load/run.go: --version through internal/version.HandleFlag; version_test.go covers it.
- internal/architecture/components.yaml: component load-main with mayImport protocol, and an exception to internal/version.
- docs: ADR 0037 artifact table row; release-and-publishing-plan.md entry R3.10.

Out of scope: an image or Dockerfile for the tool; installers installing it; changes to the load tool's behavior beyond --version; Makefile and scripts/check.ps1 changes; signing changes beyond the existing checksums bundle.

## Acceptance
1. Given the branch is merged, when `sh scripts/release-smoke_test.sh` runs, then the happy path downloads 40 assets (18 archives, 18 SBOMs, checksums.txt, its bundle, two installers) and passes.
2. (negative) Given a fixture draft in which one robotelos-load archive or its SBOM is missing, when the smoke test runs, then it fails and names the missing asset. Verify that the existing fixtures cover this; add the case if not.
3. Given the branch is merged, when `sh scripts/release-gate_test.sh` runs, then a change under protocol/cmd/ requires the release gate.
4. (negative) Given a change under protocol/ outside cmd/, when the gate test runs, then it is not treated as a release gate file. Verify that the existing fixtures cover this; add the case if not.
5. Given the branch is merged, when `go test ./protocol/cmd/robotelos-load/` runs, then TestVersionFlagPrintsTheStamp passes: --version prints a line starting "robotelos-load " with "(commit ", exits 0 and writes nothing to stderr.
6. Given the branch is merged, when `go test ./internal/architecture/` runs, then it passes with the load-main component and its exception.
7. Given a release snapshot on a runner with GoReleaser and syft (after merge), when make release-snapshot runs, then dist/ holds robotelos-load archives for six targets, each with a .sbom.json, and checksums.txt lists every one of them.
8. Given the snapshot from 7, when a reviewer runs sha256sum -c checksums.txt, then it passes for the robotelos-load archives too.

Not verified yet: a real GoReleaser snapshot with this archive (acceptance 7 and 8 are the first check); release-verify.sh step 5b (never run); cosign signing of checksums.txt covering the new archives; go-licenses text for robotelos-load on platforms other than linux amd64.

Dependencies: none open. R3 (release archives) is marked done in the plan. Related, not blocking: #125 (open, labels cli and enhancement) covers load traces, a different outcome.



## #151 Epic: harden RoboCoP realtime delivery, recovery and backpressure (Centrifuge-inspired)

Labels: enhancement, go, data-plane, e2e
URL: https://github.com/robotelos/robotelos/issues/151

## Objective

Harden Robotelos's realtime delivery implementation to production-grade reliability and resource efficiency, using Centrifuge/Centrifugo as an engineering reference, without replacing the RoboCoP protocol or weakening journal-native guarantees.

This epic follows the source-level architecture review and engineering blog in #150. It is an implementation task, not a request to repeat the research or rewrite the platform. Start by validating the concrete findings below against current main. Some are statically derived failure paths, not reproduced bugs yet. Record evidence, fix confirmed defects, and close unconfirmed findings with a reason and a regression test where applicable.

## References and decisions

- [Robotelos review baseline (2026-12-05)](https://github.com/robotelos/robotelos/tree/ee8f22021ef022348aed942a7bc40a23d4e8db90)
- [ADR 0010: delivery layer](https://github.com/robotelos/robotelos/blob/main/docs/adr/0010-delivery-layer-for-the-protocol.md) — accepted: keep RoboCoP and journal-native delivery; reconsider external gateway only on measured need.
- [Realtime delivery design](https://github.com/robotelos/robotelos/blob/main/docs/architecture/realtime-delivery-design.md), [benchmarks](https://github.com/robotelos/robotelos/blob/main/docs/architecture/benchmarks.md), [stress test plan](https://github.com/robotelos/robotelos/blob/main/docs/architecture/stress-test-plan.md), [interaction reliability](https://github.com/robotelos/robotelos/blob/main/docs/architecture/interaction-reliability.md), [fault injection strategy](https://github.com/robotelos/robotelos/blob/main/docs/architecture/fault-injection-strategy.md).
- Upstream implementation references from the previous source review: [Centrifuge hub](https://github.com/centrifugal/centrifuge/blob/8888c6e/hub.go), [node](https://github.com/centrifugal/centrifuge/blob/8888c6e/node.go), [writer](https://github.com/centrifugal/centrifuge/blob/8888c6e/writer.go), [queue](https://github.com/centrifugal/centrifuge/tree/8888c6e/internal/queue), [recovery](https://github.com/centrifugal/centrifuge/tree/8888c6e/internal/recovery), [Centrifugo PostgreSQL stream broker](https://github.com/centrifugal/centrifugo/tree/4b6d86e/internal/pgstreambroker), [PostgreSQL outbox](https://github.com/centrifugal/centrifugo/tree/4b6d86e/internal/pgoutbox), [history and recovery](https://centrifugal.dev/docs/server/history_and_recovery).
- Follow AGENTS.md, applicable nested instructions, the authoritative docs index and existing protocol conformance tests. Cross-check existing open issues and PRs (especially stress/measurement work); reuse them instead of duplicating infrastructure.

## Non-negotiable invariants

- PostgreSQL conversation journal remains authoritative. Keep the existing command/receipt transaction boundary, per-conversation ordering, idempotency, obligation checks and durable turn/execution ownership. Do not equate transport delivery with exactly-once external effects.
- A disconnected client never cancels already admitted durable work. A recovered view must never silently skip committed facts or apply an event twice. Distinguish server-sent position from client-applied checkpoint.
- Preserve RoboCoP wire compatibility, authorization, tenant isolation, capability negotiation and supported transports unless a separately reviewed protocol evolution is required.
- PostgreSQL-only remains the default deployment. No Centrifuge/Centrifugo integration, broker PoC, new Redis/NATS adapter or duplicate authoritative event log is in scope. Use upstream implementations as references only; follow repository license rules if adapting self-contained source.
- Best-effort signals may be dropped by explicit policy; durable events may be discarded from RAM only if replay remains possible. Define retention/resnapshot semantics explicitly.
- No unbounded queues, unlimited retries or recovery loops that can exhaust shared resources. Never log sensitive event payloads, tokens or user data.

## Target architecture — explicit realtime delivery kernel (required)

Robotelos owns its realtime delivery kernel. Centrifuge/Centrifugo are source-level design references, not dependencies or alternative implementations to prototype in this epic. Retain the accepted ADR 0010 and the PostgreSQL-only deployment. The purpose of modularization is to make ownership, failure isolation, lifecycle, resource accounting and independent testing explicit, not to build a second generic messaging platform.

### Logical architecture

```text
Go / TypeScript SDKs and authorized clients
                    |
Transport bindings (WebSocket, HTTP/SSE, gRPC, lane)
                    |
RoboCoP protocol engine / session
  Commands, receipts, capabilities, authorization, obligations
                    |
Realtime delivery kernel
  Connection writer and scheduling / bounded resource budgets
  Subscription lifecycle and generation fencing
  Shared conversation feed / local fan-out
  Catch-up, replay and recovery / cursor continuity
  Prepared encoding / recipient-safe reuse
                    |
    +---------------+-------------------+
    |               |                   |
Durable delivery   Recoverable streams   Ephemeral delivery
Journal reader     Bounded history or   Best-effort signals
and commit hints   current checkpoint   and presence
    |               |                   |
    +---------------+-------------------+
           Native PostgreSQL adapters
           (and in-memory test doubles)

Authoritative conversation journal and command transaction
                    |
Durable agent runtime / turn queue / execution and effects
(independent of all client and delivery lifecycles)
```

The diagram is a target, not a claim that every component is already implemented. The execution layer writes authoritative facts and does not depend on an active connection or on a successful notification. Live audio/media stays outside this kernel. Recoverable partial output is the separate R10 design/slice, not a second business event log.

### Responsibilities and dependency rules

| Boundary | Owns | Must not own |
| --- | --- | --- |
| RoboCoP server / protocol engine | Authentication context, authorization and membership policy, command validation, receipts, obligation semantics, capabilities, wire envelopes and recipient projection | Transport-specific queue mechanics or database notification lifecycle |
| Delivery kernel | Connection writer, subscription generations, shared feed, local fan-out, ordering, recovery orchestration, bounded backpressure, delivery classes and encoding reuse | Command decisions, business state mutation, external effects, provider-specific storage |
| Transport bindings | Network framing, handshake, deadlines, connection lifecycle and binding-specific reply/stream behavior | Conversation or execution semantics |
| Store / PostgreSQL adapters | Authoritative transactions and consistent snapshots; journal reads, commit hints, interest reconciliation, presence and ephemeral bus | Client session ownership or wire protocol decisions |
| Durable execution | Goals/tasks, turn ownership, operation ledger and verified outcomes | Connection-dependent execution or publication success as evidence of a business outcome |

Keep authorization decisions in the domain/protocol layer; the delivery kernel must enforce the resulting recipient scope and revocation/generation fences before new protected writes. Preserve separate connection, subscription, conversation, cursor and execution identities. The wire message types can be reused from the protocol package rather than introducing a duplicate message model. Make backend contracts consumer-defined and small; reuse store.Store, store.Interest, store.EphemeralBus, presence and transport.Conn where appropriate. Separate a read-only journal/replay capability from command mutation so delivery code cannot accidentally perform domain writes. A recoverable stream may have its own stream ID and cursor; never conflate these with the authoritative conversation sequence.

### Proposed Go package layout

```text
protocol/
  server/
    commands.go
    approvals.go
    participants.go
    session.go                  # protocol orchestration / composition
    store/                      # existing domain/store contracts
  delivery/                     # explicit native realtime kernel
    writer/                     # connection writer, budgets, scheduling
    subscription/               # lifecycle, generation, live/pull mode
    feed/                       # shared feed, fan-out, local interest
    recovery/                   # catch-up, replay, cursor coordination
    encoding/                   # immutable recipient-safe prepared frames
  transport/
    websocket/
    httpsse/
    grpcbind/
    lane/
  client/                       # Go SDK

runtime/
  internal/
    conversations/
      postgres/                 # authoritative journal, transactions
    realtime/
      postgres/                 # notification, interest, ephemeral adapters
                                # only extract where ownership is independent
```

This is the intended logical package structure, not an instruction to create empty packages or relocate every file mechanically. Review Go internal visibility, the existing monorepo module and depguard/architecture tests. Use internal subpackages where no external SDK consumer needs the API (e.g. protocol/internal/delivery if appropriate); keep stable public SDK entry points. Related responsibilities may initially share one cohesive delivery package, then split when independent contracts are proven. In particular, keep the PostgreSQL listener shared where required; do not create a second listener or connection pool simply to move files. No circular imports between protocol/server, delivery, transport, store and runtime adapters. If the exact physical layout differs, record the mapping and rationale in the canonical design and enforce equivalent boundaries.

The modular kernel is a required deliverable, not an optional optimization. Establish its ownership and extraction plan in Phase 0, make the smallest safe correctness fixes in Phase 1, and extract the tested implementation incrementally in Phase 2 (R6a). R11/R12 may improve its internals later; they are not prerequisites for modularization.

## Phase 0 — baseline, design and reproduction

- [ ] Inspect current main and active PRs; create a finding matrix with source location, reproduced/not reproduced, severity, impact, fix and test evidence. Check whether any findings have already been addressed.
- [ ] Record existing benchmark and conformance baseline on a comparable environment, including CPU, heap, queue occupancy, database statements/transactions, p50/p95/p99 and correctness counters. Reuse robotelos-load, existing bench targets, fault injection and OpenTelemetry.
- [ ] Write a short implementation plan in the existing realtime delivery design or a linked plan document. Deliver independently reviewable vertical slices, P0 before speculative performance work. Agree on explicit resource limits and latency objectives based on workloads; proposed numbers below are starting points, not established SLOs.

- [ ] Define the target delivery kernel boundaries, package/dependency map and incremental migration plan; identify the existing components that move or stay. Record the design in the canonical realtime delivery document and add or extend architecture dependency checks.

## Phase 1 — P0 correctness, isolation and bounded resources

### R1. PostgreSQL listener reconciliation

Evidence: [listener.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/runtime/internal/conversations/postgres/listener.go), especially listenAll, Add, release, serve.

The reconnect path snapshots desired channel references, releases the mutex, performs LISTEN, then marks connected. An Add/Release in that window may not be reflected in the actual subscriptions. Add can also return while disconnected or after a timeout, despite callers treating its return as readiness. Pending command completion on failed LISTEN needs review.

- [x] Write deterministic interleaving tests for Add and Release during initial connection, reconnect and failed LISTEN/UNLISTEN; test Close, cancellation, duplicate refs and reconnect churn.
- [x] Reconcile desired vs actual channel subscriptions across connection generations. Define readiness precisely: distinguish interest registered locally from active subscription at the database. Do not report successful readiness on a failed or stale generation.
- [x] Preserve the durable polling fallback and re-read on reconnect. Ensure ephemeral presence is not advertised as ready when its listener is not ready, or explicitly document degraded best-effort behavior.
- [x] Prove convergence after recovery, no stale refs or goroutine leaks, no missing durable events and no avoidable permanent loss of interest.

### R2. Membership revocation, session identity and authorization

Evidence: [feed.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/feed.go), [subscription.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/subscription.go), [ephemeral.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/ephemeral.go), [snapread.go](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/server/snapread.go), [SSE transport](https://github.com/robotelos/robotelos/blob/ee8f22021ef022348aed942a7bc40a23d4e8db90/protocol/transport/httpsse/server.go).

Cached membership reflects the feed position, not necessarily the database head. A shared snapshot can predate a concurrent removal; dequeued or in-flight frames can outlive a subscription. SSE's connection ownership check currently appears to compare principal ID only; verify full account/subject binding, token refresh and account collision semantics, without assuming exploitability.

- [ ] Define a precise authorization/revocation linearization point and permissible propagation delay; distinguish already transmitted bytes (cannot be recalled) from new delivery after revocation. Fail closed where authority cannot be established for protected content.
- [ ] Verify and harden membership checks across live delivery, replay, snapshots, ephemeral delivery, rejoin and transport/session reauthentication. Use generation/version fencing or equivalent minimal mechanisms; invalidate queued frames on effective revocation.
- [ ] Add multi-node tests for removal concurrent with publish, blocked writer, shared snapshot, lost notification, store outage and reconnect. Verify other authorized subscribers continue and no newly unauthorized content is delivered beyond the documented boundary.
- [x] Verify same-ID principals in different accounts cannot operate on another account's transport session or receive its state; test cross-tenant access and auth refresh on all applicable bindings. Avoid making a channel name the security boundary.

### R3. Subscription lifecycle and generation fencing

Evidence: session.startSub/unsubscribe and subscription.run/drain/sendBatch. A new subscription cancels an older one, while send uses the session context; assess stale in-flight sends, map cleanup and error handling.

- [ ] Reproduce subscribe/unsubscribe/resubscribe races with a blocked transport. Ensure only the current generation can enqueue new messages, preserve response-before-snapshot/frame ordering per binding, and make unsubscribe/cancellation release resources deterministically.
- [x] Ensure a stopped feed is reacquired or deliberately recovered without permanent per-subscriber polling. Inspect wait-map lifetime (waiterFor/signal), linger timers, context cancellation and cleanup for idle conversation churn.
- [ ] Add race tests for repeated churn, stale generations, feed shutdown, connection drain and concurrent server shutdown. Assert no duplicate/missing applied frames, no orphaned subscriptions and bounded registry sizes.

### R4. HTTP/SSE multi-replica routing

Evidence: httpsse/server.go stores connection IDs in a process-local map; the separate HTTP RPC looks up that map using Robotelos-Connection.

- [x] Inspect actual Helm/Ingress/proxy and UI BFF routing; verify whether stream and RPC are guaranteed to reach the same owner. Do not assume stickiness or introduce it for the durable execution layer.
- [x] Reproduce with two gateways behind a non-sticky load balancer. Choose the simplest correct deployment solution: explicit session-aware routing as an interim solution if needed, or stateless command endpoints where the protocol permits. Keep subscription/control operations routed to the connection owner.
- [ ] Test cross-node commands, reconnect after pod loss/rolling update, expired connection identity, authentication and idempotent retry of a lost receipt. Document routing requirements and limitations.

### R5. Bound producer, connection and recovery resources

Evidence: postgres/bus.go appends to an in-memory outgoing slice; store.go coalesces pending commit heads into a map and builds one SQL statement; subscription.go bounds each live queue; SSE has additional transport buffers.

- [x] Bound producer queue bytes/count and flush batch size, including while SQL stalls. Coalesce only replaceable signals; define drop policy and metrics. Bound or reconcile commit-notification queues without losing eventual journal discovery; avoid exceeding SQL parameter/payload limits.
- [ ] Enforce aggregate per-connection and process/tenant resource budgets including in-flight data, transport buffers and multiple subscriptions. Validate configuration and expose queue occupancy, drops, overflow and blocked-write duration.
- [ ] Bound catch-up concurrency and per-client read amplification. Retain the useful pull fallback for short bursts; throttle or disconnect chronically slow consumers with explicit reason and replay from the applied client cursor.
- [ ] Fault-test slow/non-reading clients and a blocked database, many active publishers, large allowed payloads and repeated overflow. Assert healthy clients remain responsive, heap and goroutine counts plateau within configured bounds, durable facts can be recovered, and no global lock is held across network I/O.

## Phase 2 — P1 delivery kernel and reliability improvements

### R6. Connection writer and fair scheduling

Learn from Centrifuge writer/queue, not its wire model.

- [ ] Implement or evolve a small transport-aware connection writer with a single logical owner for outbound streaming writes, byte-based accounting, write deadlines, cancellation, graceful drain, batching and fairness across subscriptions and delivery classes. Respect SSE's separate RPC response path; do not force unrelated replies into a blocking stream.
- [ ] Define ordering barriers (initialize, subscribe response, snapshot, subsequent frames, unsubscribe/revocation), and how priorities interact with per-conversation ordering. Control traffic must not starve durable data or violate barriers.
- [ ] Keep track of accepted/enqueued vs actually written vs client-applied positions. Do not advance a replay cursor solely because a queue accepted data.
- [ ] Reuse existing transport contracts and benchmarks. Test concurrent replies, durable frames and ephemeral traffic under blocking, write failures, overflow and shutdown for every binding.

### R6a. Extract and implement the modular realtime delivery kernel (required)

Build the target architecture above from the existing implementation and the Phase 1 fixes. Coordinate with R6 (writer), R7 (notifications), R8 (epoch) and R10 (recoverable streams); avoid duplicate implementations.

- [ ] Establish a clear composition root in the RoboCoP server. Extract connection writer/resource accounting, subscription lifecycle, shared feed/fan-out, catch-up/recovery and prepared encoding into explicit cohesive delivery responsibilities. Preserve protocol/domain policy in the server and keep transport bindings replaceable.
- [ ] Expose narrow, testable journal-read, interest/wake-up, ephemeral and presence contracts through existing seams where possible. Keep PostgreSQL journal mutation/receipts/turns in the domain store; isolate delivery-specific PostgreSQL adapter code where beneficial without duplicating listener ownership.
- [ ] Make lifecycle ownership, cancellation, error propagation, delivery-class policies, queue budgets and ordering barriers explicit across the boundaries. A blocked or failed transport must not block durable execution or unrelated connections.
- [ ] Maintain existing public Go SDK entry points and RoboCoP wire behavior. Add compile-time interface assertions, architecture/depguard checks and focused tests per component; run existing cross-transport conformance and real PostgreSQL integration tests after each extraction.
- [ ] Demonstrate the package layout with actual production-path code, not empty interfaces, forwarding wrappers or an unused parallel kernel. Document any justified deviations from the proposed layout. No new external broker integration or PoC.
- [ ] Verify baseline-relative performance and resource bounds after extraction. Do not regress journal reads per live follower, authorization, cursor recovery, throughput or latency without an explicit measured trade-off and review.

### R7. Reliable commit wake-ups and dispatch isolation

Evidence: postgres/store.go uses a 10 ms in-memory post-commit notification batch and a 30 s healthy / 2 s unhealthy fallback poll. A producer can die after commit before sending NOTIFY. Listener callbacks run synchronously; ephemeral delivery may perform a store read and delay commit wake-ups.

- [ ] Reproduce crash between commit and notification flush, notification loss, listener stalls, database/network failover and a healthy but missing interest subscription.
- [ ] Compare transaction-scoped pg_notify, bounded adaptive polling/reconciliation and a durable outbox relay. Use the existing journal if it suffices; do not add another durable log unnecessarily. Choose with measured write cost, cross-node wake-up p99, failure recovery time and database load.
- [ ] Isolate lightweight notification dispatch from expensive ephemeral processing; ensure saturation of the latter cannot prevent durable wake-ups. Define a measurable bound for commit discovery after a missed signal under healthy storage (propose <= 2 s for interactive workloads, validate against scale and revise explicitly).
- [ ] Instrument commit-to-notify, notify-to-read, fallback discovery, listener reconnections and notification drop/retry counts. Prove no committed event is permanently stranded.

### R8. Cursor epoch and restore/failover semantics

Evidence: protocol/wire.go DefaultEpoch = e1; server.cursorAt and checkCursor.

- [ ] Define when the projection identity/epoch must change: destructive rebuild, restored/replaced journal, failover with lost acknowledged writes, segment/retention changes where applicable. Normal gateway restart must not invalidate an unchanged journal.
- [ ] Implement a persisted generation or equivalent restore-aware invalidation mechanism with migration and operational runbook; a generation restored together with old data is insufficient by itself. Document actual PostgreSQL replication/RPO assumptions, and do not claim recovery of lost database commits.
- [ ] Test valid resume, wrong generation, cursor ahead, stale cursor whose sequence is within a divergent history, retention/segment boundaries, and fresh snapshot plus subsequent replay. Ensure both Go and TypeScript clients handle invalidation.

### R9. Client SDK reliability and resnapshot

Evidence: protocol/client/follow.go, reliable.go, conversation.go; ui/lib/mcop/client.ts and view.ts.

- [ ] Compare Go and TypeScript behavior: jittered capped reconnect backoff, single-flight resubscribe, cancellation and permanent auth failure, bounded pre-snapshot buffers, persisted checkpoints where needed and applied-state ordering.
- [ ] Ensure resnapshot invalidates stale state atomically, concurrent reconnects cannot overwrite a newer generation, gaps are explicit, and retries of the same intent reuse command ID and payload. Separate retryable infrastructure failure from business rejection. Preserve pending UI/command echo semantics.
- [ ] Add a shared conformance scenario matrix, including page reload, device handoff, concurrent clients, dropped receipt and lost subscription. Avoid duplicating runtime logic in the UI.

### R10. Recoverable partial output — design and minimal vertical slice

The current RoboCoP ephemeral.go implements best-effort progress frames, not a general recoverable token-stream protocol. Inventory other existing streaming paths before changing anything.

- [ ] Design a separate delivery class for partial AI output which must survive reconnect/handoff. Compare bounded stream history with replaceable current-state checkpoints. Decide explicitly whether loss of intermediate deltas is acceptable when current text/state can be reconstructed.
- [ ] Keep committed message/outcome, approval and durable UI state authoritative in the journal. Keep transient typing/progress and real-time audio separate; do not persist every token or media packet as a business event.
- [ ] Define stream identity, sequence/generation, retention, recovery/reset, finalization and association to run/message; handle late deltas after finalization. Extend protocol/capability negotiation only through a reviewed design, maintaining old clients.
- [ ] Build one small deterministic slice: browser/SDK receives partial text, a second device joins or reconnects during generation, both reconstruct the current text and converge to one final durable message. Test missed/duplicate/out-of-order chunks, expiry, process restart, and authorization. If a separate protocol decision is required, submit design and split implementation into a linked issue rather than silently changing the contract.

## Phase 3 — P2 performance optimizations, driven by evidence

### R11. Prepared encoding and efficient resume

- [ ] Profile JSON marshaling, allocations, copies, and the per-recipient delivery path in subscription.sendBatch. Reuse immutable prepared bytes/frames for genuinely compatible recipients, including sender-only unsigned.command_id, capabilities/text rendering, authorization and batch cursor/up-to-date markers. Never share recipient-private metadata.
- [ ] Measure a small recent-event ring or lighter authorized resume read instead of full snapshot reads on valid resume (snapread.go). Keep snapshot and cursor consistency, and do not introduce a second authority.
- [ ] Add equivalence tests across recipient groups, gap/overflow boundaries and capability changes; benchmark allocations, CPU and p99. Keep only changes with demonstrated value.

### R12. Local registry sharding and encoding/transport options

- [ ] Profile feedMu, per-feed mutex, listeners.mu, principalLimits.mu, snapFlight.mu and Store.mu under churn/hot channels. Introduce striped locks or fan-out improvements only where mutex/block profiles justify them; maintain lock order.
- [ ] Evaluate binary encoding/Protobuf or compression only if CPU/bandwidth evidence justifies an optional negotiated encoding. Do not silently replace JSON or break existing SDKs. Consider WebTransport only for a concrete requirement.

## Evidence and acceptance gates

Use existing load tools and tests, extend rather than create a parallel measurement platform. Workloads must distinguish one conversation with many followers from many distinct conversations with one follower each, and measure commit-to-delivery separately from socket fan-out.

| Scenario | Minimum evidence |
| --- | --- |
| Hot conversation | 1/10/100/1,000 followers; steady and burst; compare reads per event, encoding, CPU, p99 |
| Cold conversations | 1,000/10,000 independent followed conversations where environment permits; idle for multiple fallback intervals; memory, poll cost, churn |
| Multi-node | >= 2 gateways, independent worker where applicable, mixed subscriptions, rolling restart and dropped listener |
| Reconnect storm | Concurrent reconnect with recent and expired cursors; jitter, snapshot/read amplification, convergence |
| Slow consumer mix | Fast clients plus blocked/slow readers; bounded queues, recovery throttling, no starvation or loss of retained facts |
| Ephemeral flood | Sustained and burst progress/partial output, DB stall, loss policy, durable notification latency |
| Faults and security | Commit-before-notify crash, listener reconnect race, auth revocation, tenant isolation, stale generation, duplicate commands and conflicting approvals |
| Soak | Sustained run long enough to reveal goroutine/heap/registry leaks; record exact duration and limitations |

- [ ] Retain existing measured regression gate for normal shared-feed store reads (currently 1.5 views/event in the memstore benchmark; verify current threshold) and avoid reverting to per-follower DB reads. Preserve committed-event order and zero unexplained gaps or duplicate applications. All authorized views converge after recovery within documented retention.
- [ ] Report reproducible environment, exact commands, repeated runs and p50/p95/p99 (not just averages), allocations, heap, CPU, DB statements/transactions, lock contention, queue/backpressure metrics, fault outcomes and load-generator validity. Establish baseline-relative budgets before tuning; report inconclusive or regressed results, do not cherry-pick.
- [ ] Run focused unit, race, conformance, integration and fault tests; add deterministic tests before each confirmed fix. Use real PostgreSQL and actual supported transports for relevant cases, with deterministic model/provider stubs for agent behavior. Exercise failure oracles, not only code coverage.
- [ ] Run relevant repository gates (make check / make test-integration and existing race/load targets as applicable), preserve coverage floors, record exact commands/results and blockers. Do not report unrun checks as passed.
- [ ] Update canonical architecture docs, protocol spec/SDK docs, benchmarks and operational runbooks to match implemented behavior. Include the implemented delivery kernel component diagram, package/dependency map and lifecycle ownership. Keep accepted ADR 0010; reconsidering external broker adoption is outside this epic.
- [ ] Separate read-only reviewer pass per slice: correctness/security, concurrency, resource bounds, compatibility and evidence. Resolve or document every actionable finding. Final epic report maps R1–R12 including R6a to PRs, tests, measurements, decisions and remaining work.

## RoboCoP naming migration (required)

RoboCoP is the official name of the Robotelos Conversation Protocol. Use `RoboCoP` in product prose and exported identifiers, `robocop` in name-bearing lowercase identifiers and paths, and `ROBOCOP_` for name-bearing environment variables.

- [x] Migrate name-bearing code, SDKs, routes and configuration, examples, diagrams, observability labels where applicable, documentation, and public website content. State upgrade implications for changed public names. Preserve journal authority, wire semantics and public Go SDK entry points.
- [ ] Include the naming migration in the final consistency review. Search tracked paths and content case-insensitively for the previous name and variants. Record each justified historical or migration reference and the verification results.

## Delivery approach

Start with Phase 0 and R1–R5; implement small PRs referencing this issue, rather than a single large refactor. R6/R6a and R7–R9 follow with the required modular delivery kernel and measurable production-readiness improvements. R10 is a bounded feature slice subject to protocol review. R11–R12 are conditional on evidence and may be explicitly deferred with rationale. R6a must not be deferred as a speculative optimization: actual modularization is required, while purely mechanical package moves and a new generic framework are not. Centrifuge/Centrifugo integration and broker PoCs are explicitly out of scope.

The goal is to preserve Robotelos's distinguishing domain semantics while matching the relevant engineering discipline of a mature realtime kernel.





## #165 ui: add an Execution Explorer backed by authoritative execution state

Labels: enhancement, data-plane, ui
URL: https://github.com/robotelos/robotelos/issues/165

## Objective (P1)
Inventory existing execution, goal, task, work/evidence APIs and UI. Design a unified, deep-linkable execution detail with overview, plan, timeline, model calls, inputs/approvals and artifacts tabs. Reuse existing resources and SDK; implement a thin read projection only for missing query needs. Expose from playground, conversation and management console; add pagination and explicit loading/empty/error states.

## Acceptance criteria
- [ ] Authorized user can find an execution and open the same canonical detail from all entry points.
- [ ] Status and progress are derived from persisted state; reload/reconnect does not reset them.
- [ ] Account isolation is enforced on list and detail queries; missing/unauthorized IDs are handled consistently.
- [ ] A deterministic dinner scenario demonstrates execution, pending input, completion and failure in Playwright.
- [ ] Document query contracts, ownership and UI navigation.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/app/(main)/function/tasks/detail/page.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/app/(main)/function/tasks/detail/page.tsx)


## #166 ui: visualize goal plans and behavior-tree execution with React Flow

Labels: enhancement, ui, area:planner, area:behavior-tree
URL: https://github.com/robotelos/robotelos/issues/166

## Objective (P1)
Evaluate @xyflow/react from its original upstream. Build an independently implemented read-only graph for goals, hierarchical tasks and behavior-tree nodes using stable IDs, typed edges, status, selection/details and collapse/expand; keep plan structure distinct from runtime transitions. Integrate with Execution Explorer. Start with one graph library; evaluate AntV G6 only if semantic graph requirements justify it.

## Acceptance criteria
- [ ] Deterministic goal/task/BT fixtures render correct hierarchy, node types, status and selected details.
- [ ] Live committed changes update graph without replacing stable node identities or losing selection.
- [ ] Large graph fixture has measured rendering cost and usable layout; keyboard-accessible textual alternative exists.
- [ ] No client-side mutation of the plan or orchestration; tests cover unknown node type and incomplete data.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/components/exploration-graph.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/components/exploration-graph.tsx)
- [web/package.json](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/package.json)


## #167 ui: build a reusable agent activity transcript and execution timeline

Labels: enhancement, data-plane, ui
URL: https://github.com/robotelos/robotelos/issues/167

## Objective (P1)
Derive a typed activity presentation model from existing RoboCoP events and execution read models. Group operations and tool calls/results, show delegation, failures, attachments and pending approvals with expandable/lazy authorized details. Reuse across playground, conversation and Execution Explorer; separate end-user progress summaries from operator diagnostics.

## Acceptance criteria
- [ ] History/live overlap, duplicate events, ordering and reconnect are covered by deterministic tests.
- [ ] Pending inputs and approvals resolve consistently across multiple clients; mutations use existing commands.
- [ ] Sensitive model reasoning, credentials and unauthorized details are never exposed.
- [ ] Long transcripts remain usable; lazy loading, stable scrolling and accessibility are tested.
- [ ] Update event-to-presentation mapping documentation.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/components/transcript.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/components/transcript.tsx)
- [web/src/lib/activity-merge.ts](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/lib/activity-merge.ts)


## #168 model: record logical LLM invocations and physical attempts for authorized diagnostics

Labels: enhancement, data-plane, area:eval
URL: https://github.com/robotelos/robotelos/issues/168

## Objective (P1)
Audit existing Genkit, OpenTelemetry, execution ledger and eval cassette mechanisms; fill gaps with provider-independent instrumentation at the model invocation boundary. Distinguish logical calls from physical attempts; correlate execution, operation, provider/profile and trace IDs. Record latency, TTFT where applicable, usage, outcomes and retries. Build paginated LLM inspector in Execution Explorer. Separate telemetry, usage accounting and opt-in diagnostic payload storage; reuse existing replay fixtures.

## Acceptance criteria
- [ ] Streaming/non-streaming, failure, cancellation and retry paths yield correlated records without double-counting usage.
- [ ] Diagnostic payload capture is off by default, redacted, bounded, access-controlled and retained separately with deletion policy; never expose hidden reasoning.
- [ ] Tenant-isolation tests and sanitized deterministic replay fixture demonstrate debugging without real provider credentials.
- [ ] Instrumentation adds measured bounded overhead and failures do not break model invocation.
- [ ] Architecture docs describe schema, retention and access boundaries.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [llmrec/llmrec.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/llmrec/llmrec.go)
- [llmrec/capture.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/llmrec/capture.go)
- [web/src/app/(main)/function/llm-records/page.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/app/(main)/function/llm-records/page.tsx)


## #169 model: harden provider resilience, health reporting and policy-based fallback

Labels: enhancement, data-plane, area:engine
URL: https://github.com/robotelos/robotelos/issues/169

## Objective (P2)
Inventory existing provider retry/timeout/fallback and Genkit behavior first. Evaluate independently licensed Go resilience libraries (failsafe-go, sony/gobreaker) against existing abstractions. Implement only proven gaps: classified errors, bounded retry/time budgets, concurrency limits, circuit breaker cooldown and half-open behavior, scoped provider/credential health, policy-based fallback and authorized health reporting. Define local versus distributed state explicitly.

## Acceptance criteria
- [ ] Deterministic fake-provider tests cover transient errors, hard credential errors, quota limits, cancellation, half-open recovery and timeout budgets.
- [ ] Tenant or credential failure cannot incorrectly open another tenant's breaker.
- [ ] No transparent restart after committed partial stream output or side effects; policy and tests define safe behavior.
- [ ] Health reporting and diagnostics integrate with model invocation records; no secrets are exposed.
- [ ] ADR/design note explains library decision, state scope and retry ownership; avoid layered retry amplification.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [llmpool/health.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/llmpool/health.go)
- [llmpool/pool.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/llmpool/pool.go)


## #170 ui: ship a contract-compatible standalone interactive demo

Labels: enhancement, ui, e2e
URL: https://github.com/robotelos/robotelos/issues/170

## Objective (P1)
Introduce an explicit demo build/runtime mode using existing generated TypeScript Control API SDK and RoboCoP schema-compatible mock transport. Provide deterministic synthetic data for agent deployments, fleet status, dinner reservation with required input, approval, execution graph, timeline and artifacts. Evaluate public deployment linked from Hugo website; no live writes or LLM credentials. Mock transport must not become a second independently maintained API model.

## Acceptance criteria
- [ ] Demo works without Go backend, database or credentials; no requests to real production endpoints.
- [ ] Contract fixtures validate against existing schemas and exercise success, failure and reconnect.
- [ ] Production build cannot accidentally route to mock services or enable demo auth bypass.
- [ ] CI verifies demo build and Playwright journeys; document local use and public hosting configuration.
- [ ] Voice or multi-device simulation, if included, is clearly identified as simulated.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/lib/mock/enabled.ts](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/lib/mock/enabled.ts)
- [web/src/lib/mock/handler.ts](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/lib/mock/handler.ts)
- [web/src/lib/api.ts](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/lib/api.ts)


## #171 ui: expose execution artifacts and evidence in a secure workspace browser

Labels: enhancement, data-plane, ui
URL: https://github.com/robotelos/robotelos/issues/171

## Objective (P2)
Review docs/architecture/work-and-evidence-development-plan.md and existing work/evidence implementation before adding abstractions. Expose first-class artifacts with stable IDs, producing execution, media type, metadata, versions where supported, retention and permissions. Add list/detail, safe preview/download and links to producing operations and conversations. Avoid arbitrary filesystem access or new storage mechanisms unless a gap is proven.

## Acceptance criteria
- [ ] Artifacts produced by a deterministic run appear in Execution Explorer and workspace browser after reload.
- [ ] Access checks apply to metadata, preview and download across tenants; unsafe paths and media are rejected or isolated.
- [ ] Large files stream with bounded memory and clear error handling; lifecycle and retention behavior documented.
- [ ] Tests cover missing/deleted artifacts, denied access, untrusted HTML and appropriate content disposition.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/app/(main)/function/workspace/page.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/app/(main)/function/workspace/page.tsx)
- [server/workspace.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/server/workspace.go)


## #172 ui: add operational dashboards using existing telemetry and execution projections

Labels: enhancement, control-plane, ui
URL: https://github.com/robotelos/robotelos/issues/172

## Objective (P2)
Evaluate Recharts from original upstream for account-scoped product analytics: execution outcomes and duration, model latency/usage, retries, pending inputs and deployment/fleet health. Inventory existing OpenTelemetry and read models; use authorized bounded aggregations with documented windows and freshness. Keep Grafana/OTel for infrastructure observability; avoid browser querying internal telemetry backends directly.

## Acceptance criteria
- [ ] Dashboard distinguishes no data, stale data and zero values; units, time ranges and definitions are explicit.
- [ ] All aggregations respect account scope and avoid unbounded queries or cardinality growth.
- [ ] Fixture tests validate counts and distributions; charts have accessible text/table equivalents.
- [ ] Usage/cost is labeled estimated when appropriate; no invented metrics or sensitive payloads.
- [ ] Document data sources and performance budget.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/src/app/(main)/dashboard/page.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/app/(main)/dashboard/page.tsx)
- [web/package.json](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/package.json)


## #173 ui: compose a resizable conversation and execution workspace

Labels: accessibility, enhancement, ui
URL: https://github.com/robotelos/robotelos/issues/173

## Objective (P2)
Evaluate react-resizable-panels from upstream. Compose existing conversation/playground with goal/task graph, activity timeline and artifact/approval panels; reuse Execution Explorer components rather than creating duplicate data paths. Persist only client-local layout preference, not shared execution state. Provide a responsive mobile alternative and keyboard-accessible sizing.

## Acceptance criteria
- [ ] Users can inspect execution details without leaving the conversation; pending input remains actionable.
- [ ] Panel preferences survive reload without changing authoritative conversation state or affecting another client unexpectedly.
- [ ] Keyboard resizing, focus management and responsive layouts are verified; panels can be collapsed/restored.
- [ ] Existing conversation streaming and reconnect tests pass; no duplicate subscriptions or mutation paths.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/package.json](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/package.json)
- [web/src/components/ui/resizable.tsx](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/src/components/ui/resizable.tsx)


## #174 architecture: evaluate Node-free web console distribution and embedded Go assets

Labels: documentation, enhancement, ui, docker
URL: https://github.com/robotelos/robotelos/issues/174

## Objective (P3)
Create an ADR and bounded proof of concept comparing current Next.js server, static export and React SPA (Vite/TanStack Router) served by Go with optional embed.FS. Inventory current server actions/components, dynamic routes, proxy/auth/CSRF, SDK usage and streaming. Measure artifact size, startup, memory, development and release effort. Respect existing ADR 0011 and issues #139/#140: do not link server code into released CLI or collapse control/data planes. Keep Hugo and Wails independent. No wholesale migration or shipping changes before ADR review.

## Acceptance criteria
- [ ] ADR lists concrete incompatible routes/features and migration cost, security and operations trade-offs.
- [ ] PoC demonstrates deep links, auth/cookies/origin checks, API routing, SSE/reconnect and cache headers with Go-served assets.
- [ ] Compare embedded versus independently deployed UI; document appropriate binary/image ownership and build-tag strategy.
- [ ] Decision includes rollback, testing and distribution approach; implementation only in separate approved follow-up.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [web/next.config.mjs](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/next.config.mjs)
- [server/webui_embed.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/server/webui_embed.go)
- [build.sh](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/build.sh)


## #175 go: audit PostgreSQL locking, migration coordination and graceful shutdown

Labels: enhancement, go, control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/175

## Objective (P3)
Audit existing Robotelos migration job, pgx pools, advisory locks, transaction ownership and process lifecycle. Check session locks pin a connection, transaction locks use correct scope, waits/unlocks have deadlines, retries are classified/bounded, and migration coordination cannot block unrelated runtime work. Review shutdown for control/data plane, fleet agent, operator and workers: readiness, stop admission/claims, drain streams, release or fence leases, flush telemetry. Keep dedicated migration job; avoid replacing existing correct patterns.

## Acceptance criteria
- [ ] Document file/line evidence and classify each finding as already correct, actionable bug or deferred risk.
- [ ] Regression tests reproduce any confirmed locking/deadlock/cancellation or shutdown defect using PostgreSQL integration tests where needed.
- [ ] Verify graceful termination respects Kubernetes grace period and leaves no orphaned ownership or goroutines.
- [ ] Do not duplicate realtime work in #151 or CLI release architecture in #139; link follow-up findings.
- [ ] Update architecture/runbook documentation with verified behavior.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [db/db.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/db/db.go)
- [cmd/artex/main.go](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/cmd/artex/main.go)


## #176 ci: evaluate frontend compiler and tooling, and strengthen isolated test fixtures

Labels: enhancement, ui, e2e
URL: https://github.com/robotelos/robotelos/issues/176

## Objective (P3)
Assess Biome and React Compiler against current TypeScript/Next.js setup, lint conventions and CI. Measure build/runtime behavior on representative screens and inspect existing Testcontainers isolation before changing DB CI. Evaluate reusable sanitized LLM fixtures and protocol event replay for UI tests; coordinate with model recorder and demo issues. Prefer smallest change with measured benefit; do not introduce blanket churn.

## Acceptance criteria
- [ ] Document baseline and measured results, compatibility and maintenance implications; adoption is conditional on evidence.
- [ ] If adopted, CI runs formatter/lint checks and representative unit/E2E tests; existing tests remain green.
- [ ] Identify actual DB test interference (if any) and isolate affected tests without weakening coverage.
- [ ] No mass formatting or dependency migration unrelated to validated findings; update contributor docs.

## Engineering guardrails
- Inspect current main first and reuse existing APIs, SDKs, read models and abstractions. Do not duplicate implemented capabilities; document evidence and narrow scope if already covered.
- Preserve control/data-plane boundaries, RoboCoP, authoritative durable state, tenant isolation and independent execution. Do not copy AGPL ARTEX application source; independently implement patterns and verify third-party licenses.
- Use TDD with deterministic fixtures, integration tests where appropriate and update relevant architecture/user documentation. No speculative framework additions.

## Research provenance
ARTEX source snapshot `06b36d7219244c5e2b6467394f60eca160c785cf`; recommendations are based on static source inspection, not benchmarks. 
- [.github/workflows/ci.yml](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/.github/workflows/ci.yml)
- [web/package.json](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/package.json)
- [web/next.config.mjs](https://github.com/jiwoochris/artex-global/blob/06b36d7219244c5e2b6467394f60eca160c785cf/web/next.config.mjs)


## #181 secrets: a fleet's own intake stores a credential once for a valid grant and refuses every replay

Labels: enhancement, control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/181

## In plain words

A person who has a valid grant from the control plane can send a credential value to the fleet's own intake. The fleet checks the grant, stores the value encrypted, and answers only whether it now holds a credential and which version it is. A used grant cannot be used again.

Today a credential can only go to a sealed file in the control plane, which is meant for development. The design moves values out of the control plane, so it never sees one.

The idea: the fleet checks the grant's signature against the control plane's published keys and writes the value through the encrypted store that PR #123 adds. The insert under the granted version id is the spend: a second submission of the same grant fails. If the write fails, the person asks for a new grant. The old one is not retried.

We will notice it works when a valid grant stores a value the store can open, and every refused case below is refused.

## Detail

**Sequence.** Part 2 of #124. Part 1 (the signed single-use grant) is merged (PR #138). The encrypted store is PR #123. Tracking issue is #99. Design: `docs/architecture/design-secrets.md` (section 4 "Write", slice 1b, section 7).

**Decisions already taken by the owner (not options):**
1. Values go straight from the person to the fleet's intake in the engine trust zone. The intake authenticates the request by the signed grant (`docs/adr/0016-openbao-as-portable-secrets-backend.md` decision 13).
2. The control plane never sees or relays a value. The gateway and the Fleet Agent are not on the path. The sealed relay under "Not chosen" stays unchosen; it returns only if the intake is unreachable (ADR 0016, open question 6).
3. A new data-plane role `intake`, not a new cmd. Today `runtime/internal/dataplane/roles.go:13-19` lists only gateway, engine and dispatch, and the known list at line 25 must gain the new role.
4. The intake writes with `fleetsecrets.Store.Put` (`runtime/internal/fleetsecrets/store.go:82`, on PR #123) under the NOLOGIN role `robotelos_secret_intake`, which has INSERT only (`db/data/migrations/20261204100000_fleet_secret_versions.sql`).
5. Single use is the insert under the granted version id. A second submission fails with `ErrVersionExists` (`store.go:69-78` maps the unique violation). The first valid submitter wins. No separate spent-grant table.
6. A grant lives at most 10 minutes (`runtime/internal/intakegrant/intakegrant.go`, `MaxLifetime`). TLS only.
7. A failed write is not retried with the same grant. The person asks for a new grant and gets a new version id.
8. The intake verifies the grant itself with the control plane's keys, using `intakegrant.Verifier.Verify` and `intakegrant.Fetcher` (on main since PR #138; the URL must be absolute http or https, cache 5 minutes). It checks expiry and the audience `robotelos-intake:<fleet>`. It imports nothing from the control database; an architecture test in the style of `internal/architecture/fleetsecrets_test.go` enforces it.
9. No value in errors, logs, traces, audit records or conversation.

**Verified at the time of writing:**
- No intake route exists. `runtime/internal/dataplane/engine_listeners.go` serves `/healthz` and `/readyz` only.
- The data namespace takes no inbound traffic. `deploy/helm/robotelos-data/templates/networkpolicy.yaml` admits only pods of the same namespace. An intake needs inbound reach, so this is an open item.
- The control plane mounts `/.well-known/jwks.json` (`runtime/internal/controlplane/server/accounts.go:168`). Its NetworkPolicy allows port 8090 from the gateway namespace only.
- `intakegrant` does not import the control plane; the `.golangci.yml` data-plane rule denies only `runtime/internal/controlplane/`, so the intake may import `intakegrant`.
- Not checked: whether pgx with a login role that is a member of `robotelos_secret_intake` works in practice; reachability of the JWKS URL from the engine namespace.

**In scope (this slice):**
1. The `intake` role in `roles.go`, serving an intake handler on its own listener.
2. The handler verifies the grant, calls `Store.Put`, and answers `has_credential` and the version id only.
3. Startup refuses to run without the JWKS URL, fleet id and environment, and names the missing setting.

**Out of scope:**
- Exposure: Ingress or Service, TLS certificates, NetworkPolicy, JWKS network path, CORS for the UI origin (a separate issue, after the owner questions below).
- Reporting `has_credential` on the observation stream (separate follow-up).
- CLI, MCP one-time link and UI form (parity, design section 5).
- Engine resolver, revoke, delete, rotation, edge sites.
- Any change to the control-plane intake or its file store.

**Open questions for the owner:**
1. How does a person reach a fleet's intake (Ingress, Service, TLS, NetworkPolicy)?
2. CORS for the UI origin.
3. Which JWKS URL does a data plane use, and which NetworkPolicy path opens it from the data namespace to the control plane?
4. How does the fleet learn its environment and fleet id (Helm value or pool config)?
5. Which Helm values and secret does the intake's database login use?
6. Confirm pgx (`fleetsecrets` already uses `pgxpool`).
7. The response is lost after a successful insert: is the person told the version exists, or shown UNKNOWN? The design does not decide this.
8. How do the CLI (`put secret`, value from stdin), the UI form and the MCP one-time link reach the intake (design section 5)?

**Dependencies:** PR #123 is open and not merged (it can be built on its branch, but not merged before it). PR #138 is merged. #99 open. Blocks slice 2 (the engine resolver, not filed), which also needs the egress decision in design section 6 item 2.

**Size:** medium-large. If the builder finds it larger, split: 2a (this issue: role, handler, verification, Put, testable with local PostgreSQL and test-signed grants); 2b (exposure: Helm Service, Ingress, TLS, NetworkPolicy, JWKS path, CORS, after questions 1 to 5); 2c (the observation report).

**Risks:** security (a forged or replayed grant writes into another account; a value in a log leaks it).

## Acceptance

- Given the test signer and a grant for account A, environment E, secret S and version V, when the value is submitted to the intake, then the response reports `has_credential` true and version V, and the store opens the value for A, E, S and V.
- Given a grant that was used once, when the same grant is submitted again (negative), then it is refused and the row for V is unchanged.
- Given two concurrent submissions of one grant (negative), then exactly one stores and the other is refused.
- Given a grant for account A, when it is submitted for account B (negative), then it is refused and no row is written for B.
- Given a grant for environment E, when it is submitted for F (negative), then it is refused.
- Given a grant for secret S, when it is submitted for S2 (negative), then it is refused.
- Given a grant whose signature does not verify against the published keys or whose claims were changed (negative), then it is refused.
- Given a grant that is expired, or whose lifetime is longer than 10 minutes (negative), then it is refused.
- Given a grant whose audience names another fleet (negative), then it is refused.
- Given a store write that fails (test double) (negative), then the response is a refusal, and a new grant names a new version id.
- Given the test value, when the audit records, logs, traces and responses of the test run are searched, then the value appears nowhere.
- Given `go test ./internal/architecture/...`, then the intake and the verifier import no control-plane package and no package that opens the control database.
- Given the intake started without the JWKS URL, fleet id or environment (negative), then it refuses to start and names the missing setting.
- Given `make check`, then the coverage floors in `.testcoverage.yml` are met and none is lowered.

🤖 Generated with [Claude Code](https://claude.com/claude-code)




## #193 secrets: a revoked fleet secret version stops resolving and its state is visible

Labels: enhancement, control-plane, data-plane, cli
URL: https://github.com/robotelos/robotelos/issues/193


## In plain words

Today a credential stored in a fleet can be replaced, but no one can take an old value out of use. When a key leaks or a customer rotates it, the old value stays usable in the fleet, and nothing shows its state.

After this slice, a person in the account can revoke one version of a fleet secret. From then on the fleet refuses that version, reports it as revoked to the control plane, and the person can see the state. Revoking is an emergency stop, not a delete: the stored value stays in place, and deleting it is a later slice.

We would notice it works when a revoked version shows as revoked in the CLI and in the control plane, and when the fleet no longer returns a value for it. The part where a running agent stops using the value needs the engine slice (open question 4), so until then this is checked at the store level.

## Detail

**Checked on 2026-12-06 (GitHub robotelos/robotelos and the repository):**
- `origin/main` has no `runtime/internal/fleetsecrets` package and no `fleet_secret_versions` migration. Both exist only on branch `feat/99-fleet-secrets-store` (PR #123, draft, open, base main).
- On that branch the table has `state` with `ACTIVE` or `REVOKED` (`db/data/migrations/20261204100000_fleet_secret_versions.sql`, line 66). `Has` counts only `ACTIVE` rows (`store.go:104`). Opening a non-active version returns `ErrRevoked` (`store.go:137-138`). Revoke is only done in integration tests, with a direct SQL update (`store_integration_test.go:212-220`).
- That migration grants no UPDATE to the intake role or the engine role; its header says the revoke comes with its own grant in a later slice.
- Intake: PR #183 (draft, open, base `feat/99-fleet-secrets-store`, head `feat/181-fleet-intake`) adds the role, the handler and single use. Issue #181 is open.
- Grant: PR #138 (part 1 of #124) is merged, 2026-12-06 13:47 UTC. The design doc still calls it open; that doc line is stale.
- `main` has no revoke route, no CLI command, no MCP tool and no UI for a fleet secret, and no `SecretUnresolved` or revoke reporting in `runtime/internal/dataplane`.
- No issue for "revoke" of a fleet secret exists (search "revoke secret", "secret revoke fleet": only #181 came back).
- Not checked: the observation stream contract (ADR 0015, decision 6); the wording of the CLI and MCP parity rows beyond `docs/architecture/design-secrets.md` section 5.

**Decided in the design (`docs/architecture/design-secrets.md`, TARGET, sections 3 to 5 and 6 slice 3):**
- Revocation is an explicit state on a version, reported on the observation stream as `SecretUnresolved` or `Revoked`, per release and environment.
- A cached plaintext or unwrapped key is dropped on revoke (section 4, Use).
- Authority is checked in the control plane, where the session lives; the fleet checks only what it is given.
- Parity row "Revoke a version": CLI `revoke secret`, MCP `revoke_secret`, UI button with confirmation, API `POST …:revoke`. Status: CLI `get secret`, MCP `get_secret`, UI secret page, API `GET`.
- The propagation limit is measured by a test and published.
- No value appears in a response, an error, a log or an audit record.

**In scope:**
- Fleet: a revoke that sets one version to `REVOKED` in one account and one environment. The store refuses to open it and does not count it as present. The stored row is kept.
- Control plane: a route to request a revoke, with authority checked and an audit record of who asked.
- Observation: the fleet reports the revoked state; the control plane shows it per environment.
- CLI: `revoke secret` and `get secret` (state and version id, never a value).
- A measured propagation time, written into the design doc.
- Migration: one grant for the revoke writer only, nothing else.

**Out of scope:**
- The engine resolver and the DEK cache (slice 2). This slice does not change the engine.
- MCP `revoke_secret` and the UI button. The parity rule says CLI, MCP and UI work the same. Before this issue closes, the MCP and UI rows must be filed as a follow-up issue, named in this issue, or included here by decision (open question 5).
- Delete, shred, rewrap, and retention of a version pinned by a rollout (slices 3b and 4).
- Stopping a call that already holds a plaintext. A call in flight finishes with the value it has; its effect outcome stays as the existing rules say (`UNKNOWN` when ambiguous).

**Open questions (not ready until answered):**
1. How does a revoke reach a fleet? The design has no flow for it (section 4 covers write, use and delete only). Options: a signed single-use grant like the write path, or a control-plane change that the fleet pulls. Answer: the design owner.
2. Which database role may change `state`, and only that column? Answer: the design owner with a security review.
3. Is revoking an already revoked version a success with no change? Proposed: yes. Answer: the design owner.
4. The design says slice 3 needs slice 2 (engine resolver). Slice 2 has no issue, and its first decision (an egress component or a change to the gateway trust zone) is open. Answer: the design owner.
5. Are MCP and UI in this issue or in a follow-up? Answer: the design owner.

**Size:** medium if question 1 uses the existing grant pattern. If it needs a new grant type, or if MCP and UI are added, split it: 3a fleet state and observation, 3b the person's route, CLI, MCP and UI.

**Risks:**
- Security: revoke is the emergency stop. Until the revoke reaches a fleet, the version stays usable there. An offline site keeps its cache up to its expiry (design decision 5: 1 hour by default, 24 hours at most), so the propagation limit must be stated, not assumed.
- Data: no row is deleted in this slice.
- Tenancy: the revoke writer gets rows only for the account on its transaction.

## Acceptance

Each path is run with `make test-integration` against PostgreSQL, unless the line says otherwise. The pgTAP tests run under `db/AGENTS.md` (not checked).

1. Given an active version V1 of secret S in account A, environment dev, When a person of account A revokes V1 from the CLI, Then `get secret` shows V1 as revoked and the fleet reports the state to the control plane.
2. Given V1 is revoked and is the only version of S, When the store is asked whether S is present, Then it answers false.
3. Given V1 is revoked and V2 of S is active, When the store opens S, Then V2 is returned and V1 is not, and no revoked value is returned.
4. *(negative)* Given V1 is revoked, When V1 is requested by its id, Then the store returns the revoked error with no value, and the error text holds no value.
5. *(negative)* Given account B holds version V9 of a secret, When account A asks to revoke V9, Then the request is refused as not found and V9 is unchanged (row-level security test).
6. *(negative)* Given S is revoked in dev, When prod of S is opened, Then it is still active (environments are separate).
7. *(negative)* Given a person without the revoke permission, When they call the revoke route, Then the request is refused and nothing is written.
8. *(negative)* Given a version id that does not exist, When a revoke is requested, Then it is refused and nothing changes.
9. Given V1 was revoked, When the row is read after the revoke, Then the row and its ciphertext are still present (no delete).
10. Given V1 is revoked again, When the revoke is requested, Then it succeeds and changes nothing (if open question 3 is answered yes).
11. Given V1 is revoked, When the control plane reads the status, Then it shows REVOKED for that environment within the propagation time measured by the test, and the measured time is written into `docs/architecture/design-secrets.md`.
12. *(negative)* Given any revoke, When the request, the response, the logs and the audit record are inspected, Then none contains a value.
13. A pgTAP test shows that the intake role and the engine role cannot update `state`, and that the revoke writer can update only `state`.
14. An architecture test shows the control plane does not read the fleet's secret table.

## Depends on (state checked 2026-12-06)

- PR #123, `feat/99-fleet-secrets-store`: draft, open. Must merge first. It carries the `state` column and the store.
- Issue #99: open, the store's slice 1 (data-plane).
- Issue #181 and PR #183 (`feat/181-fleet-intake`): issue open, PR draft, open, based on the #123 branch. Must merge first, per the brief. Whether the revoke path needs the intake at all depends on open question 1.
- Issue #124 and PR #138: #138 merged 2026-12-06; #124 open (the grant). Needed only if open question 1 uses a signed grant.
- Slice 2 (engine resolver): no issue found; not ready. See open question 4.

Design: `docs/architecture/design-secrets.md` (TARGET), sections 3, 4, 5 and 6, slice 3.



## #195 protocol: a voice client can record how much of an agent message was heard

Labels: data-plane
URL: https://github.com/robotelos/robotelos/issues/195

## In plain words

Today the journal cannot say how much of an agent reply the person heard. A reply that was cut off looks the same as one that was heard in full, so a spoken answer to a question the person never heard can be accepted.

After this change, a voice client can add a small fact beside an agent message: how much of its audio was played, how long the whole audio was, and the text that was heard. The agent message itself is not changed, and text clients see no difference in the messages.

The idea: a new kind of journal event that points at the agent message, sent by a new command. The server checks the command against the conversation and the message text before it writes anything.

## Detail

- Protocol: `protocol/wire.go:174-175` defines only `RelReply` and `RelCause`. The annotation relation is reserved (INV-21, `docs/architecture/protocol-v1-proposal.md:704`). Add the event type `robotelos.heard` with the relation `robotelos.annotation`, and the command `robotelos.mark_heard` with target `{event_id}` and content `{played_ms, total_ms, heard_text, method, interrupted}`. Method `estimate` only; `aligned` is reserved and refused.
- Server: `protocol/server/commands.go` routes commands through `inConversation`. The server checks: the sender is a joined member of the conversation (a non-member gets `unknown_conversation`, `protocol/wire.go:72`); the target exists in this conversation, is a `robotelos.message`, and has an agent author; `played_ms <= total_ms`; `total_ms` is under a cap derived from the text length (the cap is chosen in this issue and covered by a test); `heard_text` is a prefix of the message text that ends at a word boundary.
- The connection kind `voice` is not checked. It is a hint and never an authority (INV-22). The kind only routes. (The earlier plan refused other kinds; ADR 0038 M2 does not.)
- Idempotency: the same `command_id` returns the same receipt. A second marker from the same sender for the same message with another `command_id` is a new event; the latest counts (ADR 0038 M4).
- Reader: add a method on the store reader that returns the markers of one message. `Messages` stays unchanged (ADR 0038 M11). Both stores need it: `protocol/server/memstore/memstore.go` and `runtime/internal/conversations/postgres/store.go`; the shared tests are in `protocol/server/storetest`.
- Out of scope: the gateway that writes markers (robotelos/robotelos#198), the Go client (robotelos/robotelos#196), the bind rule (robotelos/robotelos#200), the model note (robotelos/robotelos#202), any surface, word-aligned timing, any change to the message.
- Decisions taken: ADR 0038 M1 to M4 and the approved finding 1 (`total_ms`). The proposal text (`docs/architecture/protocol-v1-proposal.md`) must be changed first; that change is part of the design PR, not this issue.
- Not verified: whether PostgreSQL needs a migration for a new event type (`db/AGENTS.md` not read). The `ADR 0038` file is not on `main`: it is on PR robotelos/robotelos#192 (open, base `docs/adr-0038-voice-heard-state`), stacked on PR robotelos/robotelos#106 (open).
- Test first: a `protocol/e2e` case and a `protocol/conformance` scenario, both seen failing before the code.

## Acceptance

1. Given a conversation with an agent message and a member who joined it, when the member sends `mark_heard` with `played_ms <= total_ms`, a `total_ms` under the cap and a word-boundary prefix as `heard_text`, then the receipt is accepted and one `robotelos.heard` event with a relation to the message is in the journal, on the memory store and on PostgreSQL.
2. Given the same `command_id` is sent again, then the same receipt is returned and no second event is written.
3. Given the message event before and after the marker, then its content, identity and position are identical.
4. *(negative)* Given `played_ms` greater than `total_ms`, then the command is refused and the journal is unchanged.
5. *(negative)* Given `heard_text` that is not a prefix of the message or that ends inside a word, then the command is refused and the journal is unchanged.
6. *(negative)* Given a `total_ms` over the cap, then the command is refused.
7. *(negative)* Given the target is a message of a person, or a message of another conversation, then the command is refused and the journal is unchanged.
8. *(negative)* Given a sender who is not a member, then the answer is `unknown_conversation` and the journal is unchanged.
9. Given a client that declares a kind other than `voice` and sends a valid marker, then the marker is accepted. (The kind is not checked, see Detail.)

## Dependencies

- Blocks: robotelos/robotelos#196, robotelos/robotelos#198, robotelos/robotelos#200, robotelos/robotelos#202.
- Needs the proposal change in `docs/architecture/protocol-v1-proposal.md` (ADR 0038 is not on `main` yet; state checked today: PR robotelos/robotelos#192 open).

## Size and risk

M, at the upper edge: one event type, one command, two stores and conformance. If it grows, split the stores into a separate issue with the same acceptance for each store.
Risk: a wrong marker could bind a wrong answer later. This issue only stores the fact; the bind rule is robotelos/robotelos#200. Strict client decoders may reject the new event type (unverified outside Go).



## #196 protocol client: a message shows whether it was interrupted

Labels: data-plane
URL: https://github.com/robotelos/robotelos/issues/196

## In plain words

Go client code that reads a conversation cannot yet tell whether an agent reply was cut off, or how much of it was heard. It also cannot send the fact that the person heard part of a reply.

After this change, the client shows that a message was interrupted, with the played length and the heard text, and offers one call to record what was heard. Messages without a record look as they do today.

The idea: the client reads the new journal event that robotelos/robotelos#195 adds and maps it onto the message it belongs to. Nothing is guessed from the text.

## Detail

- Existing: `protocol/client/conversation.go` exists on the docs branch (checked). The projection of a view to a message, `client.Project`, and the files `protocol/client/robotelos/robotelos.go` and `catchup.go` were named in the earlier plan and not checked.
- Add to the message view: `interrupted`, `playedMs`, `heardText`. Add `Conversation.MarkHeard`, which sends `robotelos.mark_heard` with the fields of robotelos/robotelos#195.
- The fields are optional. A message without a record keeps the zero values and must not claim it was heard in full.
- Out of scope: the TypeScript clients (`ui/lib/mcop`, not checked for this), the server checks (robotelos/robotelos#195).
- Test first: `protocol/client/conversation_test.go` (existence not checked; create or extend it) with a fake transport that records the sent command.

## Acceptance

1. Given a view that holds a heard record for message M, when the view is projected, then M carries `interrupted` true, the played length and the heard text.
2. Given a call to `MarkHeard` with a message, played length, total length and heard text, then one `robotelos.mark_heard` command with those values is sent.
3. *(negative)* Given a heard record whose event refers to an unknown message, then no message changes.
4. *(negative)* Given a message with no record, then `interrupted` is false and the heard text is empty.

## Dependencies

- Blocked by: robotelos/robotelos#195 (not filed). State checked today: the event and command do not exist in code yet.
- Blocks: robotelos/robotelos#203, robotelos/robotelos#204, robotelos/robotelos#205.

## Size and risk

S. Risk: none for data; a client that shows "interrupted" without a record would mislead, which acceptance 4 covers.



## #198 voice: the gateway tells the journal what the person heard when speech is cut off

Labels: data-plane, voice
URL: https://github.com/robotelos/robotelos/issues/198

## In plain words

When the person talks over the agent and the agent stops, the journal currently has no record of how much of the reply was heard. A spoken answer to a question that was cut off cannot be checked against that.

After this change, the voice gateway sends the record when a reply is cut off, when a queued reply is dropped unspoken, and for every choice question, also when it was played in full. If the record cannot be sent, the person's next spoken answer is not passed on as an answer, and the agent asks again.

The idea: the gateway already knows the events of the playout. It sends a record for them to the server, with the numbers from robotelos/robotelos#197.

## Detail

- `voice/bargein.go`: the spoken message gains its event ID, so the record can name it (ADR 0038, section 4.2). The current choice detection (`admit`, around line 55) reads the open choices; robotelos/robotelos#199 later switches it to the question link.
- Trigger rule (ADR 0038 M6): interrupted messages, dropped unspoken messages (played 0), and every choice question. The rule for other fully played messages is a recommendation waiting for the owner; this issue does not write them.
- Order (M12): the record is sent on the same connection before the person's next spoken answer is forwarded. A failed send is logged and the session continues, except that the answer is then not forwarded.
- `BARGE_IN=off` sends nothing. The default of `BARGE_IN` does not change.
- Out of scope: the server bind rule (robotelos/robotelos#200), the question link (robotelos/robotelos#199), the model note (robotelos/robotelos#202).
- Not verified: the names of the fake conversation and choice reporter used by the voice tests (earlier plan names them; not checked).
- Test first: `voice/bargein_test.go` with a fake conversation client, seen failing first.

## Acceptance

1. Given barge-in on and a message with a known event ID, when the person talks over it for two words, then exactly one record is sent for that event with `interrupted` true and the played and total numbers of robotelos/robotelos#197.
2. Given queued messages dropped before anything was written, then one record each, with played 0.
3. Given a choice question played in full, then one record is sent with played above 0.
4. *(negative)* Given noise that the gateway does not treat as an interruption, then no record is sent.
5. *(negative)* Given `BARGE_IN=off`, then no record is sent.
6. *(negative)* Given a failed send, then the failure is logged, the session keeps running, and a spoken answer that depends on the record is not forwarded as an answer.

## Dependencies

- Blocked by: robotelos/robotelos#195, robotelos/robotelos#196, robotelos/robotelos#197 (none filed yet; state checked today: the command does not exist).
- Blocks: robotelos/robotelos#200 (its bind rule needs these records). robotelos/robotelos#200 must not ship before this issue is in `main`: otherwise every spoken answer is refused.
- The choice part uses today's choice detection until robotelos/robotelos#199 is in `main`; then it switches to the link.
- Shares `voice/bargein.go` with robotelos/robotelos#199; run them in sequence.

## Size and risk

M. Risk: the record and the person's answer race. Acceptance 6 keeps the order safe. Losing a record causes a repeated question, not a wrong answer.



## #200 protocol: a spoken answer does not bind to a choice the person did not hear

Labels: data-plane
URL: https://github.com/robotelos/robotelos/issues/200

## In plain words

If the person says "the second one" before the question was played to them, the agent can act on an answer to something nobody heard. Today the server checks the version, the responder and the expiry, but not whether the question was heard.

After this change, a spoken answer is taken only when the same person's record shows that they heard part of that question. A tap on a button and a typed answer work as before, because the person saw the question.

The idea: the server looks for the heard record of the question from the same person, before it takes a spoken answer.

## Detail

- `protocol/server/bindings.go:73` reads `tx.Messages(t.HistoryUpTo)`. Lines 87-89 check the version (`oc.Version != effect.Version`), the responders (`trigger.Sender`) and expiry. The new check is added here, for source `voice` only.
- The rule (ADR 0038 M8, approved as finding 3): a spoken answer binds only if a `robotelos.heard` record exists for the question's `question_event_id` (robotelos/robotelos#199), whose sender is the same participant as the trigger, with `played_ms > 0`. A record of another participant does not count (M3).
- A refused answer leaves the obligation open at its version. The refusal is returned to the caller as a reason; the agent then acts (robotelos/robotelos#201).
- A tap (`answer_obligation`) and a typed answer bind without any record.
- Uses the reader method of robotelos/robotelos#195 for the markers.
- Out of scope: the re-ask (robotelos/robotelos#201), the spoken re-ask wording (ADR 0038 M10, waiting for owner confirmation).
- Hard constraint: this issue must not ship before robotelos/robotelos#198 is in `main`. Without records from the gateway every spoken answer is refused.
- Test first: `protocol/e2e/bind_test.go`, seen failing first.

## Acceptance

1. Given an open choice with no heard record, when the person's spoken answer reaches the server, then nothing is applied, the obligation stays open at its version, and the answer is refused with a reason.
2. Given a heard record with `played_ms` above 0 from the same person for the question, when the same spoken answer arrives, then it binds with source `voice`.
3. *(negative)* Given a heard record with `played_ms` 0, then the spoken answer does not bind.
4. *(negative)* Given a heard record from another participant, then the spoken answer does not bind.
5. *(negative)* Given a tap and a typed answer to an open choice with no heard record, then both bind as before.
6. *(negative)* Given an answer at an old version, then the existing answer is `STALE`; this issue does not change that.

## Dependencies

- Blocked by: robotelos/robotelos#195 (state today: not built), robotelos/robotelos#199 (not built).
- Hard constraint: robotelos/robotelos#198 in `main` first (state today: not built).
- Blocks: robotelos/robotelos#201, robotelos/robotelos#207.

## Size and risk

M. Risk: a wrong binding is the failure this issue prevents. A missing record causes a refusal and a repeated question, which is the accepted trade-off (ADR 0038 consequences).



## #201 protocol: an unheard choice is asked again, and the old question is superseded

Labels: data-plane
URL: https://github.com/robotelos/robotelos/issues/201

## In plain words

When a spoken answer is refused because the question was not heard, the agent has no open question left to act on. The person is left with a question they never heard.

After this change, the agent raises the same choice again as a new version. The old version is closed as superseded, so a late answer to it is refused as stale.

The idea: the re-ask is a new version of the same request, not a new request. The model writes the new words; no fixed sentence is used.

## Detail

- ADR 0038 M9: `superseded` keeps its meaning in the proposal (`docs/architecture/protocol-v1-proposal.md`, section 14: a new version of the request). An answer to the old version is `STALE`.
- State checked today: the status `superseded` is in the proposal but not in the protocol code (no match in `protocol/**/*.go` outside tests). This issue adds the status to the code.
- The choice surface is built by `choiceSurface` (`protocol/server/choices.go:65`); the version is passed in (line 41 uses 1 for a new choice).
- Spoken delivery of the re-ask (ADR 0038 M10, open question 4) is not decided. This issue does the protocol part: the new version and the closed old one. Whether the new question is spoken again depends on the owner's answer.
- Not verified: the mock agent used in tests (`protocol/mockagent`, file `chaos.go` exists; its choice behaviour not read).
- Test first: `protocol/e2e/choice_test.go` with the mock agent, seen failing first.

## Acceptance

1. Given a refused spoken answer to an unheard choice, when the agent turn raises the choice again, then the obligation has a higher version and is open, and the earlier version has status `superseded`.
2. Given an answer sent to the superseded version, then it is refused as `STALE`.
3. *(negative)* Given a tap that answers the choice, then the mock agent does not raise the choice again.
4. *(negative)* Given a choice that was heard and answered, then it is not raised again.

## Dependencies

- Blocked by: robotelos/robotelos#200 (state today: not built).
- Blocks: robotelos/robotelos#207.

## Size and risk

M. Risk: a repeated question loop if the agent keeps refusing. Not covered by this issue; a limit on repeats needs its own decision.



## #202 data plane: the model is told which replies were cut off

Labels: data-plane
URL: https://github.com/robotelos/robotelos/issues/202

## In plain words

When the agent builds its next answer, it reads the earlier replies in the conversation as if the person heard them all. If a reply was cut off after a few words, the agent assumes the person knows the rest.

After this change, a cut-off reply gets a short note in the agent's history saying how far it was heard. The reply text is never shortened, and a reply with no record is passed to the model as it is today.

The idea: a note built by code and added to the history of the model. The stored messages are not changed.

## Detail

- `runtime/internal/dataplane/releaseagent/agent.go`, function `modelMessages`: add the note for messages that have a heard record with `interrupted` true.
- The note uses the text from the record (`heard_text`). That text exists only after the open estimate question (ADR 0038 question 1) is answered; until then the note can only say that the reply was cut off, and this must be stated in the issue that builds it.
- Stores: the markers come from the reader method added in robotelos/robotelos#195. `Messages` (`protocol/server/store/store.go:172`) stays the same, because the bind rule takes the last message as the trigger (`bindings.go`, around line 73).
- Both stores must return the same markers: `protocol/server/memstore/memstore.go` and `runtime/internal/conversations/postgres/store.go`; the shared tests are in `protocol/server/storetest`.
- Not verified: `protocol/server/faulttest/scenarios.go` calls `Messages`; it needs no change, unchecked. The narrator context in `runtime/internal/goalagent` was not read and is out of scope.
- Test first: a `releaseagent` test and a `storetest` case, seen failing first.

## Acceptance

1. Given a history with an interrupted agent message that has a record, when the model input is built, then it contains the note and the full message text.
2. Given the same history in the memory store and in PostgreSQL, then the markers returned are equal (`storetest`).
3. *(negative)* Given a history with no record, then the model input is the same as before this change (a golden comparison).
4. *(negative)* Given a record on a message of a person, then no note is added.

## Dependencies

- Blocked by: robotelos/robotelos#195 (state today: not built). The heard text part also needs the answer to ADR 0038 question 1 (state: open).
- Blocks: nothing.

## Size and risk

M. Risk: a note that overstates what was heard. The note says how far playback reached, which is an estimate (ADR 0038 risks).



## #203 cli: the chat shows that a reply was interrupted

Labels: cli
URL: https://github.com/robotelos/robotelos/issues/203

## In plain words

Someone reading a conversation in the terminal chat sees each agent reply in full, even when the person cut it off. The chat has no way to show what was heard.

After this change, the chat marks a cut-off reply as interrupted and shows the heard text. A reply with no record prints as before.

The idea: the chat renders the record that the client now returns (robotelos/robotelos#196).

## Detail

- `protocol/cmd/robotelos-chat/render.go` exists on `main` (checked). Not verified: which function renders an agent message, and whether it has a golden test.
- The fields come from robotelos/robotelos#196 (`interrupted`, `playedMs`, `heardText`).
- Out of scope: any voice command in the CLI (the chat has no voice channel).
- Test first: a render test with a marked and an unmarked message, seen failing first.

## Acceptance

1. Given an interrupted agent message with heard text, when the chat renders it, then the output shows "(interrupted)" and the heard text.
2. *(negative)* Given an agent message without a record, then the output is the same as before (golden comparison).
3. *(negative)* Given a record with empty heard text, then the output shows "(interrupted)" and prints no heard text.

## Dependencies

- Blocked by: robotelos/robotelos#196 (state today: not built).

## Size and risk

S. No risk to data.



## #204 mcp: conversation messages say whether they were interrupted

Labels: mcp
URL: https://github.com/robotelos/robotelos/issues/204

## In plain words

If the MCP server lets an assistant read conversation messages, those messages should say whether a reply was cut off and what was heard. This matters for parity: every capability should work the same way in the CLI, the MCP server and the web UI.

First step: find out whether the MCP server has a conversation tool at all. If it has none, this issue records that for parity and closes without code.

The idea: check the tools, then add the fields only where a message is returned.

## Detail

- First step (not done): list the MCP tools and confirm whether any returns conversation messages.
- Checked on `main`: `git grep` for "conversation" and "robotelos.message" in `runtime/app/mcpserver` gives no hit. That directory has four files on `main` (`config.go`, `config_test.go`, `main.go`, `main_test.go`). Not verified: the tool list itself, which was not read, and a tool with another name.
- If a tool exists: its message output carries the fields of robotelos/robotelos#196 (`interrupted`, `playedMs`, `heardText`).
- Out of scope: new tools; a conversation tool is a separate issue if none exists.

## Acceptance

1. Given the MCP server's tool list, when it is read, then either a tool returns conversation messages and this issue adds the fields, or the issue records that none exists and closes.
2. *(negative)* Given no conversation tool, then no code is added.
3. *(negative)* Given a tool that returns a message without a record, then its output is unchanged (golden comparison).

## Dependencies

- Blocked by: robotelos/robotelos#196 (state today: not built). The first step needs no code and can run now.

## Size and risk

S. If the first step finds no tool, the issue is closed with that finding.



## #205 ui: the console and the web UI show an interrupted reply

Labels: ui
URL: https://github.com/robotelos/robotelos/issues/205

## In plain words

A person reading a conversation in the console or the web UI sees a cut-off agent reply as complete. The page cannot show what was heard.

After this change, the page marks a cut-off reply as interrupted and shows the heard text. A reply with no record looks as before, and an unknown event type does not break the page.

The idea: the conversation view reads the record that the client now returns (robotelos/robotelos#196).

## Detail

- `apps/console/hub.go` (Go; line 284 "Send submits a text message") exists on `main`. Not verified: whether it renders messages.
- The web UI on `main`: `ui/app/[[...path]]/_components/authenticated-conversation.tsx` renders the conversation (read in part). `ui/lib/mcop/types.ts` defines the message type constant `robotelos.message` (line 84). Not verified: which component draws an agent message, and how the projection in `ui/lib/mcop` treats unknown fields and event types.
- A page must not make its own request to get the record; it uses the existing client code.
- Test first: a component test with a marked and an unmarked message, seen failing first (vitest is configured: `ui/vitest.config.ts` exists).

## Acceptance

1. Given an interrupted agent message with heard text, when the conversation renders, then the message shows "interrupted" and the heard text.
2. *(negative)* Given an agent message without a record, then it renders as before.
3. *(negative)* Given an event type or a field the page does not know, then the page still renders the rest of the conversation.
4. *(negative)* Given a record on a message of a person, then nothing is marked.

## Dependencies

- Blocked by: robotelos/robotelos#196 (state today: not built).

## Size and risk

S. Risk: strict decoding of unknown fields (unverified).



## #206 e2e: a barge-in spec fails when the journal does not say what was heard

Labels: e2e, voice
URL: https://github.com/robotelos/robotelos/issues/206

## In plain words

The barge-in test checks that the agent stopped. It does not check what the server recorded about what the person heard. A missing record would pass unnoticed.

After this change, the barge-in spec also requires that the journal records how much was heard, and that this matches the audio the caller measured. With barge-in off, the spec fails on that check only.

The idea: one new check in the scenario runner. It is a test of the product's record, not of the speech quality, which comes from fake speech services.

## Detail

- `voice/scripts/chain-specs-bargein/interrupt.json` exists; line 13 has `agent_quiet_within_ms` with n 500. The check `agent_heard_marker` does not exist in `voice/` or `runtime/` on the docs branch (grep).
- The caller measures agent audio: the `POST /v1/calls/{id}/say` response has `agent_audio_ms` (`voice/caller/http.go`, route list lines 26-30).
- Tolerance: the earlier plan proposed "within a tolerance"; the value is not set. The issue sets it and states it in the spec.
- The spec lint must accept the new check. Issue robotelos/robotelos#78 ("the spec lint reads the barge-in specs", open) covers that lint; coordinate with it.
- Failure cause: issue robotelos/robotelos#98 ("the pause cause of a failed stop check is named in the report", open) is about naming causes in the report. The new check names its cause in the same way.
- Shares `runtime/internal/e2e/e2e.go` with robotelos/robotelos#211; run in sequence.
- Test first: runner tests, then the chain.

## Acceptance

1. Given barge-in on, when `interrupt.json` runs, then the check passes when the record's played length is within the stated tolerance of the caller's measured agent audio.
2. Given `BARGE_IN=off`, when `interrupt.json` runs, then it fails on this check only.
3. *(negative)* Given a text channel run, then the check reports "not applicable", not passed.
4. *(negative)* Given a negative tolerance in a spec, then the spec lint rejects it.
5. *(negative)* Given a run with no record, then the check fails and the report names the missing record.

## Dependencies

- Blocked by: robotelos/robotelos#198 (state today: not built).
- Related and open: robotelos/robotelos#78, robotelos/robotelos#98.

## Size and risk

M. Risk: a tight tolerance makes the check flaky on slow machines.



## #207 e2e: a spoken answer given before the question was played is not taken

Labels: e2e, voice
URL: https://github.com/robotelos/robotelos/issues/207

## In plain words

Nothing tests the case where the person answers a question before it was played to them. The rule that refuses such an answer exists only on paper until a test runs it.

After this change, a barge-in spec covers this case: the person speaks over the question, the answer is not taken, and the agent asks again. A control run shows that the same answer is taken once the question was heard.

The idea: one spec pair, run through the existing scenario runner.

## Detail

- The specs live in `voice/scripts/chain-specs-bargein/` (exists; `interrupt.json` and `typed.json` checked by name only).
- Not verified: how a spec states "talk over" on a question, and the spec format for the control run.
- Test first: the spec fails before robotelos/robotelos#200 and robotelos/robotelos#201 exist.

## Acceptance

1. Given an open choice question, when the person's spoken answer is sent over the question, then the choice stays open and the agent asks the question again.
2. Given the same run with the answer sent after the question was heard, then the answer is taken (control).
3. *(negative)* Given the spec is run against a build where the bind rule is missing, then the first spec fails (the answer is taken, so the check catches it).

## Dependencies

- Blocked by: robotelos/robotelos#200 and robotelos/robotelos#201 (state today: not built).

## Size and risk

S. No risk to data.



## #209 voice caller: a call is recorded only when the caller process and the start request both allow it

Labels: e2e, voice
URL: https://github.com/robotelos/robotelos/issues/209

## In plain words

A test call should be recorded only when the caller service was started to allow it and the test asks for it. A recording is then available for download with the caller's token, and no other call is recorded.

The reason is privacy: recording is allowed only at the simulated caller and only for test calls (ADR 0040).

The idea: two switches, one set when the service starts and one in the start request, and two routes that return the files.

## Detail

- `voice/caller/http.go` routes (checked): `POST /v1/calls` (line 48), `say` (64), `mark` (111), `timeline` (112), `DELETE` (in the route list, lines 26-30). No recording routes exist (grep).
- Process switch: environment variable `CALLER_RECORDING=on`. Not present in the repository today (grep).
- Request switch: a new field on the start request, named by this issue. The start request is documented at `voice/caller/http.go:26`.
- Routes return the robotelos/robotelos#208 files and the timeline, under the same bearer token as the other routes (`Handler(token)`).
- The files are not written where the product reads them.
- Limit: 120 s per call (ADR 0040).
- Not verified: whether the caller can run with a fake `Person` in a test (test file `voice/caller/http_test.go` not checked).
- Test first: `voice/caller/http_test.go` with a fake person, seen failing first.

## Acceptance

1. Given `CALLER_RECORDING=on` and a start request with the new field, when the call ends, then the recording routes return the three audio files and the timeline.
2. *(negative)* Given the variable is not set, then a start request with the field is refused with a clear error.
3. *(negative)* Given a call started without the field, then no recording exists and the routes say so.
4. *(negative)* Given a recording route called without the caller's token, then the answer is 401.
5. *(negative)* Given a call longer than 120 s, then the recording stops at 120 s and reports truncation.

## Dependencies

- Blocked by: robotelos/robotelos#208 (state today: not built). ADR 0040 accepted; no design decision open.
- Blocks: robotelos/robotelos#211.

## Size and risk

M. Risk: a caller that is shared could be switched on by a request alone; the process switch is the guard (ADR 0040 decision 2).



## #211 e2e: a voice run keeps its audio with one flag

Labels: cli, e2e
URL: https://github.com/robotelos/robotelos/issues/211

## In plain words

To listen to a failed voice run, a tester must today rebuild the call from logs. There is no way to keep the audio of a run.

After this change, one flag on the scenario runner keeps the audio of each voice run in a directory, and the report names the files. Text runs and runs against shared environments are refused before they start.

The idea: the runner asks the caller for the files after the timeline call and stores them per run.

## Detail

- `runtime/internal/e2ecli/e2ecli.go`: `--channel` (line 137, default `text`) and `--environment` (line 119, default `local`) exist. `--record-audio` and `--record-dir` do not exist (grep).
- `runtime/internal/e2e/httpchannel.go` (exists) downloads the files after the timeline call.
- The report: the paths are listed per run. Not verified: the report struct in `runtime/internal/evals`; the earlier plan says it is there.
- The user-facing command name in ADR 0040 is `robotelos test run`; the name in the code was not checked.
- Shares `runtime/internal/e2e/e2e.go` with robotelos/robotelos#206; run in sequence.
- Decision: ADR 0040 decision 4 (no shared environment before a DPIA).
- Test first: `runtime/internal/e2ecli` tests and a voice test in `runtime/internal/e2e`, seen failing first.

## Acceptance

1. Given `--channel voice --record-audio --record-dir D`, when a run ends, then the directory D holds four files for the run (three audio files and the timeline), and the report names them.
2. *(negative)* Given the flag is not given, then there are no files and the report has no recording field.
3. *(negative)* Given `--channel text` with the flag, then the run is refused before it starts.
4. *(negative)* Given an environment other than `local` with the flag, then the run is refused before it starts.

## Dependencies

- Blocked by: robotelos/robotelos#209 (state today: not built).
- Blocks: robotelos/robotelos#212.

## Size and risk

M. Risk: a shared environment reached by hand; the runner refuses it, the caller cannot tell (ADR 0040 risks).



## #212 ci: a failed voice chain keeps its recordings for seven days

Labels: e2e
URL: https://github.com/robotelos/robotelos/issues/212

## In plain words

When the voice chain fails in CI, its audio is gone with the job. Someone must reproduce the failure to hear it.

After this change, a failed voice chain run uploads its recordings as an artifact kept for seven days. A green run uploads nothing, and an artifact over the size limit is not uploaded.

The idea: the upload runs only on failure, with a retention period and a size check.

## Detail

- `.github/workflows/ci.yml`: the voice chain job is `voice-chain` (named "voice chain"; line 251 on the docs branch, line 302 on `main`).
- Chain scripts (checked by name): `voice/scripts/chain-run.sh` exists; `chain-e2e.sh` and `chain-e2e.ps1` must pass the flag (not checked).
- Limits (ADR 0040): 7 days retention, 50 MB per CI run.
- Behaviour over the size limit is not decided in ADR 0040. This issue decides it: proposed, the upload is skipped and the log says why.
- Test first: the workflow is checked by a dry run or by a job on a branch; not verified which tool is used for that.

## Acceptance

1. Given the voice chain fails, when the job ends, then the recordings directory is an artifact with 7 days retention.
2. *(negative)* Given the voice chain passes, then no artifact is uploaded.
3. *(negative)* Given a directory over 50 MB, then no artifact is uploaded and the log states the size.

## Dependencies

- Blocked by: robotelos/robotelos#211 (state today: not built).

## Size and risk

S. Risk: artifact storage cost; bounded by the size limit.



## #213 e2e: gate Q6 passes on three consecutive main runs of the voice chain

Labels: e2e, voice
URL: https://github.com/robotelos/robotelos/issues/213

## In plain words

Barge-in (the person can interrupt the agent) is built but off by default. Its gate, Q6, is not passed, because the played position is not in the journal and the stop time is not gated.

After this change, the gate is passed when the CI voice chain passes three runs in a row on main, under five conditions: the stop time passes, the record check passes, barge-in off fails only on its own check, the unheard-choice spec passes, and the stop time is gated by the budget file.

The idea: no new feature; this is the proof that the parts of this plan work together.

## Detail

- The gate text: `docs/architecture/voice-quality-test-plan.md`, line 196 (proposed 2026-12-06 by ADR 0038). Its status line says Q6 is not passed.
- Conditions (from that text): (1) `interrupt.json` passes `agent_quiet_within_ms` (500 ms) with `BARGE_IN=on`; (2) the same spec passes `agent_heard_marker` (robotelos/robotelos#206); (3) with `BARGE_IN=off` each barge-in spec fails on its own criterion only; (4) the unheard-choice spec passes (robotelos/robotelos#207); (5) the stop time appears in the report and is gated by `voice/scripts/budgets.json` (checked: exists).
- The numbers come from fake speech services and prove timing, not speech quality.
- The stop-time margin is written as about 85 ms in the test plan (measured locally; not verified here). A flaky stop check is tracked in robotelos/robotelos#98 (open). robotelos/robotelos#82 (closed) repeated the check to measure its failure rate.
- Test first: the gate is a set of checks; each condition is shown failing before it passes.

## Acceptance

1. Given the five conditions, when the CI voice chain runs on main three times in a row, then all three runs pass.
2. *(negative)* Given one of the three runs fails, then the gate is not passed and the count starts again.
3. *(negative)* Given `BARGE_IN=off`, then each barge-in spec fails on its own criterion only.

## Dependencies

- Blocked by: robotelos/robotelos#206, robotelos/robotelos#207 (state today: not built).
- Related: robotelos/robotelos#98 (open), robotelos/robotelos#82 (closed).

## Size and risk

S for the gate itself; its risk is flakiness on slower CI machines, because the margin is small.



## #215 go: a PostgreSQL lock wait ends at a set bound with a lock-timeout error

Labels: enhancement, go, control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/215

Parent: #175. Audit: PR #194, file `docs/architecture/lock-and-shutdown-audit.md` (not on main yet; section 5, items 1 to 5 and 10).

## In plain words

Some database operations wait for a lock that another request, a migration or a worker holds. Today most of these waits last as long as the whole request, and some paths set no limit at all (a schema change, the retention sweep, a lease extension). A stuck holder can keep a request, a migration or a worker waiting for minutes, and the caller sees only a generic failure.

The idea: every lock wait gets one explicit upper bound. When the bound is reached, the caller gets a lock-timeout error it can recognise and log. The migration lock name is defined in one place.

Who benefits: operators, who see a stuck lock holder in the logs within the bound, and a migration that cannot get its lock fails fast instead of queueing behind live traffic.

## Detail

Checked on origin/main on 2026-12-06 (line numbers as read):

- Row locks: about 20 `FOR UPDATE` statements in non-test Go code without `SKIP LOCKED` (grep counts 22 matching lines; each was not reviewed). Examples: `runtime/internal/engine/engine.go:716`, `runtime/internal/controlplane/agents/agents.go:788`, `runtime/internal/controlplane/deploy/deploy.go:211`. These waits end only with the request context. The control-plane transaction helper `runtime/internal/controlplane/core/core.go:157` (`inTxOnce`) sets no `lock_timeout`. The conversation store already does (`runtime/internal/conversations/postgres/store.go:478`), which is the pattern to reuse.
- Retention: the purge transaction (`runtime/internal/retention/retention.go:217`) already sets `lock_timeout` and uses `SKIP LOCKED`. The gap is the batched sweep: the plain `DELETE ... WHERE ctid IN (...)` statements at `retention.go:127-137`, run through `sweep` at `retention.go:262-276`, have neither.
- Migration DDL: `runtime/internal/migrate/migrate.go:301-327` (`applyOne`) runs the migration SQL with no `lock_timeout`. Only the 2 minute command timeout (`runtime/internal/migratecmd/run.go:50,124`) bounds it. The advisory lock itself is taken with a blocking `pg_advisory_lock` (`migrate.go:151`, `repair.go:93`).
- Lease extension: `ExtendLease` at `runtime/internal/conversations/postgres/store.go:839-845` is a plain `UPDATE` on the worker pool with no `lock_timeout`.
- Lock key: `runtime/internal/engine/submit.go:106` takes `pg_advisory_xact_lock(hashtext(...))`, a 32-bit hash. All other advisory keys in the repository use `hashtextextended(..., 0)`. The key prefix `goals/` appears only at that line (git grep). Changing the hash function changes the key value. During a rolling update, old pods (`hashtext`) and new pods (`hashtextextended`) would then lock the same conversation under different keys, so the mutual exclusion of the submit decision would not hold during the rollout. This needs a rollout-safe design before the change. Not checked: how the charts roll pods.
- Migration key literal: `'robotelos.migrate'` appears four times: `migrate.go:151`, `migrate.go:155`, `repair.go:93`, `repair.go:97`.

Decisions taken: none. Open question for the owner: the default lock bound for control-plane transactions (the conversation store uses 10 s today).

Out of scope: the shutdown of roles (the other issue of this series), the dispatch claim release (ADR 0002 decision issue), and the voice catalog lock (the audit classes it correct).

Suggested shape, not a prescription: one configured bound for lock waits, validated at startup, applied to the paths above; one named constant for the migration key.

## Acceptance

- Given a second database session holds a row lock that a control-plane transaction needs, When the transaction waits, Then it returns a lock-timeout error within the configured bound. (PostgreSQL integration test, `-tags=integration`.)
- Given a second session holds a row lock that the retention purge needs, When the sweep runs, Then the sweep returns within the bound and the affected row is skipped or reported, not waited on.
- Given a second session holds a lock that blocks a migration statement, When the migration runs, Then the statement fails with a lock-timeout error within the bound and the migration is not recorded as applied.
- Given a second session holds the migration advisory lock, When a second migrate run starts, Then it returns a lock error within the bound and does not wait for the full 2 minute command timeout.
- Given a second session holds the row that a conversation lease extension updates, When the extension runs, Then it returns an error within the bound and does not report the lease as extended.
- (negative) Given a holder releases its lock 1 second before the bound, When the waiter runs, Then the waiter succeeds and no timeout error is returned.
- Given two submits for the same conversation on an old and a new engine pod during a rolling update, When both run, Then at most one creates a run. This must hold before the lock key function is changed.
- Given the source tree, When the migration key is searched, Then the literal appears in one definition only (git grep).

## Dependencies and size

- #175 (open): parent audit.
- PR #194 (open): carries the audit document. This issue does not need it merged to start.
- Size: medium (about 8 sites, one shared helper, integration tests that need a second session).
- Risk: a bound that is too short makes requests fail under load that was previously just slow. A migration that times out leaves the database as it was (the DDL runs in one transaction on the transactional path; the online path runs without one, see `migrate.go:309-313`). Rollback: revert the bound, which is a configuration value once the helper exists.
- Invariants: no external effect is touched. Tenant ownership of rows is unchanged. Not checked: `docs/PRD.md` section 3 in full.



## #216 go: the accounts, engine and gateway roles stop within a bound and report not ready first

Labels: enhancement, go, control-plane, data-plane
URL: https://github.com/robotelos/robotelos/issues/216

Parent: #175. Audit: PR #194, file `docs/architecture/lock-and-shutdown-audit.md` (not on main yet; sections 2, 4 and 5, items 6 to 8).

## In plain words

When the platform stops a pod, the process should stop within its grace period, and it should stop reporting ready before it stops accepting work. Three roles do not do this yet:

- The accounts role keeps answering its health probe as healthy during shutdown. Its database pool and its native gRPC server are closed without a limit.
- The engine keeps reporting ready on SIGTERM. Its progress emitter gets a time limit per message, not for the whole stop.
- The gateway closes its database pool without a limit, and the telemetry flush for traces, metrics and logs shares one time budget, so one slow exporter can use up the budget of the others.

Why it matters: a pod stopped by a rollout can be killed in the middle of its work, and traffic can still be sent to a pod that is going away.

The idea: each role stops in one bounded sequence, reports not ready first, and each telemetry signal gets its own part of the flush budget.

Who benefits: operators and rollouts. Done when a stop with a stuck dependency returns within the documented bound.

## Detail

Checked on origin/main on 2026-12-06:

- Accounts role, `runtime/internal/controlplane/server/accounts.go`: `GET /healthz` always answers 200 (around line 180). On shutdown the HTTP server is shut down with a 10 s bound (around line 186). The native gRPC server is stopped by a deferred `stopNative` (line 156), which returns `server.GracefulStop` (`runtime/internal/controlplane/server/native.go:161`) with no bound. `cleanExpiredSessions` and `keepFresh` are started on a child context (lines 158-163) and not awaited. `defer pool.Close()` (line 91) has no bound.
- Engine role: readiness is served in `runtime/internal/dataplane/engine_listeners.go:54-101`; `unready` checks the database with a 2 s bound (lines 22-23, 85-94). Not re-read: whether SIGTERM changes readiness. The audit (PR #194) says it does not. The listener shutdown has a 5 s bound (`engine_listeners.go:126`).
- Progress emitter: `runtime/internal/goalagent/progress.go:70-74` uses a 20 s timeout per line. The stop waits for each line in turn, so the total is not bounded.
- Gateway: `runtime/internal/gateway/gateway.go:212-231` (`Close`) calls `closePools`, which calls `pgxpool.Close` on the data pool (`gateway.go:36`, `212-214`). `pgxpool.Close` waits for connections to be returned; no bound.
- Telemetry: `otelsetup/telemetry.go:123-131` (`finish`) runs all shutdown functions with one context. The callers `runtime/app/dataplane/main.go:51` and `runtime/app/controlplane/main.go:48` pass one context. Its 5 s length was not re-read at the callers.
- Not checked on main: the charts. The audit says `terminationGracePeriodSeconds` is set in PR #194 only.

Out of scope: fleets, dispatch and the fleet agent (fixed in PR #194; not re-checked here), the operator (its shutdown timeout not read), the executions role (bounded at 10 s per the audit), the handling of running agent turns (the gateway lets leases expire; see the dispatch decision issue), and the chart values.

Decision needed from the owner: the bound of each role, recorded in the budget table of the audit. Suggested split if the owner prefers smaller issues: one issue for accounts, one for engine, one for gateway and telemetry.

## Acceptance

- Given the accounts role with a native gRPC client that never ends its stream, When the role is cancelled, Then it returns within its documented bound and logs which step timed out. (negative: an open stream must not block the return)
- Given the accounts role is shutting down, When the platform readiness probe is requested, Then it answers not ready before the listener closes.
- Given the engine role receives SIGTERM, When its readiness probe is requested before the listener closes, Then it answers 503.
- Given a progress emitter whose sink blocks on every line, When the engine role stops, Then the stop returns within the overall bound and not after the sum of the per-line timeouts.
- Given a gateway whose data pool has a connection held by a stuck query, When the gateway closes, Then the close returns within its bound and logs the pool that did not close.
- Given a telemetry exporter for traces that hangs, When the flush runs, Then the metrics and log exporters still get their own share of the budget. (negative)
- Given all roles are healthy, When each is stopped normally, Then the process exits 0. (negative: the bounds must not turn a clean stop into a failure)
- The budget table in the audit (section 4) matches the bounds in code for every role named here.

## Dependencies and size

- #175 (open): parent audit.
- PR #194 (open): the budget table and the charts' grace period live there. Not merged on 2026-12-06.
- Size: large (four code areas and one shared flush). The suggested split above makes each part medium.
- Risk: a bound that is too short ends a drain before in-flight work is saved. Readiness changes can take a pod out of rotation earlier than today. Rollback: revert per role.
- Invariants: no change to external effects. Not checked: `docs/PRD.md` section 3 in full.



## #217 data-plane: the owner decides what a shutdown does with a cancelled dispatch claim

Labels: enhancement, go, data-plane
URL: https://github.com/robotelos/robotelos/issues/217

Parent: #175. Audit: PR #194, file `docs/architecture/lock-and-shutdown-audit.md` (not on main yet; section 3, last paragraph, and section 5, item 9).

Type: decision issue. The repository has no decision label; the owner's answer is recorded in ADR 0002 or a new ADR, then the behaviour is tested.

## In plain words

When the data plane stops in the middle of dispatching an execution, it does not give back the claim it holds on that execution. The claim stays marked as taken until its lease runs out, so another worker can take the work only after that delay. Re-sending the work is believed to be safe, because the harness returns the earlier result for the same dispatch identity. That was read in the code and not tested for every case.

The question for the owner: should a shutdown release the claim at once, so the work moves faster, or should it leave the claim to expire, so the lease length is the only take-over delay? Both are valid. Each needs a rule for an outcome that is still unknown.

Value: a clear and tested rule for what happens to work cut short by a restart.

## Detail

Checked on origin/main on 2026-12-06:

- `runtime/internal/domain/executions/service.go:137` calls `Release` on the error path, and `service.go:150` calls `Complete`. Both use the caller's context. When shutdown cancels that context, the store call fails.
- `runtime/internal/persistence/postgres/store.go:276` (`Complete`) and `:330` (`Release`) run on that same context.
- `runtime/internal/dataplane/dispatch/dispatch.go:42-43` documents that a repeated dispatch after a lost response is safe because the harness returns the original receipt for the same DispatchID. Not tested for each ambiguous outcome: for example, the harness accepted the work but the receipt was not stored, or the harness is still running when the claim is taken over.
- Governing document: `docs/adr/0002-engine-owned-progression-and-operation-ledger.md` (exists on main; its text was not re-read for this issue). Repository rule in AGENTS.md: an ambiguous external outcome is `UNKNOWN`, and exactly-once is not claimed without evidence.

Options for the owner (the issue does not choose):

- (a) Release and complete on a detached context with its own bound. A release that fails must be logged, and a claim whose outcome is unknown must not be released as if it had failed.
- (b) Leave the claim to lease expiry. ADR 0002 then states the take-over delay as the lease length, and tests check that no early take-over happens.

Out of scope: the lease length itself, the shutdown bounds of the other roles (the other issue of this series), and the handling of running agent turns.

## Acceptance

- Given the owner has chosen (a) or (b), When the decision is merged, Then ADR 0002 or a new ADR states the choice, the bound (for a) or the take-over delay (for b), and the outcome written for an unknown result. (documentation check)
- Given a dispatch that the harness accepted is cut short by shutdown, When another worker dispatches the same claim, Then the harness returns the original receipt and no second effect is recorded.
- Given a cut-short dispatch whose outcome is unknown, When its claim is taken over, Then the execution is recorded as `UNKNOWN`, not as succeeded or failed. (negative)
- Given option (a) is chosen, When shutdown cancels a dispatch, Then the release is written within the chosen bound although the request context is cancelled, and a failed release is logged with the claim identity.
- Given option (b) is chosen, When shutdown cancels a dispatch, Then the claim stays leased until its lease expires and no other worker takes it before. (negative)

## Dependencies and size

- #175 (open): parent audit.
- PR #194 (open): carries the audit that found this.
- Size: small for the decision; medium for the tests, which need a harness double that can accept and then drop the response.
- Risk: releasing a claim whose effect already happened would allow a second effect. This is the reason the unknown case is part of the acceptance.



## #220 cli: robotelos delete removes a prompt, model, skill or MCP server by name

Labels: enhancement, cli
URL: https://github.com/robotelos/robotelos/issues/220

## In plain words
Today a prompt, model, skill or MCP server is deleted with its own command: `prompt delete`, `model delete`, `skill delete`, `mcp-server delete`. After this change one command deletes any of the four, `robotelos delete KIND NAME`, and the four per-type delete commands are removed. The command finds the resource by its exact name, reads its current version itself, and deletes it only if that version is still current. A deletion cannot be undone, so the command asks before it deletes on a terminal, and scripts pass `--yes`. Archive and unarchive stay as they are; archiving is the reversible choice. Why: the declared-resources plan wants one delete command for every kind, as kubectl has. We would notice it working when `robotelos delete prompt NAME --yes` removes the prompt, a later `get` reports it missing, and the old `prompt delete` answers with a pointer to the new command.

## Detail
- **Scope.** Prompt, Model, Skill and McpServer only. Out of scope: deleting from a file (`delete -f`); deleting Agent, Persona, MockUser, Channel and McpServerBinding; the MCP tools and the web UI form (MA-DECL-32); the rest of MA-DECL-15.
- **Depends on PR robotelos/robotelos#187 (open).** The exact-name lookups it reuses (`findPrompt`, `findSkill`, `findModel`, `findMcpServer` in `runtime/app/cli/*apply.go`) are on that PR's branch, not on `main`. No hard dependency on the get issue, filed alongside this one; the lookup helpers may be shared with it.
- **Confirmation (owner decision, one correction to today's behaviour).** On a terminal the command asks for confirmation and deletes only on a yes. When standard input is not a terminal and `--yes` is absent, it refuses and changes nothing; it never waits. `--yes` skips the question. Today the four per-type commands do not ask: they refuse without `--yes` and never prompt (`promptcmds.go:180-196`, `modelcmds.go:213-229`, `skillcmds.go:165-181`, `mcpservercmds.go:289-305`). The prompt is therefore new for these four kinds.
- **Version.** The command reads the stored version and sends it as the precondition, as the per-type commands do with no `--expected-version` (`promptcmds.go:197-207`). The server refuses a version that moved (version conflict), and nothing is removed.
- **Refusals from the server.** A model that an agent release uses is refused with a message to archive it instead (`models.go:463`). A prompt that an agent release uses is refused with a message to remove it from the agent first (`prompts.go:594`). Whether skills or MCP servers refuse while in use was not checked.
- **Exact name and scope.** The same rules as get: exact name, client-side; a prompt or skill name in several scopes is refused and asks for `--scope`. `--account` as elsewhere.
- **`--ignore-not-found`.** A name that does not exist exits 0 and reports that nothing was deleted. Without it, a missing name is an error.
- **Output.** `prompt/NAME deleted` (and the same for the other kinds).
- **Removed commands.** `prompt delete`, `model delete`, `skill delete`, `mcp-server delete` are removed with no alias (DO9). They answer "unknown command" with a pointer to `robotelos delete KIND NAME`. Today `removedCommands` (`runtime/app/cli/promptcmds.go:235-255`, applied in `command.go:109-112`) answers only `create` and `update`; it must also answer `delete`.
- **Parity test.** `TestEveryAuthoringRPCHasExactlyOneCLICommand` (in `modelcmds_test.go:184`) maps the Delete RPCs through `platformCommandForMethod` (`platformcmds.go:117-139`, command table at :194-247). The four Delete RPCs map to `delete KIND`.
- **Callers to move** (found by grep on the branch): `runtime/app/cli/platformcmds_integration_test.go:491, 628, 731, 854`; `promptcmds_test.go:140`, `skillcmds_test.go:116`, `mcpservercmds_test.go:229`; `platformcmds.go` tables above; the command help strings in `promptcmds.go:183`, `modelcmds.go:216`, `skillcmds.go:168`, `mcpservercmds.go:292`. The lock tests in `runtime/internal/controlplane/platformapi/locking_*` name operations with the old command strings (`locking_constraints_test.go:21-28`, `locking_parity_integration_test.go:379-411`); whether they need changing is not checked. No doc page names these delete commands (checked for `*delete*` in `docs/` and `site/`).

## Acceptance
Run: `go test ./runtime/app/cli -run 'TestDelete.*' -count=1`, `go test ./runtime/app/cli -run TestEveryAuthoringRPCHasExactlyOneCLICommand -count=1`, `go test ./runtime/app/cli -count=1`, `make test-integration` (PostgreSQL through Testcontainers), `./scripts/check.ps1`; CI runs `make check`.

1. Given a stored prompt, when `robotelos delete prompt NAME --yes` runs, then it prints `prompt/NAME deleted`, and a following `robotelos get prompt NAME` (once #219 lands) or `prompt show` reports it missing. Integration against PostgreSQL, for each of the four kinds.
2. Given a stored model, when `robotelos delete model NAME` runs on a non-terminal without `--yes`, then it refuses, names `--yes`, and the model is still stored. *(negative)*
3. Given a terminal, when `delete` runs without `--yes` and the answer is no, then nothing is deleted. *(negative; test with an injected terminal check, not by hand)*
4. Given a model that an agent release uses, when delete runs with `--yes`, then the server refusal is shown, the message says to archive, and the model is still stored. *(negative)*
5. Given a version that moves between the read and the delete, when delete runs, then the conflict is reported, nothing is removed, and the message names the stored version. *(negative; fake that returns a version conflict)*
6. Given a prompt name in two scopes, when delete runs without `--scope`, then it is refused and names `--scope`; with `--scope` only that prompt is deleted. *(negative for the first part)*
7. Given no such name, when delete runs, then it is an error; with `--ignore-not-found` it exits 0. *(negative for the first part)*
8. Given the old commands, when `robotelos prompt delete ...`, `model delete`, `skill delete` or `mcp-server delete` runs, then it answers "unknown command" with a pointer to `robotelos delete KIND NAME`, and removes nothing. *(negative)*
9. `TestEveryAuthoringRPCHasExactlyOneCLICommand` passes with the four Delete RPCs mapped to `delete KIND`.
10. `archive` and `unarchive` for models and MCP servers still work (existing tests in `runtime/app/cli` pass).

## Related
- #219 (open, filed first): get for the same four kinds; shares the exact-name lookup; not a blocker.
- #184, #188, #189, #190 (open): the apply slices for these kinds.
- PR robotelos/robotelos#187 (open): the branch with the lookups this reuses.
- MA-DECL-10 (delete for Prompt) and MA-DECL-15 (delete for Model, Skill, McpServer).



## #225 cli: an Agent file names its model, prompt, personality, skills and sub-agents

Labels: enhancement, cli
URL: https://github.com/robotelos/robotelos/issues/225

## In plain words
An agent file names what it uses instead of pasting version IDs. Today `robotelos apply -f` takes the model, prompt, personality, skills and sub-agents of an agent as raw IDs, so a person has to look them up and paste them. After this change those fields accept names. At each apply a name resolves to the current version of that model, prompt, personality or skill, or to the published release of the sub-agent of that name. A name that does not exist, matches twice, or names an archived model is refused before anything is written, and the message names the field and the name. The output shows which version each name resolved to. IDs that work today keep working.

Why: the declared-resources plan needs agent files that people can read and write by hand, and that a later `get` can produce. We would notice it working when an agent file with names applies the same stored spec as the same file with IDs, and a second apply reports `unchanged`.

## Detail
- Code today (checked on branch `feat/219-get-kinds`, not yet on robotelos `main`): the agent file struct and `parseAgent` in `runtime/app/cli/platformcmds.go` (struct ~370-398, parser ~409-461) pass `spec.model`, `prompt`, `personality`, `skills` and `subAgents` to the server unchanged as `model_version_id`, `prompt_version_id`, `personality_version_id`, `skill_version_ids` and `sub_agent_release_ids` (platform.proto:241-262). Only `servers[]` take names, resolved by `resolveServerPins` (`runtime/app/cli/resources.go` ~305-335).
- Existing lookups to reuse: `findModel` (`modelapply.go:153`, exact name, includes archived), `findPrompt` (`promptapply.go:132`, refuses a name in two scopes), `findSkill` (`skillapply.go:149`), `agentOf` (`platformcmds.go:307`, exact name, UUID-shaped input is taken as an ID). These come with the open PRs #187, #188 and #189.
- Name or ID: the CLI already treats a UUID-shaped string as an ID (`uuidPattern`, `platformcmds.go:283`). This issue uses the same rule for every reference. A name that is UUID-shaped cannot be written; it is refused with that reason.
- Personality is a prompt whose type is `personality` (`prompts.proto:79`, `platform.proto:246`). `findPrompt` does not filter by type, so the personality lookup must add the type filter (`prompt_type`). Not checked: whether `ListPrompts` filters by type on the server.
- Scope: the file has no scope key per reference. An ambiguous prompt, personality or skill name is refused and the message lists the scopes that match. Whether a reference gets a scope key is an open question for the owner, not part of this issue.
- Sub-agent: the name resolves to the agent with `agentOf`, then to its newest release by number through `ListAgentReleases` (platform.proto:470, `order_by` defaults to oldest first). An agent with no release is refused.
- Archived: only `Model` (and `McpServer`) can be archived today (ROBOTELOS-AGENT-TASKS.md, D7/DO8). This issue refuses an archived model named in a file. Other kinds: no archive check, not checked whether they can be archived.
- Versions: a name without a version means the newest version at each apply (owner decision 2026-12-06, DO5). This applies to the new name references only. `servers[].version` keeps today's behaviour: a missing version keeps the held one (`runtime/internal/controlplane/agents/pins.go:191-194`).
- Refusal happens before any write: resolution runs before `UpdateAgentDraft` / `CreateAgent` in `buildApplyAgent` (`resources.go:240-302`), as `resolveServerPins` already does.
- Output: the apply line names the version each reference resolved to (one line per reference or one suffix per field; the exact format is for the builder).
- Size: the brief says S. I judge M: five reference kinds, a personality type filter, the release lookup and refusals before writes.
- Out of scope: server-side stored intent and the reference as written (MA-DECL-14, not built: the server keeps no record of a name); `name@version` syntax (MA-DECL-04); version lists for models and MCP servers (MA-DECL-03); MCP and UI forms (MA-DECL-32); `get agent -o yaml` (the next issue); diff and init.
- Risk: a name that changes meaning between two applies changes the agent. The output names the version each time so the change is visible. No secret is involved.

## Acceptance
Tests named here are to be written. Run with `go test ./runtime/app/cli -count=1` and `./scripts/check.ps1`.

1. Model by name: Given a model named `m1` with a current version, When an agent file names `spec.model: m1`, Then the stored draft holds that version and the output names it.
2. Prompt by name, personality by name, skill by name: Given each exists once, When the file names it, Then the stored draft holds its current version.
3. Sub-agent by name: Given an agent `a1` with two releases, When the file lists `a1` in `subAgents`, Then the newest release is stored.
4. Unknown name (negative): Given no model `nope`, When the file names `spec.model: nope`, Then apply fails naming `spec.model` and `nope`, and no draft is written (test against a fake client that records writes).
5. Ambiguous prompt, personality or skill name (negative): Given the name exists in two scopes, When the file names it, Then apply fails listing both scopes, and nothing is written.
6. Archived model (negative): Given model `m2` is archived, When the file names it, Then apply fails naming `spec.model` and `m2`, and nothing is written.
7. Sub-agent without a release (negative): Given agent `a2` has no release, When the file lists it, Then apply fails naming `subAgents` and `a2`.
8. ID still accepted: Given a file that carries a version ID in `spec.model`, When applied, Then it is stored as today.
9. Name-or-ID rule: Given a UUID-shaped string that is not an existing ID, When it is used as a model reference, Then it is treated as an ID and refused by the server as today (test documents the rule).
10. Nothing written on refusal: for each negative case above, the write calls on the client are zero.
11. Integration (PostgreSQL, `make test-integration` or `MASAIC_TEST_DATABASE_URL`): Given an agent file with names and the same file with IDs, When both are applied, Then the stored spec is equal; a second apply of the names file reports `unchanged` and the draft revision does not change.
12. Output: the apply line shows the resolved version for each name.

## Dependencies
- #187 (open, PR robotelos/robotelos#187, prompt apply; state checked today: open).
- #188 (open, model apply; state checked today: open).
- #189 (open, skill apply; state checked today: open).
- #219 (open, get for the four kinds; state checked today: open). Issue B depends on this issue.
- MA-DECL-14 (reference as written) is not built and is not needed for this issue.

Related: MA-DECL-19, 18 and the part of MA-DECL-05 that names the model (ROBOTELOS-AGENT-TASKS.md). Labels copied from #188: `enhancement`, `cli`.



## #226 cli: get agent writes an Agent file that apply reads unchanged

Labels: enhancement, cli
URL: https://github.com/robotelos/robotelos/issues/226

## In plain words
`robotelos get agent NAME -o yaml` prints the agent as an agent file, with names instead of IDs, so the output can be saved, edited and applied again. Today a person cannot read an agent back in the form `apply -f` takes, so an agent can only be recreated from memory. After this change the printed file applies unchanged: the apply reports `unchanged` and no new draft revision is written. Where the file cannot be written faithfully (an old model version, an ID with no name, stored guardrails) `get` refuses and names the field, instead of printing a file that would change the agent.

Why: the round trip is the proof that the file format and the stored agent agree. We would notice it working when `get agent NAME -o yaml | apply -f -` reports `unchanged` on a real account.

## Detail
- Depends on #225 (issue A, names in the agent file) and on #219 (`get` for Prompt, Model, Skill and McpServer). Both are open. This issue was checked against branch `feat/219-get-kinds`, not robotelos `main`.
- Today: `getAgent` (`runtime/app/cli/resources.go:805-817`) prints the Agent record only. `-o yaml` is refused for agents (the `get` dispatch at `resources.go` ~701 refuses it for kinds that are not written back; not checked line by line).
- Reverse lookup, current version only: Model, Prompt, Skill and McpServer carry `version_id` of their current version (`models.proto:129`, `prompts.proto:114`, `skills.proto:115`, `mcp_servers.proto:200`). `ListPromptVersions` and `ListSkillVersions` exist; `ListModelVersions` and `ListMcpServerVersions` do not (checked: no such RPC in `api/proto/robotelos/controlplane/v1/`). So an old model or MCP server version cannot be named; `get` refuses it (MA-DECL-03).
- Sub-agents: `ListAgentReleases` (platform.proto:470) gives release id and number; the printed reference is the release the draft points to.
- Servers: `servers[]` already has a `version` key (`platformcmds.go:363-367`); its value is a version ID, and apply passes it as the pinned version.
- `status` block: the printed file carries `status` (draft revision, current release number, changed since release). Apply does not accept it today: `parseAgent` decodes with `KnownFields(true)` (`platformcmds.go`, ~409-461), so a `status` key is refused. This issue must make apply accept and ignore `status`, and the issue states that as a required change.
- Guardrails: the draft holds `guardrails_input` and `guardrails_output` (platform.proto, fields 11-12). The file has no key for them. `get` refuses when any are stored (DO12). Apply keeps stored guardrails (`buildApplyAgent`, `resources.go:240-302`).
- Open question (owner decision, needed before the builder starts): how a printed reference is pinned. Facts: the agent file has a `version` key only for `servers[]`, and it holds a version ID. Model, prompt, personality and skills have no version key; sub-agents take release IDs. Under issue A a bare name follows the newest version, so a printed name would move on the next apply. Options:
  1. Print the version or release ID for every reference that has no version key. Apply already accepts IDs today and they stay frozen. No new syntax; names are not printed for those references.
  2. Add a `version` key per reference (new file syntax; needs a decision and a change to issue A).
  3. Print names and accept that a later newer version changes the agent on re-apply. This contradicts the owner decision that every printed reference is pinned.
  The owner chooses. The acceptance below is written for option 1 and needs a change for 2.
- Every printed reference is pinned to the version it has when printed (owner decision). Follow-newest is not preserved in the printed file until MA-DECL-14.
- Size: M (the brief). Reverse lookups for four kinds, a new yaml output, the `status` key, and refusals.
- Out of scope: MA-DECL-03 (version lists, old versions), MA-DECL-14 (stored reference), `diff`, `init`, `name@version` syntax (MA-DECL-04), release, rollout and evaluation yaml. `agent -o name` is in scope (acceptance 10).
- Also in scope: the `agents` list in yaml as `---` separated documents.
- Secrets: the printed file contains no credential or auth value; a test asserts this.

## Acceptance
Run with `go test ./runtime/app/cli -count=1`, the PostgreSQL integration tests (`make test-integration`), and `./scripts/check.ps1`.

1. Minimal round trip: Given an agent with a name and a model only, When `get agent NAME -o yaml` output is applied with `apply -f -`, Then apply reports `unchanged` and the draft revision does not change (integration, PostgreSQL).
2. Full round trip: Given an agent with model, prompt, personality, skills, servers with tools, sub-agents, temperature and runtime settings, When its output is applied unchanged, Then apply reports `unchanged` and the stored spec equals the one before (integration).
3. Status ignored: Given the output with the `status` block, When applied, Then the `status` block is accepted and not stored (negative case for a `status` key outside the block is still refused).
4. Newer version exists (negative): Given the printed file is taken, and then a newer prompt version is published, When the printed file is applied, Then it does not move the agent to the newer version (option 1) and the output says so.
5. Old model version (negative): Given the draft points at a model version that is not the current one, When `get` runs, Then it refuses naming `spec.model`.
6. ID with no name (negative): Given a reference whose ID resolves to no record, When `get` runs, Then it refuses naming the field and the ID.
7. Stored guardrails (negative): Given the draft has guardrails, When `get` runs, Then it refuses naming the guardrails and prints no file.
8. No secret: Given any agent with a model that has an auth config, When `get` prints the file, Then the output contains no `authConfig`, credential or token value.
9. List form: Given two agents, When `get agents -o yaml` runs, Then the output is two documents separated by `---`, and each applies unchanged.
10. `-o name`: Given an agent, When `get agent NAME -o name` runs, Then it prints `agent/NAME` only.

## Dependencies
- #225 (issue A, open, names in the agent file; filed today): this issue needs it.
- #219 (open): get for Prompt, Model, Skill and McpServer; state checked today: open.
- #187 (open, PR robotelos/robotelos#187, prompt apply, state checked today: open).
- MA-DECL-14, MA-DECL-03: not built; not needed for option 1.

Labels copied from #188: `enhancement`, `cli`. Related: MA-DECL-12, MA-DECL-04 (ROBOTELOS-AGENT-TASKS.md); DO5, DO8, DO12 (ROBOTELOS-AGENT-SDK-DESIGN.md).



## #227 control-plane: a prompt or skill name identifies one resource in its account

Labels: enhancement, control-plane
URL: https://github.com/robotelos/robotelos/issues/227

## In plain words
Today one account can hold two prompts with the same name, one as a team prompt and one as a personal prompt, and two members can each hold a personal prompt of the same name. A name then does not say which prompt is meant, so a command that uses a name must ask for a scope or refuses. After this change a prompt name is unique in its account, team and personal alike, and a skill name is unique in its account the same way. That is already the rule for agents. A second prompt or skill with a taken name is refused with the conflict the service already returns. The migration does not rename anything: if the account already holds duplicates, the migration stops and lists them, and a person decides what to rename.

Why: a name in a file, in an agent, or in a delete should identify one resource. We would notice it working when a name resolves without asking for a scope, and when creating a second prompt or skill with a taken name is refused in every surface.

## Detail
Checked on `origin/main` of robotelos/robotelos (not on a branch), unless marked.

**Today's rule.** `db/control/migrations/20261118340000_prompts.sql:82-84` drops `prompts_account_name_unique` (created in `20261117100001_control_plane_resources.sql:133`) and adds `prompts_team_name_idx (account_id, name) WHERE scope = 'team'` and `prompts_personal_name_idx (account_id, owner_user_id, name) WHERE scope = 'personal'`. Skills: `db/control/migrations/20261118350000_skills.sql:71-73`, the same pattern (original constraint at `20261117100001_control_plane_resources.sql:160`).

**Tests that pin today's rule.** `db/control/tests/prompts.test.sql:155-172` (a personal prompt may share a team name; another member's personal prompt does not collide) and `db/control/tests/skills.test.sql:163-174`. These change with the rule. Go tests: `runtime/internal/controlplane/prompts/prompts_integration_test.go` (`TestNamesAreUniquePerScope`), `prompts_edge_integration_test.go` (`TestScopesKeepTheirOwnNamesAndTheirOwnersApart`), and the skills equivalents.

**Precedent for account-wide names.** Agents: `agents_account_name_unique` (`20261117100001_control_plane_resources.sql:252`); `db/control/migrations/20261118370000_agents.sql:74-75` says team and personal agents share one space of names; `db/control/tests/agents.test.sql:142` asserts that another member cannot take a name held by a personal agent.

**Other kinds.** Models: `UNIQUE (account_id, name)` (`db/control/migrations/20261117110000_ai_models.sql:25`). MCP servers: `mcp_servers_name_unique` (`20261118360000_mcp_servers.sql:64`). Personas: per scope, like prompts (`20261122100000_test_fixtures.sql:44-45`). Channels: `workspace_channels` is unique per `channel_key` (`20261123150000_workspace_channels.sql:31`); it is a catalogue, not a named resource, so it is out of scope.

**Service.** `runtime/internal/controlplane/prompts/prompts.go:116-125` maps SQLSTATE 23505 to `ErrNameTaken` (`prompts/spec.go:22-23`, text "a prompt with this name already exists", wraps `core.ErrConflict`). `platformapi/platformapi.go:224` and `:287-290` turn a conflict into ABORTED. Skills: `skills/skills.go:137-145`, `skills/spec.go:24-25`.

**Duplicate copies.** `prompts.go:531-534` takes an advisory lock keyed on the scope and lists names `WHERE scope = $1`; `skills.go:548-551` does the same. The list runs under the row policy `prompts_select` (`20261118340000_prompts.sql`), which hides other members' personal names. Under an account-wide rule the list must see every name of the account, or a copy retries five times and fails. Not checked: that every connection that runs this list uses that policy role.

**CLI.** `findPrompt` (`runtime/app/cli/promptapply.go:132-160`) and `findSkill` (`runtime/app/cli/skillapply.go:149`) refuse a name held in two scopes. They are on branch `feat/219-get-kinds` and in open PR robotelos/robotelos#187 (branch `feat/184-prompt-apply`), not on `origin/main`. After this lands their two-scope branch can no longer be reached. Removing it is not part of this issue unless trivial.

**Migration.** A new forward-only migration in `db/control/migrations`. Applied migrations are immutable (`db/AGENTS.md`). Before the unique index is created, the migration finds every (account, name) pair held more than once across scopes and owners, and raises an exception that lists them (account, name, id, scope, owner). It changes no row.

**Row level security.** Unchanged. A unique index is not a row policy, so the existence of a name becomes visible across members (see the first owner decision).

**Out of scope.** Renaming (MA-DECL-21 and 22 decide that names become immutable; this issue leaves rename as it is). Automatic renaming of duplicates. The team and personal pin rule for agents (`docs/architecture/prompts-slice.md:74`). Personas and channels. New UI or MCP text beyond the existing conflict message.

**Risk.** A migration that refuses blocks the deploy until a person renames the duplicates. Creating the unique index locks the table for the build; the size of the tables in production is not checked. Rollback is forward-only: drop the new index in a new migration.

**Size.** M: one migration, the service change in prompts and skills (create, rename, duplicate), pgTAP and integration tests, and docs.

**Docs to update when built.** `docs/architecture/prompts-slice.md:28` and `:45`, `docs/architecture/skills-slice.md:27`, and MA-DECL-19 acceptance in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md:417` ("a name without scope resolves only if unique across visible scopes, else apply asks for the scope").

## Owner decisions open
1. **Which uniqueness.** Recommended: a prompt name is unique in the account, team and personal alike, and the same for skills (the agents rule). Consequence: a member cannot take a name that another member's personal prompt holds, and the refusal reveals that the name exists. The alternative keeps per-scope names; then `account + name` does not identify one prompt, and this issue does not deliver its goal. Who decides: the product owner.
2. **Kinds.** Recommended: prompts and skills each keep their own name space, so a prompt and a skill may share a name. Who decides: the product owner.
3. **Duplicates found by the migration.** Proposed: the migration stops and lists them; nothing is renamed silently, and a person renames them with the existing rename. Who decides: the product owner.

## Acceptance
Each line runs against a database from `make test-integration` (which includes `runtime/internal/controlplane/prompts`, `skills`, `platformapi`, `runtime/internal/pgtap`) unless stated. The test names are for the builder.

1. **Migration stops on duplicates (negative).** Given a database in which one account holds a team prompt `greeter` and a personal prompt `greeter`, When the control migrations run, Then the migration fails and its error names both ids, the scopes and the owner, and no row changes.
2. **One name per account for prompts.** Given a team prompt `greeter` in account A, When a member of A creates a personal prompt `greeter`, Then the create is refused with ABORTED and no row is written.
3. **Another member's personal name (negative).** Given member X holds a personal prompt `notes` in account A, When member Y of A creates a team prompt `notes`, Then the create is refused with ABORTED and the message is the same text as for a team clash.
4. **Other accounts are not affected.** Given account A holds `greeter`, When account B creates `greeter`, Then the create succeeds.
5. **Skills follow the same rule.** Cases 2 to 4 hold for skills.
6. **Rename onto a taken name (negative).** Given prompts `alpha` and `beta` in account A, When `beta` is renamed to `alpha`, Then the rename is refused with ABORTED and `beta` keeps its name.
7. **Duplicate finds a free name.** Given `greeter` (team) and `greeter-2` (a personal prompt of another member), When a member duplicates `greeter`, Then the copy is named `greeter-3`, and the copy succeeds.
8. **Row level security unchanged.** Given the existing policy tests in `db/control/tests/prompts.test.sql` and `skills.test.sql`, When they run after the change, Then every policy assertion still passes and only the name assertions changed.
9. **The surfaces show the conflict.** Given a prompt file (`robotelos apply -f`), an MCP prompt tool call and the UI create form each naming a taken name, When applied, Then each shows the service's conflict text and writes nothing. Verified by `go test ./runtime/app/cli ./runtime/internal/mcpapi -count=1`; the UI case is checked by hand (not checked how the UI renders ABORTED).

## Dependencies
- #184 (prompt file apply, OPEN; PR robotelos/robotelos#187, OPEN): holds `findPrompt`. Not a blocker; its two-scope branch becomes unreachable.
- #189 (skill file apply, OPEN): holds `findSkill`. Same.
- #225 (agent file names its prompts and skills, OPEN): acceptance 5 (ambiguous name) becomes unreachable. Not a blocker.
- #220 (delete by name, OPEN): benefits from unique names. Not a blocker.
- #219 (get, OPEN): not a blocker.
- MA-DECL-19 and MA-DECL-22 (`ROBOTELOS-AGENT-TASKS.md:413-417` and `:490`): MA-DECL-19 text changes when this lands. This issue does not depend on MA-DECL-22.



## #230 control-plane: no named resource takes a UUID-shaped name

Labels: enhancement, control-plane
URL: https://github.com/robotelos/robotelos/issues/230

## In plain words

Today a resource name can be any text that matches the naming pattern, including text shaped like an id, such as `3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b`. The agent file that #225 adds reads a UUID-shaped value as an id, so an agent that is named like a UUID would be read as a reference to some other resource. After this change every named resource refuses a UUID-shaped name, on create and on rename where rename exists. The refusal is one rule, used by every kind, and the message names the rule. The character rule does not change, and no existing name is renamed silently.

Why: a name must mean the resource it names, and an id must mean one resource. We would notice it working when creating a resource named like a UUID is refused in the command line, the MCP tools and the web UI with the rule named, and when a name that looks like an id is never read as an id.

## Detail

Checked on `origin/main` (commit 252235ab) unless marked. Shape of the rule today, per kind:

| Kind | Rule today and where it is enforced | Accepts a UUID-shaped name today |
|---|---|---|
| Agent | pattern and no `--`: `agents.ValidName` (`runtime/internal/controlplane/agents/agents.go:155`); DB `agents_name_format`, `agents_name_no_consecutive_hyphens` (`db/control/migrations/20261117100001_control_plane_resources.sql:248-249`); proto `platform.proto:350`, `:429` | yes |
| Prompt | proto `prompts.proto:70`; DB `prompts_name_format` (`db/control/migrations/20261118340000_prompts.sql:61`); no Go check | yes |
| Skill | proto `skills.proto:69`; DB `skills_name_format` (`db/control/migrations/20261118350000_skills.sql:53`); no Go check | yes |
| Model | proto `models.proto:79`, pattern `^\S(.*\S)?$` (spaces and capitals allowed); DB only length 1 to 64 (`db/control/migrations/20261118320000_models.sql:112`); no Go check | yes |
| MCP server | proto `mcp_servers.proto:155`, pattern allows capitals, dots and underscores; DB `mcp_servers_name_format` (`db/control/migrations/20261118360000_mcp_servers.sql:67`); no `--` rule | yes |
| Fleet | Go `nameFormat` and length 63 (`runtime/internal/controlplane/fleets/fleets.go:89`, `:136`) | yes (not in the brief; found while checking) |
| Account slug | proto `admin.proto:135`, pattern `^[a-z0-9][a-z0-9-]{1,62}$`; DB check in `db/control/migrations/20261124120000_platform_account_writes.sql:21`; the web form uses another pattern, `ui/app/admin/accounts/_lib/schema/admin-account.schema.ts:12`, with length 2 to 50 | yes (36 characters fit) |
| Environment | not a free name: DB `environments_name_valid` allows only `dev`, `stg`, `prod` (`db/control/migrations/20261117100001_control_plane_resources.sql:69`). The `platform.proto:350` and `:429` lines named in the brief are agent name fields | not applicable |
| Channel key | pattern `^[a-z][a-z0-9_]{0,62}$` (`api/proto/robotelos/controlplane/v1/channels.proto:51`, `runtime/internal/controlplane/channels/channels.go:278`, DB `workspace_channels_key_format`); no hyphen, so it cannot be UUID-shaped | no (no change needed) |
| Persona, mock user | test fixtures only: length 1 to 120 (`api/proto/robotelos/controlplane/v1/test_fixtures.proto:71`, `:109`; DB `personas_name_valid`, `mock_users_name_valid` in `db/control/migrations/20261122100000_test_fixtures.sql`) | yes |
| MCP binding | not built: no message in `api/proto` (ADR 0032 keeps it unbuilt) | not applicable |

Facts that shape the work:

- **Server-side enforcement is Go and DB, not the proto rules.** No Go source outside generated code on `origin/main` imports the validation library (`buf.build/go/protovalidate`), so the `buf.validate` rules are not evaluated by any interceptor in this repository. Not checked: whether a gateway outside this repository applies them.
- **The rule is not in the code yet on `origin/main`.** `core.IsUUID` exists (`runtime/internal/controlplane/core/core.go:103`) and no name check calls it.
- **The ambiguity is in the working tree, not on main.** On branch `feat/225-agent-names` (uncommitted), `isName` treats every UUID-shaped string as an id (`runtime/app/cli/agentnames.go:96`). This issue removes the need for that rule: once names cannot be UUID-shaped, the rule can be read without ambiguity.
- **The rule text is repeated.** `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md:53` is the only design document with the naming convention (checked by grep of `docs/` for the wording). The same wording is in the proto comments (`platform.proto:347`, `prompts.proto:68`, `skills.proto:67`, changed only with `make generate`), in the flag help (`runtime/app/cli/agentcmds.go:33`, `promptcmds.go:38`, `skillcmds.go:35`), in the MCP input schemas (`runtime/internal/mcpapi/agents.go:78`, `prompts.go:75`, `skills.go:59`) and in the agent error text (`agents.go:272`, `lifecycle.go:58`).
- **Rename exists today** for agents (`lifecycle.go:57` checks a new name) and for the other kinds whose update takes the same spec with a name. Not checked for each update RPC. Renaming in general is MA-DECL-21 and MA-DECL-22 in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md:490` (a task id, not an issue) and is out of scope here.
- **Existing data is not checked.** The project is greenfield (assumed, not verified). A query must run before enforcement. Personal prompt and skill rows are hidden from other members by row-level security, so the query must run as a role that sees every row:

```sql
SELECT 'agents' AS kind, id, name FROM agents WHERE name ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
UNION ALL SELECT 'prompts', id, name FROM prompts WHERE name ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
UNION ALL SELECT 'skills', id, name FROM skills WHERE name ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
UNION ALL SELECT 'ai_models', id, name FROM ai_models WHERE name ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
UNION ALL SELECT 'mcp_servers', id, name FROM mcp_servers WHERE name ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
UNION ALL SELECT 'accounts', id, slug FROM accounts WHERE slug ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$';
```

  Table names are from the migrations listed above; not run. If the query finds rows, nothing is renamed by the change (see owner decision 2).

- **Migration.** A DB check, if added, is a new forward-only migration in `db/control/migrations`, written to run twice as `db/AGENTS.md` requires (the existing name checks are listed by table, name and check in `20261118340000_prompts.sql:60-62`). It must not change a row.
- **Proto CEL.** A rule like `!this.matches('^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')` is the likely form in `buf.validate`. Not checked: not run with `buf`.

**Shared function.** One Go function in the controlplane core package (next to `IsUUID`) decides the rule, and every named kind calls it before writing. The character rule stays in each kind as it is today.

**Out of scope.** Renaming. A minimum length or a leading-letter rule. Changing the character rule of any kind. Name-or-id references in agent files (#225). Tool names in agent pins. Channel keys (cannot match). Any new UI text beyond the message the server returns.

**Size.** M: one function, one check per kind in Go, one migration with pgTAP tests if a DB check is added, the proto comments and docs, and tests.

**Risk.** A DB check on a table that holds a UUID-shaped name fails the migration until a person renames it. The check locks the table while it is built. Rollback is forward-only: drop the check in a new migration.

## Owner decisions open

1. **Account slugs and test fixtures.** Recommended: slugs are named resources and take the rule (they appear in web addresses); personas and mock users are test fixtures and do not. Who decides: the product owner.
2. **Existing UUID-shaped names.** Proposed: the migration stops and lists them, as in #227, and nothing is renamed silently; a person renames them. Who decides: the product owner.
3. **Proto rule.** Recommended: add the CEL rule to each proto as well, so the contract states it, after `buf` has been run on it. Who decides: the product owner.

## Acceptance

Each line runs on a checkout of this branch. The Windows command is the one from `AGENTS.md`.

1. **Shared rule refuses a UUID-shaped name.** Given the shared function, When it is given `3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b` and the same text in capitals, Then it refuses both. Run: `go test ./runtime/internal/controlplane/core -count=1`.
2. **Shared rule accepts names that are not UUID-shaped.** Given the shared function, When it is given `a1b2c3` and `abcdefgh-ijkl-mnop-qrst-uvwxyz012345` (36 characters, not in the 8-4-4-4-12 hex layout), Then it accepts both. Run: the command of line 1.
3. **Each named kind refuses on create (negative).** Given an account, When a create of an agent, prompt, skill, model, MCP server and account slug is sent with `3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b`, Then each is refused with the invalid-argument code, the message names the rule, and no row is written. Run: `go test -tags=integration ./runtime/internal/controlplane/agents ./runtime/internal/controlplane/prompts ./runtime/internal/controlplane/skills ./runtime/internal/controlplane/models ./runtime/internal/controlplane/mcpservers ./runtime/internal/controlplane/accounts -count=1` (set `DOCKER_HOST` as in `AGENTS.md` on Windows).
4. **Each kind refuses on rename (negative).** Given an existing resource of each kind that supports rename, When it is renamed to the UUID-shaped name, Then the rename is refused and the name stays. Same command as line 3.
5. **Command line, MCP and web UI show the rule.** Given a resource file with the UUID-shaped name, When `robotelos apply -f <file>` runs, Then the message names the rule and nothing is written. Run: `go test ./runtime/app/cli ./runtime/internal/mcpapi -count=1`. The web UI message is checked by hand (not checked how the UI shows the error).
6. **Other names are not affected.** Given names that matched before, such as `greeter` and `a1b2c3`, When they are created, Then they succeed. Covered by the success cases of line 3's command.
7. **Migration and pgTAP (only if a DB check is added).** Given the new migration, When the control database is migrated twice, Then it applies both times and the pgTAP suite passes. Run: `make test-integration`.
8. **Existing data is checked before enforcement.** Given the query in Detail run against a development database, When it returns rows, Then the owner decides what happens to them before the check is merged. Not runnable by the builder without a database; the result is posted on the issue.
9. **Whole build.** Run: `./scripts/check.ps1`, then `go vet ./runtime/...`.

## Dependencies

- #225 (OPEN, label `cli`): an agent file names its model, prompt, personality, skills and sub-agents. Not a blocker. Its uncommitted `isName` rule in the working tree is the ambiguity this issue removes.
- #227 (OPEN): prompt and skill names unique in the account. Not a blocker, but both change the name constraints of `prompts` and `skills` (`db/control/migrations/20261118340000_prompts.sql:82-84`, `20261118350000_skills.sql:71-73`). Their migrations must be ordered.
- MA-DECL-22 (task in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md:490`, not an issue): rename. This issue does not depend on it.



## #249 e2e: the two Rounds scenario tests pass in the coverage check on every open PR

Labels: bug, e2e
URL: https://github.com/robotelos/robotelos/issues/249

## In plain words

The coverage floors check of the CI workflow runs every Go test package, including the scenario tests. Two scenario tests for asking missing values in rounds (`TestRoundsFiveValuesAreOneRound`, `TestRoundsAValueThatWasCutAloneStillHoldsItsStep`) fail in that check on several open pull requests. Their pass or fail follows whether the pull request contains the fix that made their requests show the times (merged on main as 3cfd587, PR #186). The failing runs we checked are on heads that do not contain that fix. The one passing main run we checked contains it. So the red gate looks like a stale-base problem, not random timing. Nobody has yet shown that the tests pass on a pull request that contains the fix, under the load of a full run.

Why it matters: about 15 open pull requests show a red "ready to merge" gate because of this, so they cannot merge without a rerun.

The idea: confirm the cause on one pull request, then bring the open pull requests onto main, and show that the two tests pass repeatedly in the same check.

## Detail

Verified on origin/main (the head of the checked clone was 1f7f9e1):

- Both tests are in `runtime/internal/scenarios/rounds_test.go` (line 152 and line 283), with the build tag `integration`. The test world uses scripted planner, interpreter, chooser and narrator models, not a live model (`scenario_test.go`, `newWorldWith`). Eventual waits use a 60 s deadline in `approveUntil` (`rounds_test.go:37`), and the whole world has a 60 s context (`scenario_test.go:94`).
- `make coverage` (`Makefile:403-404`) runs `go test -tags=integration,devtools ./...`, so the scenario package runs in that check. Issue #180 says no `TestRounds*` test runs in CI; that is true for the integration job and the flake workflow, but not for `make coverage`.
- Job logs (verified with `gh api repos/robotelos/robotelos/actions/jobs/<id>/logs`): job 146118153426 (run 47657559211, main, commit f8d07dad, 2026-12-06) and jobs 146426066815 (PR run 47758123733, commit 2acb1252), 146455935316 (PR run 47766646011, commit b1e108c7) show the same two failures, at 22 s and 63 s (job 146132372118, PR run 47658992878, commit 9432e8e4, was not fetched), and the package line reports 950.9 s (job 146118153426), 942.5 s (job 146426066815) and 1141.4 s (job 146455935316). Durations of the other two runs are not checked.
- Commit 3cfd587 (PR #186, merged 2026-12-06 18:00 UTC, "Show the times in the Rounds test requests so the time guard accepts them") is an ancestor of origin/main. It is not an ancestor of f8d07dad, 2acb1252, b1e108c7 or 9432e8e4. It is an ancestor of e829f08, the main run 47785641646 (2026-12-07 09:00 UTC) whose coverage check passed.
- Issue #180 (closed 2026-12-06 18:00 UTC) describes the same two tests failing on main from the time rule in `runtime/internal/planning/taskplanner/grounding.go`; it was closed when the main package was green again. This issue is about open pull requests whose heads predate that fix.
- The job logs also contain engine lines "did not settle in 256 steps" (one occurrence in job 146426066815) and "sql: database is closed" (38 occurrences, between 06:02 and 06:16 UTC, before the failure line at 06:17). Not checked: which test emits these lines, and whether they cause the failures.
- Open pull requests named in the report (#154, #155, #159, #160, #235, #243) are all open; their mergeability states are UNKNOWN, DIRTY or UNSTABLE. Whether each one contains 3cfd587 is not checked.

Investigation direction (not a fix):
1. Check one failing PR head against main with 3cfd587 included, and see if the two tests then pass.
2. Check whether the same two tests fail on a commit before 3cfd587 when run alone (not checked).
3. Look for the source of the "database is closed" lines and check whether it is in the failing tests' window.

Out of scope:
- Changing the time rule in `grounding.go`, or the assertions in the two tests.
- Changing the CI gate itself, for example by moving the scenario package to another job. Separate issue if wanted.
- Rewriting the rounds tests.

Related: #180 (closed, same tests, main), PR #186 (merged, the fix on main), PR #145 and #127 (merged, earlier rounds work).

## Acceptance

- Given a pull request whose head contains commit 3cfd587 or a later commit of origin/main, when the coverage floors check runs on it, then the package line for `runtime/internal/scenarios` shows `ok` and neither test is reported as failed.
- Given that same head, when someone runs `go test -tags=integration -count=10 -run 'TestRoundsFiveValuesAreOneRound|TestRoundsAValueThatWasCutAloneStillHoldsItsStep' -timeout 30m ./runtime/internal/scenarios` (how the test database is provided is not checked), then all 10 runs pass.
- Given three consecutive coverage floors runs on open pull requests that contain 3cfd587 or a later commit, when they finish, then none reports these two tests as failed. (positive)
- Given a pull request whose head does not contain 3cfd587, when the coverage floors check runs on it, then it reports these two tests as failed. This documents the cause and is expected to fail until the branch is updated. (negative)
- Given the time rule in `runtime/internal/planning/taskplanner/grounding.go`, when the change is reviewed, then the diff does not touch it. (negative)

## Size

S. No code is expected if the cause is confirmed as stale bases. If the tests fail on a head that contains the fix, the work grows to M and needs its own triage.

## Risk

None to data. The gate of about 15 open pull requests stays red until the cause is confirmed.



## #258 booking: a cancelled table can be booked again with the same request

Labels: data-plane, e2e
URL: https://github.com/robotelos/robotelos/issues/258

## In plain words

Today a person who books a table, cancels it, and then asks for exactly the same table again is not booked. The second request is answered with the first booking, which no longer exists. The person believes the table is theirs; the restaurant has nothing.

The cause is that the provider is told the same idempotency key for the same step in one conversation. The provider remembers the first key and does not book a second time, even after the first booking was cancelled.

The idea: a capability can say which other capabilities it supersedes. A cancel supersedes the booking. When a cancel for the same resource sits in the ledger between two identical bookings, the second booking gets a new key and is made. Without such a declaration nothing changes, so the protection against a double booking from issue 56 stays in place for everything else.

This slice adds the cancel capability to the provider stub and the engine registry first, then the declaration and the key rule. The value is noticed when a person can cancel and rebook the same table and the provider shows one active booking at the new state.

This is a design-first item. The design note (docs/architecture/design-superseding-capabilities.md, not yet on main) needs owner approval before any code is written.

## Detail

Current state, checked on origin/main at 5081f572:

- The engine sets the key per step of a conversation: `idemKeyFor` in `runtime/dataplane/engine/engine.go:761-768` returns `<conversation>/<op key>/<12 hex of input digest>` for capability steps. The test `TestTheSameStepInTwoRunsOfAConversationHasOneIdempotencyKey` in `runtime/dataplane/engine/opkey_test.go` asserts that the same step with the same input gets the same key. That test is the PR 85 behaviour and must stay green when nothing supersedes.
- The provider stub registers only `restaurant.reserve`: `RegisterRestaurant` in `faultkit/providerstub/restaurant.go` (constant `RestaurantReserve`). It has no cancel. The server takes an idempotency key per call (`faultkit/providerstub/server.go:30, 54`); how it dedupes was not checked in this issue.
- The capability registry is `runtime/dataplane/capabilities/registry.go` on main (the function `restaurantReserve` at line 35 is the only restaurant entry). Note: a local checkout has a different path, `runtime/internal/capabilities/registry.go`; that path is not on origin/main and must not be used.
- `docs/PRD.md` section 3, invariant 6: every consequential external write has a stable idempotency identity; an ambiguous outcome stays `UNKNOWN`. The superseding rule must keep that: a released key only applies when a superseding step for the same resource is recorded.

Decisions already taken (owner, 2026-12-07):

- The engine does not hard-code how a changed wish is handled. Modify versus cancel-and-rebook depends on what the provider offers.
- Each capability has its own key, so a modification never collides with the booking.
- Specs judge the outcome (exactly one active booking at the new time), not the path.
- The release rule: a capability may declare which other capabilities it supersedes (for example `restaurant.cancel` supersedes `restaurant.reserve`). The key of a later identical step is released only when a superseding step for the same resource is in the ledger between the two.

Out of scope:

- Conversation rollover, which gets a new conversation id and books again (owner decision pending).
- How the agent chooses a changed wish.
- A modify capability.
- Any change to the key for a step that no superseding capability covers.

Dependencies:

- Issue 56 (https://github.com/robotelos/robotelos/issues/56, "double booking"), open. First slice merged in PR 85 (https://github.com/robotelos/robotelos/pull/85), merged 2026-12-04.
- The design note docs/architecture/design-superseding-capabilities.md: PR pending, not on main at the time of checking. Needs owner approval before code.
- The cancel capability in the stub and the registry is part of this issue, not a separate one.

Size: M.

## Acceptance

Scenario 1, cancel and rebook (positive):
- Given a conversation with a reservation for table X at 19:00 that is confirmed,
- When the person cancels it and asks for table X at 19:00 again,
- Then the provider records two reserve effects and one cancel effect, and exactly one booking is active at 19:00.

Scenario 2, repeated request without cancel (negative, PR 85 unchanged):
- Given a conversation with a reservation for table X at 19:00 that is confirmed,
- When the same request for table X at 19:00 is made again with no cancel in between,
- Then the provider records one reserve effect and the second request is answered with the first booking.

Scenario 3, cancel of another resource does not release (negative):
- Given a conversation with a reservation for table X at 19:00 and a reservation for table Y at 20:00,
- When the person cancels table Y and asks for table X at 19:00 again,
- Then the provider records one reserve effect for table X, and no new reserve effect is sent with a new key.

Scenario 4, a spec judges the outcome only:
- Given any spec of the cancel-and-rebook path,
- When the spec runs,
- Then it passes if exactly one booking is active at the requested time, and it does not assert which path (cancel then book, or modify) produced it.

Scenario 5, no superseding declared (negative):
- Given a provider with no capability that supersedes the reserve capability,
- When an identical step is repeated after any other step in the same conversation,
- Then the key is the same as before this change (PR 85 behaviour).

Each case is a failing test first, seen red, then green. Scenarios 1 and 3 run against the provider stub and the engine, with the engine ledger checked.

## Related issues and blockers

- #56 "booking: a repeated request in one conversation does not create a second booking": open. Parent of this work.
- PR #85 "Send the provider one key for the same step in a conversation": merged 2026-12-04.
- Design note docs/architecture/design-superseding-capabilities.md: pending, not on main. Blocks code.
- Cancel capability in the provider stub and the registry: part of this issue.



## #263 voice: a real LiveKit test call keeps what the agent said

Labels: e2e, voice
URL: https://github.com/robotelos/robotelos/issues/263

Blocked by: robotelos/robotelos#262 (merge first).

## In plain words

A voice test that fails today keeps the simulated caller's side of the call, but the real LiveKit person does not keep what the agent said. Once this is done, a test call recorded with both switches on also keeps the agent's voice, so a failed test can be heard from both sides.

The reason: the recording exists to show what really happened in a failed voice test, and the real person is the one path where the agent's side is still missing.

The idea: the real person hands the agent's audio to the recorder, as the simulated caller's person already can, with the time each part arrived. It stops handing it over when the call ends.

## Detail

- The contract is on PR #262 only, not on main: `AgentAudioSink` and `SetAgentAudioSink` in `voice/caller/recording.go` (lines 25-30 on the branch). The caller sets it once, after `Join` and before any `Speak` (`voice/caller/caller.go`, lines 194-196 on the branch). `joined` is set at the same point, so the recording's zero equals the timeline's zero.
- Gap: `voice/livekit/person.go` does not implement it. The agent's audio is decoded in `OnTrackSubscribed` (line 59) and fed to `detectorSink.WriteSample` (line 50), at 16 kHz (`voice.STTRate`, line 63). The tap goes there, with the arrival time. The speech detector already gets these samples; one tap serves both.
- Stop: `Leave` (line 154) must clear the sink under the person's mutex, and the delivery must check it. The return value of `NewPCMRemoteTrack` (line 63) is discarded today, so the track is not closed by the person; the guard must not rely on the track stopping. `Hangup` calls `Leave` before it saves the recording (`caller.go`, `Hangup`).
- Decided by the owner (2026-12-07), to revisit if real recordings miss audio: `Join` waits `Settle` (1.5 s by default) before it returns, and the sink is set only after that. Agent audio in that window, for example a greeting, would be lost under the contract as written. Accept the loss and say so in the caller's README. Buffering from the track start is the alternative if it matters later.
- CI proof, which is partial: job `voice gateway` in `.github/workflows/ci.yml` (line 279 on the branch) installs libopus and libsoxr and runs `go vet` and `go test -race` with `-tags=voice_native` over `./voice/...`. It proves the code compiles and the new unit test runs. It does not prove a real call: the LiveKit tests in `voice/livekit` need `LIVEKIT_URL` and the key pair and skip without them, and job `voice chain` does not use the tag. The real-call check is therefore a local stack run, unless the owner adds a CI step.
- Test helper: `voice/lktest` (on the branch) starts a real LiveKit server in a container and needs a container engine. A fake room or track is the other option; the builder chooses. Test first: the sink test is seen failing before the change.
- Out of scope: the runner flag (robotelos/robotelos#211, B4); CI artifact upload (B5, not filed); the file names and the timeline format, which PR #262 sets; the simulated caller, which PR #262 already covers.

## Acceptance

1. Given `CALLER_RECORDING=on`, a local stack with the real LiveKit person, and a call started with `record: true`, when the agent speaks and the call ends, then the recording lists `agent: true`, `agent.wav` and `mix.wav` can be fetched, and `agent.wav` contains the agent's speech. (Local stack run; not part of CI.)
2. Given a fake track that delivers agent audio after `Join`, when the person's test runs under the `voice_native` tag, then the sink receives the samples at 16 kHz, and the arrival times never go back.
3. *(negative)* Given the sink was set and `Leave` has returned, when the track delivers more audio, then the sink receives nothing more.
4. *(negative)* Given a call started without `record: true`, when the agent speaks, then no sink is set, the recording is not written, and the existing voice tests pass unchanged.

## Related

- robotelos/robotelos#209 (OPEN): the B2 issue. It stays open until this is done, because its outcome includes the agent's audio. The B2b pull request says `Closes #209`.
- robotelos/robotelos#211 (OPEN, B4): the runner flag. Not a blocker.
