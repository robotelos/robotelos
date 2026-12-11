# Design: the day, then the time, of one date-and-time field

> Status: DRAFT for agreement; the engine slice (section 9; issue 43) IMPLEMENTED 2026-12-11 | 2026-12-03 | The narrator (`missing` on the ask), the interpreter's view of the open field and the live measure are not built. The rest of this status line is the state of 2026-12-03: nothing is built. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run. It closes the first item of "What is not covered" in `design-partial-answers.md`.

## 1. Why

A reminder has one field for its moment: `at`, format `local-date-time` (`runtime/dataplane/capabilities/registry.go:97-100`). A person often gives the two halves in two messages: "Remind me to call the dentist", "tomorrow", "at 9".

Partial answers do not help, because they keep whole fields:

- `KeepPartial` takes a part only when fewer fields are given than asked (`engine/partial.go:145-147`). A question with one field has no part.
- The first half is recorded as a complete answer and refused: a date-and-time without a time is "a time is needed", one without a day is "a day is needed" unless a day is known (`engine/dateanswer.go:146-147, 153-166`). The refusal tells the person which half is missing (the reason travels in the constraint, `dateanswer.go:55-58`).
- The half that was said is then gone. "at 9" after "tomorrow" has no day to stand on and is refused again; the person must say both in one message.

What already works, so it is not rebuilt: when the first request names the day ("remind me tomorrow to call the dentist") and the model labels it, the question keeps that day (`namedDays`, `dateanswer.go:222-239`; `knownDay`, `dateanswer.go:175-185`), and "at 9" alone completes it. The gap is a day or a time said **in an answer**.

## 2. What it does

- A half of a date-and-time field that is valid on its own is kept on the open question: the day as the person said it with the instant it was said, or the time. The other half is asked, and only that.
- The second half completes the field. The date is composed from the kept day, counted from the instant it was said (so "tomorrow" stays that day after midnight), and the time.
- A half given again replaces the kept half of the same kind. A message that gives both is a complete answer, as today.
- A kept day wins over the day known from planning; a day in the completing answer wins over both.
- The question keeps its expiry and its responder. The version goes up with each kept half. A half from someone else is ignored. A half is not kept while an answer waits for the engine's decision.
- The narrator is told the half that is kept and the half that is asked (the `kept` list of `design-keep-after-refusal.md`, with `missing: "time"` or `missing: "day"` on the ask). It writes the question.
- A day in doubt is asked back as today. For a reminder a wrong date is cheap (`registry.go:104-105`), so no confirmation follows; for another capability with such a field it does.

## 3. How

