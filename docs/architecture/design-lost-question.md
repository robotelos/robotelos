# Design: an open question is never lost

> Status: L3 built (robotelos/robotelos#244), L2 built (2026-12-07) and L1c built (part of robotelos/robotelos#40, 2026-12-09: `OpenObligations` lists, and `AnswerObligation` and `KeepPartial` take, only a question of a `RUNNING` run; a redelivered message still gets its receipt; the run is read without a lock, because the application role may not lock a run, so a run that pauses between that read and the commit can still take one answer, which is not lost; no test has two runs in one conversation, the refs rest on `labelObligations` being unchanged); L1a built (part of robotelos/robotelos#40, 2026-12-10: `narrator.AllowedAsserts(facts)` derives the offered kinds from `needs` in a fixed order, `messageSchema` takes them, facts that allow no kind are refused by `Compose` and by the narrator model without a provider request and not as an outage, `Decode` stays the second guard), not measured (needs a live Ollama with `qwen3:8b`; no narrator eval was run; old narrator cassettes replay, but their key is built from the request, not the schema, and they were recorded with all fifteen kinds on offer, so a replay cannot show this change). Known risk of L1a: for a call with only a `user.message` fact the schema allows `REPLY` only, so a reply that promises an action (baseline case `after-answer-correction-en`, "I'll adjust the booking to five people") is no longer rejected by its kind and posts without a retry; a wrong fact id still passes the schema and is caught by `Decode` (case `cancelled-effect-de`). L1b built (part of robotelos/robotelos#40, 2026-12-10): two nullable columns on `robotelos_engine_waits` without a default (migration `20261210130000`), `untold_since` and `untold_trigger`. When a report with the prefix `r/ask/` gives up, `setState` sets `untold_since` in the same commit on the open questions that report was to tell (a permanent failure recorded by `recordTx` does the same), and `step()` does not pause for it: the run stays `RUNNING` and sleeps on the question until it lapses (the lapse and its stop report are unchanged). The scope comes from the key: `r/ask/open` covers the questions of round 1, `r/ask/open/<n>` those of round n, `r/ask/again/<command>` only the question of that refused answer (the command's `subject`), and `r/ask/again/<change>/<wait>` (a refused change asks every open question again, `changes.go`) only the question `<wait>`; a question of a later round, already open since the plan was adopted, is not marked by the first round's report. A key of any other form, or an answer command that is not found, fails safe: giving up marks every open question of the run's steps untold, and being posted marks none told. Every other report that fails still pauses the run with `report_failed`. A later `r/ask/` report that is posted clears both columns of the questions in its own scope only, so a re-ask of one question leaves another untold. A question loses its mark when it closes: answered, lapsed, superseded or cancelled. `OpenObligations` reads the columns into `Obligation.UntoldSince` and `UntoldTrigger` (the payload is not written, so no version moves). The gate in `goalagent`: a question is carried as the `plan.needs_input` fact when it is untold, or when its `untold_trigger` is the message being processed (a lease lost or a reply made again reopens it); it is carried on plain, work and silent turns (a silent turn then replies), and not on an answer, a stop, a wait, a go-on or a recorded yes or no. When the reply asserts `NEEDS_INPUT` for that fact, `engine.MarkTold` clears `untold_since` and writes the message id into `untold_trigger`, only while `untold_since` is the value read; no row is no error. A turn whose reply cannot be written with the question is written once more without it (a silent turn stays silent), and the question stays untold. The clear sits at the end of `Agent.Reply`, after the reply is composed and before the server commits the post; the remaining window: if the commit is lost and the same message is never processed again, the question was marked told without being posted, and the person learns of it only from the lapse report. Runs already paused with `report_failed` are left as they are (no resume path). Known limits of L2: the idempotence test covers the Accept-time path only, and two PENDING answers to one wait can make the person get the question twice (`restoreKept` raises the version). Original status: DRAFT for agreement | 2026-12-03 | Nothing was built. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run. The three paths were found by reading; only L1 has a recorded live observation.

## 1. Why

A question of a plan step is state in the engine (an `INPUT` wait). The person only knows of it when a message says it. In three places the state stays and the message does not come. The person then waits for nothing, or answers a question they never read.

Where it is recorded: `docs/architecture/robotelos-agent/DIAGNOSIS-OLDER-SPECS-2026-11-26.md`, defect 5 ("a lost question and a paused run"), seen inside the specs `approval-yes`, `approval-no-fallback` and `replan-while-waiting`. The concurrent case is named as a limit in `design-partial-answers.md`, section 4. No e2e spec and no evalkit case covers a lost question today.

## 2. The three paths (verified in code)

| Path | What happens | Where |
|---|---|---|
| **L1: the narrator cannot write the question** | The report `r/ask/open` or `r/ask/again/...` is a `conversation.post` Operation. `Reporter.Invoke` returns an error when `Compose` fails and no fixed sentence exists for the fact; `narrator.Fallback` has none for `plan.needs_input` (`goalagent/reporter.go:60-69`, `narrator/narrator.go:206-236`). After `MaxReportAttempts` = 5 tries, each with up to 3 model calls, the Operation is `FAILED` (`engine/engine.go:38, 1103-1104`, `narrator.go:340-343`) and the run is paused with `report_failed` (`engine.go:396-399`). The wait stays `OPEN`. Nothing in the engine package resumes such a run (the only resume is for an abandoned run, `engine.go:977-983`) | recorded live: the model asserted `CANCELLED` for a `plan.needs_input` fact five times |
| | Before L1c (fixed there: `OpenObligations` now lists only questions of `RUNNING` runs) the next message made it worse: `OpenObligations` listed the wait without looking at the run (`engine/answers.go:69-73`), the reply is recorded as an `ANSWER` command, the turn is silent because an answer was recorded (`goalagent/agent.go:339-344, 385-386`), and the command is never applied because only `RUNNING` runs are claimed (`engine.go:120`) | by reading |
| **L2: a silent turn and a refusal nobody reports** | The agent says nothing after a recorded answer and leaves the talking to the engine. The engine reports a refusal only when the person can mend it (`mendable`, `answers.go:683-689, 696-698`). `ANSWER_STALE`, `ANSWER_CLOSED` and `ANSWER_REFUSED` (`answers.go:379, 387, 394, 397, 406, 410, 465-469`) are not reported. A stale answer leaves the question open in a newer version, unsaid, until it lapses after 30 minutes (`waits.go:20`) and the run stops with `input_expired` (`engine.go:405-406`) | by reading; the cause is a partial and a full answer that commit together |
| **L3: an answer that is not taken skips the repeat** | In `answerObligations`, an answer that fails with stale, closed, expired or wrong responder runs `continue` before the loop that collects what is still asked (`goalagent/obligations.go:199-200, 215-223`). The reply is then written from the person's message alone | by reading |

Not a loss, for completeness: a new request while a step question is open starts a second run and does not repeat the question (`agent.go:381` requires `!out.Work`); the question stays open and answerable. A planner question is closed on purpose when the person asks for something else (`agent.go:364-369`).

## 3. What it does

1. **L1a, remove the known cause.** The narrator's answer schema lists all fifteen assert kinds on every call (`models/schemas.go:64`, used at `models/models.go:185`). The schema for one call offers only the kinds the facts of that call allow (the map `needs`, `narrator.go:153-169`). A kind that is not on offer cannot be picked, so `CANCELLED` for a `plan.needs_input` fact cannot be written.
2. **L1b, a question that could not be told is told with the next turn.** A failed ask report no longer pauses the run. The wait is the question; the report only tells it. The run stays `RUNNING` and sleeps on the wait, the wait records that it was not told, and the person's next message (whatever it says) gets the question from the agent's own turn, which has the history and a different prompt context. The lapse stays as it is, and its stop report already has a last-resort sentence (`narrator.go:197-198`). No new fixed sentence is added.
3. **L1c, a run that is not running asks nothing.** `OpenObligations`, `KeepPartial` and `AnswerObligation` take a question only when its run is `RUNNING`. A reply to a question of a paused run is then not swallowed as an answer.
4. **L2, the engine speaks when the agent stayed silent.** When an answer is refused as stale and the question is still open, the engine puts the question again in the same decision, with what is asked now (and what is kept, `design-keep-after-refusal.md`). The Operation key is the command's, so a decision taken twice tells once. `ANSWER_CLOSED` stays unreported: the question was answered or lapsed and has its own report.
5. **L3, the repeat is never skipped.** After an answer that was not taken, the agent reads the open questions again and adds what is still asked to the facts. A person who may not answer (wrong responder) is not asked: the question is not theirs.

## 4. How

- `messageSchema(kinds []string)` in `runtime/dataplane/models`; the kinds come from the facts through an exported `narrator.AllowedAsserts(facts)`. `REPLY` is always allowed when a `user.message` fact is present.
- `engine.go:396-399`: a `FAILED` Operation with the prefix `r/ask/` sets the column `untold_since` of the open step questions instead of pausing (built: not the payload, whose rewrite would raise the version and make open answers stale; see the status). `Obligation` exposes `UntoldSince` and `UntoldTrigger`. `stillAsking` is used when any open question is untold.
- `answers.go:69-73, 188-191` and `partial.go:66-69` join `robotelos_engine_runs` on `status = 'RUNNING'`.
- `refuse` in `applyAnswerCommand`: for `ANSWER_STALE` with an open wait, read the row again and call `askAgain` with it. `askAgain` gets a parameter that says the outcome is to be reported.
- `answerObligations`: the `notTaken` branches fall through to a fresh read (`engine.OpenObligations`) for that obligation.

## 5. What is not covered

- A person who never writes again after L1 still gets no question; the question lapses and they are told that. Delivering a fact code that the client words itself is task 28 of `PLANNING-IMPROVEMENTS-TASKS.md` and is not repeated here.
- Runs that are already paused with `report_failed`. Whether they need a repair job is an open question.
- The planner question (a wait without a step) and the approval question: their reports were not traced for this document. The approval question has a last-resort sentence already.
- A limit on how often a question is repeated: `design-vague-and-not-that-part.md`, slice V4.

## 6. Parity (CLI, MCP, UI)

| Surface | Change |
|---|---|
| CLI (chat) | none in the interface; receives the question with the next reply |
| UI (`ui/`, through the SDK) | none in the interface; the same messages |
| MCP | no path to step questions today; if one is added it must use the same three engine calls, which now check the run |

## 7. Tests (red first) and live measure

- Narrator unit: with facts `user.message` and `plan.needs_input`, the schema offers `REPLY` and `NEEDS_INPUT` only. Models test: a scripted model that answers `CANCELLED` is impossible under the schema; the decoder test for a non-schema model stays.
- Engine scenario L1: a reporter that always fails for the ask report. Today: run `PAUSED`, wait `OPEN`. Wanted: run `RUNNING`, wait untold; the next turn (a greeting) carries the question; an answer then books.
- Engine scenario L1c: a wait of a paused run is not listed and not answerable.
- Engine scenario L2: a partial and a full answer on the same version, the full one applied second: today no report; wanted one re-ask Operation with the current asks, once, also when the decision is repeated.
- Goal agent L3: `AnswerObligation` returns stale; the facts contain a `plan.needs_input` with what is open now.
- e2e spec `question-survives-narrator-fault` (scripted profile, a fault at `narrator.compose`), written in English.
- Live with `qwen3:8b`: a conversation of the shape in the diagnosis (a taxi request with a value missing, then "No, I do not want a taxi" while the value is asked; the first message of the recorded run is not in the diagnosis), 5 runs before and after; count runs in which a question is open and no message says it. The rate of the assert fault itself is read from the narrator reports (`msg.Attempts` above 1).

## 8. Known solutions used

- Classic Rasa names the outcome "this turn did not fill what was asked" and asks again (`rasa/core/actions/forms.py:413-427`), and Mantle keeps a pending confirmation through side talk; both from `learnings-rasa-and-planning.md` (in the main checkout, untracked; clone commit `60a3cff`). We keep the state in the engine and repeat from state, not from a template.
- Constrained decoding removes a class of wrong outputs (ToolDec, cited in `DESIGN-DETERMINISTIC-PLANNING.md`, section 6.1; the paper was not read for this document).
- The predecessor sweeps pending conversation interactions on a schedule and processes them again (the earlier implementation, `apps/agent-runtime/src/worker/ingress/pending-conversation-interaction-sweeper.ts`; only the head of the file was read). Here the next turn plays that role; a sweeper is not proposed.

## 9. Risks

- A narrower schema changes the narrator's input on every call: measured against the committed narrator baseline, no case may get worse.
- A run that sleeps on an untold question holds a goal slot for up to 30 minutes.
- Checking the run status in `OpenObligations` changes what the interpreter is told: a paused run's question disappears from the prompt.

## 10. Open questions for the owner

1. L1b: keep the run running with an untold question (recommended), or keep the pause and add a resume path?
2. Should already paused `report_failed` runs be repaired, or left to lapse?
3. Order inside this document: L3 and L2 first (small, pure code), then L1a (schema, needs a measurement), then L1b and L1c. Agreed?
