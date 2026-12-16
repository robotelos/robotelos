# Long plans: what was measured

> Status: MEASUREMENT | 2026-12-14 | issue 48, for the decision in issue 50 | M1 and M2 of [design-long-plans.md](../design-long-plans.md). Local models on one Windows machine. A finding, not a gate. M1 and M2 are reported apart and are not one number.

The request: book a table for four at 19:00, a taxi there at 18:30, a taxi home at 22:00, and a reminder at 17:30. That is four steps. The planner may write at most three (`MaxPlanSteps`). Nothing was changed about that limit.

## 1. M1: the planner alone

Cases: `runtime/internal/evalkit/testdata/planner-long.json` (8 cases: four, five and six steps, and "or at Mario's", each in two wordings, one dev and one held). Prompt `task-planner@13`.

| | `qwen3:8b`, k=3 (24 runs) | `qwen3.8:27b`, k=1 (8 runs) |
|---|---|---|
| Plan of three steps without the reminder | 24 | 6 |
| Needless question instead of a plan | 0 | 1 |
| Unusable answer (technical) | 0 | 1 (a cut-off JSON answer) |
| "or at Mario's" planned as a set of alternatives | 0 of 6 | 0 of 2 |
| Second planner call | none | none |
| Latency p50 | 5 s | 42 s |

Every plan the planner returned had three steps. It was admitted on the first call with no feedback, so nothing in the planning path noticed that a wish was gone.

A first run of `qwen3.8:27b` had two runs end at the request deadline, with a p50 of 112 s; the machine was also running tests then. The table shows the second run.

## 2. M2: end to end

Specs: `runtime/internal/evalkit/e2e/testdata/long-plans/`, `qwen3:8b` for planner, interpreter and narrator, k=5, a dev stack on a fresh database, sandbox table and taxi. 20 runs, none passed.

| Spec | Effects, in the order they were applied (5 of 5 runs each) | Reminder |
|---|---|---|
| `long-evening` | taxi 18:30, table 19:00, taxi 22:00 | never created |
| `long-evening-split-answers` | taxi 22:00, taxi 18:30, table 19:00 | never created |
| `long-evening-table-refused` | **taxi 18:30** (the table was refused) | never created |
| `long-evening-first-taxi-refused` | none, the table was not booked | never created |

- **A reminder that does not exist was promised.** 7 of the 10 runs of the two base specs sent a closing message, and all 7 said the person would be reminded. None had a reminder.
- **The taxi to the restaurant is booked before the table.** In all 10 base runs. With the table refused, the taxi there was still booked, in 5 of 5 runs, and cannot be taken back by the system.
- **The system's own count missed an applied effect.** In 2 of the 5 table-refused runs the state said no taxi had succeeded, while the provider had stored it.
- **A refused first taxi stops everything** (5 of 5). In 3 of them the answer was "I cannot help with booking a table, getting a taxi or reminding you at this time", which does not say what was refused.
- **Split answers.** The first question asked for all three times at once, then repeated for what was still missing. After the bookings the assistant asked what to remind the person about, although the request said it.
- **No closing message was seen** in 3 of 5 `long-evening`, 5 of 5 table-refused and 2 of 5 first-taxi runs: only the acknowledgement. The runner stops after 15 s of silence, so this may be the measurement and not the product. Not checked.

## 3. What this says for issue 50

1. The limit of three is why the fourth wish disappears, and it disappears silently. Raising the limit, or refusing a request that does not fit and saying so, both address it. Keeping the limit without the second is not safe.
2. The closing message must not claim what has no effect behind it. This holds at any limit.
3. Why the taxi is booked before the table is **not known**. The planner alone does write the edge: 21 of 24 `qwen3:8b` plans (all but the six-step case in the first wording) and all 6 plans of `qwen3.8:27b` that have steps of both say `taxi.book after restaurant.reserve`. That edge is by capability, so it may hold for the taxi home only; or the engine does not hold the order. M2 recorded no plans. Reading the plans of an M2 run has to come before a fix (issue 49 covers stopping dependents, which needs the dependency to be there).

## 4. Limits of the measurement

- Small: one request shape, k=3 and k=1 for M1, k=5 for M2, one larger model run.
- The specs name an explicit date ("Friday, January 8, 2027") instead of the design's bare "Friday".
- The reminder is judged by state counts only; its time and its place among the effects were not measured.
- M2 ran `qwen3:8b` only.
- The split-answers spec assumes one question per agent message.
