# ADR 0021: The in-process step executor and the harness message set (`Model`, `Invoke`, `Emit`, `Yield`)

- **Status:** Accepted, 2026-11-25. The project owner's answers Q1 and Q2 to the ReAct plan, decision S-a, and decisions 12 and 14 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12, all of 2026-11-25.
- **Implemented:** no. `runtime/dataplane/steps`, `runtime/dataplane/react` and the executor files do not exist. One model step with returned tool requests exists (`(*Models).RequestTools`) and has no production caller. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Who owns the loop of the `react` strategy, in which form a strategy asks the engine for its next action, and how that form relates to the Harness contract of ADR 0002. Not the mapping of each message onto Operations (ADR 0024), not sandboxed agent code (ADR 0022).
- **Depends on:** ADR 0001 (Harness), ADR 0002 (engine-owned progression, the message set), ADR 0009 (Genkit for model access), ADR 0020.
- **Supersedes:** the "manual tool requests" decision of ADR-MA-005 is carried here; its title's "compare ADK before framework adoption" is closed (no ADK). The `Strategy` Go interface of `ROBOTELOS-AGENT-SDK-DESIGN.md` section 5 is not built.
- **Evidence:** read on 2026-11-25, nothing executed: `api/proto/robotelos/harness/v1/harness.proto` (`Start`, `Inspect`), `harness/internal/runtime.go`, `runtime/dataplane/models/tools.go` (`RequestTools`), `runtime/dataplane/engine/engine.go` (`step`, the claim, the lease); `REACT-STRATEGY-PLAN.md` sections 1, 3.1 to 3.4; study sections 1.2 (F3, F5), 4.4, 10. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The `react` strategy needs a loop: ask the model, run tools, ask again. Four documents described different owners for that loop, and the remote harness stream wasn't built.

**Options.**

- A framework loop (Genkit or ADK)
- Build the remote harness stream first
- An engine-owned loop with an in-process step executor

**Decision.** The engine owns the loop. A strategy is a pure decision over committed state, and Genkit performs one model step without running tools. The harness speaks four messages (Model, Invoke, Emit, Yield), executed in-process for now.

## Context

ADR 0002 says the Harness contract is one bidirectional stream on which a harness sends `Invoke`, `Model`, `Emit` and `Yield`, and the engine answers each from the ledger. That stream is not built: the proto has two unary calls, and the harness runtime keeps receipts and epochs in memory (a prototype, as ADR 0001 says).

The `react` strategy needs a loop: ask the model, run the tools it asks for, ask again, answer. Four descriptions of who drives such a loop were in the documents at once (report A, finding B6): the unary proto, the stream of ADR 0002, a Go `Strategy` interface, and a step executor. This ADR fixes one.

## Decision

1. **The engine owns the loop.** Genkit performs one model step and returns the model's tool requests; it never executes a tool and never continues by itself (ADR 0009). No ADK, no Genkit agent loop, no framework session.

2. **A strategy is a pure decision over committed state.** Given a view of the run's ledger and the release's settings it returns the next request. It does no I/O, holds no state between calls and reads no clock. After a crash the same ledger gives the same request.

3. **The requests are the harness message set of ADR 0002, as Go values**: `Model` (ask the model), `Invoke` (run a tool), `Emit` (say something to the person), `Yield` (wait for a person), plus bookkeeping values for "advance an unfinished Operation", "stop" and "done". They live in a package of their own that knows no strategy (`runtime/dataplane/steps`, TARGET), because the executor must not know ReAct.

4. **An in-process step executor in the engine turns each request into Operations**, with the engine's existing decide, insert, dispatch and record path. It is entered from `Engine.step` by one branch on the run's strategy (ADR 0020 decision 5). A run of the goal path does not pass through it.

5. **The remote harness is a later transport of the same executor.** When agent code runs outside the engine (a sandbox, ADR 0022), it produces the same message values over a stream, and the executor treats them as it treats the in-process ones. Nothing in the first `react` slices depends on the stream.

6. **No Go interface named "strategy".** There is one producer of step requests today. An interface is added when the second producer exists (the remote harness), at that seam.

7. **Terminology.** The box the owner's picture calls "Agent Harness" is the **Engine**. "Harness" means only the sandboxed runner of agent code under `harness/` and `api/proto/robotelos/harness/v1`.

## Alternatives considered

- **A framework loop (Genkit's own tool loop, or ADK's Runner).** Rejected. ADR 0002 requires engine-owned progression and one Operation ledger; ADR 0009 excludes framework-owned durability. ADK Go was compared for ADR-MA-005 and not selected: its Runner, session and agent-tree abstraction is larger than the model-call boundary that is needed.
- **Build the remote harness stream first and run the loop behind it.** Rejected for now (study section 10): the remote path needs a lease heartbeat or an asynchronous Operation state (a provider call that outlives the 75 s lease lets another engine claim the run), suspend on `Yield` (`ExecutionHost.Suspend` has no production caller) and a stream contract that does not exist. None of it is needed for a first answer.
- **A `Strategy` interface with `Step(ctx, StepInput) (StepProposal, error)`.** Not built: one implementation, and the repository rule is an interface only at a real test or replacement seam.
- **Extend the goal path's step function to ReAct.** Rejected: its approval and reconcile code reads the plan's steps (`approvals.go` `stepOf`, `engine.go` `reconcile`), and a run without a plan would fail there. The executor has its own handling and leaves that code untouched.

## Consequences

- The Harness contract has two states that must be named whenever it is cited: the built prototype (`Start`, `Inspect`) and the target stream of ADR 0002. `AGENTS.md` names the proto as "the Harness contract"; that is the prototype.
- The message set gets its first user without any change to the proto. When the stream is built, its messages must carry what the Go values carry.
- The models adapter needs a field for earlier turns and must stop failing a whole step on an unknown tool or an invalid argument; those become tool results the model reads (ADR 0024).
- A Wasm guest with effects, later, gets this message set as its only host interface (ADR 0022).

## Verification

To build with the first slices of the ReAct plan (none exists yet):
- a table test of the pure decision: for a sequence of ledger views it returns `Model`, `Invoke`, `Model`, `Emit`, done, with no clock and no I/O, and step ten sorts after step nine;
- a scenario on PostgreSQL in which a `react` run without tools posts the model's answer through the ledger, and a run with an empty strategy behaves as before;
- an architecture test that the message package imports the standard library only and that the pure decision package imports nothing but it.

## Open points

1. The shape of the stream messages and the handshake of the remote harness (ADR 0002 decision 8) are not designed. Not needed before the sandbox provider of ADR 0022.
2. Token streaming to the client is not part of the executor; only the ephemeral kind `progress` is built in the protocol.
