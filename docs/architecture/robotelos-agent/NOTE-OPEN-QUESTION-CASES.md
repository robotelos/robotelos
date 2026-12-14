# Replies to an open question, and fallback and wait plans: cases and first numbers

> Status: MEASUREMENT | 2026-11-27 | Numbers from runs of this tree's cases; no product behavior changed.

## What the files are for

| File (`runtime/internal/evalkit/testdata/`) | Asks |
|---|---|
| `open-question.json` (36 cases) | While a value is asked: is a reply read as an answer, a change, a cancel, a doubt or a new request? |
| `planner-fallback.json` (14 cases then; 18 since issue #47) | Does the planner write "X, or Y if X is not possible" as alternatives, and "wait for X, then remind me" with an order? |

They are not part of any committed baseline. Run them with `--data`. `robotelos-eval interpreter --attempts 2` runs a case with the retry the product uses; a report records its attempts and is not compared with a report of another number. With more than one attempt the retry also covers an unavailable model and bad output, the second call carries a correction, and the latency covers both calls.

## Interpreter, with the retry (2 attempts), prompt `interaction-interpreter@17#f185409ca62d`

Passed runs. `qwen3:8b` k=3, `qwen3.8:27b` k=1.

| Group | qwen3:8b | qwen3.8:27b |
|---|---|---|
| answer | 24/24 | 8/8 |
| change | 6/12 | 4/4 |
| cancel | 15/18 | 6/6 |
| stop everything | 9/9 | 3/3 |
| refusal of a part, bare "no" | 3/6 | 2/2 |
| no to a guess | 3/3 | 1/1 |
| unsure | 0/21 | 2/7 |
| new request | 15/15 | 5/5 |
| Total | 75/108 | 31/36 |
| Median time per reply | 0.8 s | 6.5 s |

- `qwen3:8b` reads "no, I do not want a taxi" as an answer (the case expects a cancel, the taxi being all the work) and a bare "no" as rejecting an approval that is not open.
- No act says "unsure". The cases expect small talk (no change of state); both models mostly treat a doubt as something else, the larger one as an answer.

## Planner, prompt `task-planner@12#ceef4c4ac335`

A run may make up to three planner calls; a run that needed a second call counts as failed.

| Group | qwen3:8b (k=3) | qwen3.8:27b (k=1) |
|---|---|---|
| fallback | 0/24 | 3/8 |
| wait, then remind | 5/18 | 3/6 |

- On `qwen3:8b`, 15 of 42 runs of the whole file gave no usable plan.
- Of the larger model's 8 failed runs, 7 ended in a question about a value that was given or could be worked out (the eighth needed a second call). Two of them carried a provenance quote that repeated itself, so the code did not trust the value. The others are not explained.

### Why fallback runs fail: the split of a recorded report (2026-12-13)

`robotelos-eval planner --report FILE` prints a recorded report with no model call, and puts every failed run of a case that wants a set of alternatives in exactly one class, tried in this order: set refused (the planner gave a set back with a code `ALTERNATIVE_*`), no usable plan (the repairs ran out), wrong order (a wanted set with its branches in another order), no set (a plan without any set, also one that became a question of its labels), other (with its text). A run failed when it has an error or a verdict that does not pass.

Over the committed baseline `baselines/planner-qwen3-8b.json` (`qwen3:8b`, k=2, prompt hash `1bd6940691c0`, the `alt-*` cases of `planner.json` only):

| Class | Runs |
|---|---|
| set refused | 0 |
| no usable plan | 0 |
| wrong order | 0 |
| no set | 1 (`alt-means-held-en`: a sequence instead of a set) |
| other | 13 (all questions from the labels of a plan; the plan was not recorded) |
| failed, of 18 runs | 14 |

- This is not the file `planner-fallback.json` nor the prompt above: it does not explain the 0/24 of the table.
- The baseline predates the recording of the plan behind a question and of the feedback codes, so 13 of 14 failures are "other, not recorded" (two of them made two calls whose codes were not recorded). The old data cannot decide whether the ordering fix comes first; a new run records both.
- Wrong order cannot be seen for a set whose branches share one capability (`restaurant.reserve|restaurant.reserve`). Only the planner's slot question of a plan keeps the plan; a question from other paths stays "other".

## A change that was measured and not kept

Offering "cancel" in the retry note for a change while a value is asked: on `qwen3:8b` one case got better and none worse (the committed dataset unchanged at 453/501), on `qwen3.8:27b` one case got worse. It did not change how "no, I do not want a taxi" is read. Dropping one part while a question is open needs its own design.

## Limits

- The larger model ran once per case.
- The values of free-text fields (a destination) are compared exactly, where a case states them at all.
- The expected labels of the refusal, doubt and fallback cases are a judgement of their author.
- Not measured in a live conversation. The case ids keep the word of their first group even where the expected label differs (`oq-cancel-*`, `oq-*-place-*`).
