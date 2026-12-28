# Design: keep the part of an answer that is valid

> Status: TARGET | 2026-12-02 | Built: the engine keeps valid partial values on the open question (`runtime/dataplane/engine/partial.go`); the goal agent calls it. Verified: scenario tests with a scripted interpreter, the tests, vet and lint of the touched packages (a full `make check` stopped at an unrelated substrate test, see the pull request), and live runs with `qwen3:8b`. Both orders book live with `qwen3:8b` after the schema rule of section 5.

## 1. Why

A question can ask for several fields, for example a table booking asks `date` and `time`. The goal agent recorded an answer only when one message held every asked field. A reply with only one of them was thrown away, so "on Friday" and then "at 8 pm" never completed the booking: the person was asked again for both. The interpreter read both replies correctly; the loss was in the engine path.

## 2. What it does

- A valid value from a partial answer is kept on the open INPUT question (`given`, per field: the value as spoken, the time it was said, the message that carried it). Only fields still missing are asked again. A kept value changes only when a later message names its field (issue 44, `design-vague-and-not-that-part.md` V1): the new value replaces it at once after the same check as a first value (`engine.KeepPart` with `Replace`); a value that fails the check replaces nothing, the old value stays and the refusal with its reason is in the `plan.needs_input` fact (the narrator wording that tells the person is not built yet).
- The stored `ask` is not shortened. What is open is the `ask` minus `given`, computed when it is read. An engine from before this change reads the full `ask` and refuses a partial answer instead of booking a placeholder, so a rolling deploy is safe. Deploy the engine first: until then a partly answered question stays refused.
- Each value is checked on its own. A value that is not valid is not kept and stays asked; the answer reports which fields were kept.
- The question keeps its expiry and its responder. A partial answer from someone else is ignored. The question version goes up with each kept value. A late answer built on an older version is refused as stale.
- A kept day keeps the time it was said, so "tomorrow" stays the same day after midnight. A kept doubtful day is still asked back for confirmation after completion.
- If the completed answer is refused (invalid, change refused, incomplete), the kept values are dropped and the question is asked again as a whole.
- A question without a schema keeps nothing.
- No database migration: `given` lives in the existing payload.

## 3. Where it is used

Only the goal agent calls `engine.KeepPart` (`KeepPartial` is its older form, called by tests) (`runtime/dataplane/goalagent/obligations.go`). The Control API, CLI and UI get the behaviour through the server. MCP has no path to this answer.

## 4. What is not covered

- Reminders: day, then time of one `local-date-time` field. That is one field, not two.
- A kept value can be corrected since issue 44 (V1); the interpreter is still told only the open fields, so a correction is taken only when the model names a kept field on its own.
- A full answer and a partial answer that commit at the same moment: the full one is refused as stale and is not asked again; the question stays open until it lapses. Nothing is booked wrongly.
- A replan that replaces the question loses the kept values.

## 5. Live result and open limit

With `qwen3:8b` on the dev stack ("Please book a table for four."):

| Order | Result |
|---|---|
| "on Friday", then "at 8 pm" | asks only the time, then asks for confirmation; after "yes" the booking is made (4 December, 20:00) |
| "at 8 pm", then "on Friday" | before the schema rule: refused, because with only `date` open the model added `time: "00:00"` to the day and the refusal dropped the kept time. After it (2026-12-02): asks only the day, then asks for confirmation, and after "yes" the booking is made (2 of 2 runs; a third run ended in a TECHNICAL_ERROR, an inspect timeout on a cold model, and is not counted) |

The second order failed on `main` before this change too (the first reply was lost), so it is not a regression. The cause was the interpreter schema, which offered `time` for every date-format field (`runtime/dataplane/models/schemas.go`). The rule now: the member `time` is in the schema unless every open field has format `date` (`interaction.Request.AsksTime`). For a question whose open fields are all dates the cause is addressed; the second row now books.

Known limit: a date next to a plain or `local-date-time` field still gets `time` in the schema, because the plain field may hold a time. The model may still add a `time` to the date, and the engine refuses it as before.

## 6. Verification

Failing tests first (both orders ended with two asks and version 1; the function did not exist), then green: `runtime/internal/suites/scenarios/partial_answers_test.go`, `keep_partial_test.go`. They cover both orders to a booking, redelivery, a stale version, an expired question, a wrong responder, an invalid value, a day said before midnight, no overwrite, a refusal that restores the question, a pending answer, an old engine, a full re-answer and another account.
