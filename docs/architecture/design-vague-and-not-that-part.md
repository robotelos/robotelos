# Design: vague answers and "not that part"

> Status: DRAFT for agreement | 2026-12-03 | V1 engine and agent path built (issue 44, 2026-12-11; owner decision: replace at once), see "V1 as built" below; V2 to V4, the interpreter cases and the live measure are not built. Code read on branch `fix/date-without-time` (`894e9d8b`). It builds on `design-partial-answers.md` and on the earlier proposal `design-unsure-and-decline-part.md` (PROPOSED, 2026-11-29, untracked in the main checkout), whose measurements decide what is not tried again here.

## 1. Why

A person does not answer a question field by field. They say "the time is fine, but not Friday", "no, make it 9", "in the evening", "a few of us". Today:

- **A kept value cannot be corrected, and the correction is dropped without a word.** After "at 8 pm" is kept, "no, 9, on Friday" gives a time for a field that is no longer asked. The interpreter is told only the open fields (`goalagent/obligations.go:51-68`), the answer is built from the open asks only (`obligations.go:170-177`), and a field that still waits in its step cannot be changed by name (`engine/answers.go:668-670`). The booking is made with 20:00.
- **A no to the confirmation ends everything.** A step whose day is in doubt waits for a yes like an approval (`behavior.go:80-84`). "No, at 9" is a reject: the step fails and the run stops as declined (`engine/engine.go:536-539`). The values the person may change are loaded only while a step question is open (`goalagent/agent.go:108-113`), so nothing offers the time to the interpreter at that point. The engine itself could take the change: a changed step is asked again in a new approval row (`engine/approvals.go:198-207`).
- **A vague value is asked again without limit.** A value that fails its check is not kept and is asked again with the constraint (`answers.go:709-727`). Nothing counts how often (`design-unsure-and-decline-part.md`, section 3.1, point 4).
- **A vague value made exact by the model is taken.** "In the evening" can come back as `19:00`. That is the guard of `design-time-nobody-said.md` and is not repeated here.

## 2. What was measured before, and what follows from it

From `design-unsure-and-decline-part.md` and `robotelos-agent/NOTE-OPEN-QUESTION-CASES.md` (`qwen3:8b`, k=3, two attempts):

- A new act `DECLINE_PART` was read in 0 of 27 runs. A new act `UNSURE` passed on seen wording (91%) and failed on fresh wording (46%), with regressions in both runs.
- A change while a value is asked passes 6 of 12; a no to a guess 3 of 3; a refusal of a part 3 of 6.

So this design adds **no new act**. The model keeps reporting values; code decides from state what a value means. That is the "one set-value command, also for corrections" of Rasa CALM (`learnings-rasa-and-planning.md`, first row of the table), applied where code can already tell: a value for a field that is kept is a correction.

Scope: the parts of one question or one offer (fields). Dropping a whole step ("no taxi, but keep the table") stays with the earlier proposal, section 3.3, whose mechanism is not designed.

## 3. What it does, in four slices

**V1: a kept value can be replaced.**
- The interpreter is told the kept fields of an open question as known values (name, description, kept value), the same way it is told changeable values of other steps.
- A value for a kept field replaces it, after the same check a first value gets. The version goes up, the instant and the message of the new value are stored. A value that fails its check replaces nothing; the kept value stays and the narrator is told the new one was refused and why.
- A message that gives a correction and the missing fields completes the question in one answer.

*V1 as built (2026-12-11):* `engine.KeepPart` takes `PartialAnswerRequest.Replace` (a kept field, not also in `Values`) and returns what was kept, replaced and refused (faults with the constraint) and the new version; `KeepPartial` keeps its signature. A correction is checked by `whyNotTaken` (the reasons behind `wouldTake`); the same value writes nothing; whether its time was shown is judged on the correcting words. A half of a kept `local-date-time` is completed with the other kept half, never with the day the planning knew. The message of a replaced value is recorded under `superseded` in the payload, so it changes nothing when delivered again. Nothing is corrected while an answer is pending. In the agent, a name that is no open field and fits exactly one kept field is a correction; with a complete answer the correction is made first and the answer names the returned version; a refused or pending correction answers nothing, and the `plan.needs_input` fact carries a `refused` member. Not built: the narrator wording that tells the person why (a prompt change that needs a measure with a model first); the person is not told yet that a correction waits behind a pending answer;  the interpreter is not told the kept fields (no `KnownField` widening; the cases of section 7 come first).

**V2: a guess that is refused without a new value is no longer offered.** (measured first, see section 7)
- A `CONFIRM` ask carries the planner's guess (`taskplanner/slots.go:146-147`). When the person rejects the guess and names nothing else, the ask becomes `MISSING` and loses `assumed`, so the narrator stops offering it.
- The signal is an entry with the field's name and an empty value. This is a new convention for the model and is kept only if it passes its marks.

