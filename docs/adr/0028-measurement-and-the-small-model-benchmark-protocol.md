# ADR 0028: Measurement and the small-model benchmark protocol

- **Status:** Accepted, 2026-11-25. Owner decision O9 of the architecture consolidation and the defaults E-Q1, E-Q2, E-Q4, E-Q5 and E-Q6, taken from the measurement review because the owner did not object (DECIDED-BY-DEFAULT; the owner may reverse them). **Amended in the fix round of 2026-11-25:** owner decision O14 replaces the default E-Q8 and the first wording of decision 8; decision 3 names the usage column.
- **Implemented:** partly. The evaluation runner, the datasets for planner, interpreter, narrator and chooser, and the call and duration metrics exist. Since 2026-12-13 each successful model call also records the tokens its provider reports as `gen_ai.client.token.usage` (robotelos/robotelos#464); the usage column of decision 3 exists since 2026-12-13, but nothing writes it yet, so tokens are not stored per Operation or run. A seed, the structural plan digest, the selection suite and the A/A noise baseline do not exist. Checked against the code on 2026-11-25 (read, not run); the token line on 2026-12-13.
- **Date:** 2026-11-25
- **Scope:** Which document is the authority for how Robotelos measures model-dependent behaviour, and the few rules that other decisions depend on. The metric catalog, suites, run parameters, statistics, baselines and result format are **not** restated here: they are in [`docs/architecture/measurement-design.md`](../architecture/measurement-design.md).
- **Depends on:** ADR 0006 (OpenTelemetry API in core packages), ADR 0020 (two comparable strategies), ADR 0027 (claims that need measuring).
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/internal/models/models.go` and `telemetry.go` (two instruments, calls and duration; no token count), `runtime/internal/obs/obs.go` (`Allowed`), `runtime/internal/evalkit`, `runtime/internal/evals`, `docs/architecture/measurement-design.md`, `docs/architecture/observability.md`; the measurement review of the consolidation. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The product's key claims (small models do reliable work with `goal_task`; how it compares with `react`) had no agreed way to be tested, and three documents described measurement differently.

**Options.**

- A new measurement document beside the others
- A custom token counter
- One measurement design as the single authority

**Decision.** `docs/architecture/measurement-design.md` is the single authority for metrics, the benchmark protocol, statistics, gates and results. Benchmarks run on the owner's development machine against the reference model `qwen3:8b`, with five runs per case for a gate.

## Context

Three documents described measurement and testing with overlapping vocabularies, and the claims that matter most for the product had no agreed way to be tested: that the `goal_task` strategy lets small models do reliable work (ADR 0027), and how it compares with `react` on the same tasks (ADR 0020). The review found, among others: no token count anywhere; no seed is sent; no measurement of run-to-run noise at one commit; "failed checks" is a sum over graders with no clean denominator; the plan digest contains model-written prose, so it cannot tell whether two runs planned the same structure.

## Decision

1. **One authority.** `docs/architecture/measurement-design.md` is the single document for measurement: metric catalog, benchmark protocol, statistics, gates and the result ledger. Other documents link to it and do not restate it. No second measurement document is created.

2. **Where it runs, and the reference model.** Measurements run on the owner's development machine. The reference model is `qwen3:8b`. Results from different host classes are not compared.

3. **Count first.** Tokens and model calls per run are recorded before any change that claims to reduce them. Tokens use the GenAI histogram `gen_ai.client.token.usage` with one new allowed attribute key, `gen_ai.token.type`. In the ledger the usage of a model call is stored in an additive, nullable column `usage` of the Operation, the same column for both strategies, and never inside the Operation's `result` (ADR 0024 decision 2 gives the reason).

4. **The model name is never a metric attribute.** Model names come from tenants' releases. The model matrix lives in result files, not in OpenTelemetry.

5. **Repetitions.** Five runs per case for the gate, three for the model matrix. Numbers are not compared across different repetition counts. A seed is sent for evaluation runs only.

6. **A claim about a small model is a statistical statement**, made as the measurement design defines it (cases that pass every run, with an interval, paired comparison on the same cases, and the A/A spread as the floor). "Within the noise" is not a result without a measured noise.

7. **Lanes.** Deterministic count gates fail the build. The reference-model gate runs on the fixed host. The model matrix, quantisation and edge hardware are informational. A cassette replay lane for a small held-out set follows the first baseline.

8. **The two strategies are compared on the same tasks and the same external system (owner decision O14).** An MCP server is connected once, and the connection layer is shared: the server resource and binding, the serving connection, the secret resolver, the client library and the invoking runner. `react` addresses a tool directly; `goal_task` addresses a capability whose implementation points to the same tool. Each strategy keeps its own catalog, provider key and policy check (ADR 0020 decisions 9 and 10). Both can run against the same mock once a capability can be implemented by an MCP tool (ADR 0019 decision 3a, tasks S2-1 to S2-6). Until then no goal-path scenario runs on the MCP mock, and the measurement design says what can be compared.

## Alternatives considered

- **A new `MEASUREMENT-AND-BENCHMARKS.md` beside the existing documents.** Rejected (E-Q1): it would be a fourth place for the same subject; the existing design is extended.
- **A custom token counter (`robotelos.model.tokens`).** Not chosen (E-Q2): the GenAI semantic-convention histogram carries the same data with one attribute key. The convention's name was taken from memory in the review and is to be checked against the specification when the instrument is built.
- **The model name as a metric label, for a per-model dashboard.** Rejected: unbounded cardinality from tenant data, against the attribute allow-list of `runtime/internal/obs`.

## Consequences

- Cards that promise fewer calls or tokens (the calls-per-goal prototypes) cannot be judged until decision 3 is built. Those prototypes reduce calls by non-text means only; replacing model-written sentences by fixed text in code is ruled out (owner decision O12, with the removals of O12-fix, ADR 0020 consequences).
- History in the ledger (two and three runs per case) stays as recorded and is not compared with new numbers.
- The gate depends on one machine being available; it is a gate on that host only.

## Verification

The proof of each rule is defined in the measurement design. For this ADR: every new instrument ships with a test that asserts its value and that no unbounded attribute and no payload leaks (`runtime/internal/obs/obstest`, as `runtime/internal/scenarios/telemetry_test.go` does); the first A/A baseline is recorded before any later difference is reported.

## Open points

1. **OPEN (owner, O9):** the model tags of the small-model matrix (about 1B, 2B and 4B) and the edge device are not named yet.
2. Whether Genkit's Ollama configuration passes a seed is unverified; until then a run header says `seed: none`.
3. Token usage on the Azure (OpenAI-compatible) path was not checked.
