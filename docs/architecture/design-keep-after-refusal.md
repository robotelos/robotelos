# Design: keep what was valid after a refusal, and tell the narrator what was kept

> Status: PART A BUILT (issue 39), PART B BUILT (issue 41) | 2026-12-07 | Builds on `design-partial-answers.md`. Part A: `restoreKept(refused)` and `refusedFields` in `runtime/dataplane/engine`; tests in `runtime/internal/scenarios/keep_partial_test.go`. Part B: the `kept` list is in five facts (partial answer, a turn that answered nothing, re-ask after a refusal, reopening a question, the next round); prompt rule 19 (narrator@20); grader `no-reask`. Measured 2026-12-11 (qwen3:8b, set dev, k=3, 147 runs per arm): the three new cases passed 9 of 9 with and without the rule, so the model did not re-ask once `kept` was in the facts; the rule makes the reply name the kept value. Behavior without `kept` in the facts and the live booking dialog were not measured. The sections below are the original text of 2026-12-03. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run.

## 1. Why

Two faults remain after partial answers:

1. When a completed answer is refused, the engine drops every kept value, also those that were fine: `refuse` calls `restoreKept` for any mendable outcome while something is kept (`runtime/dataplane/engine/answers.go:362-368`), and `restoreKept` writes `given` as empty (`partial.go:192-194`). The person is asked for everything again although one value was wrong.
2. After a partial answer the narrator is told what is still open and not what was kept. The fact is built from `stillAsked` only (`runtime/dataplane/goalagent/obligations.go:215-223, 258-259`); the same holds for the repeat on a turn that answers nothing (`stillAsking`, `obligations.go:280-294`) and for the engine's own re-ask (`askAgain`, `answers.go:699-704`). The narrator can only know the kept value from the history, which it may ignore.

## 2. What it does

**Part A: restore only what was refused.**
- A refusal that names fields of the question (`ANSWER_INVALID` with `FieldFault` paths) drops the kept value of each named field that has one. Every other kept value stays and is not asked again.
- In the most common case nothing is dropped at all: "at 8 pm" is kept, the day that follows is refused, and the fault names `/date`, which was given in this answer and never kept. The time stays kept, only the day is asked, and the row is not written, so its version stays and the next answer fits it.
- A fault can also name a kept field: a kept value is composed again when the question completes (`dateanswer.go:209-211`). That value is dropped and asked again.
- A refusal that names no field of the question still drops all kept values, as today. That covers `ANSWER_INCOMPLETE`, `ANSWER_CHANGE_REFUSED`, an invalid change beside the answer (it carries no `FieldFault`, `answers.go:573-575`), and a fault whose path is a field the question never asked (the whole step input is validated, `obligation.go:221-227`).
- The question version goes up only when the row is written. A late answer built on an older version stays stale.

**Part B: tell the narrator what was kept.**
- Every `plan.needs_input` fact about a question that keeps values carries a `kept` list next to `ask`: field, description and the value in the form the contract uses (a day as `2026-12-04`, a time as `20:00`), not the day object the model wrote. The narrator writes the sentence; no wording is fixed in code.
- The list is in five places that speak about an open question: after a partial answer, on a turn that answered nothing, in the engine's re-ask after a refusal, when a question is reopened, and when the next round opens.

## 3. How

- `restoreKept(ctx, tx, o, refused []string)` rewrites `given` without the refused fields through `writeKept`, and returns the question with `Asks` as `asked` minus what is still kept. With nothing to drop it does not write. With no refused field of the question it drops all. The stored `ask` stays whole, so an engine from before this change still refuses a partial answer and still drops everything: a rolling deploy is safe in both directions.
- `refuse` passes the fields of `faults` it already holds (`answers.go:421-424`).
- `Obligation` gets an exported read, `Kept() []KeptField{Field, Description, Value}`. The value is composed from the kept raw value and the instant it was said, the way `take` does it (`dateanswer.go:202-215`), so "tomorrow" said before midnight shows the day that was meant.
- `reaskEntries` and `askEntry` stay. The three fact builders add `kept` when it is not empty.
- The narrator prompt gets one rule for `kept` (do not ask for it again; it may be named). This is a prompt change and is measured (section 6).
- No migration. `given` is in the existing payload.

## 4. What is not covered

- A kept value still cannot be corrected by the person: `design-vague-and-not-that-part.md`, slice V1.
- A replan that replaces the question still loses kept values.
- A full and a partial answer that commit at the same moment still end in `ANSWER_STALE`; that the person then hears nothing is `design-lost-question.md`, path L2.
- The same refusal can repeat without limit. The limit on re-asking is `design-vague-and-not-that-part.md`, slice V4.
- A fault on a field outside the question cannot be mended through this question. Today and after this change the person is asked again and refused again. Not solved here.

## 5. Parity (CLI, MCP, UI)

| Surface | Part A | Part B |
|---|---|---|
| CLI (chat through the gateway) | through the server, no change | reads the narrator's message |
| UI (`ui/`, through `sdk/control-api-ts`) | through the server, no change | reads the narrator's message |
| MCP | no path to an INPUT answer today, as before | none |

No interface changes, so there is nothing to add per surface. If MCP gets an answer path later it must call `AnswerObligation` and `KeepPartial`, never write the row.

## 6. Tests (red first) and live measure

Engine scenarios (`runtime/internal/scenarios`):
- kept `time`, then an invalid `date`: `time` stays kept, the version is unchanged, the re-ask fact lists only `date` with reason `INVALID` and lists `time` under `kept`; the next valid `date` books.
- a kept value that fails when composed again is dropped alone; the other kept value stays.
- `ANSWER_INCOMPLETE` and a refused change drop all kept values (today's test stays green).
- a fault on a field outside the question drops all.
- an answer built on the version before a field-wise drop is stale.
- a message delivered twice after a field-wise drop keeps nothing twice and books nothing twice.

Goal agent: the fact after a partial answer lists the kept field with the composed value; no `kept` member when nothing is kept; the same for `stillAsking`.

Narrator: three new cases in `evalkit/testdata/narrator.json` (kept time and asked day; kept day and asked time; refusal that kept one). Each lists under the case member `not_ask_for` the question phrases that would ask for the kept field again (never the value, which the reply may name); the grader `no-reask` fails a reply that contains any of them, in any case, and a case without the member is not judged on it. Pass mark fixed before the run: the reply asks for no kept field in 3 of 3 runs, and no committed narrator case gets worse.

Live with `qwen3:8b`: "Please book a table for four.", "at 8 pm", "on the 31st of February", "on Friday". Expected: the third reply asks only for the day; the booking is Friday 20:00 after the confirmation. Three runs; technical errors are reported apart.

## 7. Risks

- A wrong kept value that was not the refused one stays. Mitigation: a value is kept only after its own check, and the whole input is checked again on completion.
- The narrator names a kept value wrongly. Mitigation: the value is in contract form; measured with the reply cases.
- More facts in the narrator prompt: size measured before and after.

## 8. Open questions for the owner

1. One change or two? The first draft proposed one. I now recommend two small ones: part A is engine only and is proven by scenario tests; part B changes the narrator prompt and needs a model measurement that can fail without blocking A.
2. Should the kept value be shown to the narrator as the contract value (`2026-12-04`, recommended) or as the person's words (which the engine does not store today)?
