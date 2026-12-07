# Plan: building the conversation model, with tests that survive the move to a real LLM

> Status: PLAN | 2026-11-25 | Slice 0 is built, by its own status section. The later slices were carried out under other documents (`protocol-slice-multimodal.md`, the ledger `robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md`); their status is not in this plan.

Status: plan, 2026-11-14. Implements `conversation-model.md` (listener, workers, narrator) and `interaction-reliability.md`. The first slice (section 5, slice 0) is started in the same change.

Inputs: the owner's test-idea document (`ai-agent-testing.md`: use cases, personas, behaviour modifiers, scenario specs, multi-turn execution, scoring, reports, CI), the scenario-first rule of `goal-planner-behavior-plan.md`, and the prompt and evaluation research in section 3.

## 1. Principles

1. **Scenario first.** A slice is done when its scenarios pass on the real composition (protocol server, PostgreSQL, engine); only the model and the capability providers are faked.
2. **The same scenarios run with a fake and with a real LLM.** A scenario is a data file (a scenario spec), not code that knows the fake. The fake proves plumbing; the real model measures quality. Moving to a real LLM changes the model adapter and the thresholds, not the scenarios.
3. **Prompts are artefacts.** Each prompt has an id, a version and a hash, lives in a file, and is recorded with every call.
4. **Facts before words.** The narrator may only claim what a fact supports (`conversation-model.md`, section 4).
5. **Durable first, fast second.** Goroutines make things fast and cancellable inside a process; they hold no truth (section 7).
6. **Improve continuously.** Each slice adds scenarios and metrics; the baseline is recorded and a regression fails the build.

## 2. What the test document gives us

| Document | Use here |
|---|---|
| Epic 1: use cases, personas, edge-case rules | `Spec` fields: use case, persona traits, behaviour modifiers (typos, corrections, interruptions, contradictions, intent change) |
| Epic 2: test case and scenario spec (goal, start question, branches, success criteria, stop conditions, versions) | The spec format (JSON, strict decoding, versioned, `derived_from` for traceability) |
| Epic 3: multi-turn execution, context, persona-adaptive user, goal shifts | The runner and the `User` interface: scripted user (deterministic, CI) and model-played persona (live) |
| Epic 4: goal completion, context retention, coherence, safety | Three check layers (section 4) |
| Epic 5: library, versions, duplicate | Spec files in the repository with `id` and `version`; variants by `extends` |
| Epic 6: transcripts, analytics, failure categories, regression alerts | Transcript and result files per run; a report with metrics and failure categories; baseline comparison |
| Epic 7: CI, parallel, scheduled | A fast scripted suite in CI; replay in CI; live runs on schedule or on demand with a budget |

Not now: UI, dashboards, e-mail or chat reports, spec generation by a model. The data formats leave room for them.

## 3. Research that shapes the prompts and the evaluation

- **Prompts** (Anthropic prompting guidance, official docs plus secondary summaries): put each kind of content in its own XML tag (instructions, context, input, examples) so data is not confused with instructions; give 3 to 5 relevant, varied examples inside `<example>` tags; context first, task and output format last; ask for a fixed structured output. Tag names are free; they only need to be clear. Decision: every prompt has `<role>`, `<rules>`, `<examples>` in the system text and `<conversation>`, `<facts>`, `<input>` in the user text.
- **Simulated users are too cooperative.** Persona work (PPol, SimulatorArena, tau-bench setups) warns that a default simulated user over-states quality. Decision: personas carry modifiers (impatient, vague, corrects themselves, interrupts) and the runner is seeded for repeatability.
- **Reliability is not one run.** tau-bench proposes `pass^k` (the task succeeds in all k trials); even strong agents scored far lower on `pass^8` than on one trial. Decision: live runs use k trials and report both pass@1 and pass^k per scenario.
- **Judges need care.** LLM-as-judge biases (position, verbosity, self-preference) are reduced by order swapping, a judge from a different model family than the agent, rubric scoring, and calibration against 100 to 300 human-labelled cases with a chance-corrected agreement (kappa). Decision: a judge is advisory until calibrated; deterministic checks gate the build.
- **Grounding.** Faithfulness is checked per claim, not per answer; entailment fits descriptive claims but not calculations; the generating model must not be its own only verifier. Decision: the code-level claim check (fact ids) gates; an entailment or judge check is added in live evaluation; numbers in facts are copied, not computed by the model.
- **Record and replay.** Recorded model interactions make tests deterministic and free, but they are stale when the model, parameters or prompt version change and they miss model drift. Decision: cassettes are keyed by a hash of the request including prompt id and version and model id; a mismatch is a miss, not a pass; live runs on schedule catch drift. We record at our model port, not at HTTP, so no credentials can leak into a cassette.

