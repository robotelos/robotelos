# Design: no booking at a time nobody said

> Status: DRAFT for agreement; the answer side (section 4, "Answers"; issue 42) IMPLEMENTED 2026-12-11 | 2026-12-03 | The planner side is issue 36 (closed). The rest of this status line is the state of 2026-12-03. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run. **The record of the booking itself (card `task_748f7f61`) was not available: the id is in no file of this checkout, and the dev database was not read.** The cause below is established as a path the code leaves open, not as the path this run took.

## 1. Why

The card: a table was booked for 2026-12-01 at 19:54, from a message of 2026-11-30 that named no time. A booking at a minute like 19:54 is not a default anyone chose. It is the kind of value a model writes when it has a clock in front of it.

## 2. How a time can appear (verified in code)

There is no default time and no clock in code that fills a value: `knownDay` never assumes today (`engine/dateanswer.go:173-185`), and the planner's placeholder for a missing value is labelled `default` and is meant to be asked and never sent (`prompts/files/planner.md:19`, `taskplanner/slots.go:111`; P4 below is the exception). The time comes from a model, and code lets it through in four places:

| Path | What is unguarded | Where |
|---|---|---|
| **P1: the planner, a time field** | The planning call shows the clock to the minute: `now: 2026-11-30 19:54 (Monday)` (`taskplanner/render.go:76-80`). `restaurant.reserve` has `time`, a string of format `local-time` (`capabilities/registry.go:44`). A value labelled `user` or `derived` is `FILLED` (`slots.go:102-104`). The grounding check holds only days of format `date` to a quote in the request, and only numbers to their digits (`taskplanner/grounding.go:47-57, 179-187`). A time is a string and is checked by neither. The prompt forbids inventing a time (`planner.md:17, 24`); nothing enforces it | "Book a table for four tomorrow": day from "tomorrow", `time: "19:54"` labelled `derived`, no question, booked |
| **P2: the planner, a date-and-time field** | `dayFields` is format `date` only (`grounding.go:183`), so a `local-date-time` value (`reminder.create.at`) is not even held to a quote. `ApplyDays` replaces the day and keeps whatever time the model wrote (`taskplanner/dayspec.go:130-136`) | a reminder at the minute of the call |
| **P3: an answer** | The interpreter may write a `time` for a plain field beside a date (`goalagent/obligations.go:93-94`), and nothing compares it with the person's words. Only a day can be in doubt and be asked back (`dateanswer.go:73-77`); a time never is | "on Friday" answered to a question for day and time, and the model adds a time |
| **P4: more than five missing values** | `planAsks` cuts the questions to `MaxQuestions` = 5 (`taskplanner/answer.go:37`, `taskplanner/next.go:319-321`), and the engine marks open only the fields in that list (`engine/planning.go:118-128`). A sixth missing value is not open, and its step is sent with the planner's placeholder. No test covers the cut | by reading, not run. A placeholder is a value such as 00:00, so this does not explain 19:54. The red test and the fix are in `design-long-plans.md`, B2 |

P1 fits the card exactly if the message was sent at 19:54 local time on 2026-11-30; that is not verified. The guard is the same whichever path it was.

Not the cause, checked: the step is not sent with a placeholder while a value is open (`behavior.go:225-231`), a kept partial value is never invented by code (`engine/partial.go:128-134`), and a lapsed question stops the run instead of sending (`engine/engine.go:405-406`).

## 3. What it does

**The rule: a time of day is taken without asking only when the person's words show it in digits.** Anything else is a guess, and a guess is asked back with the value on offer, exactly as a number nobody wrote is today (`grounding.go:14-18`). Code reads no word of any language; it compares digits.

- A time `HH:MM` is shown when the text has a run of digits equal to the hour, in 24-hour or 12-hour form (19 or 7 for 19:00), and, when the minutes are not 00, a run equal to the minutes. "at 7", "19:30", "7 pm" are shown (what is built is `taskplanner.TimeSaid`, see "Built for every language" below). A run that is part of the day's quote (the 5 of "on the 5th") does not count.
- A time that is not shown ("at noon", "in the evening", "in two hours", or nothing at all) becomes `LOW_CONFIDENCE`: the plan is adopted with the field open, the person is asked to confirm, and the value the model wrote is offered. One extra question for a worded time is the price; a booking at a made-up minute is not possible.
- A date-and-time field is held to both rules: its day to the quote, its time to the digits.
- In an answer the same test runs against the words of the answering message. A time that is not shown puts the step in doubt, and the step waits for a yes that names the composed value, as a doubtful day does.
- A counter records every time that equals the clock of the call to the minute and is not shown: the signature of this card.

