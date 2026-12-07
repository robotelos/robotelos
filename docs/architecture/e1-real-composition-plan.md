# E1: the first real end-to-end slice (plan)

> Status: HISTORICAL (record) | 2026-11-25 | Executed plan of 2026-11-16; its section 7 lists what was built. Current composition: `engine-and-harness.md` section 6 and the ledger `robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md`.

Status when written: plan for agreement, 2026-11-16. Decisions of 2026-11-16 are recorded in section 5; nothing here is built. It continues `goal-planner-behavior-plan.md` (analysis of the TypeScript runtime, the Go design, slices 0 to 7) and does not repeat it.

## 1. Why this slice

Slice 1 of the Goal plan is built and passes as scenarios (S1, its crash variants, S31, S39), and the interaction layer, narrator, progress frames, presence and choices exist. All of it is composed only by the scenario test. No process runs the engine loop or the goal agent: the gateway uses the mock agent, the model is scripted, and the only capability providers are fakes. The TypeScript runtime has the same problem (6 of 50 scenarios, "no production Goal to durable result flow", progress file of 2026-11-15). E1 closes that gap for one path before anything is added in breadth.

## 2. What E1 delivers

A person types or says "remind me tomorrow to call Anna" in the console. The agent answers at once (narrator), a plan is made by a real model, the engine runs it, a reminder row is written exactly once, progress lines are shown while it runs (when someone listens), and a closing message arrives in the conversation, spoken too if the person is in a call.

## 3. Work, in order (each step test first: red run, code, green run, coverage of the new code)

1. **One composition.** A constructor builds goal agent, engine, providers and models from a config; the production start path and the scenarios both call it, so the test and the product cannot diverge. First red test: the scenario S1 started through this constructor.
2. **Model access.** One small internal package implements `engine.Model`, `narrator.Model` and the interpreter's model on Genkit Go (ADR 0009), with separately configured model ids (interpreter, narrator, planner). Keys and addresses come from the environment only. Tests use a fake provider (as in the ADR spike) and the existing recorded-evaluation wrappers; a real model runs in a separate, opt-in suite.
3. **First real capability, `reminder.create`.** Writes a row in its own table, keyed by the idempotency key, with `Lookup` answering from that key. Tests: a second attempt with the same key writes nothing; an `UNKNOWN` outcome is resolved by `Lookup`.
4. **Progress.** `ProgressEmitter` is registered as the provider of `progress.emit`, with the gateway's presence and bus.
5. **Process.** The engine is its own role (`engine`, as in `deployment-units.md`): `runtime/dataplane/cmd/dataplane` or a role of the `robotelos` binary runs `engine.Run` with the composition; the gateway runs the goal agent and the interpreter side. Both share the database. Tests: scenario S1 with the engine in a separate loop from the gateway's server; a crash of the engine process between commit and dispatch (existing hooks).
6. **By hand.** Console, text and voice (the local setup used for the voice gateway), with the real model.

Not in E1: Goal lifecycle commands (slice 2 of the Goal plan), approvals, alternatives, delegation, parallel steps, a second capability, a Broker.

## 4. Done when

- S1 and its crash variants pass through the production composition on real PostgreSQL.
- The by-hand run works with the real model, and the recorded variant of it passes in CI without a model.
- `make check` is green, and coverage of each new package is reported (floors raised only after tests exist).
- This document and the Goal plan's status section are updated.

## 5. Decisions

| # | Decision | Date |
|---|---|---|
| 1 | Genkit Go provides model access (ADR 0009 is to be accepted); the first provider is **Ollama** (local, no key, no cost) | 2026-11-16 |
| 2 | The first capability is `reminder.create` in PostgreSQL | 2026-11-16 |
| 3 | The engine is its own role from the start, not inside the gateway process | 2026-11-16 |
| 4 | Interpreter, narrator and planner models are configured separately (small and fast for the first two) | 2026-11-16 |

## 6. Risks and open points

- **Ollama is not installed on this machine** and no model is pulled. The GPU is an AMD Radeon RX 9070 XT (RDNA 4); whether Ollama uses it on Windows is unverified, so latency is unknown. Installing Ollama and choosing models is the first by-hand step.
- **Structured output from small local models.** The planner and the interpreter need strictly valid JSON for the proposal and `interaction-v1`. Both already validate strictly and retry once; a small model may fail more often than a hosted one. The recorded evaluation set measures this before it is relied on. Genkit keeps a hosted provider a configuration change.
- **Voice latency.** The planner runs after the immediate reply, so the call is not silent while it thinks; the interpreter runs before the reply and must be fast.
- **Engine as its own role** means two processes to start for every test of the whole path; the composition constructor and one start script keep that cheap.
- ADR 0009 is a proposal. Acceptance is a change of its status plus a note of the dependency licenses (the CI license check must pass with Genkit and the Ollama plugin).

## 7. Status (2026-11-16)

Built, test first:

- **Step 1, one composition** (`runtime/dataplane/compose`): `compose.Agent` and `compose.Engine` build the goal agent, the engine, the progress emitter and the reporter; the end-to-end scenarios build their world through them. The package is at 100 % coverage and S1 with its crash variants passes through it on PostgreSQL. The refactor exposed a defect that an earlier lint fix had introduced in `engine.go` (a wrapped nil error is not nil); the scenarios on PostgreSQL are the only tests that catch that class of fault and are not part of `make check`, so they are run by hand before every change to the engine until a CI job runs them.
- **Interpreter prompt v3**, measured with the evaluation kit (`runtime/internal/evalkit`, `runtime/cmd/robotelos-eval`) on `qwen3:8b` with a schema-constrained answer and k=3: tuning set 84 of 84 exact, held-out set 69 of 81 (85 %), no unusable answers, latency median about 450 ms. Baselines are in `runtime/internal/evalkit/testdata/baselines/`. The held-out set has 27 cases, so a difference of a case or two is noise. Known weakness: turns meant for someone else are often answered (SILENT is under-detected), and "can you also reserve tables?" is read as work.
- **The evaluation kit** covers the interpreter. The planner, the narrator and whole scenarios are the next targets of the same kit; fault injection for scenarios reuses the crash hooks of the engine.

Next: step 2 (model access through Genkit, which needs the schema-constrained answer the measurements used), step 3 (`reminder.create`), step 4 (progress provider in the engine role), step 5 (engine as its own process, `runtime/dataplane` is being prepared for it by another change).