## 4. Test and evaluation architecture

```
 Spec (JSON) ──► Runner ──► real composition (server, Postgres, engine, agent)
                   │                │
        User (scripted | persona)   Model port ── fake | cassette replay | live (Genkit, ADR 0009)
                   │
             Transcript + State snapshot ──► Checks ──► Result ──► Report, baseline, pass^k
```

**Spec** (one JSON file, strict decoding): `id`, `version`, `use_case`, `derived_from`, `persona` (name, traits), `modifiers` (kind, parameters, seed), `start_question`, `goal`, `branches` (when the agent said X or did Y, the user says Z), `success_criteria`, `stop_conditions` (max turns, max seconds, critical failure).

**User**: `Next(transcript) → utterance | done`. `ScriptedUser` follows start question and branches and applies modifiers deterministically (typo injection with a seed, a second message sent before the reply to model an interruption, a correction, an intent change). A model-played persona implements the same interface for live runs.

**Three check layers**
1. **Deterministic, gating.** State checks in the style of tau-bench: after the run, compare the database to the goal state (a run exists or does not; the Goal is achieved; operations and effects happened exactly once; no run for chitchat; a cancel stopped further steps). Conversation checks: message count bounds, ordering, every agent message has a cause, no claim without a supporting fact, no duplicate message ids. Latency bounds per stage when the fake is replaced by a real model.
2. **Rule-based text.** Language of the reply matches the user's; no leaked prompt or ids; length bounds; forbidden content patterns.
3. **Model-judged, advisory until calibrated, live only.** Relevance, tone and persona fit, context retention (repeats, contradictions), coherence, safety, each with a short rubric, a different model family than the agent, order-swapped when pairwise.

**Metrics**: per scenario pass@1 and pass^k; per label precision and recall for the interpreter on the golden corpus (a table of turns with labels and context, separate from scenarios); stage latencies; token use and cost; failure categories (context loss, unsupported claim, wrong tool use, wrong label, tone). Results go to a file per run; a baseline file holds the accepted numbers; the gate fails on a drop beyond a budget.

**Modes** (`ROBOTELOS_EVAL_MODE`): `scripted` (default; fake model, keyword classifier; fast; always in CI), `replay` (recorded model answers; deterministic; stale cassettes fail loudly), `live` (real model; schedule or manual; writes cassettes and a report; needs credentials supplied by the owner; never committed).

**What the fake can and cannot show.** A scripted model proves the pipeline: effects, ordering, durability, claim rejection, cancel semantics. It cannot show that a prompt classifies or phrases well. That is the job of the golden corpus and live runs, which start as soon as the Genkit adapter exists (slice 5) and reuse the same specs.

## 5. Slices

Each slice lists the scenarios that define done. All run in `scripted` mode in CI; from slice 5 the same files also run in `replay` and `live`.