**Built for every language (issue 129, 2026-12-24).** `taskplanner.TimeSaid` (`timequote.go`) is the one rule for the planner, for the reference of a changed booking, and for answers. It replaces `TimeShown`, whose list of English words ("pm", "o'clock", "half past") read one language better than all others. The owner's rule: neither code nor a check holds a word of any language. The model reads the time; code compares digits:

- A time with a colon in the message ("19:30") is its own proof.
- Any other needs the quote the model gave for it. The quote is in the message, and its numbers are one hour (24-hour or 12-hour form) and the minutes, if there are any, and nothing else. "um 19 Uhr", "at 7 pm", "à 20h15", "19時" and the digits of other scripts are shown. "von 15 bis 17 Uhr" has two hours and is asked back when one time is wanted.
- An answer has no quote. All its words are the quote, so a number that nothing explains leads to a question.
- A number that another number or a day holds is that value's: the people ("für 7"), the day of the month with the month and the year written beside it ("am 5.12.", "8月5日"), the days from now ("in 3 Tagen"). It counts for the time only when the words hold it once more ("für 7 um 7").
- Some numbers are taken only when another one is left for the time, because the words may not write them at all: the date a weekday stands for ("Samstag, den 20., um 19 Uhr", but "Samstag um 20 Uhr"), one or two days and whole weeks from now ("in 2 Tagen um 19 Uhr", but "übermorgen um 2"), and another time given together with this one ("von 10 bis 11 Uhr" for a start and an end).

What this costs: a time in words only ("um halb acht", "at noon") is asked back once with the time on offer, in every language alike, English too. So is a day and an hour that are the same number, said once ("am 5. 12 Uhr" for the 5th of December), and an answer whose people in words are as many as the hour ("seven people, at 7").

What it does not catch, because only a reader of the language could: digits that are right and read wrongly. "Halb 8" taken for 20:00, "um 7 Uhr abends" for 07:00, "in 2 Stunden" for 14:00, "Freitag, den 8." for 20:00, "in 2 Tagen" for 14:00, the 7 of "gate 7" for 19:00 when the model quotes it for the time. The digits are there, so these pass; the approval of a booking and the message that a reminder is set name the time.

## 4. How

- `taskplanner/grounding.go`: `timeFields(def)` (format `local-time`, and the time half of `local-date-time`); in `ClassifySlotsFor`, a filled time field with a source other than `default` that fails `TimeSaid` becomes `SlotLowConfidence`. `dayFields` gains `local-date-time` for the quote rule. No change to the answer format and none to the prompt.
- The existing path does the rest: `planAsks` turns the slot into a `CONFIRM` ask with the value (`slots.go:146-147`, `taskplanner/next.go:228-231`), the engine opens the question, the narrator asks.
- Revisions use the same check with the request of the revision (`next.go:174`).
- Answers (IMPLEMENTED, issue 42): `ObligationAnswerRequest` and `PartialAnswerRequest` have `Words`, the text of the message; `goalagent` fills them from the message (`firstText`), and the ANSWER command stores them (`words`, absent when empty). The command id does not change. `composeDates` returns doubt for a time that `taskplanner.TimeSaid` does not find in `Words` (`Obligation.timeInDoubt` in `engine/dateanswer.go`); `applyAnswerCommand` marks the step for confirmation on doubt (`if doubt && !step.Approval`), so the step waits for a yes that names the composed value. The rule runs for every format that holds a time: a `local-time` string, or a `local-date-time` string or day-and-time object. A zoned `date-time` string is not judged (the planner's `timeFields` skips it too): `TimeSaid` never matches a zoned value, so judging it would ask for a yes on every answer. The time of the guess on offer (a `CONFIRM` ask's `Assumed`) needs no words, since a yes turns into the guess; only its time part is compared, seconds dropped, so "yes, but Saturday" keeps the guessed time on another day. A kept value stores `unshown: true` when its time was not shown (`keptValue.Unshown`, omitted when false); when the question completes, a kept time is judged by that flag, never by the words of the completing message. A command recorded without `Words` (older gateway), and a value kept before the flag existed, are judged as before: no time doubt.
- Telemetry: `robotelos.planner.time_equals_clock` through the existing instruments.
- First step of the build, before any code: read the planning Operation of the card's run and note the label and quote of `time`. If the time was not the model's, this design is wrong and is revised.

