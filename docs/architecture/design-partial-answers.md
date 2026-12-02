# Design: keep the part of an answer that is valid

> Status: TARGET | 2026-12-02 | Built: the engine keeps valid partial values on the open question (`runtime/internal/engine/partial.go`); the goal agent calls it. Verified: scenario tests with a scripted interpreter, `make check`, and a live run with `qwen3:8b` for one order of two. Not met: time first, day second (section 5).

## 1. Why

A question can ask for several fields, for example a table booking asks `date` and `time`. The goal agent recorded an answer only when one message held every asked field. A reply with only one of them was thrown away, so "on Friday" and then "at 8 pm" never completed the booking: the person was asked again for both. The interpreter read both replies correctly; the loss was in the engine path.

## 2. What it does

- A valid value from a partial answer is kept on the open INPUT question (`given`, per field: the value as spoken, the time it was said, the message that carried it). Only fields still missing are asked again. A kept value stays and is not overwritten by a later message.
- The stored `ask` is not shortened. What is open is the `ask` minus `given`, computed when it is read. An engine from before this change reads the full `ask` and refuses a partial answer instead of booking a placeholder, so a rolling deploy is safe. Deploy the engine first: until then a partly answered question stays refused.
- Each value is checked on its own. A value that is not valid is not kept and stays asked; the answer reports which fields were kept.
- The question keeps its expiry and its responder. A partial answer from someone else is ignored. The question version goes up with each kept value. A late answer built on an older version is refused as stale.
- A kept day keeps the time it was said, so "tomorrow" stays the same day after midnight. A kept doubtful day is still asked back for confirmation after completion.
- If the completed answer is refused (invalid, change refused, incomplete), the kept values are dropped and the question is asked again as a whole.
- A question without a schema keeps nothing.
- No database migration: `given` lives in the existing payload.

## 3. Where it is used

Only the goal agent calls `engine.KeepPartial` (`runtime/internal/goalagent/obligations.go`). The Control API, CLI and UI get the behaviour through the server. MCP has no path to this answer.

## 4. What is not covered

- Reminders: day, then time of one `local-date-time` field. That is one field, not two.
- A kept value cannot be corrected, and the narrator is not told what was kept.
- A full answer and a partial answer that commit at the same moment: the full one is refused as stale and is not asked again; the question stays open until it lapses. Nothing is booked wrongly.
- A replan that replaces the question loses the kept values.

## 5. Live result and open limit

With `qwen3:8b` on the dev stack ("Please book a table for four."):

| Order | Result |
|---|---|
| "on Friday", then "at 8 pm" | asks only the time, then asks for confirmation; after "yes" the booking is made (4 December, 20:00) |
| "at 8 pm", then "on Friday" | not met: with only `date` open the model adds `time: "00:00"` to the day, the engine refuses a date with a time, and the refusal drops the kept time |

The second order failed on `main` before this change too (the first reply was lost), so it is not a regression. The cause is the interpreter schema, which offers `time` for every date-format field (`runtime/internal/models/schemas.go`). Open design question: offer `time` only when a `local-date-time` field is open, or ignore a time on a date-only field.

## 6. Verification

Failing tests first (both orders ended with two asks and version 1; the function did not exist), then green: `runtime/internal/scenarios/partial_answers_test.go`, `keep_partial_test.go`. They cover both orders to a booking, redelivery, a stale version, an expired question, a wrong responder, an invalid value, a day said before midnight, no overwrite, a refusal that restores the question, a pending answer, an old engine, a full re-answer and another account.
