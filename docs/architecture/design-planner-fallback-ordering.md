# Design: fallback plans are tried in the order the person gave, and only after a real refusal

> Status: DRAFT for agreement; F6 IMPLEMENTED (issue #46, 2026-12-10, section 4) | 2026-12-03 | Apart from F6 nothing is built. Code read on branch `fix/date-without-time` (`894e9d8b`); every file:line below was read, nothing was run. The numbers are from `robotelos-agent/NOTE-OPEN-QUESTION-CASES.md` (2026-11-27) and were not repeated.

## 1. Why

"Book a table on Friday, or on Saturday if Friday is not possible" is a set of alternatives: try the first, and the second only if the first was refused. Measured with `evalkit/testdata/planner-fallback.json` (14 cases): `qwen3:8b` wrote the wanted set in 0 of 24 fallback runs and the wanted order in 5 of 18 "wait, then remind" runs; `qwen3.8:27b` in 3 of 8 and 3 of 6. The diagnosis of 2026-11-26 (defects 3 and 4) shows what the model writes instead: the choices chained by `dependsOn`, and steps without the order the person asked for.

## 2. The faults (verified in code)

| # | Fault | Where |
|---|---|---|
| F1 | **Nothing checks which branch is the first choice.** The order of trying is the order in which the model listed the branches. `order` keeps it (`taskplanner/plan.go:240-247`), `Lower` puts the branches under the Fallback in it (`behavior/behavior.go:113-118`), `Next` walks it (`behavior.go:246-266`). A model that lists Saturday first books Saturday | planner and tree |
| F2 | **The eval does not grade the order for most cases.** A set is compared as the capabilities of its branches (`evalkit/planner.go:291-303`). For the four cases with one capability (`fb-day`, `fb-restaurant`, `fb-party`, `fb-taxi-time`) "restaurant.reserve\|restaurant.reserve" is the same with either value first | eval |
| F3 | **Chained choices both run.** Without a set, two choices are two steps of a Sequence, and both are sent (`behavior.go:235-245`). `DuplicateEffects` stops only the same capability with the same input (`taskplanner/answer.go:445-470`). The person gets both bookings, or the run stops with "the planner made the same fault twice" (`taskplanner/next.go:99-103`) | planner |
| F4 | **Three of the eight fallback cases cannot pass by rule.** A set must share an outcome or a declared purpose (`answer.go:282-289, 350-386`); only `taxi.book` and the trip capability declare one (`capabilities/registry.go:69`, `trip.go:32`), and the prompt forbids other sets (`prompts/files/planner.md:16`). `fb-table-reminder`, `fb-taxi-reminder` and `fb-event-reminder` want a booking with a reminder as the second choice | catalog rule against case labels |
| F5 | **Independent steps run in the order of their keys, not "at the same time".** The prompt says "Steps run at the same time unless you order them" (`planner.md:15`). The tree is one Sequence in topological order with the smallest key first (`plan.go:281-282`, `behavior.go:61-64`), and it sends one intent at a time (`engine/engine.go:505`). A reminder with the key `remind` is created before a table with the key `reserve`; the first failure stops every later step (`behavior.go:241-243`) | prompt against tree |
| F6 | **The next branch is tried after outcomes that are not a refusal.** Any `FAILED` Operation handed over (before issue #46; fixed, section 4). `FAILED` is also what a result becomes that the provider reported as applied but whose facts cannot be read (`engine.go:936-940`, `1018-1027`): the first choice took effect and the second is sent too. A lapsed approval is `Failed` for the tree as well (`engine/approvals.go:441-442`), so the second choice is tried although nobody said no | engine |

The fault the task names, in one sentence: **the order of a fallback is taken from the model unchecked and is mostly not even graded, and what the model writes instead of a set makes both choices run.**

## 3. What it does

1. **Order from the person's words (F1).** Each branch differs from the others in at least one value, and that value's label quotes words of the request (`FieldSource.Quote`, already checked to be in the request for days and numbers, `taskplanner/grounding.go:47-57`). The branch whose quote comes first in the request is tried first. Code reorders the branches; nothing is sent back to the model. When the quotes do not decide (missing, equal, or the branches differ only in capability), the model's order stays and the plan is marked `order: model` for the reports.
2. **Grade the order (F2).** A case may state `alternativesFirst`: the value of the field that tells the branches apart, for the first branch. The four one-capability cases get it.
3. **A chain that looks like a choice goes back once (F3).** Two action steps of one capability, or of capabilities with a purpose in common, that are joined by `dependsOn` with no binding between them and no set, get the issue `CHAINED_ALTERNATIVE`. The model repairs it into a set or removes the dependency. It is feedback, not a rewrite: code cannot know that a second table was not wanted.
4. **A refusal with evidence only (F6).** A Fallback goes on to the next branch when the branch before was refused with nothing done: the provider's `NOT_APPLIED` with a reason, or the person's no. A result that cannot be read stays what it is, an applied effect whose facts are missing: the run stops as uncertain and the person is told what may have been done. A lapsed approval ends the set as expired.
5. **Say what the tree does (F5).** The prompt sentence becomes true to the tree: steps run one after the other; write `dependsOn` when one may only happen after another worked out. A prompt change, kept only if the measurement does not get worse.
6. **F4 is a decision, not a fix.** Either the three cases are relabelled (a reminder is not a second choice for a booking; expected: a plan for the booking and no set), or the catalog may declare that one capability can stand in for another's purpose. See section 9.

## 4. How

- `taskplanner`: a pure `orderBranches(p PlanAnswer, request string) PlanAnswer` after `ApplyDays` in `judge` and `NextRevisionStale` (`next.go:129, 193`); `CHAINED_ALTERNATIVE` beside `DuplicateEffects`; a new code in `proposal.go`.
- `behavior` (built, issue #46): an outcome `Refused` beside `Failed`, and `Decision.Refused`, which a Sequence passes up. `Fallback` continues only on a refusal; `Failed` ends it. Owner decision: the rule applies to every run; `LoweringVersion` stays 1 and is not persisted, the plan structure is unchanged.
- `engine` (built, issue #46): an Operation keeps why it ended in the closed column `outcome_code` of `robotelos_engine_operations` (migration `20261210120000`: empty, `NOT_APPLIED`, `RESULT_UNREADABLE`). `record` sets `NOT_APPLIED` for a refusal (a typed `NOT_APPLIED` or a legacy `ErrRefused`), not for every permanent failure (no provider, a call never sent stay without a code); the lookup of `reconcile` keeps it after a crash. `executing` maps `FAILED` with `NOT_APPLIED` to `Refused` and an approval to `Refused` only for a no; a lapsed approval ends the set. A result the provider reported done that cannot be read (in `record` and in both lookup paths of `reconcile`) becomes `UNKNOWN` with `RESULT_UNREADABLE`; the result is not kept (no digest); `reconcile` stops such an Operation uncertain before any lookup or resend. The `work.stopped` report carries a list `uncertain` of these Operations only (narrator prompt v15, one clause in rule 12).
- `evalkit`: the new member and grader; the reports split failed fallback runs into no set, wrong order, set refused, no plan.

## 5. What is not covered

- A second choice the person did not name. None is ever invented.
- Fallbacks derived by code from a purpose ("no taxi, so the way on foot"): `learnings-rasa-and-planning.md`, step 5 of its order, still to be measured.
- Conditions over facts ("if it rains"): PI-13 of `DESIGN-DETERMINISTIC-PLANNING.md`, deferred.
- More than two sets or three branches (`proposal.go:59-63`).

## 6. Parity (CLI, MCP, UI)

| Surface | Change |
|---|---|
| CLI (chat, `robotelos-eval planner`) | the same plans through the server; the eval report shows the split |
| UI (`ui/`, through the SDK) | none in the interface; a plan view, where one exists, shows the branches in the order tried |
| MCP | starts work through the same engine path; no tool changes |

## 7. Tests (red first) and live measure

- `taskplanner`: an answer with Saturday listed first for "on Friday, or on Saturday if Friday is not possible" compiles with Friday first (red today: the model's order stays). Quotes that do not decide keep the model's order. Two reservations chained by `dependsOn` give `CHAINED_ALTERNATIVE`; two independent reservations do not.
- `behavior`: table tests for `Refused` against `Failed` in a Fallback; lowering version 1 unchanged.
- Engine scenarios: first branch `NOT_APPLIED` runs the second; first branch applied with an unreadable result sends nothing more and stops as uncertain (red today: the second is sent); approval of the first branch lapses, nothing of the second is sent (red today).
- `evalkit`: `alternativesFirst` graded; a run with the branches swapped fails.
- Before any build: split the failed runs of the existing reports by class (reading, no model). If "no set at all" dominates, point 1 changes little on `qwen3:8b` and points 3 and 4 carry the value; say so in the result.
- Live with `qwen3:8b`, k=3, `--data planner-fallback.json` before and after: sets written, first branch right, runs that needed a second call, no plan. Then one live conversation with the test capabilities refusing Friday: the booking is Saturday, once.

## 8. Known solutions used

- Fallback (selector) semantics, first child first, are the standard of behavior trees (Colledanchise and Ögren, arXiv 1709.00084, as read for `DESIGN-DETERMINISTIC-PLANNING.md`, section 6.1; not read again here).
- Models choose tools far better than they wire dependencies, most of all at 7B to 13B (TaskBench, arXiv 2311.18760, same source). That is the case for deriving the order in code and against a prompt-only fix.
- Rasa CALM and Mantle have no construct for "X, or Y if X is not possible" (`learnings-rasa-and-planning.md`).
- The predecessor asks the person after a partial failure (`compensate`, `retry`, `accept_partial`, `modify_plan`; the earlier implementation, `apps/agent-runtime/src/mastra/server/partial-failure-decision-route.ts`, head read only). That is the model for point 4: an unclear first choice goes to the person, not to the next branch.

## 9. Risks

- "First in the request" is not always the first choice ("Saturday if need be, but I prefer Friday"). Code cannot read that; the model's order is overruled wrongly in such a sentence. Measured by adding four such cases; if they fail, point 1 is limited to feedback.
- Point 4 stops runs that today finish by luck. That is the intended trade: no second effect without evidence.
- `CHAINED_ALTERNATIVE` costs one planner call of three.

## 10. Open questions for the owner

1. F4: relabel the three cases, or allow a stand-in purpose in the catalog?
2. Point 1: reorder in code (proposed), or only send the order back as an issue?
3. Point 4: is a lapsed approval of the first choice the end of the set (proposed), or should the second choice be offered with its own question?