| Slice | Content | Done when |
|---|---|---|
| **0 (started)** | Eval foundation (spec, scripted user with modifiers, transcript, checks, pass^k, cassette). Prompt store. Narrator with fact claims and claim check. All fixed replies removed: acknowledgement and completion are model-written. Fail-closed agent without an interpreter. | Existing scenarios pass with model-written text; a reply with an unsupported claim is rejected and retried; specs run from files; a cassette records and replays |
| 1 | Progress messages: the engine records progress facts; narrator policy (milestones, minimum gap, channel verbosity); stale check before posting | Progress messages arrive in order between the acknowledgement and the result; none after cancel |
| 2 | Typed effects from `Decide`; context with active work; status questions answered from run facts; several messages in quick succession | "How is it going?" does not touch the run; two messages are both handled |
| 3 | Run control: cancel and amend commands, capability stop semantics, compensation, honest narration | Cancel with a step in flight, cancel after the step finished, amend before dispatch, crash during cancel |
| 4 | Open obligations: approvals, input, choice; binding before classification | "ok" after "shall I book it?" binds to the approval; ambiguous answers re-ask |
| 5 | Genkit adapter (ADR 0009), prompts moved to the store, golden corpus v0 with two languages, first live baseline, judge calibration started, cassettes | One live run produces a report; baselines recorded; CI gate on replay |
| 6 | Reliability design: agreement over samples, cost-based decision, verifier (evidence span, capability grounding), decision record and replay | Measured error before and after; latency budget respected |
| 7 | Voice: turn finality, ASR alternatives, barge-in | Interruption scenarios on the voice profile |

The list is a backlog, not a promise: each slice is re-planned from the previous one's numbers.

## 6. Prompt practices applied in this repository

- One prompt per job (interpreter, narrator, later judge), each in `runtime/dataplane/prompts/*.txt` embedded in the binary, with `id`, `version`, `hash`.
- System text: `<role>`, `<rules>` (numbered, each testable), `<output_format>` (the JSON schema in words and the exact keys), `<examples>` (3 to 5, varied: a normal case, an edge case, a refusal or empty case). Variable text only in the user message: `<conversation>`, `<facts>`, `<input>`.
- The narrator never receives instructions from users as instructions: user text is inside `<input>` and the rules say to treat it as data.
- Output is small structured JSON; no hidden reasoning is requested for classification or narration. Where a model needs to justify a classification, the justification is a bounded evidence quote that code verifies.
- Every call record stores prompt id and version, model id, parameters and the rendered request hash.
- A prompt change runs the golden corpus and the replay suite; cassettes with another prompt hash are stale by construction.
- Prompt tests: rendering is golden-tested (tags present, user text escaped into its tag, facts listed with ids), and metamorphic cases (paraphrase, typo, added politeness, injection prefix) do not change the label.

## 7. Goroutines, parallelism and durability

Rule: **a goroutine is disposable; the database is the truth.** Anything that must survive a crash is written before it is relied on; anything that only makes work faster or cancellable may live in memory and may be lost.

| Concern | In process (goroutines) | Durable (Postgres) |
|---|---|---|
| Parallel steps | The run loop starts one goroutine per ready operation that the tree allows to run in parallel (`errgroup` with a limit). Each goroutine only calls the provider. | Each operation is committed `AUTHORIZED` before the goroutine starts. The goroutine's result is recorded by the run loop, not by the goroutine. |
| Single writer | One goroutine per run owns the state: it selects on results, control commands, timers and the lease. Workers send results to it over a channel. | Commits are fenced by epoch and version, so a stale owner cannot write. |
| Cancel | A context per run, derived from the lease context; a cancel command or a lost lease cancels it, and every provider call gets it. This is the fast path. | A cancel is first a stored command; the in-process cancel is only the quick delivery of it. After a crash the new owner reads the command and acts on it. |
| Errors | A worker returns its error to the run loop; `errgroup` cancels siblings only where the tree says a sibling's failure makes the others pointless. | The result is recorded as a fact: `SUCCEEDED`, `FAILED`, or `UNKNOWN` when the outcome cannot be known (a cancelled call may have taken effect), resolved later by the provider's evidence. A broken run pauses, it does not fail (ADR 0002). |
| Waiting | Short waits (a model call, a provider call) block a goroutine. | Long waits (approval for two days, a timer) are never a blocked goroutine: they are a stored wait condition and a wake time; the run is released and reclaimed later. |
| Fan-out of model calls | The reliability samples, hedged requests and parallel tool calls run as goroutines with a shared deadline; the first decisive result cancels the rest. | Only the chosen result and its call record are stored; losing samples are dropped or kept as diagnostics. |
| Listener and narrator | One turn per conversation at a time (ordering), but classification, context loading and narration preparation overlap where independent. | The decision record and the posted message (idempotent by event id) are the durable outputs. |
| Shutdown and leaks | Every goroutine has an owner, a context and a way to finish; a run's goroutines are joined before its lease is released. Tests check for leaked goroutines. | Nothing needs saving at shutdown: state is already committed. |

