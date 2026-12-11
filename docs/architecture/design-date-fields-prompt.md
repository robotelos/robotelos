# Design: new date instructions for the message interpreter

> Status: TARGET | 2026-12-01 | Built: the prompt, the fix of section 3.1, the cases and the baselines, in a branch, not merged. Marks 1 and 2 passed and mark 5 failed (all three on the prompt before the fix); mark 3 is partly met (time only: not met); mark 4 passed with `GOFLAGS=-p=2`
> Code is described as on `origin/main` at `34c1f6d2` (the files named here are unchanged since `df36310f`). Measurements: ledger rows [E27](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) (experiment), [E28](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) (marks) and [E29](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md) (fix and live check).

## 1. Why

When a task asks "when?", `qwen3:8b` often adds a day the person did not say. The engine composes the date from what the interpreter returns.

A new text for the `<date_fields>` part of the prompt was measured on 40 new sentences (three runs each) and on the 16 committed date cases.

Robotelos's tests and quality goal are English, so the English share matters most:

| English only | today | new text |
|---|---|---|
| new sentences passed | 31/60 | 54/60 |
| day added to a time-only reply | 15/21 | 0/21 |
| said day missing | 2/39 | 0/39 |
| committed date cases passed | 18/24 | 24/24 |

German, for completeness: new sentences 33/60 to 48/60, committed 18/24 to 24/24.

**It did not pass the marks fixed for the experiment** (all languages together): a day was added in 3 time-only runs where 2 were allowed (all German), two replies that passed before failed every run, and the latency mark is not settled. The owner chose on 2026-11-30 to design its adoption anyway.

## 2. What the engine does with the answers that matter

Read from the code (`runtime/dataplane/engine/answers.go`, `dateanswer.go`, `taskplanner/dayspec.go`); not exercised live.

