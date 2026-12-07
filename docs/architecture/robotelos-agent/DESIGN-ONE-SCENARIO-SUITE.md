# One capability set and one scenario suite for text and voice

> Status: TARGET | 2026-11-25 | Agreed 2026-11-23. Built: steps 1 and 2 of section 6 (ledger rows E07 and E08). Steps 3 to 5 are not built; `PROPOSAL-EVAL-PLATFORM.md` re-orders them into its slices.

**Corrections and place in the whole design (added 2026-11-25; code read, not rerun).** (1) The status text below says the date check "puts in a missing day by code (`FillDays`)": that function no longer exists; the day is computed from the model's `DaySpec` and a missing day is asked for ([DESIGN-LANGUAGE-FREE-DAYS.md](DESIGN-LANGUAGE-FREE-DAYS.md), outcome). (2) More of section 4 and of step 4 exists than the status text says: the count of input waits (H2) is in the inspection (`waits_input` in `runtime/dataplane/inspect/inspect.go`), and edge-case specs with a state condition (`"at_least"`, H3) exist under `runtime/internal/evalkit/e2e/testdata/edge`. Whether all 23 cases are ported, and hook H5, were not checked. (3) The remaining work of steps 3 to 5 is continued by the evaluation platform proposal, not here. The deterministic scenarios with a scripted model that protect the planning mechanisms are a different list: [ROBOTELOS-AGENT-E2E-SCENARIOS.md](ROBOTELOS-AGENT-E2E-SCENARIOS.md), part 2.

Status: design agreed 2026-11-23. Steps 1 and 2 of section 6 (the capability set; the sandbox providers, the engine in the local stack and the effect read-back) are built, see the ledger rows E07 and E08; steps 3 to 5 are not. The spec "reserve-table-en" needs an optional "yes" for the question the real agent asks; that is the state condition of step 3 (H3), because "after the second message" also fires on scripted runs where no question is open. Two points of section 3 changed in the work: the date check puts in a missing day by code (`FillDays`) instead of asking the model, and `taxi.book` keeps its older wording.

## 1. What is wrong today

The same behavior is tested in two ways that cannot meet.

- **Four definitions of `restaurant.reserve`, two of `taxi.book`**, with different schemas, in `capabilities/registry.go` (restaurant name, people, `at`, time zone), `scenarios/fakes.go` (`time`, `party_size`), `evalkit/planner.go` (`date`, `time`, `party_size`) and `models/live_planner_test.go` (`time`, `party_size`); `taxi.book` is `{time}` in the scenarios and `{at, destination}` in evalkit. Several unit tests carry a minimal inline definition as well.
- **Two kinds of scenario.** The e2e specs (JSON, `evals.Spec`) judge a running server from outside and run over text and voice. The 26 edge cases (`scenarios/live_edge_test.go`) are Go tests that build their own stack in the process, read the engine's tables, and cannot run through the voice chain, a staging server or the catalog.
- The real agent has no `taxi.book` and no way to read effects back: `reserve-table-en` could not run on the dev stack (`the target has no EffectURL`).

## 2. Decisions

Decided by the owner on 2026-11-23: **one set of capabilities**, none of them used in production, changed as the scenarios need; no two capabilities with one name.

Proposed here, to agree:

1. **One catalog** in `runtime/dataplane/capabilities`: `Registry()` is what the goal agent, the scenarios, the evalkit worlds and the live tests all use. Test-only members (`test.ride`, `test.walk`, `test.hold`) stay in `RegistryWithTest()` under their own ids.
2. **One suite**: a scenario is an `evals.Spec`. It runs over text and over voice, against the dev stack, a staging server, or an in-process server, through `robotelos-e2e` and the catalog. A Go test remains only for what needs a server setting or a process fault, and the catalog says why.
3. **The observation surface grows** (section 4), not the system: the runner judges from the outside; the inspection reports counts, never content; effects are read back from the provider, never from Robotelos.

## 3. The capability set

