# The test pyramid: unit, integration and one end-to-end suite that runs against any environment

> Status: TARGET | 2026-11-25 | Built: parts; `evalkit/cmd/robotelos-e2e` and `evalkit/e2e` implement the top layer and cite this file. The owner's agreement is not recorded in the document. Continued by `robotelos-agent/PROPOSAL-EVAL-PLATFORM.md`; measurement: `measurement-design.md`.

Status when written: design for agreement, 2026-11-17. Nothing here is built. It sorts the tests that exist into three layers, and it
designs the top layer so that the same suite can run against a local stack, Dev, Staging and Production, and can look inside
the system as well as at its outside. It builds on `measurement-design.md` (benchmarks and load tests), `observability.md`
(metrics, traces, logs), `conversation-model-plan.md` section 4 and `planner-design.md` section 9 (evaluation).

## 1. What exists today

About 185 test files in the main tree; 27 of them carry the build tag `integration`.

| What | Where | Needs | What it really is |
|---|---|---|---|
| Pure and fake-backed tests | everywhere, no tag | nothing | unit |
| Store, migration, row level security, pgTAP, gateway, controlplane, dataplane | `runtime/internal/...` with `integration` | Docker (Testcontainers) or `ROBOTELOS_TEST_DATABASE_URL` | integration |
| Goal, plan and engine scenarios (S1, crashes, repair, clarification) | `runtime/internal/suites/scenarios` with `integration` | Docker | integration, but they speak the protocol through an in-memory pipe in one process |
| Protocol conformance over four transports with a mock agent | `protocol/e2e` | nothing | called "e2e", it is a protocol test: no real agent, no real process |
| Gateway on PostgreSQL chatted with over WebSocket, gRPC and SSE | `runtime/dataplane/gateway` with `integration` | Docker | integration, with the mock agent |
| Interpreter and planner against a real model | `evalkit`, `robotelos-eval`, `models/live_planner_test.go` | Ollama | evaluation of a model, not of the system |
| Load smoke over real transports | `protocol/loadtest`, `robotelos-load` | a running target | already remote-capable |
| Console UI in a browser | `apps/console/e2e` (Playwright) | `wails dev` | UI test |
| Voice call with a LiveKit server | `voice/livekit` | container | media test |

The gap: **no test drives the whole product from outside, over a network transport, the way a client does**, because no
production process composes the goal agent, the engine and the planner yet (E1 step 5). The word "e2e" is used for four
different things.

## 2. The three layers

| Layer | Question | Boundary | Speed | Where it runs |
|---|---|---|---|---|
| **Unit** | Is this function or type right? | one package, no I/O, fakes only for time and randomness | milliseconds, whole layer under a minute | every change, every machine |
| **Integration** | Do these parts work together with real infrastructure? | one process, real PostgreSQL, fakes only at the outer edge (model, capability providers, clock, network of others) | seconds each, minutes in all | every change in CI |
| **End to end** | Does the deployed system do what a person asked, as a client sees it? | the deployed system as a black box over a network transport, plus a read-only window into its inside | seconds to minutes each | after a deploy, nightly, on demand, per environment |

Rules for the pyramid:

- **Many unit tests, fewer integration tests, few end-to-end tests.** A behaviour is tested at the lowest layer that can show
  it. A fault found at a higher layer gets a test at the lowest layer that could have caught it.
- **Pure decisions are unit tests**: `NextPlanning`, `DerivePlan`, `AnswerSchema`, the validators, the evaluator, the router.
  Their inputs are data and their outputs are data.
- **A real database is integration**: anything with SQL, row level security, fences, leases, crash recovery. The scenarios
  stay here. They are the only place where a crash is injected (hooks in the engine), which no deployed system allows.
