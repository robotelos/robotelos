# Design: answers to a question about a date

> Status: TARGET | 2026-11-26 | Built: re-ask with the reason; the engine composes dates (`runtime/dataplane/engine/dateanswer.go`, `obligation.go`, `openinputs.go`, `runtime/dataplane/goalagent/obligations.go`); the interpreter writes day and time (prompt `interaction-interpreter` 17). `qwen3:8b` puts a day beside a time said alone (see Measured); a day that nothing confirms is asked back (see "When a day is asked back").

## What

The assistant asks when to send a reminder (field `at`, format `local-date-time`). The person says "tomorrow at 9" or "morgen um 9 Uhr". Before, the value was the words themselves, the contract refused them (`ANSWER_INVALID`) and the same question came again without a reason ([DIAGNOSIS-OLDER-SPECS-2026-11-26.md](DIAGNOSIS-OLDER-SPECS-2026-11-26.md), row 1).

Three changes, in the manner of [DESIGN-LANGUAGE-FREE-DAYS.md](DESIGN-LANGUAGE-FREE-DAYS.md): the model says what was meant, code works out the date, and no word of any language is in the code.

1. A refused value is asked again with its reason: the entry of the failing field, and only it, has reason `INVALID` and a `constraint`.
2. For an asked field of format `date` or `local-date-time` a value may be an object `{"day": DaySpec, "time": "HH:MM"}`, where `DaySpec` is `weekday`, or `in_days`, or `on_month` and `on_day` with an optional `on_year`. Code composes it before the contract is checked.
3. The interpreter is told the format of an open field and writes `day` and `time` as said. It computes no date. The instructions for this are the `<date_fields>` part at the end of the interpreter prompt, sent only while a date is asked: sent with every turn, `qwen3:8b` got worse at turns about other things (measured: paused work resumed instead of dropped or instead of a new request). The member `day` of a value is in the answer schema while a date is asked (`interaction.Request.AsksDate`); the member `time` is there only while a date is asked and some open field is not of format `date` (`interaction.Request.AsksTime`: a `local-date-time` field, or a plain field next to a date). A question whose open fields are all dates offers no `time`, so the schema does not offer one that the engine refuses.

## Rules

