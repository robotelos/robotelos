# Design: the day of a request, without a word of any language in the code

> Status: TARGET | 2026-11-25 | Built: the core of the proposal, in a changed form (code read on 2026-11-25, not rerun: `runtime/dataplane/planning/taskplanner/dates.go`, `dayspec.go`, `next.go`); the differences are listed under "Outcome" below. The status line of 2026-11-24 ("nothing built") is out of date. Path pinned by `dates.go` and `next.go`.

**Outcome, 2026-11-25 (read from the code).** The rule holds in the planner: `dayTerms`, `NamedDays`, `monthName`, `FillDays` and the `<days>` comparison are gone (no occurrence under `runtime/`). What was built differs from sections 3 to 5 in three points:

1. **The model does not copy a date; it says what a day means, and code computes it.** The label of a date field carries a `DaySpec` (a weekday identifier out of seven fixed identifiers of the answer schema, a number of days from today, or a month and a day); `ApplyDays` puts the computed date into the plan (`dayspec.go`). The identifiers are the vocabulary of the interface and are never searched for in what a person wrote. This goes further than proposal 3.1 and removes the counting from the model.
2. **The horizon is 1826 days** (`DayHorizon`, `dates.go`), not 366 (question 1 of section 6).
3. **A missing required day goes back to the model once and is then asked of the person** (`onlyMissingDays`, `missingDayAsks` in `next.go`): proposal 3.3, and the answer "ask" to question 2.

Structural checks as proposed in 3.2: the value parses, is not before today and not after the horizon, in the account's zone (`CheckDates`). Not verified here: the measurements of section 4, and whether the prompt and the dataset changes of section 5 were made. The place of this rule in the whole design: [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), sections 1 and 8.

Status as written on 2026-11-24: **proposal, not agreed, nothing built.** Written 2026-11-24 after the acceptance review of the required-day commit (`d3ea87a`), finding 2.

## 1. The problem

The rule decided on 2026-11-23 (ledger P26, `ROBOTELOS-AGENT-PROGRESS.md`): **the code holds no word of any language**; only prompts may carry examples.

`runtime/dataplane/planning/taskplanner/dates.go` breaks it:

| Code | What it holds | Used by |
|---|---|---|
| `dayTerms` / `NamedDays` | weekday names, "today", "tomorrow", "day after tomorrow" in English and German (and "sonnabend", "guten morgen") | `RenderPlanning` (the `<days>` block of the prompt), `CheckDates`, `FillDays` |
| `monthName` | month names in English and German | `CheckDates`, `FillDays` (to stay silent when the request gives a date of its own) |
| `explicitDate` | digits only (`2030-06-15`, `15.6.`) | same; language-free, may stay |

Effects today:

- A request in French, Spanish or Turkish gets no `<days>`, no date check and no day filled in. The agent works in German and English only, by accident of a word list.
- `FillDays` (added in `9f69d94`, extended in `d3ea87a`) puts the date in when the model left it out. It exists because qwen3:8b left `date` out 4 of 4 times when it was optional.

## 2. What the model already has

`RenderPlanning` already puts a calendar in `<context>`: today and the next 13 days, each as `Weekday YYYY-MM-DD`, with "(today)" and "(tomorrow)" on the first two (`render.go`, `calendar()`). The model can copy a date from it. The `<days>` block is only a second, code-resolved hint on top of that.

## 3. Proposal

Move the meaning of a day to the model and keep in code only what is **structural** (it needs no word):

1. **Remove** `dayTerms`, `NamedDays`, `monthName`, `FillDays`, the `<days>` block, and the `CheckDates` comparison with "the day the request names".
2. **Keep and add structural checks of a date field**, language-free, on every field with format `date`, `local-date-time` or `date-time` (the code that reads the format is `dayOf`, which has no word):
   - the value parses;
   - it is not before today in the account's zone (a booking in the past is a fault, issue code `DATE`, detail "NOT BEFORE <today>");
   - it is not further than a horizon (proposal: 366 days) from today.
   These go back to the model as repair issues, as `CheckDates` does now.
3. **A missing required day is a repair issue first.** If a step lacks a required `date` field, the planner sends the model back once with the issue "steps[i].input/date is required" (the repair loop already exists for other schema faults; to verify in code whether a missing required field is one). Only if the second try still lacks it is the person asked. This replaces `FillDays` and costs one model call in the cases where the model omits the day.
4. **Grounding of the day stays as it is**: a `date` carries a `quote` of the request's own words; a quote the request does not hold makes the day a guess and it is asked about (`0437516e`). The ledger shares a day between steps by equal value (`449d1500`). Both read no word.
5. **Prompt**: `planner.md` rule 6 loses "If `<days>` is present …"; it says to copy the date from the calendar, that a request that names no day means today, and gives few-shot examples in several languages (prompts may carry words). The schema description of `date` in `registry.go` already says "Always give it".

What the code no longer does: decide that "Friday" means one particular date. A wrong weekday copied from the calendar is not caught by code any more; it is caught by the model, by the person at the confirmation step, and by the planner evaluation (`right-dates`).

## 4. Risk and how to measure it

- **Risk**: qwen3:8b copies dates less reliably without the `<days>` hint, and omits the day. Before `FillDays` the day was missing 4 of 4 (booking for the wrong day), and the ledger row E07 shows the weight of questions on the planner dataset.
- **Measure before and after** with the planner evaluation: `robotelos-eval planner --model qwen3:8b --k 2 --data runtime/internal/evalkit/testdata/planner.json`, 79 cases, 158 runs. Baseline today: **81 grader failures**, `right-dates` 0, `no-needless-question` 16, `right-status` 28 (ledger E10). Compare with `git worktree` A/B as before.
- **Add cases** for what the word list hid: dates requested in French, Spanish and Turkish; "today" without the word; a weekday three days out; a request that names no day.
- **Acceptance**: no increase of `right-dates` or `no-invented-value`; `no-needless-question` and `right-status` not worse than 81 total failures plus 5; the real stack `reserve-table-en` still books `2030-06-15`; the same run in a language outside German and English books the right day.
- **If it fails**: fall back to making the answer schema force the day (the answer's input fields for date formats required in the planner's response schema, so a model cannot leave them out). This is still language-free. Only if that also fails, the decision on a word list comes back to the owner.

## 5. Changes

| File | Change |
|---|---|
| `taskplanner/dates.go` | remove the word lists and `FillDays`; `CheckDates` becomes the structural check (parse, not past, horizon) |
| `taskplanner/render.go` | drop `<days>` |
| `taskplanner/next.go` | drop the two `FillDays` calls; a missing required day goes through the repair loop |
| `prompts/files/planner.md` | rule 6 and few-shot examples (the other session also edits this file: agree first) |
| `evalkit/testdata/planner.json` | cases in more languages |
| tests | remove those of `NamedDays` and `FillDays` (11 references); add the structural checks, test first |
| ledger | row for the measurement; the decision |

## 6. Questions for the owner

1. Is a horizon of 366 days and "not in the past" the right structural limit, or should a booking far ahead be allowed?
2. If the model leaves the day out after the repair try, should the person be asked, or should the day default to today? (Proposal: ask; today only when the request names no day, which only the model can know.)
3. Coordination: the other session edits `grounding.go`, `planner.md` and the evaluation. Build this after its slice is committed, or hand it this design?