- **Model quality is evaluation, not a layer.** It uses the same layers' tooling (the kit) but measures rates, not pass or fail.
- **The coverage gate counts the unit tests and the integration tests** (`-tags=integration`; `AGENTS.md`, section Coverage; floors in
  `.testcoverage.yml`), so `make check` needs a container engine or `ROBOTELOS_TEST_DATABASE_URL`.
  (Corrected 2026-11-25: this line first said "unit tests only; integration and end-to-end tests are not allowed to
  make a package pass".)

Housekeeping, so the names say what the tests are:

- The tag `integration` stays. The scenarios move nowhere but get documented as integration scenarios.
- `protocol/e2e` is renamed in the documents (not the directory) to **protocol conformance**; its tests are integration tests
  with a mock agent over four transports.
- MCP capability providers are faked at the outer edge by a real MCP server, `mcpmock`, not by a double of
  the client. Besides its six default tools it serves declared fixture tools whose answers come from a fixture table
  (`NewServerWith`, `HandlerWith`, `CountingHandlerWith`): a matched input gives a fixed result or a refusal (an error
  result), and a call without a fixture fails as a protocol error (`fixture_not_found`), so a test sees a gap in its fixtures
  instead of a made-up answer. The table is in memory today (`MemoryFixtures`, issue #296); a reader backed by the database
  comes in a later slice. (Added 2026-12-11.)
  A third behaviour, a lost answer (`LostAnswer`, served by `FixtureHandler` on `/mcp` only), applies the call once and
  aborts the connection before its answer is sent, so the client sees a transport error without a result; a repeat with the
  same idempotency key (`_meta["io.robotelos/idempotency-key"]`), tool and input gets the stored first answer and causes no
  second effect. A call without a key, or a key reused with another tool or input, is a protocol error. `Counts` tells the
  received calls from the applied effects, so a test can show that a retry did not act twice. The client classifies the
  lost answer as an unknown outcome, not as a refusal (robotelos/robotelos#405). (Added 2026-12-11, updated 2026-12-13.)
  An event (`EventFixtures`, in memory) decorates a fixture table so that one tool's answers change after calls of
  another: after a set number of applied calls of the first tool, optionally only with one input, or when the test calls
  `Advance`, a second tool answers with the event's result or refusal for every input the table knows, while the first
  tool keeps its answers ("cancelled after 2 calls"). A repeat under a stored idempotency key and a protocol error do not
  count; an input the table does not know still fails with `fixture_not_found`. The fixture table and reader backed by the
  database and the shared dinner run are the remaining parts of #296. (Added 2026-12-11.)
  A result and a lost answer can carry structured content, and the fixture file of `robotelos-mcpmock` declares both structured
  content and events ([mcp-mock-server.md](mcp-mock-server.md)). The store backed by the database keeps no structured
  content and refuses to claim a lost answer that has one. (Added 2026-12-30.)
  The seams of the mock are pluggable: a fixture table may also keep the lost answers per idempotency key and decide
  whether a repeat is the same request (`AnswerStore`), see every call before it counts as an effect (`EffectObserver`,
  whose error fails the call without an effect) and check the declared tools (`ToolValidator`); `EventFixtures` forwards
  them to its base, and a table without its own store keeps the keys in memory. (Added 2026-12-11.)
  The store backed by the database (`runtime/internal/mcpmock/pgfixtures`) implements all of them for one account over the
  control tables `mcp_mock_fixtures`, `mcp_mock_events` and `mcp_mock_lost_answers`, as a login that is a member of
  `robotelos_mcpmock` (not a superuser, not `BYPASSRLS`) with `robotelos.account_id` set on every connection. The binary
  `runtime/cmd/mcpmock` uses it when `MCP_MOCK_DATABASE_URL` and `MCP_MOCK_ACCOUNT` are both set (one alone is an error;
  neither keeps the in-memory default tools) and reads the account's tools once at start, so a tool seeded later needs a
  restart. Inputs are compared as jsonb there, so `1`, `1.0` and `1e0` are the same input (the in-memory table keeps
  numbers as written). Event counts and lost answers persist across restarts. A replay waits until the owner released the
  key or the claim is older than a lease (30 s by the database clock), which recovers a crashed owner or an ambiguous
  claim without a second effect. Seeding is SQL only for now; there is no UI or CLI for these tables yet. The shared
  dinner run is the remaining part of #296. (Added 2026-12-11.)
- The word "e2e" is reserved for the suite in section 3. The Playwright tests of the console and the LiveKit call test keep
  their own place as UI and media tests and are not part of the pyramid's end-to-end layer.

## 3. The one end-to-end suite

**One suite, one runner, one way in: the protocol over a network transport, from outside.** No second kind of end-to-end test.

### 3.1 Shape

- **Scenarios are data**, not code: the format that `evals.Spec` already has (a persona, scripted or model-played turns,
  branches, success criteria). One spec is run by one runner against any target. New behaviour is a new spec file, not a new
  test function.
- **The runner** is a command, `robotelos-e2e`, and a thin `go test` wrapper for CI. It dials the target with `protocol/client/dial`
  (WebSocket, gRPC or SSE, the same code `robotelos-load` uses), drives the specs, reads what came back, and writes a **report in
  the format of the evaluation kit**, so a run can be a baseline and a later run is compared with it.
- **The target** is configuration, never code: address and transport, token (by environment variable name, never a value),
  account, and a **profile**:
  - `scripted`: the system under test runs with a scripted model and fake capability providers. Expectations are exact. This is
    what CI and a local stack use.
  - `live`: a real model and real (sandbox) capabilities. Expectations are **invariants and rates**, never exact words.
- **Modes**: `check` (each spec once, pass or fail, safe as a smoke after a deploy) and `evaluate` (each spec k times, metrics,
  `pass^k`, comparison with a baseline, tolerances). Same specs.

### 3.2 What a spec may expect

Never wording of a model's reply. Four kinds of expectation, each stated in the spec:

1. **Protocol facts**: an outcome event of kind `succeeded`, a message from the agent after the user's, an obligation raised
   and answered, the number of agent messages between bounds.
2. **Invariants of the system**: one effect for one request (counted at the sandbox provider), no Goal for a chat turn, no
   effect for a question, a run that is `COMPLETED` or `PAUSED` with a reason, never silently lost.
3. **Computed expectations**: a time is computed from the clock the spec sets for the run ("tomorrow 09:00 in the account's
   zone"), never written as a date.
4. **Rubric for a judge** (later, calibrated against human labels): tone, language, no claim beyond the facts. A spec marks
   which checks need a judge; the `check` mode runs without one.

### 3.3 Looking inside: the inspection capability

A black box cannot say why a run took the path it took. For evaluation the suite needs the inside, and it must get it the same
way in every environment, so it cannot read the database (not allowed in Staging and Production) and must not depend on a
tracing backend that differs per environment.

**Proposal: an optional, negotiated, read-only protocol capability `diagnostics.run`**, granted by the server at `initialize`
only to a principal with a diagnostic scope, on an environment that enables it (like `delivery.ephemeral`). It adds one
command, `robotelos.inspect_run`, whose target is a run or the conversation, and whose answer is a snapshot of what the engine
recorded:

- the run: status, pause reason, epoch, timings per phase (accepted, planned, first effect, reported, completed);
- the **planning calls**: prompt reference, catalog digest, model id, token counts and latency, the codes fed back on a repair
  (never the model's text, never provider errors), the decision taken;
- the **Operation ledger**: key, kind, capability, state, attempt, duration, whether it was resolved by evidence;
- the Goal: status, criteria and their truth, the facts' names (values only for a principal that may read them);
- the interpreter's decision for each turn (label, work or not, latency) and which narrator facts were used.

Content that belongs to a person (their words, the text of a reply) is not in the snapshot beyond what the conversation already
shows the same principal. In Production the diagnostic scope belongs to **synthetic test accounts only**. The runner also
sends a W3C `traceparent` (the client already supports it) so that, where a trace backend exists, a run can be looked up there
too; that is a bonus, not the contract.

### 3.4 Environments and safety

- A target declares itself: the discovery document carries `environment` (`local`, `dev`, `stg`, `prod`) and whether it is a
  sandbox for effects. The runner reads it and **refuses** to run a spec whose needs the target does not meet (a spec that needs
  an effect does not run on a target without a sandbox provider).
- Every spec runs as a synthetic account created for the run; nothing of the test is visible to real accounts (row level
  security); the data is removed by the retention job or a runner clean-up.
- In Production only the `check` mode, only specs tagged `prod-safe`, only the sandbox capabilities (for example a reminder in
  the test account's own table), with a rate limit. Evaluation runs on Dev and Staging.
- Cost: a `live` run costs model calls; the report states the number of calls and the tokens.

### 3.5 Local use

`robotelos dev up` starts PostgreSQL, applies migrations and runs the gateway; with E1 step 5 it starts the engine role as well.
`robotelos-e2e run --target local --profile scripted` then runs the same specs a deploy gate would. A developer and the pipeline
use the same command.

## 4. How a behaviour finds its layer (examples)

| Behaviour | Unit | Integration | End to end |
|---|---|---|---|
| A relative time is written as a local time | `DerivePlan`, `RenderPlanning` | | one spec with a computed time (`live` rate) |
| A faulty plan is repaired from codes and paths | `NextPlanning` | scenario with a scripted model | one spec, `live` evaluation shows the repair rate |
| A crash during planning asks the same question again | | scenario with crash hooks | not possible from outside |
| A reservation happens exactly once | | scenario with the provider's idempotency | one spec counts effects at the sandbox provider |
| A question starts nothing | `Decide`, `Route` | scenario | one spec, invariant "no Goal, no effect" |
| Row level security hides another account | | pgTAP and store tests | one spec with two synthetic accounts |
| The same conversation on two transports | | protocol conformance | the runner runs each spec over every transport the target offers |
| The gateway shuts down gracefully | | gateway integration test | not needed |

## 5. Work in order

1. **Rename and document** (no code): this document, `AGENTS.md` and `features/local-development.md` say what each layer is and
   how to run it (`make test`, `make test-integration`, `robotelos-e2e`).
2. **The inspection capability**, test first: the negotiated capability, the command, the snapshot of a run, authorization by
   scope, no personal content beyond the conversation. First in the in-memory server with a mock run, then from the engine.
3. **The runner**: specs over a real transport against a target, the report in the kit's format, `check` and `evaluate`, target
   configuration and the refusal rules. First against the gateway integration environment.
4. **E1 step 5** (the engine as its own role) makes a deployed system with the real agent possible; the first specs: a plan with
   an effect, a repair, a question, a refusal, a chat turn.
5. **The pipeline**: unit and integration on every change; `robotelos-e2e check --profile scripted` against an ephemeral stack on
   every merge to the branch; `robotelos-e2e evaluate --profile live` nightly on Dev with a baseline; `check` after each deploy to
   Staging and Production (sandbox only).
6. **The judge** for rubric expectations, after the kit has a grader interface and a human-labelled calibration set.

## 6. Decisions needed

1. **One E2E suite, spec-driven, over the network transport** (this document), instead of several test kinds. The Playwright and
   LiveKit tests stay outside the pyramid as UI and media tests.
2. **Inside view through a negotiated read-only protocol capability** (`diagnostics.run` and `robotelos.inspect_run`), not through
   database access and not only through traces. Granted to synthetic accounts only in Production.
3. **Profiles `scripted` and `live`** of the system under test, set by deployment configuration, with exact expectations only in
   `scripted`.
4. **Production policy**: `check` mode only, specs tagged `prod-safe`, sandbox capabilities, synthetic account, rate limit.
5. **Renaming without moving**: `protocol/e2e` is "protocol conformance", the scenarios are "integration scenarios".
6. **Where the runner lives**: `evalkit/e2ecli`, called by the command `evalkit/cmd/robotelos-e2e` (it needs the evaluation kit and the spec format, both in `runtime`), sharing
   `protocol/client/dial` with `robotelos-load`.

## 7. Guardrails and graders: one definition, two uses

A **guardrail** is a deterministic check on what the system says or does, written once. It is used in two places:

1. **At run time**, where a violation can still be stopped: the output is refused, the model is asked again with the reason
   (the narrator already does this for its claims, `narrator.Decode`), or the thing is never shown to the model.
2. **In evaluation**, where the same check is a **grader** that counts violations over many cases and runs, so that a prompt or a
   model change shows up as a rate. Whatever cannot be decided by code (tone, helpfulness, "answers in the user's language
   naturally") is a rubric for a calibrated judge model, and is only ever measured, never used to stop a message.

The first guardrail to move from a prompt rule to code is the one the first live run showed: the narrator's prompt says "do not
mention ids", yet the closing message said "The reminder ID is rem_83b6…". A prompt rule is a wish; this is the pattern for each:

| Rule today (a sentence in the prompt) | Guardrail in code | Where it stops the violation | Grader in the kit |
|---|---|---|---|
| Do not mention ids, runs, facts, tools | **Source filter**: outputs of a capability that are internal are marked in its catalog entry (`Internal`) and never put into the facts the narrator sees; a model cannot say what it was not shown. As a second line, the text is checked against every identifier of the run | the facts, then `narrator.Decode` (reject, retry with the reason) | share of messages that contain an identifier |
| Say something is done only if a fact says so | exists: assertions need facts of the right kind | `narrator.Decode` | share of rejected first attempts |
| Never invent a value the user did not give | exists for plans: input checked against the schema, `CLARIFY` checked for a required field | `DerivePlan`, `CheckClarification` | invented value where a question was right |
| Reply in the language of the user | detection of the language of the reply against the language of the turn (a small, conservative check for the languages we serve) | optional retry; first only measured | share of replies in another language |
| A reply is short and speaks like a person | length bound exists; tone is a rubric | `narrator.Decode` (length) | judge rubric |
| No promise of results or times that no fact gives | a check for time and number words that appear in no fact | `narrator.Decode` | share of messages with an unsupported number |

So yes: the evaluation can check the narrator, and it should, with the same checks that guard it. The kit gets a **grader
interface** (a name, a function from the case, the run's internal record and the output to a verdict) with three kinds: code
graders (the table above), expectation graders (exact label, set, computed value) and judge graders (rubric, calibrated against
human labels). A target (interpreter, planner, narrator, whole scenarios) is a dataset plus the graders that apply to it.

Work, test first: (1) the `Internal` flag in the catalog entry, the source filter in the engine's report and the identifier check in
`narrator.Decode`; (2) the grader interface in the kit, with the identifier and unsupported-number graders and the narrator as a
target with about 40 cases of facts (reports, progress, questions, refusals, chat), measured on `qwen3:8b` before and after; (3) the
planner target (planner design section 9); (4) the language grader; (5) the end-to-end runner of section 3, whose reports use the
same graders on whole conversations, over the network, in every environment.

Decisions: 7. Guardrails are written once and used as runtime checks and as graders. 8. Internal outputs are marked in the catalog
entry and never shown to the narrator. 9. A judge model is only ever a grader, never a guardrail that stops a message.