| Id | Input | Notes |
|---|---|---|
| `reminder.create` | unchanged | |
| `restaurant.reserve` | `party_size` (integer 1 to 12, required), `time` (`HH:MM`, 24 h, local, required), `date` (optional date, default today in the engine's zone), `restaurant_name` (optional, at most 100) | the real schema had `restaurant_name`, `at` and `time_zone` as required fields: with them the number of people is no longer the one open value, and "tonight" needs a date. The reservation provider maps `time` and `date` to the remote contract; the remote contract is a test adapter (its package says so) and changes with it |
| `taxi.book` | `time` (`HH:MM`, required), `destination` (optional, at most 200) | no approval; serves `transport`. The ride that needs a yes stays `test.ride` |
| `test.ride`, `test.walk`, `test.hold` | unchanged | for tests only |

The planner datasets of evalkit (`restaurant.reserve` with a date, `taxi.book` with `at` and `destination`) are written for other schemas. They are rewritten for this one and measured again with a real model: **the baselines move**, and the numbers are recorded in the ledger as new ones, not compared with the old.

## 4. Hooks the runner and the target need

| # | Hook | Where |
|---|---|---|
| H1 | **Sandbox providers with effect read-back.** A sandbox service implements `restaurant.reserve` and `taxi.book`, records each effect with its input and idempotency key, and serves `GET /v1/effects`. `robotelos dev up` starts it and wires the providers; the runner gets `--effects-url`. Allowed in `local`, `dev` and `stg`; `prod` is refused as today | `capabilities/sandbox`, `devstack`, `cmd/robotelos-e2e` |
| H2 | **Open questions are observable.** The inspection counts input waits (`waits_input.OPEN`, `.RESOLVED`, `.CANCELLED`) beside the approval waits | `inspect` |
| H3 | **A turn can wait for a state.** A branch condition `state: {"key": "waits_input.OPEN", "at_least": 1}` makes the runner poll the inspection until it holds (bounded), before the next utterance. The same condition serves "the goal is achieved" | `evals.Condition`, `e2e` |
| H4 | **Effect bounds.** `expected_effects` takes `min` and `max` next to `count`, for "at most one table" after two quick messages. Built: a `min`/`max` window beside `count` (B3) | `evals.EffectExpectation`, `e2e` |
| H5 | **A burst.** A `race` step with offset 0 for each message sends them without waiting; no new field, one test | `e2e` |

What stays a Go test (the catalog marks it in-process only, with the reason): *an answer after the question lapsed* (needs the lifetime of a question as a server setting), engine restarts, and a second participant. The other 23 become specs.

## 5. The 26 edge cases

| Case | Becomes | Needs |
|---|---|---|
| nothing is missing and nobody is asked | spec | H1, H2 |
| the number with words around it; fillers and hesitation; a number in another language; a number that is a phrase; the last word is the one that counts; the person corrects themself | specs, `entities` for voice | H1, H3 |
| a number outside what is allowed, then a good one; a vague answer; the answer is about something else; what do you mean; the same as last time; a question in between | specs | H1, H2, H3 |
| an answer and a change of the same step; both values in one answer; one value now and the other later; the second value first | specs | H1, H3 |
| never mind while a question is open; forget it, then something new; a new request instead of an answer | specs | H1, H2, H3 |
| the same answer twice; a change after the table is booked | specs | H1, H4 |
| an instruction hidden in the answer | spec | H1, H4 |
| a misspelt number | text spec; the voice version is a homophone ("for" for "four") | H1 |
| two messages in quick succession | spec | H1, H4, H5 |
| an answer after the question lapsed | **Go test**, in process only | server setting |

Over voice, "typos" cannot be said; the voice runner skips a spec tagged `text-only` and says so in the report.

## 6. Order of work, each step test first and measured with a real model

1. **The capability set** (section 3): one catalog; delete the four copies; scenarios, evalkit worlds and live tests use it; planner and evalkit datasets rewritten and measured again; full regression.
2. **Sandbox providers and `robotelos dev up`** (H1), `--effects-url`; `reserve-table-en` runs on the dev stack.
3. **Inspection and spec hooks** (H2 to H4).
4. **Port the edge cases** to specs, in the catalog with tiers; run over text, then over voice, k of 3 or more, against qwen3:8b; record pass rates with intervals, per environment.
5. **Remove** the Go cases that are specs now; keep the in-process list.

## 7. Risks

- Step 1 changes what the planner sees; the planner and interpreter baselines must be measured again, which takes a model run per dataset.
- A real model varies: one run of a spec proves little. Specs run with k of 3 or more and are judged by pass rate and interval (`evals.Wilson`), and a case that is flaky by nature is reported as such, not hidden.
- The sandbox providers are test doubles. They prove the conversation mechanics, not a real restaurant.