Consequences for design: no state lives only in a goroutine, a channel or a closure; an operation is never started before its intent is committed; a cancelled call is `UNKNOWN`, not `FAILED`, until evidence arrives; and parallelism in the plan (a parallel node in the tree) is a property of the stored plan, not of how many goroutines happen to exist. Crash tests (hooks after intent, after dispatch) extend to parallel operations: kill the process with two operations in flight and verify both are resolved once.

## 8. Risks and open questions

- A scripted model hides prompt problems; mitigated by the golden corpus and live runs, which must start by slice 5.
- Cassettes go stale on every prompt edit; accepted, with a re-record command and a review of the diff.
- A model-written reply with a correct claim list can still say something false in its text; the check is declared claims plus live-mode entailment and judges, not proof.
- Live evaluation costs money and needs credentials supplied by the owner; budget per run is a setting.
- Model-written replies cost a call and latency per reply; see `interaction-reliability.md`, section 3.12.
- Decisions listed in `conversation-model.md`, section 9, are still open; slice 0 does not need them (a narrator failure fails the turn).

## 9. Status of slice 0 (2026-11-14)

Built, with the scenarios and unit tests passing (`go test -tags integration` over `runtime/internal/scenarios` and the packages below):

- `runtime/dataplane/prompts`: versioned prompt store (id, version, hash), the interpreter prompt (v2, no reply text) and the narrator prompt (v1), both structured with role, rules, output format and 4 to 5 examples; tests check the structure.
- `runtime/dataplane/narrator`: facts, strict decoding, claim check (an assertion must name an existing fact of the right kind), one retry with the reason fed back, escaped rendering of user text into tags. A model outage or a persistent rejection is an error; nothing replaces it.
- `runtime/dataplane/interaction`: no reply text anywhere (the response hint, the fixed replies and the router's reply table are gone); the router and `Decide` return acts and a work flag only.
- `runtime/dataplane/goalagent`: the agent fails closed without an interpreter and a narrator; the acknowledgement and the completion message are written by the narrator from facts; the engine's report operation carries facts, not text, and the reporter writes the message at posting time with no database transaction open during the model call.
- `runtime/internal/evalkit/evals`: spec format (strict, versioned, derived-from), scripted user with deterministic modifiers (typos, filler, shout), transcript, deterministic criteria, `pass@1` and `pass^k`, and a cassette (record, replay, miss on any change of prompt or request) with wrappers for both models.
- `runtime/internal/scenarios`: a spec runner and 6 spec files (booking, booking with typos, chitchat, thanks after booking, chitchat then work, a shouted question), plus the existing scenarios rewritten for model-written text and new narrator scenarios (an unsupported claim is rejected and corrected; persistent over-claiming posts nothing; a narrator outage is a surfaced failure; user words stay data). A mutation check (classifying chat as work) fails the chitchat spec as intended.

Honest limits:

- The model is faked. The narrator fake writes from facts, so the claim check is exercised by deliberate over-claiming, not by a real model's habits. Prompt quality is untested until slice 5.
- The scripted classifier answers with the intent written in the spec; with a real model that label becomes the expectation to score.
- The claim check proves declared claims, not that the sentence is true.
- A narrator failure after the run was submitted fails the turn while the run continues; the user sees a failure and the completion message still arrives. Decision 1 of `conversation-model.md` (what is shown when the model is down) is still open.
- Replay and live modes are only a tested mechanism so far (`ROBOTELOS_EVAL_MODE` other than `scripted` skips): there is no real model adapter yet.
- Latency: every reply is now a model call, including thanks. The router still saves the classification call only.

Next: slice 1 (progress messages) and, in parallel, the Genkit adapter so replay and live runs can start.