## 5. What is not covered

- A time the model reads wrongly from real digits ("7" as 19:00 for a breakfast). The digits are there; only the person can correct it.
- A wrong day with a real quote: unchanged, see `DESIGN-TYPED-DATE-ANSWERS.md`.
- Free text and names. Only numbers, days and now times are held to the request.
- Hiding the minute of the clock from the planner. It is needed for "in two hours", and a prompt change needs its own measurement.
- A time in a change given beside an answer (`Changes`, "step.field", `changeTexts` in `goalagent/obligations.go`) and a value changed through `ChangeableValues`: only its day is judged (`changedDaysInDoubt`); its time is not held to the words. Not part of issue 42.
- Whether the "shown" flag of a kept time survives a correction of the kept value: issue 44.

## 6. Parity (CLI, MCP, UI)

| Surface | Change |
|---|---|
| CLI (chat) | through the server: one more question when a time is not in digits |
| UI (`ui/`, through the SDK) | the same messages; no interface change |
| MCP | work started through MCP is planned by the same code, so the same guard applies; no tool change |

## 7. Tests (red first) and live measure

- `taskplanner` unit, red today: an answer for "Book a table for four tomorrow" with `time: "19:54"` labelled `derived` and the call's clock at 19:54 gives a `CONFIRM` ask for `time` (today: no ask). The same for `reminder.create.at` with the time of the clock. Shown times pass: "at 7 pm" with 19:00, "19:30" and "um 19 Uhr"; "on the 5th at 7" does not let 05:00 pass; minutes need their own digits.
- Engine scenario, red today: the plan above books nothing until the person confirms; a scripted "yes" books 19:54, a scripted "at 8 pm" books 20:00.
- Engine scenario for answers: "on Friday" with a model that adds `time: "00:00"`; with `Words` the step asks for a yes, nothing is sent before it.
- Evalkit: the planner dataset gets cases without a time (4 capabilities, English), wanted status: a question for the time. A grader counts times not shown that were taken. Report how many committed cases with a worded time now get one more question; that number is the cost and goes to the owner before merge.
- Live with `qwen3:8b`, 10 runs: "Please book a table for four tomorrow." at a clock that is not on the hour. Count bookings made without a time said (wanted 0), questions asked, and `time_equals_clock`. Technical errors apart.

## 8. Known solutions used

- The predecessor's slot classifier, already the model for `slots.go` ("the model extracts, the system decides what is blocked", `slots.go:14-16`).
- Rasa checks typed slot values in code and rejects them with a re-ask, and does not trust the model's `confirmed` value in Mantle, which we noted we should not adopt (`learnings-rasa-and-planning.md`).
- State and checks held by code raise task success most for small models (Hudeček and Dušek, arXiv 2304.06556, read in full for `STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md`).

## 9. Risks

- More questions: every worded time is confirmed. Measured as above.
- Measured on the answer side (issue 42): of the existing scenarios, one needed an extra yes. It said its time in German ("morgen um 9 Uhr"), which the English-only marker rule does not read; its input is now English. On `evalkit/testdata/interpreter.json`, 8 of 26 cases with a wanted time get one more yes: 5 German ("um 9/17/20 Uhr", "um acht Uhr früh", "um Viertel nach zehn") and 3 worded English ("ten past four in the afternoon", "half two in the afternoon", "8 in the evening"). The owner accepted this cost (2026-12-11). Issue 129 widened the shared rule for planner and answers together (section 3): of the 8, the German ones with digits are no longer asked, and "8 in the evening" is not either. Not covered here: a time in `Changes`/`ChangeValues` beside the answer, the format `date-time` with a zone, and the flag across a correction of a kept value (issue 44).
- A request full of other numbers can show the hour by accident ("for 7 people" and a made-up 19:00). The check lowers the rate and does not reach zero; the counter and the live run show what is left.
- An older gateway sends no `Words`: answers are judged as today until both sides are deployed.

## 10. Open questions for the owner

1. DECIDED 2026-12-24 (issue 129): the quote must be in the request and hold the digits of the time. The question was: strict rule (digits or a question, proposed), or also accept a time whose quote is in the request and differs from the day's quote? The second asks less and lets "book a table" pass as the quote of a time.
2. Should every booking whose capability is not cheap to get wrong ask for a yes that names day and time, whatever the grounding says? It would have stopped this card too, at one question per booking.
3. Can the run behind the card be read (database or trace), so that the first step can confirm the path?