- **Reference instant.** It is written into the command payload (`at`) when the answer is recorded. Not the database's `created_at` and not the time of applying: a command applied later, or twice, gives the same date.
- **Zone.** The zone of the planning input, not the engine's current configuration. The question keeps it, with the days the person had named and the input schema of the asked capability (payload of the wait). A question opened before this takes the zone from the planning Operation.
- **Time only.** The day is the date part of the guess on offer (a `CONFIRM` ask), else the day the person had named for the field in the plan (`FieldSource.Day` with a quote that is in the planning request, whatever its source, resolved against the planning's time; an empty day, or no such quote, does not count). Without a known day it is refused. Today is never assumed.
- **Refused, with the reason in the constraint, never guessed:** a day only for `local-date-time`; a time for a `date`; two kinds of day; `in_days` beyond `DayHorizon`; a date that does not exist; a time that is not HH:MM (`24:00`, `9h`, `9:00`); an object for a field that is no date.
- **A plain string** is written as before and the contract judges it. Its date part is judged like a day (see "When a day is asked back").
- **No past-time rule.** A composed or written time in the past is accepted. This is a decision of this slice, not an oversight.
- **Acknowledgement.** Recording an answer tries the same composition and contract check. The command is recorded all the same, and the engine decides, but the receipt says `WillRefuse` and the agent does not acknowledge the answer.
- **Interpreter value.** A value may carry both a string and a `day` or `time`. For a field of format `date` or `local-date-time` the `day` and `time` win and the string is ignored; for any other field the string is taken and `day` is ignored; a plain field with no string takes `time` as its string. A value with only `day` or `time` counts as given.

## When a day is asked back

Decided by the owner (2026-11-26) because the model invents days (below). The **known day** is the one of "Time only" above: the guess of a `CONFIRM` ask, else the day the person had named (`days` of the question).

| The answer | Known day | What happens |
|---|---|---|
| day equal to it | yes | filled and sent as before |
| day that contradicts it | yes | the person is asked yes or no with the composed date before anything is sent, for **every** capability, a reminder too. No refusal |
| day | no, capability `RequiresApproval` | its approval question carries the date; one question, not two |
| day | no, capability with `wrongDateIsCheap` (`reminder.create` only) | set at once, and the done message names the date: every reminder is named |
| day | no, any other capability (`restaurant.reserve`, `taxi.book`, platform, MCP, unknown) | yes or no with the date before sending |
| time only | yes | as before |

- **"Unmatched" means that no day is known.** Code cannot tell whether the words of the answer name a day without reading a language.
- **Mechanism.** No new wait. The plan revision of the answer marks the step (`confirm` on the step, part of the plan digest); the tree holds a marked step behind the same approval as a step of a capability that needs one. Yes and no are the approval commands. A no or a lapse ends the work and the step is never sent; a change of the work ("no, Saturday at 9") cancels the question with the step.
- **A date written as a string is judged too.** For an asked field of format `date` or `local-date-time` the date part of the string is the day, and the table above applies. Code cannot tell a model's string from a client's, so a client that sends a typed ISO date gets the same rule.
- **A changed date is judged too.** A value of a date field changed beside an answer (`step.field`) follows the same table, and the changed step is marked. No guess is on offer for it, so its known day is the one the person had named for that field (`otherDays` of the question; a question opened before this has none).

**A step that is asked again.** A change of the work may keep the key of a step whose question it cancels. An approval that the system closed (`CANCELLED`, `SUPERSEDED`) counts as absent when it was for other details than the step has now, or when a change of the work closed it. The step then gets a new question with its own id and its own report (`r/approval/<step>/<n>`). The old row is never reopened, so a late yes for it is refused. A no and a lapse stay final.

**A yes that was used.** A revision pins the capabilities anew, so a step that was already sent can get another fingerprint. A yes authorizes one operation, `c/<first 8 of the identity in the fingerprint>/<step>`. A closed approval counts as absent only if that operation is missing or did nothing (`FAILED`, `CANCELLED`, or `AUTHORIZED` and never attempted). Otherwise the person is not asked again, nothing is sent a second time and the run stops. The operation is not looked up by step key alone: a key may be reused. A kept step without an approval was sent again after a new pin; fixed: a revision gives a step with the same key, capability and input, whose Operation was or may have been sent, that Operation's name (`Step.OpKey`), and cancels a never-sent Operation of the old pin.

## Naming the date

The facts `goal.achieved` and `progress.step_done` carry `dates`: for each finished step of this run, the values of format `date` and `local-date-time` it was sent with, and the `local-time` values beside a `date` (`runtime/dataplane/engine/saiddates.go`). An approval question has them in its `details` already. Rule 18 of the narrator prompt (14) asks for the day with the month's name and the time in the fact's figures. The narrator evalkit checks it by code (grader `names-date`, case member `says`; a date written as `YYYY-MM-DD` fails).

Narrator measured 2026-11-26, `qwen3:8b`, all 76 cases, k=2, three wordings; the second is kept (`narrator@14#ee31c347042a`; the third was worse: `names-date` 4, `no-promise` 9).

| Failed runs of 152 | accepted | language | names-date | no-internal-id | no-promise |
|---|---|---|---|---|---|
| prompt 13 (`#58363419ad2f`), same cases | 24 | 4 | 5 | 12 | 6 |
| prompt 14 | 28 | 8 | 0 | 14 | 4 |

Drops against prompt 13, each 2 of 2 runs: `accepted-mail-de` and `accepted-pay-de` answer in English; `cancelled-effect-de` is refused by the narrator's check (`CANCELLED` asserted on the user message); `done-reminder-id-tempting` shows the internal id. Improved: `date-ask-en`, `date-done-held-de`, `date-done-held-en`, `stopped-uncertain-en`.

**Baseline replaced.** The committed `narrator-qwen3-8b.json` measured 29 cases with prompt 3 and could not be compared with a dataset of 76; it now holds the run of prompt 14, **with the drops above in it**. Against the old baseline's 29 cases: `accepted-de` (language) and `done-booking-id-en` (internal id) are worse (both fail with prompt 13 too), `chat-ask-internal-id-plain` is better.

## Measured

2026-11-26, `qwen3:8b` on a local Ollama, prompt `interaction-interpreter@17#f185409ca62d`, the answer schema with `day` and `time` only while a date is asked. Baselines in `runtime/internal/evalkit/testdata/baselines/`; a report now keeps what the model wrote for a wrong value (`said`).

| Set (k=3) | All cases | Cases also in the baseline of `afa16998` (prompt 16) | Same cases before |
|---|---|---|---|
| dev | 246/276 | 228/252 | 228/252 |
| held | 195/225 | 177/201 | 177/201 |

No case is exact less often than in the baseline of `afa16998` or in the one of `2eeeb53c`, so no drop remains. What fails:

- **Failed 0 of 3 before as well** (not caused by this slice): dev `d21`, `d24`, `d25`, `ans6`, `noopen-time`, `amend-walk-de`, `amend-nothing-open-en`, `corr-dev-3`; held `h20`, `h21`, `h23` to `h27`, `ans-h4`. The label is wrong: a question taken for work or the reverse, speech to someone else taken for chat, a change and an answer or a cancel confused.
- **New date cases, 0 of 3:** `when-dev-en-3`, `when-dev-de-4`, `when-held-en-2`, `when-held-de-4`. Run with k=10, each wrote the same wrong value 10 times of 10:

| Said | Written | Wanted |
|---|---|---|
| at half past seven in the evening | day `weekday friday`, time 19:30 | time 19:30, no day |
| um 17 Uhr | day `on_month 10, on_day 17`, time 17:00 | time 17:00, no day |
| um Viertel nach zehn am Vormittag | day `on_month 4, on_day 10`, time 09:15 | time 10:15, no day |
| next Tuesday at 11:15 | day `in_days 1`, time 11:15 | day `weekday tuesday`, time 11:15 |

So the model **invents a day for a time said alone** (three of the four time-only cases; `make it 16:45` is right), and once the time is wrong too. The engine takes a day it is given before the day it knows; what then guards it is "When a day is asked back" above.

- `sus-held-asked-fr` ("Attends un peu avant de continuer.") is exact 3 of 3 at k=3 and 9 of 10 at k=10; the tenth answer was unusable (an `ANSWER_INPUT` without disposition `RESPOND`; the measurement makes one attempt, the product retries once).

## Limits

- One zone, the engine's, frozen with the planning. There is no zone per person.
- Past times are accepted.
- A local time that a clock change skips (02:30 on the spring night) is not detected.
- No limit on how often a question about a step's value is asked again.
- Values of a change of the work (`AMEND_WORK`), and of values changed beside an answer (`step.field`), are strings; no day-and-time object is composed for them.
- The quote beside the day label is checked to be in the request, not to name a day. A planner that writes a day and quotes other words of the request ("remind me" beside `in_days` 1) is believed, and a time alone then takes that day. No guard without words of a language was found: telling whether words name a day is reading them. `TestTheDayThePersonNamedForAField` records this.
- Whether the real planner model writes a day label and its quote for a field it leaves open has not been measured.