- **Payload.** A new member `parts` in the wait payload, by field: `{"day": {...}, "time": "", "at": instant, "trigger": message id}`. It is not `given`: an engine from before this change reads `given` as "this field is answered", which a half is not. Such an engine ignores `parts`, asks the whole field and refuses a half as today. Rolling deploy is safe in both directions; deploy the engine first.
- **Keeping.** `KeepPartial` gets a second rule beside whole fields: an asked `local-date-time` field whose value is an object with exactly one of `day` and `time`, where the other half is neither kept nor known, is kept as a part after its own check (the day resolves in the question's zone, `DaySpec.Resolve`; the time is `HH:MM`). `admitsPart` allows one field of one asked when it is a half. The reply lists it as `Parts`, apart from `kept` fields.
- **Composing.** `Obligation.composeDate` (`dateanswer.go:136-171`) takes the missing half from `parts` before it looks at the known day: the kept day is resolved at its own instant, as `take` does for kept fields (`dateanswer.go:207-209`).
- **Goal agent.** `answerObligations` (`goalagent/obligations.go:167-214`) tries the complete answer first, as today. When the engine says it will refuse and the value is a half, it calls `KeepPartial` with it. The decision which of the two applies is the engine's: a new field `Half` on the receipt of `AnswerObligation` says so, and no command is recorded for a half.
- **Interpreter.** Nothing new in the schema: `day` and `time` are already offered for a date-and-time field (`interaction.Request.AsksTime`, `interaction/interpreter.go:177-179`), and `given` already builds the object from either (`obligations.go:83-100`). The open field shown to the model says which half is known, so that "at 9" is read as a time and no day is added.
- A refusal of the completed field drops the parts of that field (it is the refused field, `design-keep-after-refusal.md`, part A).
- No migration.

## 4. What is not covered

- A field of format `date` beside a field of format `local-time` (the table booking): two fields, covered by partial answers already.
- A correction of a kept half by a message that does not give that half again ("no, not tomorrow"): `design-vague-and-not-that-part.md`.
- A time said without a day when no day is ever given: the day stays asked. Today is never assumed (`dateanswer.go:173-174`).
- A replan that replaces the question loses the parts.

## 5. Parity (CLI, MCP, UI)

| Surface | Change |
|---|---|
| CLI (chat) | through the server |
| UI (`ui/`, through the SDK) | through the server; a form that sends both halves at once is a complete answer |
| MCP | no path to this answer, as before |

## 6. Tests (red first) and live measure

Scenarios with a scripted interpreter (`runtime/internal/scenarios`), red today because both orders end in two refusals:
- "tomorrow", then "at 9": one question for the time, then the reminder at 09:00 of the day after the first message.
- "at 9", then "tomorrow": one question for the day, then the same.
- the day said at 23:58 and the time at 00:02: the day counted from 23:58.
- a half delivered twice; a stale version; an expired question; another responder; a half while an answer is pending.
- a second day replaces the first; a full answer after a kept half uses the answer.
- an invalid half ("at 25:00") is not kept and is asked with its reason.
- an engine without the change, given a payload with `parts`, asks the whole field and books nothing wrong.
- a capability where a wrong date is not cheap: the completed field asks for the yes.

Unit: `composeDate` with a part for each half; `KeepPartial` accepts one half of one field and refuses two halves as a part.

Interpreter cases (existing `when-*` families in `evalkit/testdata/interpreter.json` plus 6 new "only a time" and 6 "only a day" replies to a date-and-time question): the model writes only the half that was said. Mark fixed before the run: no committed case that passes 3 of 3 passes in fewer. `design-reply-reading-model.md` records that four `when-*` cases with "only a time" fail 3 of 3 on `qwen3:8b` with a wrong value; they are the base line.

Live with `qwen3:8b`, 3 runs per order: "Remind me to call the dentist.", then the two halves in each order. Report questions asked, reminders created and their `at`.

## 7. Risks

- The small model adds the missing half itself ("at 9" becomes tomorrow 09:00 or today 09:00). A day the answer gives is in doubt only where a wrong date is not cheap, so for a reminder it would be taken. This is the same harm as `design-time-nobody-said.md` and is closed by its answer-side guard; build that first.
- Two ways to keep (`given`, `parts`) in one payload. Kept small: `parts` only for date-and-time fields, read in one place.

## 8. Decisions of the owner

1. A kept day against the day known from planning: the day said last wins. Agreed. Agreed 2026-12-11 (as built): it contradicts the known day, so the completed field is asked back as an answer's day that contradicts it is (`dayInDoubt`).
2. Where a wrong date is cheap, the composed date is not said back before the reminder is created; the result message names it (`engine/saiddates.go`). Agreed.

## 9. As built (engine slice, 2026-12-11)

Built in `runtime/dataplane/engine` (`dayparts.go`, `partial.go`, `dateanswer.go`, `answers.go`) and `runtime/dataplane/goalagent/obligations.go`. Differences from section 3:

- **Routing.** There is no `Half` field on the receipt of `AnswerObligation`. The goal agent asks the exported pure predicate `Obligation.LeavesHalf(values, at)` before it records an answer: true only when a value is one half of an asked `local-date-time` field, valid on its own (a time `HH:MM`; a day that resolves in the question's zone), and the other half is neither kept nor known. Such a message goes to `KeepPartial`, never to `AnswerObligation`. An invalid half ("at 25:00") is not one, so it is still recorded as an answer and refused with its reason. A half that completes the field (the other half is kept, or the day is known) is an answer.
- **Keeping.** `KeepPartial` keeps the half in `parts` (`{"day": {...}, "at", "trigger"}` or `{"time": "HH:MM", "at", "trigger", "unshown"}`) and never lists it among the kept fields it returns, so the field stays asked. `unshown` is recorded for a time half as for a kept time (issue 42). A half delivered again by the same message is found by its trigger before anything is replaced and before the version goes up, so the day keeps the instant of its first delivery. A half of the same kind from another message replaces the kept one.
- **Composing.** `composeDate` takes the missing half from `parts`: the kept day resolved at its own instant, the kept time as it was kept. A kept day is a day the person said: it is compared with the known day (`dayInDoubt`), and is not itself a known day, so where a wrong date is not cheap the completed field asks for a yes. A kept time that was `unshown` asks for a yes.
- **Refusal.** Agreed 2026-12-11, differs from section 4: a refusal that names the field drops its part, unless the refused answer gave only the other half: "tomorrow", "at 25:00", "at 9" keeps the day and makes the reminder. A refusal that names no field of the question drops every part, as it drops every kept value.
- **Two fields.** In a question that asks another field too, the half that completes a kept part is kept as the composed date-time, and the part is dropped.
- **Known limit.** A message delivered again after a newer half has replaced its half is no longer found by its trigger, so it would overwrite the newer half. A redelivery of the latest message is safe.
- Not built: `missing` on the ask for the narrator, the open field shown to the interpreter, the interpreter cases and the live measure of section 6.