| Interpreter answer | Engine | Consequence |
|---|---|---|
| "today" **and** a day of a month ("9:30 in the morning on the 14th of December", English, new failure) | refuses `ANSWER_INVALID` | the question is asked again; nothing is booked. The same wording may fail again |
| day without a time ("am dritten Dezember um 15 Uhr", German, new failure) | refuses: a time is needed | asked again; nothing is booked |
| repeats the day already known | accepted, as if no day was given | no effect |
| adds another day than the known one (today's fault) | takes it and asks the person to confirm | an unnecessary or wrong confirmation question |
| adds a day when none is known (today's fault) | asks to confirm, except for capabilities where a wrong date is cheap, which accept it | there it can act on the wrong day |
| drops a said day while a day is known | uses the known day without asking | wrong date; the new text did this in no run |

The interpreter does not retry because a date is wrong. It runs at temperature 0, so the same wording is likely to be read the same way again.

## 3. Change

1. Replace the `<date_fields>` part of `runtime/dataplane/prompts/files/interpreter.md` with the measured text (appendix) and raise `version: 17` to `18`. Since the fix (3.1) the `@17` text is also kept, as `<date_fields_mixed>`.
2. Add the 20 English sentences of the new set to `runtime/internal/evalkit/testdata/interpreter.json`, set `held`. They have been seen, so they guard against regressions and are not new evidence. The "14th of December" one is included although the new text fails it.
3. Record the two baselines (`interpreter-qwen3-8b-dev.json`, `-held.json`) again. The committed ones are separate runs, not the runs of section 8: `interaction-interpreter@18#5f1dc7070a65`, k=3, attempts 1 (dev 92 cases, 252 of 276 runs exact; held 99 cases, 267 of 297).

No change to the answer schema, engine, API or storage. Go code changes only for the fix (3.1): the choice of the prompt part and one evalkit case field. The experiment code was never committed; its measurements are in [ledger row E27](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md).

**Reach:** the new text is sent only when every open value is a date field. A date field asked beside a value without a format gets the `@17` text, and a turn with no date field gets no date part: both send the same system prompt as at `34c1f6d2`. The rule applies to **every provider and model**, not only `qwen3:8b`. Only `qwen3:8b` (local Ollama, temperature 0) was measured; Azure and other models were **not**.

### 3.1 Fix: a time invented on a table question

**Fault.** A live check on 2026-11-30, with the new text sent for every date question: on a table booking the reply "on Friday" stored `"time":"00:00"`. The table's `time` is a value without a format in the interpreter's `OpenField`, and a `time` written on such a field is passed to the engine as its value (`runtime/dataplane/goalagent/obligations.go`). The live transcripts and stored commands are not in the repository.

**Rule.** `promptFor` (`runtime/dataplane/interaction/interpreter.go`) chooses per call:

| Open values | System prompt |
|---|---|
| all are dates | with the new date part (`<date_fields>`) |
| a date beside a value without a format | byte-identical to `34c1f6d2`: the `@17` text, kept as `<date_fields_mixed>` |
| no date | the date part is cut, as before |

`runtime/dataplane/interaction/dateprompt_test.go` fixes these system prompts by SHA-256 (constants `shaOnlyDates`, `shaDateAndPlain`, `shaNoDate`). When this design was measured, the one for "all are dates" was that of `@18#573ed7e004ad`, the prompt of section 8. The test now pins the hashes of the current prompt, version 19 (robotelos/robotelos#291 added rule 11a and a sentence to `CANCEL_WORK`); the date sections did not change, so the cases above still hold, but the measurements below are of `@17` and `@18` and were not repeated on `@19`.

**Cases.** Evalkit has a new case field, `noValueFor`: any value, day or time for a named field is wrong. Four held cases use it (`table-held-day-1` to `-4`). The dataset has 191 cases (dev 92, held 99).

**Marks of the fix and results** (`qwen3:8b`, local Ollama, temperature 0):

| # | Mark | Result |
|---|---|---|
| 1 | a mixed question sends exactly the base request | met: unit test on the system prompt; the diff changes no other part of the request |
| 2 | no dataset case worse | met. Each re-recorded baseline against the baseline at `34c1f6d2`: no case in both got worse; `when-dev-de-4`, `when-dev-en-3`, `when-held-de-4` and `when-held-en-2` went from 0/3 to 3/3. The base baselines do not hold the cases added here (for those, see mark 2 in section 8). Against the baselines of `@18` before the fix (not committed) no earlier case changed its pass count |
| 3 | table replies as with the base build, no invented time; the 4 new cases pass | met. 48 table replies (k=1) scored identical between the fixed and the base build, 0 invented times. The 4 new cases: 0/12 without the fix, 12/12 with it. Neither comparison is in the repository |
| 4 | `make check` passes | passed on 2026-12-01, exit 0, total coverage 91.3%, lint 0 issues, **with `GOFLAGS=-p=2`**. Two earlier normal runs failed on time limits in packages this change does not touch: `runtime/controlplane/internal/e2e` and `runtime/dataplane/conversations/postgres` in one, a database connect in `runtime/dataplane/gateway` in the other. The logs are not in the repository |
| 5 | live, table booking: "on Friday" adds no time | met on 2026-12-01: the next question asked only for the time. The transcript is not in the repository |

**Known weaknesses, kept.** Table questions get the base instructions. Of the 48 table replies, day only was right in 19/24, time only in 6/12 (a day was added in the other 6), day and time in 3/12.

**Found live, not caused by this change** (transcripts not in the repository):

- Table booking: after "on Friday", the reply "at 8 pm" is asked for the time again and the booking does not finish. A build of `34c1f6d2` gives the identical conversation.
- A taxi request ends in an internal issue (log: "the planner made the same fault twice"). The base build gave the same reply.

The live-check scenarios only count agent messages, so their PASS says nothing. The live results come from transcripts and stored engine commands.

## 4. Order of work (test first)

1. Branch from `origin/main`.
2. Add the cases; run them with today's prompt and record the failures (red). Red and green are runs against the live model: no Go test changes behaviour here, so `make check` alone cannot show them.
3. Change the prompt and version; run again (green).
4. Re-record baselines, `make check`, review. The fix of 3.1 also has Go unit tests.
5. One live check, then a draft pull request. No merge.

A planning note (`PLANNING-IMPROVEMENTS-TASKS.md`, step 24) says to agree changes to `interpreter.md` with the session that tunes prompts. Checked on 2026-11-30 before step 3: no running session, no open pull request and no uncommitted edit touched the file.

## 5. Pass marks, fixed before building

| # | Check | Mark |
|---|---|---|
| 1 | every dataset case with a date field, old and new prompt, same machine, three runs | no case committed before this change passes fewer runs with the new text |
| 2 | the 20 new English cases, 60 runs, counted by their ids from the report written with `--set held --out` | at least 51 (54 measured) |
| 3 | live, dev stack, English: time only with a day already known; day and time; the "14th of December" sentence | the first two end on the right date; the third books nothing on a wrong date |
| 4 | `make check` | passes |
| 5 | median latency of all dataset cases with a date field after the change (the committed ones and the 20 new), taken together; old and new prompt alternating, on a quiet machine | at most 25% slower |

If a mark fails, the change is not proposed for merge. Mark 5 matters: the experiment measured +27% on the new sentences (783 to 993 ms median, with other tests running during part of it) and -4% on the committed cases.

## 6. Parity

| Capability | CLI | MCP | UI |
|---|---|---|---|
| date instructions of the interpreter | not applicable (built-in prompt) | not applicable | not applicable |

## 7. Decisions

The owner accepted the three recommendations below on 2026-11-30.

1. **German words in the text.** The measured text names German words such as "morgen" and "abends", as today's text does less often. Recommended: adopt it exactly as measured and spend no further effort on German. Removing them would need a new measurement.
2. **Unmeasured providers.** Recommended: accept and say so in the pull request. The alternative is to measure on Azure first, which needs your access.
3. **Known regression.** The English "14th of December" reply gets worse (asked again). Recommended: accept it and keep the case visible. Changing the text again would restart the measurement.

Later on 2026-11-30, after being told that mark 5 failed (section 8) and that a failed mark means no proposal for merge, the owner accepted the slowdown and said to continue to a draft pull request. No merge.

On 2026-11-30 and 2026-12-01 the owner approved building the fix of 3.1 and accepted that the time-only live check (mark 3) is not met: draft pull request, no merge.

## 8. Results

Marks 1, 2 and 5 were measured on 2026-11-30: `qwen3:8b`, local Ollama, temperature 0, three runs, two attempts. Old prompt `@17`, new prompt `interaction-interpreter@18#573ed7e004ad`, which is **the prompt before the fix**, not the committed `@18#5f1dc7070a65`. They were not measured again on the final prompt; in particular **mark 5 was not re-measured**.

| # | Result | Numbers |
|---|---|---|
| 1 | passed | no committed date case passes fewer runs; the 16 cases: 36/48 to 48/48 |
| 2 | passed | the 20 new English cases: 54/60 (old prompt 30/60). Not passing with the new text: `when-held-said-09` (0/3 before and after) and `when-held-said-10` (3/3 to 0/3) |
| 3 | **partly met** | live. "on Friday at 5 pm" stored day friday 17:00 (passed); "uh, 9:30 in the morning on the 14th of December" stored 12-14 09:30 (passed); both run again on 2026-12-01 on the final build and passed. A time-only reply with a day given earlier: **not met** (asked again, for the ISO format), accepted by the owner. Transcripts and stored commands are not in the repository |
| 4 | passed on the final build | as mark 4 of the fix (3.1): 2026-12-01, with `GOFLAGS=-p=2` |
| 5 | **failed** | see below |

**Mark 5.** All 36 date cases, old and new prompt alternating.

| Run | Median, old to new | Change | Per round | p90, old to new | Counted |
|---|---|---|---|---|---|
| no build or test process seen before or after any round | 772 to 974 ms | +26% (limit +25%) | +24%, +25%, +32% | 920 to 1373 ms (+49%) | yes |
| earlier; other processes started during the later rounds | 916 to 1106 ms | +21% | +39%, +22%, +2% | not recorded here | no: the mark requires a quiet machine |

The rule for which rerun counts was set before the result of the rerun was seen.

**Mark 5 failed.** By section 5 the change is then not proposed for merge. The owner was told this and accepted the slowdown afterwards (section 7). The limit was not changed.

## Appendix: the text

The `<date_fields>` part, sent when every open value is a date (3.1). The prompt file holds the `@17` text after it, as `<date_fields_mixed>`.

```
<date_fields>
This part applies to a date field: an <open_value> with format="date" or format="local-date-time". For such a field, never write the date or a day into "value" and never compute a date: leave "value" empty ("") and say what the user said, in any language, in "day" and "time". A value has "field" and "value", "time" only if this turn names a time, and "day" only if this turn names a day.
Read the words in <input> only and answer two separate questions: do they name a day, and do they name a time? A day that was mentioned earlier in <conversation>, in a <known_value> or in a guess is not named by this turn.
These words name a day, also when a part of the day or a time is joined to them, so the value has "day":
- today or a distance from today: "today", "tonight", "this morning", "this evening", "heute", "tomorrow", "morgen" (tomorrow, alone or before a part of the day or a time; "morgens" is not this word), "übermorgen", "in five days";
- a day of the week, also inside a longer word such as "Dienstagnachmittag";
- a day of a month, such as "the 21st of April" or "am 9. Juni".
These words alone name only a part of a day, not a day, so the value has no "day": "morgens", "vormittags", "mittags", "nachmittags", "abends", "nachts", "in the morning", "in the afternoon", "at night". A clock time alone names no day either. Never fill "day" to make the value look complete.
"day" is one of three forms, chosen by the words the user used. None of the examples is a default:
- a distance from today ("today" and "tonight" 0, "tomorrow" and "morgen" 1, "übermorgen" 2): {"in_days":5};
- a day of a month: {"on_day":9,"on_month":6}, with "on_year" only when the user said a year;
- a name of a day of the week, always the English name, never a number: "next Saturday" is {"weekday":"saturday"}, "mittwochs" is {"weekday":"wednesday"}.
Never mix the forms. "time" is HH:MM on the 24-hour clock ("9" is "09:00", "6 pm" is "18:00", "a quarter to nine in the evening" is "20:45"). A time of day goes into "time", never into "value", also when it is all the user said. Leave out "time" when the user named no time or the format is "date". A field without such a format never has "day" or "time". If the user agrees to a guess="X", write "value":"X".
Examples for <open_value field="at" format="local-date-time">:
- "5 pm would suit me" is {"field":"at","value":"","time":"17:00"}
- "nachmittags um 14:10" is {"field":"at","value":"","time":"14:10"}
- "tomorrow afternoon at 3:05" is {"field":"at","value":"","day":{"in_days":1},"time":"15:05"}
- "heute Nacht um 23:50" is {"field":"at","value":"","day":{"in_days":0},"time":"23:50"}
- "Dienstagnachmittag um fünf" is {"field":"at","value":"","day":{"weekday":"tuesday"},"time":"17:00"}
Examples for <open_value field="date" format="date">, where there is never a "time" and "value" stays empty:
- "lieber Samstagabend" is {"field":"date","value":"","day":{"weekday":"saturday"}}
- "erst in fünf Tagen" is {"field":"date","value":"","day":{"in_days":5}}
- "the evening of May 2nd" is {"field":"date","value":"","day":{"on_day":2,"on_month":5}}
</date_fields>
```