**V3: a no with a value at the confirmation is a change, not the end.**
- While a step waits for the yes that confirms its values, the agent offers those values to the interpreter as changeable.
- A reject or an answer that carries a value for one of them is recorded as a change of that value (`engine.ChangeValues`). The engine revises the plan and asks for the yes again with the new value. A bare "no" still declines.
- An approval that the capability's policy requires is treated the same way for its input values. The decision itself is never changed by a value.

**V4: after two replies that filled nothing, stop repeating.**
- The open question counts replies of the person that neither kept nor replaced a value and were not a cancel or a new request. A message delivered twice counts once.
- At two, the next fact is `plan.input_deferred` (the name of the earlier proposal): what is still missing, the guess when there is one, and that the work waits until the question lapses. The narrator writes the message. The question stays answerable.

## 4. How

- V1: `Obligation.Kept()` (from `design-keep-after-refusal.md`) feeds `interaction.KnownField`. `PartialAnswerRequest` gets `Replace map[string]json.RawMessage`; `KeepPartial` applies it under the same lock and checks (`wouldTake`). The "kept before" shortcut (`partial.go:84-93`) compares the message id per field, so a redelivered correction is applied once. In `answerObligations`, a value whose name is a kept field goes to `Replace`; the completeness test counts open fields only, as today.
- V2: `KeepPartial` accepts `Rejected []string`; for a `CONFIRM` ask it rewrites the stored ask (reason and `assumed`). This is the first change of the stored `ask`, so an older engine still sees the field as asked: safe.
- V3: `agent.go:108-113` also loads `ChangeableValues` when exactly one confirmation or approval is open, limited to the steps that wait for it. In step 4 of `Reply`, a reject or answer whose values resolve to those names (`offeredName`) calls `ChangeValues` and records no decision.
- V4: a counter `unfilled` and the last counted message id in the wait payload, written by a small engine call from `stillAsking` and from the branch where nothing was kept. No migration.

## 5. What is not covered

- Dropping a step of the plan; "not sure" as its own reading (both measured and not passed).
- A correction of a value of a step that has started (refused today, `answers.go:536-537`; unchanged).
- Two open questions that keep the same field name in two goals: the qualified name rules of `fieldKey` apply unchanged and were not examined for corrections.
- Vague values that code could resolve ("this evening" as a range). Nothing is guessed.

## 6. Parity (CLI, MCP, UI)

| Surface | V1 to V4 |
|---|---|
| CLI (chat) | through the server; no new command |
| UI (`ui/`, through the SDK) | through the server; if the UI later shows kept values or the confirmation as a form, it must send a correction through the same engine calls |
| MCP | no path to step questions or confirmations today; unchanged |

## 7. Tests (red first) and live measure

- V1 scenarios: kept `time` 20:00, then "21:00 and Friday" books Friday 21:00 (today: 20:00, this is the red test); a correction alone replaces and asks only the rest; an invalid correction keeps the old value; redelivery; stale version; another responder; a correction while an answer is pending is not applied.
- V1 interpreter cases (new file `open-question-correct.json`, at least 10 corrections of a kept value and 6 answers that mention a kept value without changing it). Marks fixed before the run on `qwen3:8b`, k=3, two attempts: corrections read with the right field and value in at least 70% of runs; no committed case that passes 3 of 3 passes in fewer.
- V2 is measured before it is built: at least 10 rejected guesses without a new value, 8 with one. Marks: the empty entry in at least 70%, no invented value in any run, no regression. If it fails, V2 is dropped and the guess stays on offer.
- V3 scenarios: a step in confirmation, "no, at 9": the plan has 21:00, a new confirmation is open, the old row is closed, nothing was sent; a bare "no" declines as today; a value for a step that started is refused.
- V4 scenarios: two unfilled replies give `plan.input_deferred` once; a kept or replaced value resets the count; a redelivered message does not count.
- Live with `qwen3:8b`, 3 runs each: (a) "Please book a table for four.", "at 8 pm", "no, 9 pm, on Friday", "yes"; (b) the same up to the confirmation, then "no, at 9", "yes"; (c) "hmm", "not sure" and then "Friday at 8". Report bookings made, values booked, and questions asked per run.

## 8. Risks

- V1 widens what a small model is told (known values beside open fields). The same widening made answers worse when open work was shown beside a question (`agent.go:146-149`: 4 of 16 against 15 of 16). This is the main risk and the reason the interpreter marks come before any engine work is merged.
- V3 turns a no into a change when the model attaches a value the person did not say. The new confirmation shows the value, so the person can still say no.
- V4 can stop repeating too early for a person who is thinking aloud. The question stays answerable.

## 9. Open questions for the owner

1. V1: replace a kept value at once (proposed), or ask "20:00 or 21:00?" first?
2. V3: also for approvals required by policy, or only for the date confirmation?
3. V4: is two the limit, and should the deferred message offer the guess?
4. If the V1 interpreter marks fail on `qwen3:8b`: stop, or try the larger reply model of `design-reply-reading-model.md` for turns with a question open?
