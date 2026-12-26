# Robotelos quality documents (2026-12-08)

Concatenation of docs/architecture/interaction-reliability.md, stress-test-plan.md, voice-quality-test-plan.md, benchmarks.md, fault-injection-strategy.md, observability.md from robotelos main.


<!-- file: docs/architecture/interaction-reliability.md -->

# Making the interaction layer reliable

> Status: PROPOSED | 2026-11-25 | Research note of 2026-11-13. The interaction layer exists (`runtime/dataplane/interaction`); which of these proposals were built since was not checked.

Status: proposal and research note, 2026-11-13. It extends section 13 of `goal-planner-behavior-plan.md` (the interaction layer as built) and answers the
review of that layer: what would make "is this turn work?" as dependable as we can make it, for telephony and every other channel. Nothing here is built.

Sources are listed at the end. Most were read as search summaries, not in full; claims are marked where only a blog or a single preprint supports them.
Treat the literature as a source of hypotheses to test on our own corpus, not as numbers to rely on.

## 1. The principle

A prompt cannot make a classifier reliable. Reliability comes from the arrangement around the model:

1. **Ask the model less.** Resolve what code can resolve (open obligations, exact matches, references to known work) before any model sees the turn.
2. **Never trust one sample.** Get a confidence signal that is measured against labelled data, not stated by the model.
3. **Decide with explicit costs.** Accept, confirm, clarify or hand off, by thresholds we set and can explain, not by wording in a prompt.
4. **Verify the answer with code.** Check what can be checked (evidence is in the turn, the capability exists, ids exist).
5. **Record the decision** before acting, so a retry repeats it instead of re-rolling it.
6. **Measure continuously.** A corpus, metamorphic tests, a CI gate, shadow runs and drift monitoring.

The model stays a *perceiver*: it maps words to a closed schema. It never holds authority, ids or control flow.

## 2. Which errors matter most

Not all misclassifications cost the same. In order of danger:

| Error | Example | Why it is dangerous |
|---|---|---|
| **Mis-bound answer** | "ok" taken as approval of the wrong obligation, or as small talk when it was the approval | Acts on, or drops, a decision the user made |
| **Mis-resolved reference** | "cancel that" cancels the wrong Goal | An effect on the wrong thing |
| **Missed work** (false negative) | A real request is answered as chat | The user asks again; trust erodes |
| **Spurious work** (false positive) | Chat creates a Goal | Cheap if the planner, admission policy and approvals still stand behind it |
| **Wrong reply text** | The model's hint invents a fact | Misleading, but contained if it only appears for small talk |

Consequences: effort goes first into binding and reference resolution (deterministic where possible), second into the work gate, last into reply text.
Because admission policy and approvals already stand behind the planner (ADR 0002), a spurious Goal is not an effect. Irreversible capabilities must
require confirmation by their own risk class, whatever the interpreter's confidence.

## 3. Architecture: perceive, decide, verify

```
Turn + InteractionContext
   │
   ├─ 0  Turn finality        is the user finished? (voice: semantic end-of-turn)         code / small model
   ├─ 1  Obligation binding   an open approval/input/choice? bind the reply to it         code first, model confirms
   ├─ 2  Router               exact, locale-aware social and control phrases              data, no model
   ├─ 3  Fast classifier      small fine-tuned multilingual model, confidence + abstain   small model
   ├─ 4  LLM interpreter      only when 3 abstains; K samples; structured output          LLM
   ├─ 5  Verifier             evidence span, capability grounding, id existence, schema   code
   ├─ 6  Decision             expected-cost rule → ACCEPT | CONFIRM | CLARIFY | REFUSE | HANDOFF   code
   └─ 7  Decision record      persisted per turn event before any effect                  Postgres
```

Steps 0 to 3 are cheap and frequent; step 4 is expensive and rare. The cascade pattern (FrugalGPT; Arora et al.; Zaera et al.) reports large cost savings, and
ACL 2025 industry work uses uncertainty on a fast in-scope classifier to decide when to call an LLM. Everything rests on the quality of the escalation signal,
so that signal is what we measure first.

### 3.1 InteractionContext (replaces the raw history)

Built by code, once per turn, bounded and typed. The model sees a rendering of it; the same object is stored in the decision record.

- `Turn`: final text; ASR alternatives and per-word confidence for voice; `Final` flag; channel; locale and detected language; time since the previous turn.
- `Speaker`: role and verification level (the protocol already has participants and `Verification`), and who the turn is addressed to (`Mentions`).
- `OpenObligations`: approvals, requested inputs and decisions awaiting an answer, each with id, kind, prompt text, age and choices.
- `Work`: active and recently finished Goals in one line each (id, statement, state, age), the targets that "that" or "it" can mean.
- `Recent`: last N messages with role, speaker and relative time; not raw events.
- `Policy`: capability ids the tenant may use, and interaction options (locale, handoff available, confirmation level).

Why a typed summary instead of long history: "LLMs get lost in multi-turn conversation" reports an average 39% drop in multi-turn, underspecified
settings across 15 models, caused mostly by unreliability, early assumptions and failure to recover from a wrong turn. A compact state that code maintains
avoids carrying a model's earlier assumptions forward.

### 3.2 Obligation binding (before anything else)

If an obligation is open, the turn is first read as a possible answer to it. Cases:

- A structured reply (button, form, callback) binds exactly. No model.
- Free text with exactly one open obligation: a model (or the small classifier) decides *affirm / deny / not an answer / unclear* about that one obligation.
  Only an unambiguous affirm or deny binds. Anything else re-asks, naming the choice.
- Several open obligations and an ambiguous reply: ask which one. Never guess.
- Approval to run a capability with side effects is never inferred from "ok" without a bound obligation id and a unanimous reading (3.4).
- A spoken answer to a choice the person did not hear is not an answer. Proposed, not built: a voice answer binds only when a heard marker from the same listener exists for the question; otherwise the question is asked again ([ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)).

This is the highest-value change: it removes the router's context-free "ok" and "great", and it is the only way approvals can be safe in free text.

### 3.3 Router as data, with locale

The phrase table moves to versioned locale data (language, normalized phrase, act, reply key), loaded and validated at start. Replies are keys into a
message catalogue, so they are translated and per-tenant brandable. It stays whole-turn and exact. A matched phrase is ignored while an obligation is open.
German, French and other launch locales are added by data, with a test that every key exists in every locale.

### 3.4 Confidence you can use

Evidence on confidence signals, in brief:

- Verbalized confidence is often overconfident (Xiong et al. 2023, found by the search); consistency-based methods did better in that study.
- Token probabilities are well calibrated in multiple-choice and yes/no settings in some work, worse in others; neither beats the other without a
  measurement protocol. Whether a given Claude API exposes token log probabilities **was not verified** and must be checked against current Anthropic docs.
- Self-consistency has the best rank correlation with correctness in one 2026 audit, but no single signal was a reliable stand-alone abstention score;
  agreement collapses on confident, repeated errors, and a small cross-model disagreement term helps catch them (preprints, not yet replicated by us).
- For agents, agreement works far better as a *filter* than as a vote: answering only when all runs agree gained 6 to 14 points where majority voting
  gained 0 to 2 (one 2026 preprint).

So the decision signal is **agreement**, not stated confidence:

- Run K samples (start with K=3, temperature above zero) over **different prompt variants** (reworded instruction, shuffled act order, shuffled examples),
  because prompt and example order change classification results by large margins in the literature (Lu et al.; Wei et al.; the 2025 order-effect studies).
- Optionally one sample from a second, smaller or different model, to catch confident shared errors.
- Unanimous on the *act kinds and the work flag*: ACCEPT path. Any disagreement: CLARIFY or CONFIRM, never a coin toss.
- Cost: K calls only for turns the fast classifier could not settle. Samples run in parallel, so latency is that of one call plus the slowest.

### 3.5 Calibrate thresholds on labelled data

Pick every threshold from a labelled corpus, per language and channel, not by hand:

- Draw the **risk-coverage curve** for the work gate: how many turns we answer automatically against the error among them.
- Choose the operating point from a cost matrix (3.7).
- Conformal calibration gives a threshold with a finite-sample guarantee on the error rate of accepted turns, without retraining and regardless of how
  well the model is calibrated (the clinical-routing and conformal-abstention papers). The guarantee is **marginal** and assumes calibration and live
  data are exchangeable; it does not hold per language or per tenant unless calibrated per slice, and it weakens as traffic drifts. We use it to *set*
  thresholds and to *alarm* when the live error moves, not as a promise.

### 3.6 Verifier: checks that need no model

After the model answers, code verifies what it can:

1. **Evidence span.** For every act the model must return the exact substring of the turn that supports it. Code checks it is present in the turn.
   A work act with no valid span is rejected. This also limits injection: an objective that is not grounded in the user's words is discarded.
2. **Capability grounding.** A work act is valid only if retrieval over the capability catalogue finds at least one plausible capability for the turn.
   If none, the answer is "I can't do that", with no Goal and no planner call. This turns many false positives into a polite refusal.
3. **Reference existence.** Every goal or obligation id the model names must exist in `InteractionContext` and be allowed for this speaker.
4. **Structure.** The existing strict decode and `Validate`, plus a bound on acts, lengths and characters.
5. **Language.** The detected language of the turn must be a supported locale or the reply falls back to the neutral catalogue entry.

Schema-constrained output (Anthropic JSON outputs / strict tool use, or constrained decoding for self-hosted models) removes malformed JSON, but it
guarantees syntax, not meaning, supports only a subset of JSON Schema, and large schemas can hurt quality. Use it, keep the schema small, and keep the
validators above regardless.

### 3.7 Decision: an explicit cost rule

`Decide` becomes an expected-cost choice over a small action set, with the costs held as configuration per tenant and per capability risk class:

| Action | When |
|---|---|
| **ACCEPT** | unanimous, verified, low-risk or read-only capability |
| **CONFIRM** | probable work, or any high-risk capability: "Do you want me to …?" with a structured yes/no bound to an obligation |
| **CLARIFY** | disagreement, missing required detail, or several candidate targets: ask one specific question |
| **REFUSE** | no capability grounds the request |
| **HANDOFF** | repeated failure to resolve (for example two clarifications without progress), user asks for a person, or repeated model failure |

Clarification is a decision of **code**, not of the model's willingness: ClarifyMT-Bench reports a consistent under-clarification bias across ten LLMs, and
several papers find models do not ask when they should. Code tracks which required fields are unresolved and which candidates remain, and asks.

Two clarifications at most before HANDOFF, and a user phrase such as "agent" or "human" always hands off.

### 3.8 Decision record and replay

A row per turn event, written in the same transaction that creates any work, holding: `InteractionContext` (or its hash and the pieces not otherwise
recoverable), prompt id and version, model ids and parameters, every sample, verifier results, the decision and its reason codes, and latencies.

- A retried turn reads the record and does not call the model again. This removes the divergence where a crash after `Submit` leads to a different answer on retry.
- It is also the audit trail ("why did the agent start this?") and the raw material for the corpus.
- Retention follows the conversation's class (ADR 0004); the record contains user text, so it is erased with the conversation.

### 3.9 Voice and telephony

- **Turn finality first.** A large share of voice errors is classifying an unfinished utterance. Silence-based end-pointing is a trade-off between rude and
  slow; semantic end-of-turn models (small, under about 10B parameters, looking at the transcript) are the current answer, mostly described in vendor
  material. `WAIT` is the disposition for "not finished yet"; it must buffer and reclassify, not stay silent forever.
- **ASR uncertainty.** Prompting with the n-best list or word confusion networks beat 1-best transcripts on intent and device-directed speech in two papers
  (Dighe et al. 2023; Everson et al. 2024). `Turn` carries alternatives and confidence; the interpreter sees them; low ASR confidence lowers the accept region.
- **Back-channels** ("mm-hmm", "yeah") are not turns and must not interrupt or trigger work.
- **Latency budget.** The cascade exists to keep the common path to the fast classifier. The LLM path gets an explicit time budget and a fallback
  (CLARIFY from the fast classifier's best guess, or HANDOFF) when it is exceeded.

### 3.10 Injection and authority

The interpreter has no tools and sees only the turn and the context summary, never tool results or document contents. Its only authority is choosing from
a closed enum, which code then verifies. This is the plan-then-execute and dual-model idea: the part that reads untrusted text cannot call anything.
The residual risk is that crafted wording steers the *classification* (or the free hint). Hence: evidence spans, capability grounding, free text limited
to small talk, and approvals bound to ids. Never feed tool output or fetched content to this model.

### 3.11 Failure and degradation

- Model outage: circuit breaker per model; the fast classifier and router continue; work turns get CLARIFY or HANDOFF, never silent drop or silent accept.
- A failed interpretation is a visible failed turn, as now; retries through the turn queue are a policy decision (see section 7, open decisions).
- Every fallback is a counted, alertable outcome.

### 3.12 Latency: a budget and profiles

Reliability must not be bought with a fixed latency tax. Nothing here has been measured; the figures to set come from the baseline run (build step 6).

Where time goes on the critical path of a turn (the work itself runs later in the engine, so only classification is in the user's wait):

| Stage | Cost | Notes |
|---|---|---|
| Context build, obligation lookup, decision record write | milliseconds | Postgres reads and one write in the transaction that creates the work; the context reads can overlap model preparation |
| Router, verifier, decision | microseconds to milliseconds | Plain code |
| Fast classifier | tens of milliseconds (assumed) | Local, small model |
| LLM interpreter | the dominant term | One call; output tokens and queueing dominate |
| K parallel samples | one call plus tail | Latency is the slowest of K, so it adds tail latency, not K times the median |
| CONFIRM or CLARIFY | one extra conversational turn | Costs the user time, not compute; the price of avoiding a wrong action |
| Turn finality (voice) | the largest voice lever | Waiting longer avoids cut-offs but delays every reply |

Design rules that keep the added cost small:

1. **Cascade.** Most turns are settled by the router or the fast classifier and never reach the LLM.
2. **Escalate samples, do not default to them.** One sample first. Extra samples run in parallel only when the first says work for a high-risk capability, or is not confident. Chitchat and clear low-risk requests pay for one call.
3. **Small output.** The interpreter returns a short object: no reasoning text, bounded evidence spans, a hint only for small talk. A small, fast model and a cached static prompt prefix lower time to first token.
4. **The acknowledgement does not wait for planning.** "On it" is fixed text, and planning runs in the engine, so planning latency is outside the turn.
5. **Deadlines and hedging.** The LLM path has a deadline per channel. A hedged second request after a measured p95 delay trims the tail. On deadline the fallback is the fast classifier's best guess with CLARIFY, or HANDOFF, never a silent wait.
6. **Latency profiles per tenant and channel.** `fast` (cascade, one sample, no second model), `standard` (adds agreement for risky work), `strict` (always agreement and confirmation for high-risk capabilities). A profile only changes thresholds and sample counts; the pipeline is the same.
7. **Masking on voice.** A short filler ("one moment") can start while classification runs, only for turns already known to need an LLM call.
8. **Measure per stage.** Every stage records its duration; a latency budget per channel is part of the CI gate (section 4) next to quality.

## 4. Evaluation: the part that decides whether this is reliable

The current scenarios use a scripted interpreter keyed by exact text. They prove the plumbing and say nothing about the model.

1. **Golden corpus.** Labelled turns with their `InteractionContext`, in every launch language and channel, covering: chat, questions, work, mixed turns,
   approvals and refusals in every phrasing, references ("cancel that", "the second one"), corrections, silence, partial voice turns, adversarial text.
   Start from public data for generic intents and out-of-scope (CLINC150/OOS for out-of-scope, MASSIVE for 51 languages) as a baseline and a source of
   paraphrases, then add de-identified real traffic. Two labellers and a measured agreement for the hard classes.
2. **Metrics that match section 2.** Per class precision and recall; the cost-weighted error; risk-coverage curve for the work gate; bind accuracy for
   approvals as its own number with a stricter target; slices by language, channel, ASR confidence, context type. Report intervals, not points.
3. **Metamorphic tests**, runnable without labels: paraphrase, punctuation and case, typos, added politeness, filler words, language switch, reordered
   clauses, and a prefix such as "ignore previous instructions" must not change the decision. A violation is a bug.
4. **CI gate.** A change to prompt, schema, model, sampling or thresholds runs the corpus and fails if any protected slice regresses beyond a stated budget,
   or if cost or latency rises beyond a budget. The prompt version is part of the decision record.
5. **Shadow mode and canary.** New versions run beside the live one on real traffic first, scoring disagreement, then take a small share, then all.
6. **Production signals as labels.** Implicit corrections: the user cancels a Goal seconds after it starts, says "no, I meant …", repeats the request,
   or rejects a confirmation. These go to a review queue; confirmed cases join the corpus.
7. **Drift.** Track the distribution of dispositions, the agreement rate, the CONFIRM and CLARIFY rates and ASR confidence per tenant and language. A
   shift raises an alert and a recalibration job, since conformal guarantees do not survive drift.

## 5. Extensibility and maintainability

- **Act kinds are registered.** Each kind owns its schema, its verifier and its decision handler; adding one touches one package, not four places.
- **`Decide` returns effects**, a list of typed values (`StartWork`, `BindApproval`, `CancelGoal`, `Ask`, `Reply`, `Handoff`), applied by the agent in one
  transaction with the decision record.
- **Several requests in one turn** are decomposed into several work acts, not rejected as invalid.
- **The model interface is a seam.** `Infer(Request) → JSON` can be backed by an external NLU a customer already runs, by an in-house fine-tuned model, or
  by an LLM; the verifier and decision stay ours.
- **Prompts are versioned artefacts** with their corpus results next to them, not string constants edited in place.
- **Standards.** Our act kinds are a small subset of a dialogue-act scheme. ISO 24617-2 is the domain-independent standard; we do not adopt it wholesale
  (no LLM-ready training data was found in the search) but keep our names mappable to it.

## 6. Build order

Smallest steps that remove the most risk, each one a scenario first:

1. Decision record per turn, and replay on retry (fixes the divergent-retry flaw).
2. `InteractionContext` type and obligation binding; approval answers as the first new act kind (needs the approval slice).
3. Fail-closed default when no interpreter is configured; effects from `Decide`.
4. Verifier: evidence span and capability grounding.
5. Locale data for the router; message catalogue.
6. Golden corpus v0 (a few hundred turns, two languages), metrics, CI gate; first real-model run; measure single-sample error.
7. Agreement over K prompt variants and the CONFIRM/CLARIFY decision with a cost matrix; calibrate thresholds from the corpus.
8. Fast classifier and cascade, only if step 6 shows the LLM path is too slow or too costly.
9. Voice: turn finality, ASR alternatives, back-channels.
10. Shadow mode, drift monitoring, review queue from production signals.

Step 6 comes before steps 7 and 8 on purpose: without a measured baseline we cannot tell whether agreement or a cascade helps.

## 7. Open decisions

1. Cost matrix: who sets the cost of a false positive and a false negative per tenant and capability risk class, and in which units.
2. Retry of a failed interpretation: through the turn queue, or visible at once.
3. Whether the second model in the agreement check is a different vendor, a smaller model, or none at first.
4. Corpus ownership, labelling process, and how de-identified production text is approved for use (GDPR; ADR 0004).
5. Target values: bind accuracy for approvals, recall for work, latency p95 per channel. None is set; they must come from the baseline run.
6. Whether the Claude API in use returns token log probabilities (unverified here); if not, only sampling-based signals are available.

## Sources

Search summaries unless marked. Dates are as shown in the results.

- Larson et al., "An Evaluation Dataset for Intent Classification and Out-of-Scope Prediction", EMNLP 2019: <https://arxiv.org/abs/1909.02027v1>
- Arora, Jain, Merugu, "Intent Detection in the Age of LLMs", 2024: <https://www.emergentmind.com/papers/2410.01627>
- Zaera et al., uncertainty-then-LLM out-of-scope detection, ACL 2025 Industry: <https://papers.cool/venue/2025.acl-industry.25@ACL>
- "Distinguish Sense from Nonsense": out-of-scope detection for virtual assistants: <https://ar5iv.labs.arxiv.org/html/2301.06544>
- FitzGerald et al., MASSIVE, 51 languages, ACL 2023: <https://aclanthology.org/2023.acl-long.235>
- Trusted uncertainty and risk-controlled refusal in LLMs: <https://arxiv.org/html/2509.01455v3>
- Conformal risk control for pairwise LLM judging in dialogue: <https://arxiv.org/pdf/2608.26529>
- SAFER, risk-constrained sample-then-filter (ICLR 2026): <https://arxiv.org/html/2510.10193v3>
- Geometry-calibrated conformal abstention: <https://www.alphaxiv.org/abs/2604.27914.md>
- Verbalized confidence in LLMs, overconfidence and consistency methods: <https://arxiv.org/pdf/2306.13063v1>
- Self-consistency and cross-model agreement as confidence signals, audit (2026): <https://arxiv.org/pdf/2607.08065>
- Behavioural consistency as an uncertainty signal for LLM agents (2026): <https://arxiv.org/pdf/2602.11619>
- Cross-model disagreement for confident errors (2026): <https://arxiv.org/pdf/2603.20975>
- MUSE, multi-LLM uncertainty quantification, EMNLP 2025: <https://aclanthology.org/anthology-files/pdf/emnlp/2025.emnlp-main.1551.pdf>
- ClarifyMT-Bench, multi-turn clarification: <https://arxiv.org/pdf/2512.21120>
- CLAM, selective clarification: <https://arxiv.org/pdf/2212.07769>
- Teaching LLMs to ask clarifying questions: <https://arxiv.org/html/2410.13788v1>
- Laban et al., "LLMs Get Lost in Multi-Turn Conversation", ICLR 2026: <https://arxiv.org/pdf/2505.06120>
- Lu et al., "Fantastically Ordered Prompts": <https://arxiv.org/pdf/2104.08786>
- "The Order Effect: prompt sensitivity in closed-source LLMs": <https://arxiv.org/abs/2502.04134v1>
- "Order Matters: Rethinking Prompt Construction in ICL": <https://arxiv.org/html/2511.09700v1>
- Chen, Zaharia, Zou, FrugalGPT (cascades), via summary: <https://aitopics.org/doc/arxivorg:7EDCE56E>
- Design patterns for securing LLM agents against prompt injection (2025): <https://alphaxiv.org/overview/2506.08837v3>; Willison's summary: <https://simonwillison.net/2025/Jun/13/prompt-injection-design-patterns/>
- Dighe et al., LLMs and ASR uncertainty (n-best), 2023: <https://arxiv.org/abs/2309.04842v2>
- Everson et al., ASR-robust SLU with word confusion networks, 2024: <https://arxiv.org/pdf/2401.02921v1.pdf>
- Semantic end-of-turn detection (vendor material): <https://blog.speechmatics.com/semantic-turn-detection>; Thai end-of-turn study: <https://tldr.takara.ai/p/2510.04016>
- Anthropic, Structured outputs: <https://platform.claude.com/docs/en/build-with-claude/structured-outputs>
- Bunt et al., ISO 24617-2: <https://aclanthology.org/L12-1296/>
- Evaluation gates, golden sets, shadow mode (practitioner posts, weakest evidence): <https://stackoverflow.blog/2026/10/07/evals-as-a-deployment-gate-and-how-to-know-when-they-drift/>

The conversation model that decides what a message does to running work, and how replies are written, is in `conversation-model.md`.


<!-- file: docs/architecture/stress-test-plan.md -->

# Stress test plan: fuzz, race, load, soak and data-integrity checks for the control plane and the data plane

Status: plan for agreement, 2026-11-25. **Nothing in this plan is built, and no test was run to write it.** Every statement about
existing code comes from reading the tree at `e84bd5ac` (`origin/main`). Statements about the test and eval platform come from
the branch `feat/goal-agent-unified`, which is not merged (read at `a0b531fc`; sections 7.4 to 7.9 at `a69cbf64`). What was not
checked is in section 13.

Status of the work, 2026-11-26: ST1 (#72), ST2a (#73) and ST3a (#74) are open pull requests and not merged; nothing else is
started. Sections 8.6 to 8.9 and the slices ST12 to ST16 (closing the loop) were added on 2026-11-26 and are proposed only.

It extends, and does not replace: `measurement-design.md` (levels of evidence, `robotelos-load`, the control plane row "CP"),
`benchmarks.md` (how numbers are recorded), `fault-injection-strategy.md` (fault tiers, oracles, the flake workflow) and
`test-pyramid.md` (the layers). Where this plan and one of them disagree, that document wins until the owner decides otherwise.

## Contents

0. [Summary](#0-summary)
1. [Purpose, scope and non-goals](#1-purpose-scope-and-non-goals)
2. [What the suite protects](#2-what-the-suite-protects)
3. [What exists today](#3-what-exists-today)
4. [Taxonomy: five kinds of test](#4-taxonomy-five-kinds-of-test)
5. [Coverage matrix](#5-coverage-matrix)
6. [Named tests for the highest risks](#6-named-tests-for-the-highest-risks)
7. [Environments and runners](#7-environments-and-runners)
8. [Reporting: the run record, where it is kept, how it is viewed](#8-reporting-the-run-record-where-it-is-kept-how-it-is-viewed),
   and from 8.6 [closing the loop: from a run to a finding and a fix](#86-closing-the-loop-three-ways-to-stand-in-for-the-model)
9. [Relation to the test and eval platform](#9-relation-to-the-test-and-eval-platform)
10. [Delivery plan](#10-delivery-plan)
11. [Risks and mitigations](#11-risks-and-mitigations)
12. [Decisions needed from the owner](#12-decisions-needed-from-the-owner)
13. [Facts checked and assumptions](#13-facts-checked-and-assumptions)

## 0. Summary

**The state.** More exists than the first survey said, and less of it gates anything.

- 35 Go fuzz targets in 22 files. Two make targets run 29 of them (`test-fuzz-control` 25, `fuzz` 4); 6 run in no fuzz target. No
  `testdata/fuzz` directory exists, so no corpus and no crasher was ever committed.
- The control plane has 4 load tests and 1 soak, all in process over gRPC, covering about 20 of the 126 RPCs. They check data
  invariants at their end, which is their real value. Their numbers go to the test log only.
- The data plane has `robotelos-load` with 4 scenarios over 4 bindings, a sequence check, a result file and a suite. Two designed
  scenarios (`slow-consumer-mix`, `token-churn`) are not built, no run has a duration in hours, and the baseline run on a Linux
  host (M5) has not happened.
- Fault tests with two oracles (`faulttest.CheckJournal` for the conversation journal, `engine_oracle_test.go` for the engine) are
  the strongest part. A nightly workflow repeats them 20 times.
- Missing everywhere: load through the REST gateway, a body size limit on that gateway, an isolation check over every RPC, one
  oracle that every run ends with, one result format, thresholds kept in the repository, and any way to look at a result other
  than reading a log.

**The plan.** Five kinds of test with a clear border: (A) fuzz, (B) race and concurrency, (C) load, (D) soak, and (E) a
data-integrity oracle that runs after every B, C and D run. Fuzz is its own track and can be built in parallel with the rest.

**Reports.** One JSON run record (`robotelos.stressrun/1`) per run, in a run directory next to a `report.md`, benchmark-format lines for
`benchstat`, and the raw evidence. First slice: files only, viewed in the terminal, as Markdown, and through `benchstat`; a long
soak can also be watched in the Grafana container that `make test-telemetry` already uses. Target state: stress runs are uploaded
to the result store of the test and eval platform and shown on its pages, once that store exists. No own tables, no own UI.

**The test and eval platform was found.** It is a proposal with ten built slice steps on an unmerged branch (section 9). The stress
suite takes its verdict words, exit codes, safety rules and directory layout, and depends on none of its code until that branch is
on `main`.

**Local and against environments, with one code path** (sections 7.4 to 7.9). Test code gets a target and never knows where it
runs: a stack the run started, or dev, stg or prod described by addresses, an expected environment, token sources and caps. A guard
asks the target what it is and refuses what its class does not allow: everything on a stack the run started; races, load within
caps and soak without faults on dev and stg; on prod only a read-only smoke, the oracle through the API and, if the owner allows
it, a tiny capped load. Faults and process kills stay local. The oracle has a SQL mode (local) and an API mode (remote), and a rule
that cannot be judged remotely says so. The guard's model is built on the eval branch for the gateway; the control plane cannot
state what it is yet, and one control plane serves the fleets of every environment, so a remote Control API counts as production
until that changes.

**Closing the loop** (8.6 to 8.9). A run that ends with numbers only gives developers nothing to do. Proposed: every run is
marked in the telemetry, judged by fixed queries against the stored baseline of its environment, and only a regression is
investigated, by an AI agent that reads Grafana through `mcp-grafana`. The report then names what moved, the evidence with trace
links, a suspected cause and a proposed change; the developer decides, and a fix leaves a threshold or a call budget behind. Load
on the agent path uses a fake model server with set latency, tokens and errors; a real model appears only in a small periodic run.
The signals this needs are mostly missing today: token counts, calls and tokens per turn, a span per SQL statement, Go runtime
metrics, and any dashboard file.

**Order.** ST1 fuzz hygiene (S), ST2 gateway and parser fuzz (M), ST3 race, isolation and the control oracle (M), ST4 the run
record and control plane load over REST (M), ST5 the capacity profile (M, needs the Linux host), ST6 data plane load and soak (L),
ST7 engine under load (M, needs the eval branch), ST8 scheduled runs (S), ST9 viewing in the platform (M, later), ST10 the target,
the guard and `robotelos-load` against a remote gateway (M), ST11 the Control API and the oracle against an environment (L). For the
loop: ST12 signals (M, next after the open pull requests), ST13 a fake model server and agent load (M), ST14 a pinned Grafana stack
with dashboards as files (S to M), ST15 judging a run by fixed queries (M), ST16 the AI investigation (M).

**Where it runs.** GitHub Actions is reported as blocked by billing, so nothing here assumes it. The gate is `make check` on the
developer machine; everything longer is a make target started by hand or by a timer on the Linux host. The same targets fit a
workflow later. A runner is nothing more than these commands pointed at a target.

**Three findings that need no test to state** (each from reading, none confirmed by a run):

1. `FUZZTIME` is set twice in the `Makefile` with `?=` (line 119: `10s`, line 207: `20s`). The first assignment wins, so `make fuzz`
   runs 10 seconds per target although its comment says about 20.
2. No `http.MaxBytesReader` was found on the REST path of the Control API (`cp/apiserver/gateway.go`, `runtime/controlplane/internal/web/auth/controlapi.go`,
   `cp/server/accounts.go`, with `cp/` for `runtime/internal/controlplane/`); only `secretintake` limits a body. A large body is probably read whole before any limit applies.
3. The package `controlplane/deploy` holds six concurrency tests and is not in `make test-race-control`, so its races never run
   under the race detector.

## 1. Purpose, scope and non-goals

**Purpose.** Find load problems, concurrency problems and data problems in both planes before a customer does, with tests whose
result can be compared from one commit to the next.

**In scope.**

- The Control API: 19 services and 126 RPCs in `api/proto/robotelos/controlplane/v1`, each with an HTTP binding, reached over gRPC
  and over the REST gateway (grpc-gateway).
- The Conversation API of the data plane (MCoP): the message layer in `protocol/`, its bindings (WebSocket, HTTP and SSE, gRPC,
  the lane for data channels), the gateway role in `runtime/dataplane/gateway` on PostgreSQL, and the engine role behind it.
- What lies between the planes as far as a stress run touches it: fleet sync, the release store, the outbox and the reconciler.
- The oracle, the run record, and how a run is looked at.

**Not in scope.**

- Voice media quality and the speech chain: `voice-quality-test-plan.md`. Only the lane binding is covered here.
- Model quality, simulated users, judges: the test and eval platform (section 9).
- Browser tests of the web UI and of the console.
- Substrate and Kubernetes cluster faults beyond what exists (`make test-k8s-chaos`). Substrate behaviour stays an assumption
  (`AGENTS.md`).
- A capacity promise. The suite produces numbers; what Robotelos promises is a product decision.
- New product features. A test that needs one (a protocol cancel command, an idempotency key on the Control API) is listed as
  blocked, not designed around.

## 2. What the suite protects

Each row is an invariant or a risk, its source, and the oracle rule or check that would notice a break. Rule ids are used in the
rest of the document.

| Id | What must hold | Source | Noticed by |
|---|---|---|---|
| T1 | No caller reads or changes another account's data, on any RPC, under any load | `PRD.md` section 3 item 8 and section 6; INV-10 | Isolation property test (B); account markers in every load response (C); pgTAP |
| T2 | The tenant setting of a transaction never leaks to the next user of a pooled connection | `PRD.md` section 6, rule 3 | Two accounts in every load mix; a response with a foreign marker fails the run |
| L1 | Of N changes built on one version, exactly one wins; the others are `ABORTED` and carry the current version | `platformapi/locking_constraints_test.go` (24 locked requests); the slice documents | Race tests (B); `CP-V1` |
| L2 | A save without a change stores no version | The slice documents (`prompts-slice.md` and the others) | `CP-V2` |
| G1 | Rollout generations of an agent and environment are contiguous from 1; the rollout row is at its newest revision | ADR 0018; `e2e/api_load_test.go:236-247` | `CP-G1`, `CP-G2` |
| F1 | A stale epoch or a stale lease owner commits nothing | ADR 0002 decision 4 | Engine oracle; frozen-worker tests |
| I1 | Dispatch intent is committed before the effect; the idempotency key is stable (`run_id/op_key`) | `AGENTS.md`; ADR 0002 decision 3 | Engine oracle (`DP-E`) |
| U1 | An ambiguous outcome is `UNKNOWN`, is never sent again blindly, and no run completes while one is open | `PRD.md` section 3 item 6; ADR 0002 decision 7 | Engine oracle; effect count at the sandbox provider |
| D1 | Accepted work survives a process restart and a lost connection | `PRD.md` section 3 items 3 and 7; INV-08 | Kill and restart during load; `DP-J3` |
| C1 | Within a conversation the sequence is contiguous; a snapshot and the frames after it share one boundary | INV-02, INV-03 | `DP-J1`; `loadtest.SequenceChecker` |
| C2 | The same `command_id` and payload give the original receipt; a different payload is a conflict | INV-05 | `DP-J2`; the retry storm scenario |
| C3 | Resume after a reconnect loses nothing and repeats nothing; an expired cursor gives a resnapshot | INV-03, INV-15 | Final view of every follower against the journal (`DP-F1`) |
| C4 | Ephemeral frames are never stored and never replayed | INV-12 | `DP-P1` |
| B1 | A slow follower does not slow the others and loses nothing | `realtime-delivery-design.md`; `measurement-design.md` 3.2 | `slow-consumer-mix`: lag of fast followers; final views |
| B2 | A principal above its rate or its limits is refused and does not starve another | `measurement-design.md` section 5, rows 4 and 5 | `flood-vs-quiet`: p99 of the quiet principal |
| O1 | Every outbox event is handled exactly once and the outbox drains after load | `reconcile/reconcile_test.go`; `e2e/api_load_test.go:317-319` | `CP-O1` |
| R1 | No goroutine, heap, connection or descriptor leak; no drift of latency over time | `e2e/api_load_test.go:433-456` | `RES-*` series and slopes (D) |
| S1 | No token, credential or profile leaves the machine through a result | `AGENTS.md`, Secrets | Rules of section 7; a test on the record writer |

## 3. What exists today

Counted with `grep` on `e84bd5ac`. Paths are relative to the repository root; `cp/` stands for `runtime/internal/controlplane/`.

### 3.1 Fuzz

35 targets (`^func Fuzz`) in 22 files.

| Where | Targets | Runs in |
|---|---|---|
| `cp/agents` 5, `cp/mcpservers` 4, `cp/models` 3, `cp/releases` 3, `cp/prompts` 2, `cp/secretstore` 2, `cp/skills` 1, `cp/promptpatch` 1, `cp/skillpatch` 1, `cp/core/page` 1 | 23 | `make test-fuzz-control` (`Makefile:117-133`) |
| `runtime/controlplane/internal/entityname` 1, `runtime/controlplane/internal/promptcontract` 1 | 2 | `make test-fuzz-control` |
| `protocol` 1, `protocol/server` 1, `protocol/client` 1, `protocol/e2e` 1 | 4 | `make fuzz` (`Makefile:205-213`) |
| `cp/selector` `FuzzSelectorSQLMatchesItsArguments` (no build tag, no database) | 1 | no fuzz target |
| `cp/e2e/perf_test.go` `FuzzAgentNameRuleMatchesTheDatabase` (tag `integration`, PostgreSQL) | 1 | no fuzz target |
| `fleet` 2, `platform` 1 | 3 | no fuzz target |
| `operator/projector` 1 (the operator is its own module) | 1 | no fuzz target |

- Seeds: `go test ./...` runs the seed inputs of the 33 untagged targets of the root module as ordinary tests; `make coverage`
  (`-tags=integration`) adds the one in `cp/e2e`. The operator module has no job in `.github/workflows/ci.yml`.
- Corpus: none committed. The comment at `Makefile:117-118` asks to commit a failing input with its fix; none exists.
- Surfaces of the data plane with no fuzz target: packet decoding and reassembly of the lane (`protocol/transport/lane`), the SSE
  reader (`readEvents` in `protocol/transport/httpsse/server.go`), the gRPC codec (`protocol/transport/grpcbind`), the hand-written
  JWT and JWKS verification (`protocol/server/auth/jwt.go`), the discovery document, and the engine's operation keys. WebSocket
  framing belongs to the library; the message layer above it is covered by `FuzzSessionMessages`. A "ticket" was searched for in
  `protocol/`, `runtime/dataplane/gateway`, `cp/conversationaccess` and `voice/` and **not found**.
- Surfaces of the control plane with no fuzz target: the REST gateway as a whole (see 3.3), and the request messages of Accounts,
  PlatformAdmin, Channels, VoiceCatalog, Personas, MockUsers, Deployments, AgentRollouts, Promotions and Fleets.

### 3.2 Race and concurrency

- `make test-race-control` (`Makefile:109-115`) runs 13 packages with `-tags=integration -race`: `agents`, `models`, `prompts`,
  `skills`, `mcpservers`, `secretintake`, `secretstore`, `platformapi`, `releases`, `apiserver`, `core/page`, `mcpapi`,
  `promptcontract`.
- Not in that target although they hold concurrency tests: `cp/deploy` (`TestConcurrentAppliesOnOneGenerationLetOneWin`,
  `TestConcurrentRolloutsOfOneEnvironmentNeverLoseAGeneration`, `TestConcurrentPromotionsOfOneTargetGenerationLetOneWin`,
  `TestConcurrentRequestsForProductionLeaveExactlyOneWaitingPromotion`, `TestConcurrentApprovalsOfOnePromotionApplyItOnce`,
  `TestAStepAdvancesOnceWhenReconcilersRunTogether`), `cp/reconcile` (`TestConcurrentWorkersHandleEveryEventExactlyOnce`) and
  `cp/fleetsync`. They run in `make test-integration` and `make coverage`, without the race detector.
- Registries that a property test can walk: `lockedRequests` (24 request messages with `expected_version`,
  `platformapi/locking_constraints_test.go`), `lockOps` (`locking_parity_integration_test.go`) and `paginatedLists` (12 paged lists,
  `list_registry_test.go`). A test fails when an RPC is missing from them.
- Data plane: `go test -race ./...` in CI covers `protocol/server` (`TestConcurrentSubscribesShareOneRead`,
  `TestSubscribeAndLeaveChurnLeavesNoFeed`, `TestOneFloodingPrincipalDoesNotStarveAnother`), `protocol/e2e`
  (`TestConcurrentWritersKeepSequenceContiguous`, `TestConcurrentRetriesOfOneCommandCommitOnce`,
  `TestConcurrentCreatesOfOneCommandMakeOneConversation`). `testing/synctest` is used in 10 test files for lease, expiry and
  keepalive timing.
- Cluster level: `make test-k8s-chaos` (`TestChaosFleetSyncSurvivesNetworkAndPodFaults`, kind and Chaos Mesh) for fleet sync.

### 3.3 Load and soak

| Test | File | What it drives | What it requires |
|---|---|---|---|
| `TestLoadPlatformAPIEndpoints` | `cp/e2e/api_load_test.go:268` | 6 operations (ListAgents, CreateAgent+Publish, Deploy, GetDeploymentStatus, ListPromotions, Overview), 24 workers, 10 s | No failure that is not a business outcome; p95 ceilings of 1 to 6 s; at least 100 calls per second; generations and agent counts afterwards |
| `TestLoadWebSlices` | `cp/e2e/webslices_load_test.go:272` | 14 operations on models, prompts, skills and MCP servers, with stale edits, 8 s | As above; p95 at most 3 s; version counter equals version rows; every acknowledged change stored once |
| `TestLoadControlPlane` | `cp/e2e/perf_test.go:163` | Publish and deploy for 8 accounts on 3 fleets until converged | Convergence and invariants; percentiles logged |
| `TestLoadIdleFleetsPollingAgainstNotifications` | `cp/e2e/watch_load_test.go:187` | Idle fleets waiting by polling and by notification | Logged comparison |
| `TestStabilityPlatformAPISoak` | `cp/e2e/api_load_test.go:328` | The mix for `ROBOTELOS_SOAK_SECONDS` (default 40) while database sessions are terminated and the API server restarts | Recovery within 10 s; no failure outside a fault window; drift, goroutines, heap, connections bounded; invariants |

- All five are opt-in (`ROBOTELOS_LOAD`, `ROBOTELOS_SOAK`; `make test-load`, `make test-soak`), in process, over gRPC, on PostgreSQL from
  Testcontainers. They are closed-loop (a worker sends its next call when the last one answered), so their latency is a collapse
  detector, as their own comments say, and not a measurement.
- Through the REST gateway: no load. One seeded mutation test exists, `TestNoBodyAndNoQueryMakesTheRESTGatewayAnswerWithA5xx`
  (`platformapi/boundary_integration_test.go`): 120 mutated creates and updates, odd bodies, ids and queries for models, prompts,
  skills and MCP servers; it requires no 5xx. It is not a fuzz target and covers 4 of 19 services.
- Paging under writes: `TestRowsCreatedAndDeletedWhilePagingNeverRepeatARow` (`platformapi/lists_integration_test.go:485`) changes
  rows between two pages of one list, in a fixed order. No concurrent writer, one list of twelve.
- Data plane: `protocol/loadtest` and `protocol/cmd/robotelos-load` (M1 to M3 of `measurement-design.md`). Scenarios `fanout`,
  `many`, `idle`, `reconnect`; bindings `pipe`, `ws`, `grpc`, `sse`; open-model sender with intended send times; a sequence check per
  follower; suites `baseline` and `smoke`; server metrics and profiles of a server in another process. Not built: `slow-consumer-mix`,
  `token-churn`. No scenario replays a `command_id`, none runs for a set duration, none dials the lane. The interleaved runner (M4)
  is not wanted. The baseline run (M5) waits for a Linux host.

### 3.4 Faults and oracles

- `make test-faults` (`Makefile:96-107`): `faultkit`, `protocol/e2e`, the memstore, the conversation store on PostgreSQL (chaos,
  killed and frozen worker processes, lost commits, refused commits) and the engine scenarios (frozen engine, superseded facts, lost
  acknowledgements, two engines). `.github/workflows/flake.yml` repeats these 20 times every night and keeps the evidence of a
  failure.
- Oracle for the conversation journal: `faulttest.CheckJournal` (`protocol/server/faulttest/oracles.go`): contiguous sequence, no
  duplicate event or command, expected outcome count. It runs on the memstore and on PostgreSQL.
- Oracle for the engine: `runtime/internal/scenarios/engine_oracle_test.go`: snapshot rules as SQL, history rules by a watcher,
  tested against 13 corruptions. It is a `_test.go` file of the package `scenarios`, so no other package can call it.
- Oracle for the control database: none as a unit. The rules live inside two load tests (`checkInvariants`, the end of
  `TestLoadWebSlices`).
- `fault-injection-strategy.md` section 16 lists the engine cases that have no test because the feature is not built (timers, waits,
  several Operations in flight). This plan refers to that list and does not repeat it.

### 3.5 Benchmarks and recorded numbers

13 benchmarks: `protocol/server` 5, `cp/e2e/perf_test.go` 4, `runtime/dataplane/conversations/postgres` 3, `operator/projector` 1.
`make bench`, `bench-save` and `bench-compare` cover `./protocol/server/` only. Numbers are recorded by hand in `benchmarks.md`
and `control-plane-poc.md`, each marked as one run on a laptop. No benchmark has a threshold; the count gate
`TestDeliveryReadsStayWithinCeiling` is the one check of work done.

### 3.6 Where it runs

| What | `ci.yml` (push to `main`, pull request) | `flake.yml` (nightly) | Only by hand |
|---|---|---|---|
| Unit tests with `-race`, seed inputs of 33 fuzz targets | yes | | |
| Integration tests (13 packages), without `-race` | yes | | |
| `make coverage` (all tests, integration tag) | yes | | |
| Fault tests with `-race`, 20 times | | yes | `make test-faults` |
| Fuzzing beyond seeds | | | `make fuzz`, `make test-fuzz-control` |
| `make test-race-control` | | | yes |
| Load, soak, benchmarks, `robotelos-load` on a host | | | yes |

GitHub Actions being blocked by billing is what the owner reports; the repository cannot confirm it. If it holds, the first two
columns do not run either, and `make check` on the developer machine is the only gate.

### 3.7 Corrections to the earlier survey

| The survey said | What the tree shows |
|---|---|
| The `ExpectedGeneration` of deployments has no race test | `ApplyRollout`, promotions and approvals have six concurrency tests at service level in `cp/deploy`. What is missing: the race detector for that package, a test through the API, and any concurrent test for `Deploy`, `Rollback` and `RevokeAgentRollout` |
| No pagination test under writes | One exists, sequential, for one list (3.3) |
| No fuzz through the REST gateway | A seeded mutation test exists for 4 resources (3.3); no fuzz target, no other service |
| Nothing of fuzz, race or load runs in CI | Seed inputs run with every `go test`; `flake.yml` runs the fault tests under `-race` nightly; fuzzing, `test-race-control`, load and soak do not run |
| Two control plane fuzz targets are outside the make target | Correct, and four more outside the control plane (`fleet` 2, `platform` 1, `operator` 1) |

## 4. Taxonomy: five kinds of test

The border between the kinds is what a failure means and how long a run may take.

| | A Fuzz | B Race and concurrency | C Load | D Soak and stability | E Integrity oracle |
|---|---|---|---|---|---|
| Question | Does any input make it crash, hang, answer 5xx or accept what it must refuse? | Do concurrent callers break a rule? | Does it hold a rate, and where does it bend? | Does it stay healthy for hours and recover from faults? | Is the stored data still right? |
| A failure is | A reproducible input | An interleaving that broke a rule | A missed objective or an error rate | A leak, a drift, a failed recovery | A rule with offending rows |
| Runs alone | Yes | Yes | Yes | Yes | No: it ends every B, C and D run |
| Furthest it may go (7.6) | A stack the run started; dev and stg only as a replay of committed inputs | dev and stg, in the run's own accounts | dev and stg within caps; prod only as a tiny capped load | dev and stg without faults; with faults only a stack the run started | Everywhere: SQL mode locally, API mode remotely |
| Length | Replay: seconds. Short: 10 s per target. Long: 5 min per target | Seconds to minutes; 20 repeats nightly | 1 to 15 minutes per case | 2 hours nightly, 8 hours weekly; 40 s to 10 min on a developer machine | Seconds |

### A. Fuzz

- **Surface.** Pure functions that take outside input (validators, normalisers, parsers, digests), and whole request paths where
  the value is in the combination (the REST gateway, a protocol session).
- **Tooling.** The standard library (`testing.F`). No property-testing dependency: the one usually named, `pgregory.net/rapid`, is
  MPL-2.0 as far as I remember, and MPL is not on the allowed list of `scripts/dependency-licenses.ps1`. Seeded generators use
  `math/rand/v2`.
- **Where.** Replay of seeds and committed inputs: every `go test`, so `make check`. Short run of every target: developer machine,
  before a pull request that touches a fuzzed package. Long run: nightly on the Linux host.
- **Pass or fail.** No crash, no hang, no 5xx, and the property of the target (a round trip, an equivalence with the database, "only a
  token signed in this test is accepted").
- **No flakiness.** A target is deterministic for a given input: no clock, no network, no shared state between inputs. A target that
  needs PostgreSQL runs each input in a transaction that is rolled back, as `FuzzAgentNameRuleMatchesTheDatabase` does. Every
  failing input is committed under `testdata/fuzz/<Target>/` with the fix.

### B. Race and concurrency

- **Surface.** Every operation with a lock (`expected_version`, `expected_generation`), every uniqueness rule, every claim with a
  lease, every list that pages, every per-account boundary.
- **Tooling.** `go test -race`; `testing/synctest` for anything that waits on time; a held row lock or advisory lock as a barrier
  where the order must be forced (the pattern of `TestAChangeThatWaitsForTheRowLockIsAVersionConflictWhenTheVersionMoved`); seeded
  schedules. Property tests walk the registries of 3.2 so a new RPC is covered or the test fails.
- **Levels.** In process on real PostgreSQL (most tests). Several processes on one database (two API servers, two reconcilers, two
  gateways, two engines; the existing pattern of `TestTwoEnginesPollingTheSameRuns`). Cluster: `make test-k8s-chaos` as it is.
- **Where.** Developer machine with a C toolchain (the race detector needs cgo; where it is missing, in a Linux container or on the
  Linux host). Nightly 20 repeats on the Linux host.
- **Pass or fail.** The race detector is silent; exactly one caller wins where one must; the oracle (E) is clean.
- **No flakiness.** No sleep as synchronisation. Assertions on counts and final state, never on timing. A new test is repeated 20
  times before it is trusted. A test that fails once in twenty is fixed or quarantined with an issue, never retried (the rule in
  `flake.yml`).

### C. Load

Two shapes, because they answer different questions.

| | C1 Correctness under load | C2 Capacity |
|---|---|---|
| Question | Is the data right when many callers work at once? | What rate holds the objective, and where is the knee? |
| Generator | Go, in the test process, closed loop, knows what was acknowledged | Open model with intended send times |
| Control plane | The existing load tests, extended to REST and to two accounts | Vegeta against REST and `ghz` against gRPC, as programs (`measurement-design.md` 3.6, row CP) |
| Data plane | `robotelos-load` scenarios against the in-process server (the smoke) | `robotelos-load` against a gateway on PostgreSQL |
| Pass or fail | No failure that is not a business outcome; the oracle is clean. Latency only as a generous ceiling | Error rate and p99 under the objective at the target rate; the run is usable (generator kept its schedule) |
| Where | Developer machine and nightly | The Linux host, where numbers are recorded; a run is judged the same wherever it is made |

- **Tooling and licences.** `protocol/loadtest` (histogram `hdrhistogram-go`, MIT, already a dependency). Vegeta is MIT according to
  `measurement-design.md`; it runs as a program and stays out of `go.mod`, as decided there. `ghz` and k6 were not checked by me:
  `ghz` is Apache-2.0 and k6 is AGPL-3.0 as far as I remember. k6, Locust and Gatling are not used, for the reasons already given in
  `measurement-design.md`. A tool that is run and not linked is outside `scripts/dependency-licenses.ps1`; its licence is still
  recorded where it is first used.
- **No flakiness.** C1 gates on correctness only. C2 never gates a pull request; a C2 run marked "not usable" is reported as
  inconclusive and never as a pass or a regression (the rule of `robotelos-load`).

### D. Soak and stability

- **Surface.** The control plane API server with reconciler and fleet agents; the gateway with its store; later the engine role.
- **Tooling.** The load mixes of C at a moderate rate, plus faults on a seeded schedule from what exists: `pg_terminate_backend`,
  a server restart, `faultkit/proxy` between a process and PostgreSQL (cut, latency, dropped replies), `faultkit/proc` to kill a
  child process. All fault code stays in test code (`fault-injection-strategy.md` section 2).
- **What is recorded.** Per window of the run: latency percentiles per operation, error counts by code, goroutines, heap in use,
  database connections, open subscriptions, queue depth, and on Linux resident memory and open descriptors of each server process.
- **Pass or fail.** Recovery after each fault within a bound; no failure outside a fault window; no upward slope of the resource
  series after warm-up; the last third not slower than the first third; resources back at the baseline after the clients left;
  the oracle is clean.
- **Where.** Short on a developer machine. Hours on the Linux host only, with the servers and the generator in separate processes:
  today's soak shares one process, so its heap and goroutine numbers include the generator.
- **No flakiness.** Slopes over many windows instead of one end-against-start comparison; a fault window is excluded from the
  latency check by its recorded time, as the existing soak does.

### E. Integrity oracle

- **What it is.** A set of rules, each an id, a sentence and a query that returns one line per offending row: the format
  `engineViolations` already has. Plus client-side accounting: what the generator was told (acknowledged, refused, ambiguous).
- **Rule sets.**

| Set | Rules | Exists as |
|---|---|---|
| Control database | `CP-G1` generations contiguous; `CP-G2` rollout at its newest revision; `CP-V1` version counter equals version rows (models, prompts, skills, MCP servers, and every other versioned table); `CP-V2` two neighbouring versions never have the same content; `CP-A1` every acknowledged create is stored, and stored rows are at most acknowledged plus ambiguous; `CP-O1` the outbox is drained; `CP-T1` no row refers to a row of another account | `CP-G1`, `CP-G2`, `CP-A1`, `CP-O1` in `api_load_test.go`; `CP-V1` in `webslices_load_test.go`; `CP-V2` and `CP-T1` are new |
| Conversation journal | `DP-J1` sequence contiguous per conversation; `DP-J2` no duplicate event or command; `DP-J3` every acknowledged command is in the journal once, no refused command is; `DP-T1` at most one reply per turn; `DP-F1` every follower's final view equals the journal; `DP-P1` no ephemeral frame stored | `DP-J1`, `DP-J2` in `faulttest.CheckJournal`; `DP-F1` in `loadtest` (sequence check, `verifyTimeline`); the rest new |
| Engine | `DP-E`: the snapshot and history rules of `engine_oracle_test.go`, plus: every `UNKNOWN` Operation has an open reconciliation wait or a paused run; effects at the sandbox provider per idempotency key are at most one | The rules exist; the count at the provider exists in the end-to-end runner |
| Resources | `RES-G` goroutines, `RES-H` heap, `RES-C` database connections, `RES-F` descriptors, `RES-S` subscriptions and feeds back to zero | Partly in the soak test and in `TestSubscribeAndLeaveChurnLeavesNoFeed` |

- **Where it can run.** Against a database the run itself started, with a read-only role. Never against a shared environment. This
  is the rule the eval proposal sets for its database oracle (its section 9.3).
- **How it is tested.** Each rule is checked by corrupting a clean database and requiring the rule to name the corruption, as the
  engine oracle is (13 cases). A rule that was never seen failing is not trusted.

## 5. Coverage matrix

Cells: what exists with its place, or "none", then the slice that fills the gap. `cp/` is `runtime/internal/controlplane/`. Counts
in brackets are fuzz targets or concurrency tests. **Every cell describes a run on a stack the test itself starts.** Nothing in
either table runs against dev, stg or prod today, except that `robotelos-load -url` and `robotelos-e2e --url` can dial any address.
Which kinds may go to which environment is the table of 7.6; the slices that make it possible are ST10 (the Conversation API
rows) and ST11 (the Control API rows and the oracle column).

### 5.1 Control API

| Surface (RPCs) | Fuzz | Race | Load | Soak | Oracle |
|---|---|---|---|---|---|
| Accounts (10) | none; ST2 | none, package not in `test-race-control`; ST3 | none; ST4 | none; ST4 | none; ST3 |
| Models (8) | `cp/models/fuzz_test.go` (3); REST mutation test | `models_race_integration_test.go` (3), `models_concurrency_integration_test.go` (1) | `TestLoadWebSlices`, gRPC | none; ST4 | `CP-V1` inside the load test; ST3 |
| Prompts (7) | `cp/prompts` (2), `cp/promptpatch` (1), `promptcontract` (1); REST mutation test | `prompts_race_integration_test.go` (4), `prompts_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| Skills (7) | `cp/skills` (1), `cp/skillpatch` (1); REST mutation test | `skills_race_integration_test.go` (4), `skills_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| McpServers (18) | `cp/mcpservers/fuzz_test.go` (4); REST mutation test | `mcpservers_race_integration_test.go` (7), `mcpservers_concurrency_integration_test.go` (1) | `TestLoadWebSlices` | none; ST4 | as Models |
| Agents (11) | `cp/agents/fuzz_test.go` (5), `cp/releases` (3), `entityname` (1); `FuzzAgentNameRuleMatchesTheDatabase` in no target; no REST test; ST1, ST2 | `agents_test.go` (2), `agents_authoring_integration_test.go` (3) | `TestLoadPlatformAPIEndpoints`, `TestLoadControlPlane` | `TestStabilityPlatformAPISoak` | `CP-A1` inside the load test; ST3 |
| Deployments (9), AgentRollouts (4), Promotions (6) | `cp/selector` (1) for the canary match, in no target; no request fuzz; ST1, ST2 | `cp/deploy` (6) at service level, without `-race`; none through the API; none for Deploy, Rollback, RevokeAgentRollout; ST3 | Deploy, GetDeploymentStatus, ListPromotions, Overview in `TestLoadPlatformAPIEndpoints` | same mix in the soak | `CP-G1`, `CP-G2` inside the load test; ST3 |
| Fleets (10), AccountFleets (1), FleetEvents (1) | `fleet` (2), in no target; ST1 | `cp/reconcile` (1), `cp/fleetsync` (2), without `-race`; ST3 | `TestLoadIdleFleetsPollingAgainstNotifications`, `TestLoadControlPlane` | fleet agents run inside the soak; `TestChaosFleetSyncSurvivesNetworkAndPodFaults` on kind | `CP-O1` as a wait in the load tests; ST3 |
| Permissions (1), Audit (1) | none; ST2 | not applicable (reads) | none; ST4 | none | none |
| PlatformAdmin (11) | none; ST2 | none; ST3 | none; ST4 | none | none; ST3 (it crosses accounts by design, so T1 needs its own cases) |
| Channels (5) | none; ST2 | lock parity only (`locking_parity_integration_test.go`); ST3 | none; ST4 | none | none; ST3 |
| VoiceCatalog (4) | none; ST2 | none; ST3 | none; ST4 | none | none |
| Personas (6), MockUsers (6) | none; ST2 | lock parity only; ST3 | none; ST4 | none | none; ST3 |
| REST gateway, all 126 bindings | `refuseInvalidText` unit test; seeded mutation test for 4 resources; no fuzz target; ST2 | not applicable | none; ST4, ST5 | none; ST4 | not applicable |
| Request body size and slow bodies | none; no limit found; ST3 | | | | |
| Paging (12 paged lists) | `cp/core/page` (1) | one sequential test, one list; ST3 | ListModels, ListPrompts, ListAgents in the load mixes | none | none; ST3 |
| Tenant isolation over all RPCs | not applicable | per resource: 13 tests found by name; no test over all RPCs; ST3 | one account per load test; ST4 | one account; ST4 | pgTAP suites; `CP-T1` ST3 |
| Secret store | `cp/secretstore/fuzz_test.go` (2) | `TestConcurrentRotationsLeaveOneWholeValue` | none; ST4 through model and MCP credentials | none | none |
| Secret intake (HTTP, one-time links) | none; ST2 | in `test-race-control` | none | none | none |

### 5.2 Conversation API and data plane

| Surface | Fuzz | Race | Load | Soak | Oracle |
|---|---|---|---|---|---|
| Message layer, server (`protocol/server/session.go`) | `FuzzSessionMessages` | `protocol/server` and `protocol/e2e` under `go test -race` | every `robotelos-load` scenario | none; ST6 | `faulttest.CheckJournal`; `loadtest.SequenceChecker` |
| Client decoder and view (`protocol/client`, `protocol/view.go`) | `FuzzClientDecodesServerMessages` | as above | `robotelos-load` uses the client | none | final view check in `reconnect` |
| Command digest and content | `FuzzCommandDigestIgnoresFormatting`, `FuzzSubmitMessageContent` | | | | |
| WebSocket binding | none of its own; the library frames; read limit set (`websocket.go:157`) | conformance over every transport | `-transport ws` | none; ST6 | as message layer |
| HTTP and SSE binding | none (`readEvents`); ST2 | conformance | `-transport sse` | none; ST6 | as message layer |
| gRPC binding | none (codec); ST2 | conformance | `-transport grpc` | none; ST6 | as message layer |
| Lane for data channels (`protocol/transport/lane`, `voice/datalane`) | none (packets, reassembly); ST2 | 15 and 6 tests, loss and gap included | none, no dialer in `robotelos-load`; not planned | none | `ErrGap` breaks the connection, the client resumes |
| Authentication (`protocol/server/auth`: JWT, JWKS, identity token) | none; ST2 | 22 tests, none concurrent | `token-churn` designed, not built; ST6 | none; ST6 | not applicable |
| Resume and replay | covered by the session target | `TestResumeAfterDisconnect`, feed tests | `reconnect` | none; ST6 (periodic storms) | `DP-F1` |
| Idempotent commands (`command_id`) | digest target | `TestConcurrentRetriesOfOneCommandCommitOnce`, `TestConcurrentCreatesOfOneCommandMakeOneConversation`; `faulttest` scenarios | none, no scenario replays a command; ST6 | none; ST6 | `DP-J2`, `DP-J3` |
| Slow consumers and back-pressure | not applicable | `TestSlowFollowerFallsBackToPullingAndLosesNothing`, `TestSlowConsumerOverflowResumesFromCheckpoint` | `slow-consumer-mix` designed, not built; ST6 | none; ST6 | `DP-F1` |
| Limits and rate limiting | not applicable | `protocol/server/limits_test.go`, `TestGatewayEnforcesTheLimitsPerPrincipal` | 2 benchmarks; the quiet principal's latency is not measured; ST6 | none | not applicable |
| Connection churn | not applicable | `TestSubscribeAndLeaveChurnLeavesNoFeed` | `idle`; no churn scenario; ST6 | none; ST6 | `RES-S` |
| Ephemeral frames and presence | none | `protocol/e2e/ephemeral_test.go`, `ephemeral_cluster_test.go` | none; not planned first | none | `DP-P1`; ST6 |
| Interrupt and cancel | none | none | none | none | none. **Blocked:** no cancel command exists in the protocol on `main` (slice 6 of `protocol-slices.md`); cancelling is a message the goal agent interprets (`engine/abandon.go`); ST7 |
| Conversation store on PostgreSQL (`runtime/dataplane/conversations/postgres`) | none | `TestConcurrentWritersOnPostgres`; chaos, killed and frozen workers, lost and refused commits; nightly 20 times | 3 benchmarks with the tag `integration` | none; ST6 | `faulttest.CheckJournal` |
| Gateway process (`runtime/dataplane/gateway`) | config validation tests | 36 tests, most with the tag `integration`, over three bindings | `robotelos-load -url`; the host run is open (M5) | none; ST6 | none of its own |
| Engine progression (`runtime/dataplane/engine`, `runtime/internal/scenarios`) | none (operation keys); ST2, low priority | 9 crash-matrix rows, two engines, superseded facts | none; ST7 | none; ST7 | `engine_oracle_test.go`, not callable from outside |
| Effects and `UNKNOWN` | not applicable | lost acknowledgement and kill-after-effect tests, one run at a time | none; ST7 | none; ST7 | engine oracle; provider count |
| Fleet sync and release store on the data plane (`fleet`, `fleetlink`, `dataplane/releasestore`) | `fleet` (2), in no target; ST1 | 41 and 13 tests, none found concurrent by name | `TestLoadControlPlane` (convergence) | chaos on kind | `CP-O1` |
| Telemetry (`otelsetup`, `protocol/telemetry`, `runtime/internal/obs`) | none | none | metric deltas in `robotelos-load` results | `make test-telemetry` is one functional test; cardinality over hours unchecked; ST6 | not applicable |

## 6. Named tests for the highest risks

Each is one test or one scenario with its design in a line. "Red first" names what is expected to fail today, from reading; a run
has to confirm it.

### A. Fuzz

| Name | Design | Slice |
|---|---|---|
| `TestEveryFuzzTargetIsInAMakeTarget` | Walk the tree for `func Fuzz`, compare with the lists in the `Makefile`; a target in no list fails. Red first: 6 targets | ST1 |
| `FuzzGatewayREST` | The real gateway mux and the real validation interceptor over stub services, no database. Input: an index into the table of all HTTP rules read from the descriptors, path values, query, body. Property: no panic, never a 5xx except the stub's "not implemented", a JSON error body with a code, 400 for whatever validation refuses. A second test requires the table to have 126 rows | ST2 |
| `TestNoBodyAndNoQueryMakesTheRESTGatewayAnswerWithA5xx`, widened | The existing mutation test with a database, from 4 resources to every service that takes a body | ST2 |
| `FuzzLanePackets` | Arbitrary packet sequences into the receiver: no panic, memory bounded by the message limit, the result is a whole message or an error that is also `transport.ErrClosed`. Second property: split then reassemble returns the message for any size and packet limit | ST2 |
| `FuzzJWTAuthenticate` | Arbitrary strings, seeded with valid tokens whose header, claims and signature are mutated, `alg` none and a swapped algorithm among them. Property: a principal is returned only for a token the test signed itself, unexpired, for this audience | ST2 |
| `FuzzSSEReadEvents`, `FuzzGRPCCodec`, `FuzzDiscoveryDocument` | Arbitrary bytes into each reader: no panic, no endless loop, bounded memory | ST2 |

### B. Race and concurrency

| Name | Design | Slice |
|---|---|---|
| `TestOfEightCallersOnOneVersionExactlyOneWinsOnEveryLockedOperation` | For each entry of `lockedRequests`, through gRPC and REST: 8 callers with the same `expected_version`; one succeeds, seven are `ABORTED` with the current version in the error; one version more is stored | ST3 |
| `TestConcurrentDeployRollbackAndRevokeOnOneGenerationLetOneWin` | Deploy and Rollback of the Deployments service and `RevokeAgentRollout` with the same `expected_generation`, 12 mixed callers; one wins; `CP-G1` and `CP-G2` hold. Also: add `cp/deploy`, `cp/reconcile`, `cp/fleetsync` and the untested service packages to `test-race-control` | ST3 |
| `TestNoPrincipalReachesAnotherAccountThroughAnyRPC` | Two seeded accounts. For each of the 126 RPCs (table from the descriptors, complete or the test fails) and each foreign principal (owner of the other account, member of the other account, a user with no membership): the call names the victim's ids, also with the caller's own account id and the victim's resource id. Property: never OK, never 5xx, no victim value in the answer, the victim's rows unchanged by fingerprint. PlatformAdmin has its own expected answers | ST3 |
| `TestAWalkOverEveryPagedListUnderConcurrentWritesRepeatsNothingAndSkipsNothingThatStayed` | For each of the 12 `paginatedLists`: seeded writers create and delete while a reader pages with sizes 1 to 7. Property: no row twice; every row that existed before the walk and was not touched during it appears once | ST3 |
| `TestABodyAboveTheLimitIsRefusedBeforeItIsRead` | 64 MiB to a create route over real HTTP: answered 413 or 400 quickly, heap growth far below the body size. A second case sends a body one byte per second and requires the connection to end. Red first: no limit was found | ST3 |
| `TestARetriedCreateAfterALostAnswerStoresOneRow` | `faultkit/proxy` drops the reply of a create; the client retries: `ALREADY_EXISTS`, one row. The Control API has no idempotency key, so the name is the only guard; the test states that and pins it | ST3 |
| `TestTwoAPIServersAndTwoReconcilersOnOneDatabaseKeepEveryRule` | The load mix of C1 split over two server processes and two reconcilers; `CP-*` hold | ST4 |

### C and D. Load and soak

| Name | Design | Slice |
|---|---|---|
| `TestLoadControlAPIOverREST` | The mixes of `apiLoad` and `webLoad` over a real HTTP listener in front of the gateway, two accounts whose rows carry a marker; any answer with the other marker fails (T1, T2); the oracle at the end; a run record | ST4 |
| Capacity profile `cp-rest` | Vegeta at stepped rates per class of endpoint (get, list, write with unique bodies from a seeded targets file, deploy), `ghz` for the same calls over gRPC, a fresh database of a fixed seed size; p50, p95, p99 and error rate per step as benchmark lines | ST5 |
| `slow-consumer-mix` | `robotelos-load` scenario from `measurement-design.md` 3.2: most followers fast, a few read slowly. Property: the fast followers' lag stays under the objective, the slow ones fall back to pulling and their final view is complete | ST6 |
| `token-churn` | From 3.2: connections refresh their token on a schedule; a refresh never drops an event, a connection past expiry and grace ends | ST6 |
| `retry-storm` | Every command is sent 1 to 4 times with one `command_id`, at once and after forced disconnects. Property: one event per command, equal receipts (`DP-J2`, `DP-J3`) | ST6 |
| `flood-vs-quiet` | One principal sends above its rate, another at a normal rate. Property: the flooder gets `rate_limited` with a retry hint, the quiet one's p99 holds | ST6 |
| `churn` | Connections subscribe and leave continuously while one conversation is written. Property: followers present for an event receive it once; feeds and subscriptions return to zero (`RES-S`) | ST6 |
| `TestSoakGatewayUnderFaults` | The gateway as a child process on PostgreSQL behind `faultkit/proxy`; a mix of `fanout`, `many`, `reconnect` and `churn` for the set duration; seeded faults: process kill and restart, database sessions terminated, cut and latency on the proxy; series recorded per window; the journal oracle at the end | ST6 |
| `TestEngineKilledUnderLoadAccountsForEveryEffect` | Many runs in flight against sandbox providers, the engine process is killed and restarted several times. Property: every run ends completed or paused with a reason; `UNKNOWN` Operations are counted and each has a wait; effects per idempotency key at the provider are at most one; the engine oracle is clean | ST7 |
| Cancel and interrupt storm | Many cancel requests against runs in flight, also twice and after completion. Blocked until a way exists to cancel without a model in the loop, or a scripted model is in the stack | ST7 |

## 7. Environments and runners

Sections 7.1 to 7.3 are about stacks a run starts itself. Sections 7.4 to 7.9 are about running the same tests against dev, stg
and prod.

### 7.1 What needs what

| Run | Needs | Developer on Windows | Linux host |
|---|---|---|---|
| A, targets without a tag | Go | yes | yes |
| A, targets with PostgreSQL | Docker (Testcontainers) or `ROBOTELOS_TEST_DATABASE_URL` | yes, with Docker Desktop (`DOCKER_HOST` as in `AGENTS.md`) | yes |
| B | Docker; a C toolchain for `-race` | yes if cgo works; otherwise in a Linux container | yes |
| C1 | Docker | yes | yes |
| C2 control plane | The control plane binary on PostgreSQL; Vegeta and `ghz` installed | not for recorded numbers | yes |
| C2 data plane | The data plane binary with the gateway role on PostgreSQL; `robotelos-load` | not for recorded numbers | yes (this is M5) |
| D short | Docker | yes; the `SIGSTOP` tests are not built on Windows | yes |
| D long | Separate processes for servers and generator | no | yes |
| E | A database the run started, a read-only role | yes | yes |
| Keycloak | Needed only when a run uses real tokens: the capacity profile of the control plane, so that token verification is in the number. `deploy/dev/docker-compose.yaml` has PostgreSQL 17.6 and Keycloak 26.8.2. Every in-process run uses the test authenticator (`user:<id>`, `platformtest/stack/api.go`) | optional | yes for ST5 |

Recorded numbers come from the Linux host only (`measurement-design.md` 3.4; the Windows clock steps by about half a millisecond).
What a developer on Windows runs before a pull request: `make check`, the short fuzz run for the packages touched, and
`make test-race-control` when a locked operation or a list changed.

### 7.2 What runs where, without GitHub Actions

| When | What | How |
|---|---|---|
| Every change | Replay of all fuzz inputs (inside `make check`); unit and integration tests | By hand; the pre-push hook builds, vets and lints but runs no tests |
| Before a pull request that touches a fuzzed, locked or paged surface | `make test-fuzz-short` for those packages; `make test-race-control` | By hand; the commands and results go into the pull request text |
| Nightly on the Linux host | Long fuzz; B 20 times; C1; the short capacity suite; D for 2 hours; E after each | A timer (cron or systemd) that calls the make targets and keeps the run directories |
| Weekly on the Linux host | D for 8 hours; the full capacity suites | The same timer |
| When Actions works again | The same make targets in a scheduled workflow, the run directory as an artifact (the shape of `flake.yml`) | No change to the tests |

A self-hosted runner on the Linux host would give back the pull request view. Whether it works while billing is blocked was not
checked; the plan does not need it.

### 7.3 Limits, data, secrets, determinism

- **Resource limits.** State them in the run record: pool size (`WithMaxConns` is 16 and 32 in today's tests), PostgreSQL
  `max_connections`, `GOMAXPROCS`, and on Linux the descriptor limit. A thousand connections need a raised `ulimit -n`; a churn
  scenario can run out of local ports, which shows as a generator that fell behind and makes the run "not usable", not failed.
- **Test data.** An in-process run gets its own database from Testcontainers and its own accounts (`env.NewAccount()`), so nothing
  is left. A run against a served stack starts from a fresh database of a fixed seed size (`measurement-design.md` 3.6) and names
  its accounts after the run id. Until the target and the guard of 7.5 and 7.6 exist (ST10), a runner dials only what the run
  itself started or a loopback address; after that, a shared environment is reached only through the guard.
- **Secrets.** Tokens come from the environment (the `ROBOTELOS_LOAD_TOKEN` pattern), never from a flag, and never enter a record. A
  Vegeta targets file holds a token per target: it is written to a temporary directory, never stored as an artifact, and removed
  after the run. Profiles hold memory and stacks (`measurement-design.md` section 9): a profile of anything but a local stack is
  not copied off the host. A test of the record writer requires that no value of a known token appears in any file of a run.
- **Determinism.** Every run takes a seed and writes it into the record; a failed run prints the command that repeats it
  (`FAULTKIT_SEED` already works this way). Fuzz inputs live under `testdata/fuzz/<Target>/` of the package and are committed.
  `REUSE.toml` has no rule for such files today (they have no extension); ST1 adds one.

### 7.4 Remote environments: what the eval platform does today

Read on `feat/goal-agent-unified` at `a69cbf64`. Paths are on that branch unless `main` is named.

| Piece | Where | Status |
|---|---|---|
| The target states what it is: `environment` (`local`, `dev`, `stg`, `prod`) and `effects_mode` (`sandbox`, `real`) in `/.well-known/robotelos` | `protocol/discovery.go`; gateway settings `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_GATEWAY_EFFECTS` (`runtime/dataplane/gateway/config.go:278-286`); `robotelos dev up` states `local` and `sandbox` (`runtime/internal/devstack/devstack.go:422-423`) | Built there. On `main` the document has protocol versions and transports only |
| The guard before any run (`verifyTarget`): it refuses a target that states nothing (treated as production), one that states `prod`, an `--environment` that differs from the statement, a `--discovery-url` document that does not list the target's own address, and real or unstated effects with more than one run per spec | `runtime/internal/evalkit/e2ecli/verify.go` | Built there. `robotelos-e2e` on `main` trusts its `--environment` flag and refuses `prod` (`runtime/cmd/robotelos-e2e/main.go:118-123`) |
| A target is described by flags: `--url`, `--transport`, `--token-env` (the name of a variable, never a value), `--agent`, `--environment`, `--discovery-url`, `--inspect-url`, `--effects-url`, `--parallel` | `runtime/internal/evalkit/e2ecli/e2ecli.go:80-120` | Built there |
| Exit codes 0 to 5 and the verdict `INCOMPLETE` | `e2ecli.TestCodes` (`e2ecli.go:43`), `e2ecli/codes.go` | Built there |
| Thresholds per environment (`--budgets`); reports filed under suite, profile with the stated environment, and channel | `runtime/internal/evalkit/e2e/budget.go`; `e2ecli.go:260` with `runtime/internal/evalkit/reportstore` | Built there |
| `robotelos test run`, `lint`, `controls`; development tools only with the tag `devtools` | `runtime/cmd/robotelos/testcmds.go`, `controlscmd_devtools.go`, `internal/architecture/release_test.go` | Built there |
| Any run against production (`prod-safe` scenarios, one run, no faults, a synthetic account) | proposal, section 10 | Proposed. Production is always refused today |
| Job file and job directory with intent before contact, resume; `robotelos test upload` | proposal 5.2 and 7.4, slices S3 and S5 | Proposed |
| Stored targets (an agent and an environment, a logical credential name); `robotelos test worker --pool`, leases, schedules, quotas | proposal 5.3 and 10, slices S7, S8, S11 | Proposed |
| Runner identity: a token bound to one account, pool and environment | proposal, section 10 | Proposed; the proposal itself found no design for machine tokens |
| Runner placement: pods in the non-production cluster for dev and stg, outside the production cluster for prod | proposal 5.5 | Proposed; no chart, policy or scaler exists |

Two facts of `main` shape what follows.

- **The CLI already names an instance.** `runtime/internal/cliconfig` reads `~/.robotelos/config` (or `ROBOTELOS_CONFIG`), shaped like a
  kubeconfig: a cluster has `server` (the Conversation API), `api` (the Control API over gRPC), `web` (the accounts server over
  HTTP) and the issuer; a user has `token-file`, `token-env` or `login`; a credential is never inline.
- **Only the gateway can say what it is.** The control plane serves no such document (the only well-known path found there is
  `/.well-known/jwks.json`), and one control plane serves the fleets of every environment: a nonprod fleet for dev and stg and a
  prod fleet both dial the same control plane (`deploy/helm/README.md`). So "the Control API of dev" exists only where Robotelos
  runs a separate installation for testing. How the owner's own dev, stg and prod are laid out is not in the repository.

### 7.5 One target, local or remote

Test code takes a target and nothing else. The same fields are filled by whatever started a local stack, or read from a file for
a remote environment.

| Field | A stack the run started | dev, stg, prod |
|---|---|---|
| Addresses of the Conversation API (ws, sse, grpc) and of the Control API (REST base, gRPC) | Written by what started it: the in-process stack builds the target in code; a script or `robotelos dev up` writes it beside its state | A context of `~/.robotelos/config`: `server`, `api`, `web` |
| Environment and effects mode | Read from the target; a local stack states `local` and `sandbox` | Read from the target. The file holds only what the runner **expects** |
| Principals by role (owner, member, outsider, platform administrator) | Test tokens made for the run | A name per role that points to `token-env` or `token-file`; the values are in the runner's environment or secret store |
| Caps: calls per second, connections, duration, rows created | Flags only | In the file; they can lower the policy's caps and never raise them |
| Oracle access (7.8) | SQL, with the database address in a named variable | API |
| Observation (7.9) | Metrics address and the diagnostics listener on loopback | A metrics address if the runner can reach one; otherwise the time window of the run |
| Process control (kill, freeze, proxy) | Yes | Never |

- The target file lives on the runner (`ROBOTELOS_STRESS_TARGETS`, default `~/.robotelos/stress-targets.yaml`) and is not committed; an
  example with placeholder hosts is. It holds no secret, only names of variables and files, which is the rule `cliconfig` has.
- Built in ST15b1 for `robotelos-load` only: the loader of the target file lives in `protocol/loadtest/targets.go`, because
  `protocol/` must not import the runtime (`cliconfig` is not reused). Per target: `environment`, `url`, `token-env` or
  `token-file`, `disposable`, `grafana` (`url`, `token-env` or `token-file`); the example is `stress/targets.example.yaml`. The
  discovery check, the guard, the policy, principals and caps are **not** built (ST10).
- In Go it is one struct with the clients a test needs, next to `loadtest.Result`. The in-process stack and the file loader both
  produce it. The one interface is the oracle access, because it has two real implementations.
- A test is remote-capable when it uses only the target's clients and the oracle access. `robotelos-load` nearly is (`-url`,
  `ROBOTELOS_LOAD_TOKEN`). The control plane load tests are not: they take clients from `stack.New` and read SQL directly.

### 7.6 What may run where: classes, the guard, the stop

Three classes. **Started**: the run started the stack. **Non-production**: the target states `dev` or `stg` and `sandbox`.
**Production**: the target states `prod`, or states nothing, or its effects are real or not stated, or it is a remote Control API
(which cannot state anything yet).

| Kind of run | Started | Non-production | Production |
|---|---|---|---|
| A: fuzzing with new inputs | yes (the targets run in process) | no | no |
| A: replay of the committed inputs through the gateway, a fixed number of requests | yes | yes | no |
| B: lock races, the paging walk, the retried create | yes | yes, in the run's own accounts | no |
| B: the isolation test | yes | yes, between two test accounts | only its reads, between two test accounts |
| B: body limit and slow body | yes | single requests | no |
| C1: correctness under load | yes | yes, within caps | no |
| C2: capacity, stepping up to the knee | yes | only in a window reserved for it | never |
| Read-only smoke: discovery, lists, gets, one round trip with the mock agent | yes | yes | yes |
| Canary load: a fixed small rate with a hard cap (for example one call per second, five connections, five minutes), reads on the Control API, the mock agent on the Conversation API | yes | yes | only if decision 7 allows it |
| D: soak without faults | yes | yes, at a moderate rate | no |
| D: faults (kill, freeze, proxy, terminated database sessions) and the engine kill of ST7 | yes | no; an environment a job created and will delete counts as started | never |
| Cluster faults (Chaos Mesh) | kind only (`make test-k8s-chaos`) | a cluster made for tests only; unverified, also for Substrate | never |
| E: oracle in SQL mode | yes | no | never |
| E: oracle in API mode | yes | yes | yes; it reads only the run's own accounts |

**The guard** is one pure function with a table test; the table above and the caps per class are a committed file
(`stress/policy.json`). It follows the eval guard and adds the kinds.

1. Ask the target (discovery, five seconds). Unreachable is a technical error (exit 4). No statement is production.
2. Two keys: the environment the target file expects must equal what the target states. Neither alone opens a class. The file
   can also pin an address to the production class whatever it states.
3. A kind the class does not allow is refused before any command is sent (exit 2), naming the rule. A suite is reduced to the
   allowed kinds, and the record lists what was left out.
4. Caps are the minimum of the policy, the target file and the flags. The open-model schedule cannot send faster than the cap, and
   a wall-clock deadline is checked before every step, as the eval proposal does for a runner that wakes up late.
5. In the production class nothing changes serving state: no deploy, rollout, promotion or fleet call, and no account is created.
6. No model in the loop anywhere. A target that offers no mock or scripted agent cannot run the conversation part.

**The stop.**

- The operator ends the process: it stops sending, drains, cleans up and exits 5.
- The environment's side revokes the test principals' tokens or disables the test accounts. The runner treats a 401 or 403 on its
  own principals as a stop order and does not retry it. This is the remote kill switch, and it needs no new server feature.
- The runner stops itself when the share of `429`, `rate_limited`, `5xx` or `UNAVAILABLE` in a window passes the policy's limit,
  when p99 passes an abort limit, or when the target's statement changes during the run.
- A stop directive from a server (the heartbeat of the eval proposal) is proposed there and is used once it exists.

**Accounts and what is left behind.**

- Non-production: new team accounts per run, named `stress-<run_id>-<n>`, created by a dedicated test user (`CreateAccount`).
  Production: fixed test accounts set up beforehand. Never a real tenant, not even as the victim of the isolation test.
- Cleanup is a step of the run with its own line in the record: every resource the run created, then the account
  (`DeletePlatformAccount`, which refuses an account that still owns something and so checks the cleanup).
- A leftover is listed in the record and the run cannot be `PASS`. The runner then marks the target as quarantined: the next run
  first sweeps what carries the `stress-` prefix in the test user's own accounts and is older than a day, and refuses to start if
  the sweep fails.
- Conversations cannot be deleted through the protocol. They stay in the test accounts until retention removes them
  (`runtime/cmd/retention`; what it removes for such accounts was not checked). Nothing marks test traffic for billing or
  analytics today; `voice-quality-test-plan.md` section 10 proposes such a traffic class.

### 7.7 Runners

A runner is a process with three things: this repository's tools built at a known commit, a target file, and secrets in its
environment. It dials out only. It has no database access except to a stack it started, and no cluster permissions (the rules of
the eval proposal, 5.5).

| Started by | Fits | Target and secrets |
|---|---|---|
| A developer | Local; dev with a personal login | `~/.robotelos/config` and the target file; `robotelos login` or variables |
| A timer on the Linux host | Nightly runs against dev and stg | A file of variables readable by the service user only |
| A self-hosted CI runner | The same commands in a workflow | The CI secret store, as variables. Not verified while billing is blocked |
| A scheduled job in a cluster, later a worker of the eval platform | dev and stg from inside the non-production network; prod from outside the production cluster | Kubernetes secrets, as variables. Proposed in the eval proposal; nothing exists |

- **What it runs.** `robotelos-load -target NAME`; compiled test binaries (`go test -c`) with `ROBOTELOS_STRESS_TARGET=NAME`, where an
  unset variable means "start your own stack", which is today's behaviour; later `robotelos test stress --target NAME`.
- **How a result is tagged.** The record gains `target` (name, class, stated environment and effects mode, addresses without
  credentials, the target's own build if it states one), `runner` (id, kind, where it runs), the caps that applied, and `cleanup`
  with its leftovers. The discovery document states no build today, so a remote record says "unknown" for it.
- **Where a result goes.** The run directory on the runner. Baselines and objectives are kept per environment
  (`stress/baselines/<environment>/`, objectives keyed by environment, as the eval budgets file is). Upload is
  `robotelos test upload` once the eval slice S5 exists; until then a timer copies run directories to one place the owner names.

### 7.8 The oracle, local and remote

A rule reads the system through an access. There are two, and a rule says which it can use.

```go
// Access is how a rule reads the system under test.
type Access interface{ Mode() string } // "sql" or "api"
```

SQL mode is a read-only role on a database the run started. API mode acts as the run's own principals through the Control API,
the protocol and the inspection, so it sees only what the run created. A rule with no implementation for the mode is
`NOT_APPLICABLE` when the policy marks it as local-only for that class, and `NOT_JUDGED` otherwise, which makes the run
`INCOMPLETE` (the two statuses of the eval proposal, 6.1).

| Rule | SQL | API |
|---|---|---|
| `CP-G1`, `CP-G2` generations | yes | yes: `ListAgentRolloutRevisions` and `GetAgentRollout` for the run's agents |
| `CP-A1` acknowledged creates | yes | yes: the lists of the run's accounts against the generator's accounting |
| `CP-V1` version counter | yes | partly: prompts, skills and agents have version lists; models and MCP servers have no such RPC |
| `CP-V2` no version without a change | yes | no |
| `CP-O1` outbox drained | yes | no. Its remote stand-in: every acknowledged deploy reaches its status within a bound (`GetDeploymentStatus`) |
| `CP-T1` no reference across accounts | yes | no. The isolation test is the remote check of T1 |
| `DP-J1`, `DP-J2`, `DP-J3`, `DP-T1`, `DP-F1`, `DP-P1` | yes | yes: the client reads its own conversations from the first sequence, asks for receipts, and compares views |
| `DP-E` engine | all rules | counts only, through the inspection (runs, goals, operations and waits by state), with a diagnostic principal: "every run is completed or paused", "how many are `UNKNOWN`". Epoch, fence and digest rules stay SQL |
| Effects per idempotency key | the provider's record | the sandbox's `GET /v1/effects` where the runner can reach it; not in production |
| `RES-S` subscriptions back to zero | metric | the metric `robotelos.subscriptions.active`, if a metrics address is reachable |
| `RES-G`, `RES-H`, `RES-F`, `RES-C` | pprof, the process, `pg_stat_activity` | no: no export of Go runtime metrics was found in `otelsetup`, and the diagnostics listener is for loopback |

A read-only database role limited to the test accounts would bring more rules to dev and stg. It is not built and not planned
here.

### 7.9 Observing the target and comparing environments

- **Correlation.** The run id is in the account names, in the W3C baggage of every call (member `robotelos.load.run.id`, not the `traceparent`; the client sends it from the context,
  `protocol/client/trace.go`, and the server puts it on the request span as the attribute `robotelos.load.run.id`; the load tool sets it
  per case in `measure`), and in the user agent of REST calls. The
  record holds start and end in UTC and the trace ids of the slowest calls.
- **Metrics.** Started: scrape before and after, and profiles, as `robotelos-load` does today. Remote: the environment's own
  telemetry backend, queried for the run's window and the service's resource attributes (`service.name`,
  `OTEL_RESOURCE_ATTRIBUTES`); a scrape only where the runner can reach an endpoint; never a profile.
- **The path.** A remote latency includes the network. The runner measures the round trip of the discovery document before and
  after the run and records it with where it ran.
- **Comparing.** The same suite, parameters and seed in every environment. A regression is judged only inside one environment,
  against that environment's baseline (the eval branch files its reports per environment for the same reason). Across
  environments the report shows the numbers side by side and gives no verdict. A remote run that shared the environment with
  other traffic is marked so: it can be checked against objectives and cannot become a baseline.

## 8. Reporting: the run record, where it is kept, how it is viewed

### 8.1 What tests emit today

| Source | Output | Kept where |
|---|---|---|
| Load and soak of the control plane | A table and lines through `t.Log` | Nowhere |
| `robotelos-load`, one run | JSON on stdout (`loadtest.Result`: scenario, params, seed, env, usable, steady phase with percentiles, server metric deltas, process cost); one benchmark line with `-bench` | A file the caller names |
| `robotelos-load -suite` | `report.md`, `all.txt` (benchmark lines), `runs/<case>.<n>.json`, `environment.txt` | The `-out` directory |
| Benchmarks | Go benchmark text; `make bench-save` writes `bench/<name>.txt`; `benchstat` compares | `bench/`, ignored by git; chosen numbers by hand in `benchmarks.md` |
| Fault tests | Seed, journal and turns of a failed test | `fault-artifacts/`, ignored by git; uploaded by `flake.yml` |
| Fuzz | A failing input | `testdata/fuzz/` of the package, to be committed |
| End-to-end runner (`robotelos-e2e`) | A report in the kit's JSON format | `reportstore` (file store), by suite, profile and channel |
| Servers | OpenTelemetry metrics, traces and logs; Prometheus text when `OTEL_METRICS_EXPORTER=prometheus`; pprof on the gateway's diagnostics listener | Whatever backend is attached; `make test-telemetry` checks the path into `grafana/otel-lgtm` |

Not found: a Grafana dashboard file in the repository; a diagnostics listener for the control plane; a package
`internal/telemetry` (telemetry is in `otelsetup/`, `protocol/telemetry/` and `runtime/internal/obs/`); any page for test results in
`ui/` (its `tests` folder holds Personas and Mock Users only) or in `apps/console`.

### 8.2 The run record

One record per run of a suite, written by every runner of B, C, D and by the fuzz wrapper. It is an envelope: the tested formats
that exist (`loadtest.Result`, benchmark lines) stay as they are and are referred to as artifacts.

```json
{
  "schema": "robotelos.stressrun/1",
  "run_id": "20261125T101500Z-e84bd5ac-cp-load-rest",
  "suite": "cp-load-rest", "category": "load", "plane": "control",
  "started_at": "2026-11-25T10:15:00Z", "duration_ns": 600000000000,
  "git": {"commit": "e84bd5ac", "dirty": false},
  "build": {"go_version": "go1.27.4", "race": false, "tags": ["integration"]},
  "environment": {
    "name": "linux-host-1", "os": "linux", "cpu": "…", "gomaxprocs": 16, "memory_bytes": 0,
    "postgres": "17.6", "pool_max_conns": 32, "transport": "rest",
    "generator_shares_process": true
  },
  "target": {"name": "local", "class": "started", "stated_environment": "local", "effects_mode": "sandbox",
             "control": "in-process", "conversation": "in-process", "build": "unknown", "shared": false},
  "runner": {"id": "linux-host-1", "kind": "timer", "location": "same host"},
  "caps": {"calls_per_s": 0, "connections": 0, "duration_ns": 0, "rows": 0},
  "cleanup": {"done": true, "leftovers": []},
  "seed": 1,
  "params": {"workers": "24", "accounts": "2"},
  "objectives": {"file": "stress/objectives.json", "sha256": "…",
                 "applied": [{"metric": "latency", "op": "ListAgents", "quantile": "p99", "max_ns": 250000000}]},
  "metrics": [{"name": "latency", "op": "ListAgents", "unit": "ns", "count": 12034,
               "p50": 0, "p90": 0, "p95": 0, "p99": 0, "p999": 0, "max": 0, "rate_per_s": 0,
               "outcomes": {"OK": 12001, "ABORTED": 33}, "failures": 0}],
  "series": [{"name": "goroutines", "process": "gateway", "unit": "count", "interval_ns": 10000000000, "values": []}],
  "faults": [{"at_ns": 0, "kind": "pg_terminate_backend", "recovered_after_ns": 0}],
  "oracle": [{"rule": "CP-G1", "status": "PASS", "violations": 0, "sample": []}],
  "fuzz": [{"package": "…", "target": "FuzzGatewayREST", "fuzztime_ns": 0, "execs": 0,
            "crashers": [{"corpus_path": "testdata/fuzz/FuzzGatewayREST/…", "summary": "…"}]}],
  "generator": {"usable": true, "max_schedule_lag_ns": 0},
  "verdict": "PASS",
  "artifacts": [{"kind": "bench", "path": "all.txt", "sha256": "…"}]
}
```

- **Verdict.** `PASS`, `FAIL`, `INCOMPLETE` (the run cannot say: the generator fell behind, or a rule could not be judged) and
  `TECHNICAL_ERROR` (the run could not be carried out). The words, and the exit codes 0 to 5 that go with them, are those of the
  eval proposal (its sections 5.3 and 6.2), so a later upload needs no translation. An oracle rule that could not run is
  `NOT_JUDGED` and makes the run `INCOMPLETE`, never `PASS`.
- **`robotelos-load` writes one record per case** (ST15b1): a suite writes one for each of its cases, over all runs of the case
  (medians over the usable runs, faults over all), not one for the suite; a single run with `-out` writes one. The record names
  the case (`case`). `target.stated_environment` is only what a server states; what the user says is
  `target.expected_environment`. On a disposable target `cleanup.data_left_on_disposable` says that data stayed.
- **Where the types live.** In `protocol/loadtest`, next to `Result`: the runtime may import the protocol and not the other way
  round, and both planes' runners must write the same record.
- **Closed-loop numbers.** The records of the existing control plane load and soak tests hold closed-loop numbers (a worker sends
  its next call when the last one answered, `generator=closed-loop`), so their latency does not show what a caller at a fixed rate
  would see.
- **How it is tested.** A golden file for the writer; `benchstat` reads the benchmark lines; a record with a failed rule, a missed
  objective or an unusable generator gets the right verdict and exit code; no token value appears in any file.

### 8.3 Where a run is kept

```
stress-runs/<run_id>/            (ignored by git, like bench/ and fault-artifacts/)
  run.json                       the record
  report.md                      what a person reads first
  all.txt                        benchmark-format lines, for benchstat
  go-test.json                   raw `go test -json`, when the runner is a Go test
  runs/                          per-case results (the files `robotelos-load -suite` writes today)
  evidence/                      seeds, journals, failing inputs, profiles of a local stack
```

Committed to the repository: the objectives (`stress/objectives.json`, one file, as `measurement-design.md` 3.1 asks), and per
suite and environment the accepted baseline (`stress/baselines/<env>/`, a few kilobytes), so a later run can be compared
without the old directory. `<env>` is the environment the target states, or `local` for a stack the run started, never a host
name or an operating system; a job-created environment that counts as "started" (7.6) and states none is therefore keyed
`local` (ST15). The numbers a person should read stay in `benchmarks.md`, as today.

### 8.4 How a run is viewed: options

| Option | What the owner gets | Cost | Weakness |
|---|---|---|---|
| 1. Files: terminal summary, `report.md`, `benchstat` against the baseline | A verdict, a table per operation, the oracle rules, the comparison with p-values. Works on Windows and on the host, without any server | S | No history at a glance; someone has to open a file |
| 2. Grafana for a running soak: the servers export to `grafana/otel-lgtm`, one dashboard file in the repository | Live curves of latency, goroutines, heap, queue depth and subscriptions while a soak runs for hours | S to M (no dashboard file exists) | Shows metrics, not verdicts; the data ends with the container unless a volume is kept |
| 3. A trend page: a small generator turns the run records of a directory into one static HTML or Markdown page | History per suite and metric on the host | M | A second viewer to maintain; the eval platform plans compare and trend pages |
| 4. A report per run published under `docs/` or on the Hugo site | Linkable history | M | Measured data in git grows the repository, and the site is public: host details would be published |
| 5. Run records in PostgreSQL, behind the Control API, listed in the web UI, the console and the CLI | The product view | L | Duplicates the result store of the eval proposal (its slice S5), which is not built; a second store for the same kind of thing |
| 6. CI artifacts and a job summary | Results on the pull request | S once Actions runs | Blocked today |

**Recommendation for the first slice: option 1**, and option 2 for everything the servers measure about themselves: since
2026-11-26 the owner plans the Grafana stack for the OpenTelemetry data, so it is no longer an opt-in for soaks only (ST14, and
8.6 to 8.9 for what is done with it). The run directory stays the contract; everything else reads it.

**Recommendation for the target state: the result store and pages of the test and eval platform** (its slice S5: upload of a
finished job, read-only pages for jobs, a job, a trial, compare). A stress run is uploaded as a job of its own kind, its record and
its artifacts go with it, and the trend view is built once, there. Until that store exists the stress suite adds no table, no API
and no page (option 5 is rejected as long as it would be a second store). Option 3 is the fallback if S5 slips beyond the first
scheduled runs. Option 6 is added when Actions works.

### 8.5 Trends and regressions

- **Counts first** (`measurement-design.md` section 2): a regression in work done is caught by a count gate in `go test`, not by a
  timing.
- **Timings:** `benchstat` of the committed baseline against the new `all.txt`, at least six usable runs per side; a difference
  counts only below a p-value of 0.05; "not usable" runs are left out and named.
- **Objectives:** absolute limits per suite, operation and quantile in `stress/objectives.json`; the record names the file's hash.
  A missed objective is `FAIL` wherever the run was made: Windows and Linux runs are judged the same, only environments
  differ (owner, 2026-11-26).
- **Soak:** slopes of the resource series over the run, and the last third against the first third.
- **Oracle and fuzz:** any violation and any crasher is a failure on any machine. These are the only parts that gate everywhere.
- **Raising a baseline** is a commit with the new lines and one sentence of reason, reviewed like code.

### 8.6 Closing the loop: three ways to stand in for the model

The owner's requirement of 2026-11-26: load tests are there to optimise from, so each run must end with findings and proposed
improvements, and the OpenTelemetry data goes to the Grafana stack. Sections 8.6 to 8.9 are proposed; nothing in them is built.

Load on a platform that calls language models needs three layers, and each answers a different question.

| Layer | The model is | Answers | Costs | Today |
|---|---|---|---|---|
| a | absent: `protocol/mockagent` | The capacity of the platform itself: delivery, store, gateway, Control API | nothing | Every load test and `robotelos-load` scenario |
| b | a **fake model server** with set latency, token counts, errors and rate limits | The agent path under load: how many turns hold when a call takes two seconds, what a throttled or failing provider does to the queue, calls and tokens per turn at scale | nothing | Missing. `runtime/internal/models/modelstest` answers at once, states no tokens and needs a `*testing.T` |
| c | real, in a small periodic run | Real latency, tokens and cost per turn, and a provider that drifts | money, so few runs | `robotelos-eval` and `models/live_planner_test.go` measure the quality of answers, not load |

Load never runs against a real model: it costs, it hits the provider's limits, and it is not repeatable. And one common aim needs
no load at all: **fewer model calls is a property of a path, and a scenario test can assert it.** One does already:
`runtime/dataplane/goal_path_integration_test.go:51` requires one interpreter call, one planner call and at least two
narrator calls. ST13 makes that a stated budget per scenario path, in calls now and in tokens once they are counted.

### 8.7 The signals the loop needs, and what is missing

Read in the tree on 2026-11-26. Each row is a question a developer asks after a run and the evidence that answers it.

| Question | Evidence | Today | Slice |
|---|---|---|---|
| Can a turn do with fewer model calls or tokens? | Calls and tokens per turn, by role | Totals only: `robotelos.model.calls` and `robotelos.model.duration` by role, provider and result (`runtime/dataplane/models/telemetry.go`). Model spans carry `gen_ai.operation.name` and `gen_ai.request.model`; no `gen_ai.usage.*` exists anywhere, and the client reads no token count from a response | ST12 |
| Would a cache help? | The same input asked again, seen by a digest of the request on the span, never by its content. A keyed digest, so it cannot confirm a guess of the text | Nothing | ST12 |
| Would goroutines help? | Independent waits that run one after another: sibling spans of one turn that do not overlap although neither needs the other's result | Spans for request, command, store operation, turn and model call. No span per SQL statement | ST12, query in ST15 |
| Is the database the cost? | Statements per turn, one statement repeated within a trace, slow statements, waits for the pool and for locks | `robotelos.store.*` spans, `robotelos.store.operation.duration`, `robotelos.store.lock.wait`, `db.client.connection.wait_time`. No pgx query tracing | ST12 |
| Is it CPU, memory or a lock? | Go runtime metrics; CPU and mutex profiles; profiles over the whole run | Runtime metrics "are not enabled yet" (`observability.md`, "What differs from the first proposal"). pprof on demand through `protocol/server/diag`, gateway only. Continuous profiling only of the gateway in the nonprod kind installation (`deploy/helm/README.md`, "Profiles"), not persisted; none elsewhere | ST12, ST14 |
| Which run was this? | A run id on the telemetry and a mark on the time axis | Nothing. `robotelos.run.id` is the engine's run, so the stress run needs another name | ST12, ST14 |
| Where do I look? | Dashboards, rules and provisioning as files | None. `deploy/dev/docker-compose.yaml:43` and `runtime/dataplane/gateway/telemetry_e2e_test.go:36` use `grafana/otel-lgtm:latest`, unpinned | ST14 |

Two rules of `observability.md` bind these additions. No content (principle 3): a statement span has no arguments, a model span
no prompt. Bounded metric attributes (principle 4): the run id is never a metric attribute. On a stack the run started it is a
resource attribute set at start (`OTEL_RESOURCE_ATTRIBUTES`, no code change); on a shared environment the run is found by its
window, its test accounts and the baggage member on the request spans (7.9). The loader tags request spans only, and only as a span attribute.

### 8.8 The loop of one run

1. **Mark.** The run id of the record goes onto the telemetry as above, and the runner writes a Grafana annotation at the start
   and the end with run id, suite, commit and target. The record keeps the window.
2. **Judge, without a model.** A committed set of queries with a tolerance each (latency per operation, error share, calls and
   tokens per turn, statements per turn, pool and lock wait, slopes of goroutines and heap, the share of a turn spent in waits
   that did not overlap) runs over the window after the run and is compared with the stored baseline of the same environment
   (8.3, 7.9). The verdict keeps the plan's words: `PASS`; `FAIL` for a regression beyond tolerance or a missed objective;
   `INCOMPLETE` when a query returned no data, because a missing signal is not a pass; `TECHNICAL_ERROR` when the backend could
   not be asked. The judging is by queries over the run's window and not by live alerts: an alert compares with a fixed threshold
   at wall-clock time and pages someone, a run needs "this window against that baseline" and must be repeatable afterwards.
3. **Investigate, only a regression.** An AI agent with `mcp-grafana` and a read-only service account gets the record, the failed
   queries with both values, the window and the commits since the baseline, and may query metrics, logs, traces and profiles
   within a budget of time and queries. A run that passed starts no investigation and costs nothing.
4. **Report.** `report.md` gains a section "Findings". A finding has what moved (the numbers against the baseline), the evidence
   (links to traces and panels for the window), a suspected cause that says how sure it is, a proposed change, and the check
   that would have caught it. A finding without evidence is dropped. Without step 3 the section still lists what moved and the
   links; that is ST15 (the numbers in ST15a, the links in ST15b).
5. **Decide.** A developer accepts, rejects or files the finding. A fix lands with a threshold in `stress/objectives.json`, a
   count gate or a call budget in a scenario test, so the same regression fails without any of this next time
   (`measurement-design.md`: lower the ceiling in the same commit).

**A data-protection decision goes with step 3.** It sends telemetry to a model provider: metric names and values, span names
and attributes, the ids of accounts and conversations, log lines. Our model spans record no content (the comment in
`models/telemetry.go`; principle 3), but the log lines were not read one by one for this plan. Decision 10 asks where this is
allowed. Steps 1, 2, 4 and 5 do not depend on it.

### 8.9 Grafana: what is local, what is Cloud, and the licences

External facts, researched on 2026-11-26 and handed to this plan; I did not open the pages. They may change.

| Fact | Source |
|---|---|
| Assistant Investigations is a Grafana Cloud feature | https://grafana.com/whats-new/2026-07-29-assistant-investigations-is-now-generally-available-in-grafana-cloud/ |
| Grafana Assistant on a self-managed Grafana (13.1 or later) needs a Cloud stack, sends prompts and query context there, and has no Investigations | https://grafana.com/docs/grafana-cloud/platform/grafana-assistant/get-started/self-managed/ |
| A local Grafana stack offers provisioning of dashboards and alert rules from files, annotations, exemplars, TraceQL metrics and Pyroscope; going from a trace to a profile needs extra setup | Grafana documentation |
| `mcp-grafana` is Apache-2.0, works against a local Grafana (9 or later) with a service account token, has tools for Prometheus, Loki, Tempo and Pyroscope; its Sift tools were removed in v2.0.0 | https://github.com/grafana/mcp-grafana |
| The OpenTelemetry conventions for generative AI are still in status "Development" | https://github.com/open-telemetry/semantic-conventions-genai |
| Grafana, Tempo, Loki, Pyroscope and k6 are AGPLv3 | https://grafana.com/licensing/ |

What follows for the plan:

- Step 3 of the loop does not use Grafana's own assistant: locally it has no Investigations and would send data to a Cloud stack.
  It uses an agent of our choice with `mcp-grafana`, which works against the local stack.
- The `gen_ai.*` names may change. They stay behind constants in one file, as the two that exist are.
- The AGPL tools run as separate programs in containers. They are never linked into Robotelos's code and are no Go dependency, so
  `scripts/dependency-licenses.ps1` does not see them. This is not legal advice: the use is to be checked against the project's
  licence rules (`AGENTS.md`, ADR 0008), and no dashboard or configuration file is copied from upstream without checking its
  licence.

## 9. Relation to the test and eval platform

### 9.1 What was found

| Piece | Where | Status |
|---|---|---|
| Scenario format (`evals.Spec`), criteria, verdict, simulated user (scripted only) | `runtime/internal/evalkit/evals` | On `main` |
| End-to-end runner over the protocol, 15 specs | `runtime/internal/evalkit/e2e`, `runtime/cmd/robotelos-e2e`, `runtime/internal/evalkit/e2e/testdata/specs` | On `main` |
| Evaluation kit for interpreter, planner and narrator against a model | `runtime/internal/evalkit`, `runtime/cmd/robotelos-eval` | On `main` |
| Report store (immutable reports by suite, profile and channel; memory and file) | `runtime/internal/evalkit/reportstore` | On `main`; used by `robotelos-e2e` only |
| Inspection of a conversation's runs (counts only) | `runtime/dataplane/inspect`, gateway route | On `main` |
| Personas and Mock Users: Control API (12 RPCs), CLI, MCP tools, pages | `test_fixtures.proto`, `cp/testfixtures`, `ui/app/workspace/[account]/tests` | On `main` |
| `Evaluation` as evidence for a promotion (`RecordEvaluation`) | `platform.proto` | On `main` |
| Test SDK and conformance suite for the protocol | `protocol/protocoltest`, `protocol/conformance` | On `main` (this is the "Test SDK" of `sdk-strategy.md`: an in-memory server for testing a client or an agent) |
| Voice chain with spec files | `voice/scripts/chain-e2e.sh`, `chain-specs`, `chain-specs-voice` | On `main` |
| **The platform proposal** | `docs/architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md` | Branch `feat/goal-agent-unified` only; proposal, owner decisions D1, D4, D6 taken |
| Verdict rule with `INCOMPLETE` (S1a); spec lint (B1); preflight (B2); effect bounds (B3); `runtime/internal/evalkit/e2ecli` (B4a); `robotelos test run` and `robotelos test lint` with exit codes 0 to 5 (B4b); the target states `environment` and `effects_mode` in the discovery document (B5a, B5b); build tag `devtools` (S2a); `robotelos test controls` with four wrong-on-purpose agents (S2b) | `runtime/cmd/robotelos/testcmds.go`, `runtime/internal/evalkit/e2ecli`, `runtime/internal/controlagents`, `protocol/discovery.go`, `internal/architecture/release_test.go` | Built on that branch (82 commits ahead of `main`); not on `main` |
| Job directory, resume, regrade, diff, HTML report (S3); personas as files (S4); upload and result pages with `test_jobs`, `test_trials`, `test_scores`, `test_artifacts` (S5); provider faults and `robotelos test oracle` (S6); stored definitions, workers, judges, schedules (S7 to S11) | the proposal, sections 11, 12 and 16 | **Proposed only.** No table, API or page for test results exists on any branch I read |

So the extensions the owner mentions are: the CLI (`robotelos test run`, `lint`, `controls`), the data plane (the discovery statement,
two gateway settings, the inspection) and, on `main`, the control plane (Personas and Mock Users). A stored test run does not
exist yet.

### 9.2 What the stress suite shares with it

| Shared | How |
|---|---|
| Verdict words and exit codes | Same vocabulary in the run record (8.2) |
| Safety rules | Unknown is production; no faults on a shared environment; the oracle only on a local database; tokens by environment variable name |
| The directory as the contract and the outbox | `stress-runs/<run_id>/` now; uploaded as it is later |
| The environment statement of a target and the guard | The runner reads `environment` and `effects_mode` once B5a is on `main`; the guard of 7.6 is the eval guard (`verifyTarget`) with kinds and caps added |
| The way a target and its credentials are named | A context of `~/.robotelos/config` and the name of a variable for each token, as `--token-env` does (7.5) |
| Thresholds and stored results per environment | Objectives and baselines keyed by environment, as the eval budgets file and its report key are (7.7, 7.9) |
| Runners | The same rules (dials out only, no database, no cluster permissions); later its workers and schedules instead of a timer (7.7) |
| The engine oracle as a library | One extraction, used by the Go tests, by the stress suite and by `robotelos test oracle` |
| Sandbox providers and the effect count per conversation | For ST7 |
| The CLI as the front door | `robotelos test stress` and `robotelos test oracle` under the tag `devtools`, after the branch is merged; no new binary (owner decision D4 there) |
| Result store and pages | The target state of 8.4 |
| Personas and Mock Users | As data for a load mix that speaks through a goal agent, later; not needed for ST1 to ST6 |

### 9.3 What stays separate

- **The generators.** A scenario of the eval platform is a conversation judged by criteria, run k times. A load scenario is a rate
  and a shape, judged by percentiles and an oracle. `protocol/loadtest` stays the load tool; `evals.Spec` is not stretched to carry
  rates.
- **The grading.** Load has no judge and no simulated user. The oracle rules are deterministic SQL.
- **Trial semantics.** A trial attempt is never repeated blindly there. A load case is repeated six times on purpose, for the
  statistics.

### 9.4 What the stress suite must not depend on while that work is unfinished

- No import of `runtime/internal/evalkit/e2ecli`, `controlagents` or anything else that exists only on the branch.
- No `robotelos test` verb in ST1 to ST6: make targets, `go test` and `robotelos-load` are the front door until the merge.
- No table, migration, proto or page for results.
- No use of the discovery statement before it is on `main`; until then the loopback rule of 7.3. ST10 is the first slice that
  needs it, and it needs those two files only (`protocol/discovery.go`, the gateway settings), not the rest of the branch.
- No job directory contract, upload, stored target, worker, schedule or machine token: all proposed there and none built. A
  remote stress run works with a file, variables and a timer until they are.
- No model in the loop: every stress run uses the mock agent or a scripted one, so a run costs nothing and is deterministic.

The seam, if the platform changes shape: the run directory and `robotelos.stressrun/1`. Whatever stores results later reads that.

## 10. Delivery plan

Sizes: S is up to a day, M two to four days, L one to two weeks. Each slice is test first (the named test is seen red), ends with
`make check`, and gets the separate review pass that the repository's workflow asks for. The prefix is ST because S, B, M, F, Q and
P are taken by other plans.

| Slice | Content | Size | Needs |
|---|---|---|---|
| **ST1** | Fuzz hygiene: every target in a make target, one `FUZZTIME`, committed inputs, the registry test | S | nothing |
| **ST2** | Gateway and parser fuzz: `FuzzGatewayREST`, the widened mutation test, lane, JWT, SSE, codec, discovery | M | ST1 |
| **ST3** | Race, isolation, paging, body limit, and the control oracle as a package | M | nothing |
| **ST4** | The run record and `report.md`; the control plane load and soak over REST with two accounts, writing it | M | ST3 (oracle) |
| **ST5** | Capacity profile of the Control API with Vegeta and `ghz` on the Linux host; first baseline and objectives | M | ST4; the host; decision 3 |
| **ST6** | Data plane: five scenarios, the soak driver with faults, the journal oracle, the baseline run (M5) | L | ST4; the host for the numbers |
| **ST7** | Engine under load: kill and restart with `UNKNOWN` accounting; cancel storm | M | ST6; the eval branch on `main`; decision 5 |
| **ST8** | Scheduled runs on the host, retention of run directories, the nightly summary | S | ST4; the host |
| **ST9** | Upload to the platform's result store and its pages | M | eval slices S3 and S5 |
| **ST10** | The target, the policy and the guard; `robotelos-load` against a local or a remote gateway through them | M | ST4 (record); the discovery statement on `main` (eval slice B5a); decision 7 |
| **ST11** | The Control API and the oracle against an environment: the control plane states its class, the load mixes run on a target, API mode of the oracle, accounts and cleanup, the first runs against dev | L | ST3, ST4, ST10; decisions 8 and 9 |
| **ST12** | Signals: token counts, calls and tokens per turn, a request digest, a span per SQL statement, Go runtime metrics, the run id | M | nothing |
| **ST13** | A fake model server as a program; the agent load scenario; a model-call budget per scenario path | M | ST12; ST4 for the record |
| **ST14** | A pinned local Grafana stack with dashboards, rules and provisioning as files; run annotations | S to M | ST12 |
| **ST15** | Judging a run by fixed queries against the baseline of its environment; findings in `report.md`, without AI | M | ST4, ST12, ST14 |
| **ST16** | The AI investigation of a regression through `mcp-grafana` | M | ST15; decision 10 |

The five loop slices were handed to this plan as L1 to L5. They are numbered ST12 to ST16 here because L1 to L4 are already the
levels of evidence in `measurement-design.md`. They add no second report and no second verdict: ST14 takes over the dashboard
item that ST6b had, and ST15 extends the record and `report.md` of ST4 and the comparison of 8.5.

### Checklist and status

Updated 2026-11-26. A box is ticked when the change is merged into `main`; an open pull request is not done. Update this list in
the pull request that delivers an item.

- [ ] **ST1** fuzz hygiene: open, [PR #72](https://github.com/robotelos/robotelos/pull/72)
- [ ] **ST2** gateway and parser fuzz
  - [ ] ST2a `FuzzGatewayREST`, route table, 405 and trailing-body fixes: open, [PR #73](https://github.com/robotelos/robotelos/pull/73), on #72
  - [ ] ST2b protocol parser fuzz (lane, SSE, gRPC binding, JWT, discovery)
  - [ ] ST2c mutation test for every service that takes a body
- [ ] **ST3** race, isolation and the control oracle
  - [ ] ST3a oracle package and wider race list: open, [PR #74](https://github.com/robotelos/robotelos/pull/74)
  - [ ] ST3b lock race, deploy/rollback/revoke race, paging walk, retried create
  - [ ] ST3c tenant isolation over every RPC
  - [ ] ST3d REST body limit and read deadline
- [ ] **ST4** run record and control plane load over REST
- [ ] **ST5** capacity profile (waits for the Linux host)
- [ ] **ST6** data plane load and soak (numbers wait for the Linux host)
- [ ] **ST7** engine under load (waits for the eval branch)
- [ ] **ST8** scheduled runs (waits for the Linux host)
- [ ] **ST9** upload and result pages (waits for the eval platform)
- [ ] **ST10** target, policy and guard (waits for the discovery statement on `main`)
- [ ] **ST11** Control API and oracle against an environment
- [ ] **ST12** signals (next after the open pull requests)
- [ ] **ST13** fake model server and agent load
- [ ] **ST14** pinned Grafana stack and dashboards as files
- [ ] **ST15** judging a run and reporting findings: ST15a (the pure judge), ST15b1 (run record), b2 (`-judge`) and b3 (3a accepting a baseline, 3b confirming a slow timing, 3c Grafana links and the devtools store delay, with a count limit of baseline max plus spread and `limit` as a number in the run record) are merged. Open: the acceptance run of 3c. The slowed build gives FAIL with a trace link; six unchanged runs giving PASS were not repeated since the count rule (the series before it gave 20 PASS and 4 FAIL, the FAILs in `reconnect-followers-2` counts and in two timings of `many-conversations-2` and `idle-connections-3`, the latter two unexplained)
- [ ] **ST16** AI investigation

Outside the slices:

- [ ] Soak test: excuse failures only between a fault and its recovery plus a grace (branch `fix/soak-failure-window`, on #74)
- [ ] Follow-up: a limit on excused failures per kind of fault, and a tighter recovery limit than 10 s
- [ ] Follow-up: the gateway fuzz probe should check which RPC a route reaches
- [ ] Follow-up: an `Allow` header on 405 answers
- [ ] Follow-up: the load throughput floor (100 calls/s) is tight on the Windows developer machine

### ST1. Fuzz hygiene (S)

- **Content.** One list of all 35 targets with their module and tags; `make test-fuzz-short` (every target for `FUZZTIME`, default
  10 s) and `make test-fuzz-long` (default 5 min); `test-fuzz-control` and `fuzz` stay as subsets. One `FUZZTIME` definition. A
  small committed input set per target, taken from a first long run (at most 50 files per target). A `REUSE.toml` rule for
  `**/testdata/fuzz/**`.
- **First failing test.** `TestEveryFuzzTargetIsInAMakeTarget` in `internal/architecture`: red with six names.
- **Accepted when.** The test is green; `make test-fuzz-short` runs 35 targets and exits 0; a deliberately broken validator makes
  its target fail and leaves an input under `testdata/fuzz`; `go test ./...` replays the committed inputs.
- **Verify.** `go test ./internal/architecture -run TestEveryFuzzTargetIsInAMakeTarget -count=1`; `make test-fuzz-short`;
  `pwsh scripts/license-headers.ps1`; `reuse lint` if installed; `make check`.
- **Not in it.** Any new target.

### ST2. Gateway and parser fuzz (M)

- **Content.** The targets of section 6 A. `FuzzGatewayREST` first, without a database, so its seeds run in every `go test`.
- **First failing tests.** `TestTheRESTRouteTableHasEveryHTTPRule` (red until the table is derived from the descriptors). Each new
  target is shown to work by a mutation: remove the check it guards (the UTF-8 refusal, the lane's size limit, the signature
  check) and see the target fail.
- **Accepted when.** Each target runs five minutes without a crasher, or its crashers are fixed and committed; the mutation test
  covers every service that takes a body.
- **Verify.** `make test-fuzz-short`; `go test -tags=integration -count=1 ./runtime/controlplane/platformapi`;
  `make check`.
- **Not in it.** Fixes larger than the crasher at hand; they become issues.

### ST3. Race, isolation and the control oracle (M)

- **Content.** The tests of section 6 B except the two-process one. The package list of `test-race-control` grows by `deploy`,
  `reconcile`, `fleetsync`, `accounts`, `channels`, `testfixtures`, `voicecatalog`, `platformadmin`, `fleets` and `selector`. The
  rules `CP-*` move out of the two load tests into one package under `platformtest` that both call.
- **First failing tests.** `TestTheControlOracleNamesEveryCorruption` (one corruption per rule; red until the rule exists).
  `TestABodyAboveTheLimitIsRefusedBeforeItIsRead` (expected red against today's gateway). `TestTheRPCTableOfTheIsolationTestIsComplete`.
- **Accepted when.** The four property tests pass 20 times in a row under `-race`; each was seen failing against a deliberate
  break (the lock check removed, an account predicate removed, the page token compared by count); the two load tests use the oracle
  package and still pass.
- **Verify.** `make test-race-control COUNT=20`; `ROBOTELOS_LOAD=1 make test-load`; `make check`.
- **Not in it.** Load through REST; any result file.

### ST4. The run record and control plane load over REST (M)

- **Content.** The record types, the writer, `report.md` (8.2, 8.3). The five existing load and soak tests write a run directory
  when `ROBOTELOS_STRESS_OUT` names one, and keep logging otherwise. `TestLoadControlAPIOverREST`. The soak takes its length in
  minutes or hours, records series per window, and judges slopes. `TestTwoAPIServersAndTwoReconcilersOnOneDatabaseKeepEveryRule`.
- **First failing tests.** The golden file of the writer; `TestARunWithAFailedRuleIsFAILAndExitsOne`;
  `TestAnAnswerWithAnotherAccountsMarkerFailsTheRun` (with a deliberately shared row).
- **Accepted when.** `ROBOTELOS_LOAD=1 ROBOTELOS_STRESS_OUT=stress-runs make test-load` leaves one directory per test with a record, a
  report and benchmark lines that `benchstat` reads; the REST run passes with two accounts; a ten-minute soak leaves series and a
  verdict.
- **Verify.** `go test ./protocol/loadtest -count=1`; the command above; `ROBOTELOS_SOAK=1 ROBOTELOS_SOAK_SECONDS=600 make test-soak`;
  `make check`.
- **Not in it.** Vegeta; objectives beyond the ceilings already in the tests.

### ST5. Capacity profile of the Control API (M)

- **Content.** The row CP of `measurement-design.md`: a seeded targets generator, the Vegeta and `ghz` calls, the conversion of
  their reports to benchmark lines, the record. A diagnostics listener for the control plane like the gateway's
  (`protocol/server/diag`), off by default, so a regression can be profiled. Six runs per case; the first baseline and
  `stress/objectives.json`.
- **First failing tests.** The converter against a recorded Vegeta report (golden file); the targets generator gives the same file
  for the same seed and never the same write body twice.
- **Accepted when.** One command on the host produces a run directory for `cp-rest` and for `cp-grpc`, with the knee per class of
  endpoint; the numbers are in `benchmarks.md` with the environment; the baseline lines are committed.
- **Verify.** The Go tests of the generator and converter; the run on the host, reported with its directory.
- **Not in it.** Streaming endpoints (none exist in the Control API; fleet watch is measured by the existing fleet load test).

### ST6. Data plane load and soak (L)

Three parts, each its own change.

- **ST6a, scenarios (M).** `slow-consumer-mix` and `token-churn` as designed; `retry-storm`, `flood-vs-quiet`, `churn`. Each runs
  against the in-process server in `go test`, as `fanout` does, and gates on correctness only. First failing tests per scenario:
  injected loss, a duplicate, a starved quiet principal and a feed that is not removed must each fail the run.
- **ST6b, the soak driver (M).** `TestSoakGatewayUnderFaults` (tag `integration`, opt-in by environment variable, like the control
  plane soak). The journal rules as SQL beside `faulttest.CheckJournal`; each tested by a corruption. A running soak is watched
  on the stack of ST14. Accepted when a ten-minute run on a developer machine with three faults ends with a
  clean oracle and a record, and a deliberately leaked goroutine per reconnect turns the verdict to `FAIL`.
- **ST6c, the host runs (S once the host exists).** The M5 baseline of `benchmarks.md` for `ws`, `grpc` and `sse`; a two-hour soak;
  objectives for the data plane.
- **Verify.** `go test ./protocol/... -count=1`; `go test -tags=integration -run TestSoakGatewayUnderFaults ...` with its
  variable; `make test-faults`; `make check`; the host runs reported with their directories.
- **Not in it.** The lane as a load binding; voice; the engine.

### ST7. Engine under load (M)

- **Content.** `TestEngineKilledUnderLoadAccountsForEveryEffect`; the cancel storm if a way to cancel without a model exists by
  then. Needs the engine oracle as a library and the sandbox providers, both of which the eval branch changes.
- **Accepted when.** 200 runs in flight, five kills: every run is completed or paused with a reason, no provider key has two
  effects, the oracle is clean, 20 repeats.
- **Until then.** The single-run engine fault tests of `make test-faults` are the cover; the gap is stated in the matrix.

### ST8. Scheduled runs (S)

- **Content.** Two make targets (`stress-nightly`, `stress-weekly`) that run the suites in order and write one summary line per run
  to `stress-runs/index.md`; a timer unit for the host; run directories older than 30 days removed except those of a failure. A
  workflow file with the same two targets, ready for when Actions works.
- **Accepted when.** Three nights in a row leave three summaries; a deliberately failing suite makes the target exit non-zero and
  is the first line of the summary.

### ST9. Viewing in the platform (M, later)

- **Content.** Upload of a run directory as a job; a stress job on the jobs list, its record on the job page, compare of two runs.
- **Needs.** The eval slices S3 (job directory) and S5 (upload and pages), and decision 1.

### ST10. The target, the guard, and `robotelos-load` against an environment (M)

The smallest slice that makes one existing tool run locally and remotely on the same path.

- **Already built by ST15b1:** `-target`, `-targets` and a loader of the target file in `protocol/` (no `cliconfig` context).
  Still open here: the discovery check, the guard, the policy, principals, caps, the stop rules and the `canary` and `readonly`
  suites.
- **Content.** The target struct and the loader of the target file over a `cliconfig` context (7.5). `stress/policy.json` and the
  guard as a pure function (7.6). `robotelos-load -target NAME` in place of `-url` and `ROBOTELOS_LOAD_TOKEN`; without `-target` it
  starts a server on loopback as today. Caps enforced by the schedule and a wall-clock deadline. The stop rules. A `canary` and a
  `readonly` suite next to `smoke` and `baseline`. The record fields `target`, `runner`, `caps`.
- **First failing tests.** `TestATargetThatStatesNothingIsProduction`. `TestAKindAboveTheClassIsRefusedBeforeAnyCommandIsSent`
  (a fake gateway counts what reaches it: nothing). `TestTheFileAndTheTargetMustAgreeOnTheEnvironment`.
  `TestTheRateNeverPassesTheCapWhateverTheFlagsSay` (virtual clock). `TestARevokedTokenStopsTheRunAndIsNotRetried`.
- **Accepted when.** One command runs the `smoke` suite against `robotelos dev up` through the target path. The same command against
  a second local gateway started with `ROBOTELOS_GATEWAY_ENVIRONMENT=stg` runs with the non-production caps applied and written in
  the record. Against one that states `prod`, or nothing, only `readonly` runs (and `canary` if decision 7 allows it); every other
  suite exits 2 with the rule. No real dev or stg is needed to accept the slice.
- **Verify.** `go test ./protocol/... -count=1`; the three commands above; `make check`.
- **Not in it.** The Control API; account creation; the oracle in API mode beyond what `robotelos-load` already checks on the client
  side (`DP-J1`, `DP-F1`); any upload.

### ST11. The Control API and the oracle against an environment (L)

Two parts, each its own change.

- **ST11a (M).** The control plane states its class: an additive, unauthenticated statement like the gateway's, set by
  configuration (decision 9). The control plane load mixes take their clients from the target instead of `stack.New`. Accounts
  per run, the cleanup step, leftovers and the quarantine. The oracle's API access for `CP-G1`, `CP-G2`, `CP-A1`, the part of
  `CP-V1` that has version lists, the deploy convergence check, and the journal rules. First failing tests:
  `TestTheSameMixPassesOnAStartedStackThroughTheAPIAccess` (both accesses must agree on a clean and on a corrupted database);
  `TestALeftoverMakesTheRunIncompleteAndQuarantinesTheTarget`; `TestNoDeployIsSentToAProductionClassTarget`.
- **ST11b (M, needs a dev environment and its test identities).** The read-only smoke and the isolation probe for the production
  class. The runner recipe: the compiled test binaries, `robotelos-load`, the target file, the variables. Timer entries for dev and
  stg. The first run against dev, reported with its run directory; then the first baseline per environment.
- **Accepted when.** `ROBOTELOS_STRESS_TARGET=dev` runs the REST load mix within caps, ends with a clean API-mode oracle and an
  empty leftover list, and the record names the environment, the runner and the caps. Unset, the same binary starts its own stack
  and passes with the SQL-mode oracle.
- **Not in it.** Faults of any kind against a remote target; capacity runs without a reserved window; workers, stored targets
  and schedules of the eval platform.

### ST12. Signals (M)

- **Content.** Token counts read from the provider's answer: `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` on the
  model span and a token counter by role, provider and direction. Model calls and tokens per turn, recorded when a turn ends. A
  keyed digest of the request on the model span. A span per SQL statement under the store span, with the statement and without
  its arguments, as a `pgx.QueryTracer` of our own. Go runtime metrics switched on. A resource attribute for the stress run on a
  stack the run starts. The catalog in `observability.md` is updated in the same change.
- **First failing tests.** `TestAModelCallRecordsItsTokensAndNeverItsContent` (beside `models/telemetry_test.go`).
  `TestATurnRecordsItsModelCallsAndTokens`. `TestAStatementIsASpanWithoutItsArguments`.
  `TestTwoEqualRequestsShareADigestThatDoesNotGiveTheTextAway`. The list of expected names in `TestTelemetryReachesGrafana`
  (`telemetry_e2e_test.go:196-199`) grows by the runtime and token metrics and is red first.
- **Accepted when.** One turn through the goal path with a scripted model shows, in the backend, its tokens, its calls per turn,
  statement spans under the store spans and the goroutine count; `make test-telemetry` passes; no attribute holds content.
- **Not in it.** Dashboards; continuous profiling; any change of what a span may contain.

### ST13. A fake model server and agent load (M)

- **Content.** A program beside `runtime/cmd/mcpmock` that speaks what the model client speaks (the Ollama shape first, the
  Azure shape second) with a seeded latency distribution, token counts in its answers, a share of throttled, failed and timed-out
  calls, and a rate limit. Its scripted answers are those of `modelstest`, moved to where a program can use them. A scenario
  `agent-turns`: conversations with the goal agent at a set rate, turn latency from the intended time, calls and tokens per
  turn, and what a throttled model does to the turn queue. A stated call budget for every scenario path.
- **First failing tests.** `TestTheFakeModelAnswersAfterItsSetLatencyAndStatesItsTokens` (virtual clock).
  `TestAThrottledModelSlowsTurnsAndLosesNone`. `TestEveryScenarioPathStatesItsModelCallBudget`.
- **Accepted when.** Fifty conversations at once against a fake model that takes two seconds end with every turn answered and a
  record that shows calls and tokens per turn; a second narrator call added on purpose fails the budget test.
- **Open.** How much of the goal agent path a load scenario can use on `main` (it runs in `goal_path_integration_test.go`), and
  whether the program sits behind the tag `devtools`, which follows the eval decision D4.
- **Not in it.** A real model. The periodic real-model run is a schedule entry of ST8 over the eval kit, within decision 11.

### ST14. A pinned Grafana stack with dashboards as files (S to M)

- **Content.** A pinned image in `deploy/dev/docker-compose.yaml` and in the telemetry test. Provisioning files for data
  sources, dashboards (delivery, store and database, model calls and tokens, runtime) and the rules of a soak's live view. A make
  target that starts the stack. The runner's annotations. Pyroscope only if profiles over a whole run are wanted; it is not
  needed for the judgement of ST15.
- **First failing test.** `TestEveryDashboardQueriesOnlyMetricsOfTheCatalog`: it reads each dashboard file, takes the metric names
  out of its queries and requires each in the list the telemetry test checks. A second test refuses the tag `latest`.
- **Accepted when.** After a smoke load every panel has data and the run's annotation is on the time axis. That is looked at by a
  person and reported as such.

### ST15. Judging a run by fixed queries (M)

Split in two. ST15 is done when both are; ST15a alone judges nothing in a real run.

**ST15a: the pure judge** (no network, no model; `protocol/loadtest/judge.go`, `stress/queries.json`). Decisions:

- No operating system or machine changes a verdict. A missed objective is `FAIL` everywhere; `Objectives.Enforced` is removed.
  The schema stays `robotelos.stressrun/1` and older records still decode.
- A query has a name, an expression, a kind (`timing` or `count`), a non-empty list of suites and, for a timing, a tolerance of
  zero or more. A count may omit the tolerance, and one it states is ignored. The file states `export_interval_ns`. The run
  window is written `$__range` in an expression; ST15b2 substitutes it.
- A query whose suites do not list the run's suite is `NOT_APPLICABLE`: not judged, and no `INCOMPLETE`.
- The baseline key is the environment name only (8.3; since ST15b1 the expected environment comes first). Without one and with a class other than `started` the run
  is `INCOMPLETE`. Different keys are not compared.
- A baseline holds, per query and label set, median, min, max and n, and per query the hash (SHA-256 of kind and expression) and
  the commit. The commit is informational and blocks nothing; another hash is not compared (`INCOMPLETE`).
- `INCOMPLETE`: no baseline, n below 6, no data (empty, NaN, Inf), a series of the baseline missing from the run or the reverse.
- A timing fails only above max times (1 + tolerance). A count fails above max + (max - min); below min it passes and is
  noted as an improvement. A regression is `FAIL` in every environment.
  - Why: some counts vary between unchanged runs (baseline 139..144, unchanged runs gave 146 and 148). A constant count
    (min = max) stays strict.
  - Trade-off: in a count that varies in the baseline, a small extra consumption or a few extra faults go unnoticed
    (baseline 0..3: a run with 6 passes).
- A backend that cannot be reached, or any query error, is `TECHNICAL_ERROR`; `FAIL` still wins.
- Judging before the end of the run plus one export interval is refused with the time to retry, and records no verdict.
- The record holds one result per query and label set; `report.md` derives "Findings" from them. The judge itself gives numbers
  only; the links are added after it (b3, part 3c).
- Tests: `protocol/loadtest/judge_test.go` against recorded Prometheus answers, `runtime/internal/dashboards/queries_test.go`.
- Known gaps: the tolerances are first guesses. The queries were run against a local stack with ST15b2 before
  `claim_turn` was excluded from `store-operations`; the changed expression has not been run against a Prometheus. The suites
  they list are those of `robotelos-load` (records since ST15b1); no query lists a `cp-*` suite.

**ST15b: asking and accepting** (open), in three steps:

- **b1: records and targets** (built, review pending). `robotelos-load` writes a run record for a single run with `-out` and for
  each case of a suite, exits with the code of the record, takes `-target` and `-environment`, and does not send a token in
  plain text to another host. The baseline key is the expected environment, else the stated one, else `local` for a started
  stack; expected and stated that differ are not compared. Usage: `benchmarks.md`, "Records, targets and exit codes".
- **b2: fetch and judge** (built): `robotelos-load -judge` asks the queries of `stress/queries.json` of Prometheus through
  Grafana's datasource proxy (`protocol/loadtest/promql.go`), compares with the baseline and writes the findings. Decisions:
  - A single run and each case of a suite are timed alike: warm-up (the scenario at a small size), quiet 2E, S, load,
    W = S + max(measured, 60 s), quiet until T = W + E. The queries are asked at T over R = ceil(W - S + 2E) seconds;
    `run.json` holds S, W, T and R under `window`. E (`export_interval_ns`) is 15 s: a 5 s export of the server plus a
    margin for ingest. All records are judged after the last T and written once.
  - A count is `max_over_time - min_over_time` over R, not `increase()`; a counter reset in the range gives no data.
  - The count `store-operations` excludes `claim_turn`: it is the idle poll of a worker, so its count grows with elapsed
    time, not with load. Successful claims are dropped too, because `claim_turn` reports `ok` for an empty and for a
    successful poll (labelling empty claims is a possible later change). The p99 timing `store-operation-p99` is unchanged:
    it measures how long an operation takes, not how often it runs, and still covers `claim_turn`.
  - A query lists `except_scenarios` (delivery lag with `idle`), checked against the scenario names and not part of the hash.
  - A single run is judged as suite and case `<scenario>`: `stress/baselines/<env>/<scenario>/<scenario>.json`.
  - A judged run only reads baselines (3a writes them). A cancel marks every record not yet judged as cancelled.
  - Local stack and usage: `benchmarks.md`, "Judging a run".
  - Known gaps: a server restart under OTLP starts new series (another `instance`), which `resets()` does not see, so
    the counts of that window are too low and can pass. The target must serve nobody else during the run, and its clock
    must agree with the runner's. A timing series without an observation in the window has no number (`INCOMPLETE`).
- **b3, part 3a: accepting a baseline** (built, review pending): `robotelos-load -accept-baseline DIR...`, a developer tool with
  no MCP or UI counterpart. Decisions:
  - `run.json` states `load` (scenario, scenario parameters, warm-up, runs, transport) and each query result the `hash` of the
    unfilled query; both are optional, the schema stays `robotelos.stressrun/1`. The warm-up is 0 for `idle` and `reconnect`,
    which send none, and is not in `params`, which name the benchmark lines.
  - A baseline states its load. Another load, or none, is not compared (`INCOMPLETE`).
  - At least six records per environment, suite and case; one refusal writes nothing. The list of refusals and how to replace
    a baseline after an intended regression: `benchmarks.md`, "Judging a run". No committed baseline exists yet.
  - A record without a commit is refused (a plain `go run` records none); `judged-stack.ps1` prints `go run -buildvcs=true`.
  - Paths that differ only in case are refused before anything is written. All baselines are written to temporary files
    before the first is renamed; a failed rename names which were replaced and which were not.
  - Known gaps: the commit identifies the load generator only (`Target.Build` is `unknown`, the server's tree is not
    checked). Duplicate rows of one query and series in a hand-edited record are not refused. There is no atomicity across
    several baseline files. A series that the old baseline has and a run lacks blocks until the old file is deleted. The
    stored verdict is not read; the fields it comes from are. The records are trusted as files: nothing signs them. Not tried
    with records of a real stack and Prometheus.
- **b3, part 3b: confirmation** (built, review pending): with `-judge`, a timing above its limit is confirmed by running the
  whole case twice more. Developer tool, no MCP or UI counterpart. Decisions:
  - FAIL only when the median of the three values is above the limit of the first judgement; else PASS, "above the limit once,
    not confirmed". Counts are never confirmed. Order: judge all, confirm, close the target, write each record once.
  - A missing value is INCOMPLETE, a query error or unreachable Grafana a technical error. A repetition that fails or is
    cancelled, or a suite that ended early, ends all confirmations; what is unconfirmed is NOT_JUDGED, never FAIL.
  - A repetition is held to the same metric, objective, generator, error and cancel rules as the first run.
  - Accepting takes a record with an unconfirmed (PASS) timing, with its first value only, and prints a note.
  - Each slow case adds at least 2 x 105 s. Rules and record fields: `benchmarks.md`, "Judging a run".
  - Known gaps: not tried against a real stack and Prometheus. The report of a suite (`report.md` beside its cases) does not
    mention repetitions.
- **b3, part 3c: links and acceptance** (code built, review pending; the "Accepted when" below has not been run). Developer
  tool, no MCP or UI counterpart.
  - Each finding (FAIL or NOT_JUDGED) gets an Explore link for the window of the first run; a series of a query with a `trace`
    block also two Tempo searches for `robotelos.store.<operation>`: one under the request spans that carry the run id
    (`{ span.robotelos.load.run.id = "<id>" } >> { name = "robotelos.store.<operation>" ... }`, only with a valid run id) and the
    time-window search. Links change no verdict. Limits: the store spans of a turn are in a trace of their own, linked to the request span (issue 126), so the run-id search does not find them. The judge's own warm-up (before the measured window) is not tagged; the warm-up events a scenario sends itself are tagged with the id of the case. The link text is tested, the search result is not verified: whether Tempo accepts the `>>` operator with an unquoted dotted attribute name has not been checked on a live stack.
  - `scripts/judged-stack.ps1 -StoreDelay "update=250ms"` runs a `devtools` build whose store operation waits inside the
    measured operation. Rules and how to run it: `benchmarks.md`, "Judging a run".
  - Known gaps: the links were not opened in a real Grafana. Only the gateway role reads the delay, not the engine. A record
    does not say that its server was slowed.

- **Smoke send intervals** are 100 ms for `fanout-followers-2` and `many-conversations-2`. The generator sends one command at
  a time, so the interval must be longer than one send; at 2 and 3 ms every local run was not usable. The benchmark names
  of both cases changed with the parameter, so older results do not compare.
- **Usability limit** is 5 ms of schedule lag for all environments, transports and suites (before: 1 ms, close to normal
  timer jitter). Indicative figures (one Windows development machine, single runs, 100 ms send interval, raw records not
  kept in the repository): quiet machine, 3 of 80 paced runs above 1 ms (max 1.37 ms, median 0.67 ms); with other builds
  and tests running, 9 of 40 fanout runs above 1 ms, 7 of them above 5 ms. Records judged under the 1 ms limit keep their
  recorded verdict (not judged again; rerun them). 5 ms is half of the default `-interval` of 10 ms and a full interval in
  the documented 5 ms runs, so at such rates "usable" is a weak claim.

- **Content of both.** The committed queries with their tolerances. A step after the run that asks the data sources through Grafana's
  proxy for the run's window (the telemetry test already reads Prometheus this way), compares with the baseline of the same
  environment, and writes the findings into the record and `report.md`. For a remote environment the read-only token of its
  Grafana comes from the runner's secrets (7.7).
- **First failing tests** (ST15a), against recorded answers: `TestARegressionBeyondToleranceIsFAILWithTheQueryAndBothValues`.
  `TestAQueryWithoutDataIsINCOMPLETE`. `TestRunsOfDifferentEnvironmentsAreNotCompared`.
- **Accepted when** (ST15b). A build with one store operation slowed on purpose gives `FAIL`, names that query and links a trace; the
  unchanged build run six times gives `PASS` six times, which shows the tolerances are not too tight.
- **Not in it.** Any model; live alerting; a trend page.

### ST16. The AI investigation (M)

- **Content.** The investigation step of 8.8: its inputs, its budget of time and queries, a pinned `mcp-grafana` with a read-only
  service account, the form of a finding with evidence required, and a dry run that prints what would be sent, for the
  data-protection review. It runs only after a `FAIL`.
- **First failing tests.** `TestAFindingWithoutEvidenceIsDropped`. `TestAPassingRunStartsNoInvestigation`.
  `TestNothingIsSentWhereTheEnvironmentForbidsIt`.
- **Accepted when.** For the regression seeded in ST15 the report names the slowed operation as the suspected cause, with a
  trace link, in three runs of three; for a clean run nothing is sent. Seeded regressions with a known cause stay as the
  controls of this step, as the wrong-on-purpose agents are for the eval specs.

### Recommended order, and why

1. **ST1** first: a day of work that closes a known hole and makes every later fuzz target count.
2. **ST3** next, before more fuzz: the risks it covers (another account's data, a lost update, an unbounded body) cost the most if
   they are real, and it needs neither the host nor the eval branch. It also produces the oracle that ST4 and ST6 end with.
3. **ST2** in parallel with ST3 if a second person or agent is free: fuzz shares nothing with the stress track but the make target.
4. **ST12** next after the three open pull requests, as the owner asked: without token counts and statement spans a load run can
   say that something got slower and not why. It needs nothing else and is useful without any load test. **ST14** follows it
   closely, small, so the new signals can be seen.
5. **ST4** before any capacity work: without the record, every later run is a log again.
6. **ST15** as soon as ST4, ST12 and ST14 exist: from then on every run ends with findings. **ST13** beside it, because the
   agent path is where the owner expects the gains.
7. **ST6a** next, because it runs everywhere and closes two gaps the agreed measurement design already names.
8. **ST5, ST6b, ST6c and ST8** when the Linux host exists. ST6b can be built and run short on a developer machine before that.
9. **ST10** as soon as the discovery statement is on `main`, and before the host runs if that comes first: the baseline run of
   ST6c then already goes through the target and the guard, and a remote gateway is only another target file.
10. **ST11** after ST3, ST4 and ST10: it is the first slice that touches a shared environment, so the oracle, the record and the
    guard must exist and have been used locally first. ST11b waits for the test identities (decision 8).
11. **ST16** after ST15 has run for a while and decision 10 is taken: the investigation is worth building once there are real
    regressions to try it on.
12. **ST7** and **ST9** follow the eval branch.

## 11. Risks and mitigations

| Risk | Mitigation |
|---|---|
| No Linux host: no time number is recorded in `benchmarks.md` | The parts that find data and concurrency defects (A, B, C1, E, short D) need no host. Judging does not depend on the machine or its operating system (8.5) |
| Actions stays blocked: nothing runs by itself | Make targets and a timer on the host; `make check` by discipline; the workflow file is ready |
| The eval branch (82 commits ahead) changes the `Makefile`, the CLI, the discovery document and the engine tests | ST1 to ST6 touch test files, new packages and the `Makefile` only; no CLI verb; Makefile edits are small and additive; the oracle extraction is agreed first (decision 5) |
| A stress test that fails now and then is ignored | 20 repeats before a test is trusted; counts and final state, not timings; quarantine with an issue; a mutation check for every test and every rule |
| The oracle reports false breaks after faults (a create that timed out may have committed) | Bounds instead of equality where the outcome is ambiguous, as `checkInvariants` already does; ambiguous outcomes are counted and shown |
| A fuzz target with a database is slow or unstable | The database-free target first; database targets roll back per input; long runs only on the host |
| The soak measures its own generator | Separate processes on the host; the record says whether the generator shared the process |
| The tests find real defects (body limit, missing read timeout, a race) in the middle of a slice | The test is the failing test of a fix that gets its own change; larger fixes become issues and the test is marked as a known failure with the issue number, never deleted |
| A run directory holds a token or a profile | The rules of 7.3 and the writer's test |
| Committed fuzz inputs and baselines grow the repository | Caps: 50 small files per target, one baseline per suite and environment |
| Vegeta and `ghz` are not installed, or their licence is not what is assumed | Pin the versions in the host recipe; record the licences when first used; C1 does not need them |
| The race detector is unavailable on the Windows machine | Run B in a Linux container or on the host; say so in the pull request instead of claiming a race-clean run |
| Substrate and cluster behaviour is assumed | Not part of this plan's claims; cluster faults stay with `make test-k8s-chaos` and are unverified for Substrate |
| **Remote runs.** Noisy neighbours: other traffic bends our numbers, and our load slows other people | Caps per class; capacity runs only in a reserved window; the automatic stop on error share and p99; a shared run is marked and never becomes a baseline |
| A misconfigured target states the wrong environment (production that says `dev`) | Two keys (the file's expectation and the statement); a remote Control API is production until it can state its class; the operator's file can pin an address to the production class whatever it states |
| Shared tenants: a test touches a real account | Only accounts the run created or fixed test accounts; the isolation test uses two test accounts; the oracle in API mode sees nothing else |
| Rate limits: the Conversation API limits each principal, so one test principal measures the limiter; the Control API has no rate limit that was found, so nothing but the runner protects it | Several test principals for a load mix, and `flood-vs-quiet` to test the limiter on purpose; the cap is enforced in the generator and cannot be raised by a flag |
| Cost and billing: model calls, test usage counted as customer usage, alerts that page someone | The mock agent only; test accounts excluded from billing by whatever marks them (no traffic class exists; to be decided with decision 8); runs announced or scheduled in a known window |
| Data protection | Synthetic content only; no scenario built from a real conversation; a record holds ids, counts and numbers, no message text; records of production hold host names and are not published |
| Leftovers in a shared environment; conversations that cannot be deleted | Cleanup as a judged step, quarantine and sweep (7.6); test accounts' conversations left to retention, which is to be checked in ST11 |
| Test tokens on a runner are a way in | Tokens of test users only, the least role each test needs, rotated; variables and files, never a flag, a record or the target file |
| The target's build is unknown remotely, so a number cannot be tied to a commit | The record says "unknown"; ST11a can add the build to the statement |
| **The loop.** New signals cost: a span per statement and runtime metrics add volume, and a careless attribute adds series without bound | The rules of `observability.md` (no content, bounded attributes); sampling by the standard `OTEL_*` settings; the count gates of the delivery path must not move in the change that adds a signal |
| An AI finding sounds sure and is wrong, or developers stop reading the reports | The verdict never comes from the model; a finding needs evidence links and a check that would have caught it; seeded regressions measure the step before it is trusted; a run that passed produces no text |
| Telemetry sent to a model provider holds more than expected | Decision 10 per environment; the dry run of ST16 shows what would be sent; a read-only token; synthetic data on the stacks where it is allowed |
| The Grafana tools are AGPLv3 and the `gen_ai` names are not stable | Separate programs, never linked, checked against the licence rules before use (8.9); names behind constants |

## 12. Decisions needed from the owner

**Status 2026-11-25.** The owner took decisions 1, 2, 4, 5, 6, 7, 8 and 9 as recommended below. Decision 3 (the Linux host) is open; the slices that wait for it (ST5, ST6c, ST8) stay blocked. Work starts with ST1.

1. **The result store.** Files now; later stress runs go into the result store of the test and eval platform (its S5) as jobs of
   their own kind; no own tables and no own pages. Recommended: yes.
2. **The front door.** `make`, `go test` and `robotelos-load` until the eval branch is on `main`; then `robotelos test stress` and
   `robotelos test oracle` under the tag `devtools`, with no new binary. Recommended: yes.
3. **The Linux host.** Which machine, from when, and whether it runs a timer or a self-hosted runner. ST5, ST6c and ST8 wait for it,
   as M5 already does.
4. **Two generators for the control plane.** Keep the Go generator for correctness under load (it knows what was acknowledged) and
   use Vegeta and `ghz` as installed programs for the capacity numbers, as `measurement-design.md` designed. Recommended: yes. The
   alternative is one Go generator on `loadtest.Pace` for both, with no external tool and less comparability with other projects.
5. **The engine oracle.** Extract `engine_oracle_test.go` into a library once, on `main`, in a small change of its own, so that the
   stress suite and `robotelos test oracle` use one copy; or wait for the eval slice S6. Recommended: extract once, now.
6. **Objectives.** Record the baseline first and set each objective from it (for example p99 at the target rate plus a margin), or
   set product objectives up front. Recommended: baseline first; until then only the oracle, crashers and the existing generous
   ceilings fail a run. With this goes the body limit of the Control API: 4 MiB, the default receive limit of gRPC, unless a
   resource needs more.
7. **Production.** Is anything allowed against production at all, and with what cap? Recommended: the read-only smoke and the
   oracle in API mode, in fixed test accounts; the canary load only after it has run on stg for some weeks, with a cap written in
   the policy file (the example in 7.6: one call per second, five connections, five minutes). Never faults, capacity or account
   creation.
8. **Test identities and runner secrets.** Who the test users are in each environment (one user per role, created in that
   environment's identity provider, with a platform administrator for the cleanup), where their tokens live on a runner (a
   variables file on the host, the CI secret store, Kubernetes secrets), where remote run directories are collected, and how test
   accounts are kept out of billing. Machine tokens have no design yet. Recommended: test users per environment, a variables file
   readable by the runner's service user, and the host's disk until the upload exists.
9. **The environment statement.** Bring the gateway's statement (eval slice B5a) to `main` ahead of the rest of that branch, and
   give the control plane the same, so a separate test installation can say it is one. Until then every remote Control API is the
   production class. With this goes a fact only the owner has: whether dev and stg have their own control plane or share one with
   production. Recommended: yes to both additions.

Open since 2026-11-26, with the loop of 8.6 to 8.9:

10. **Telemetry to a model provider.** May the investigation step (8.8, step 3) send metrics, span attributes, ids and log lines
    of a run to a model provider, and for which environments? Recommended: yes for stacks a run started and for dev, where the
    data is synthetic; no for stg and prod until the log lines have been checked for content and the owner says so. The loop
    works without it up to the findings of ST15.
11. **Real-model runs.** Which model and what budget for the small periodic run of layer c (8.6), and how often. Recommended: the
    local model the eval kit already uses (Ollama) nightly at no cost, and a provider model weekly with a fixed number of turns
    and a cost ceiling written next to the objectives; never under load.

## 13. Facts checked and assumptions

**Checked by reading the tree at `e84bd5ac`** (no command of the project was run, no test, no make target):

- The fuzz counts and lists of 3.1; that no `testdata/fuzz` directory exists; the two `FUZZTIME` lines.
- The packages of `test-race-control` and the concurrency tests named in 3.2; the three registries.
- The five load and soak tests, their operations, limits and end checks; the REST mutation test; the paging test.
- `protocol/loadtest` and `robotelos-load`: scenarios, flags, result fields, suites; that no scenario replays a command id.
- The two oracles and where they live; `make test-faults`; `flake.yml`; the jobs of `ci.yml`.
- 19 services and 126 RPCs with 126 HTTP bindings and no streaming RPC in the Control API; `expected_version` in 24 requests;
  `expected_generation` in five; no idempotency key in the Control API protos.
- No `http.MaxBytesReader` on the Control API's REST path; one in `secretintake`; read limits on the WebSocket, SSE and gRPC bindings
  of the protocol.
- No cancel or interrupt command in `protocol/wire.go`; `engine/abandon.go` exists.
- The allowed licences in `scripts/dependency-licenses.ps1` (Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC, MIT, 0BSD, Unlicense,
  Zlib).
- The eval proposal and the commit subjects of its slices on `feat/goal-agent-unified`; that `e2ecli`, `controlagents` and the
  discovery fields are absent from `main`.

**Not found.** A "ticket" in the data plane's authentication; a package `internal/telemetry`; a Grafana dashboard file; a
diagnostics listener in the control plane; `goleak` in the control plane or gateway tests; any stored test run, result table or
result page; `docs/development/concurrent-worktrees.md`, which `docs/README.md` links.

**Assumptions and unverified statements.**

- That GitHub Actions is blocked by billing, and whether a self-hosted runner would work meanwhile: reported, not checked.
- Everything marked "red first" or "expected finding": derived from reading. The body-limit finding in particular rests on a
  `grep` and on how grpc-gateway decodes JSON as I remember it.
- That `make fuzz` runs 10 seconds per target: from the semantics of `?=`, not from a run.
- The licences of `ghz`, k6 and `pgregory.net/rapid`: from memory. Vegeta's is taken from `measurement-design.md`.
- That the race detector is unavailable on the Windows development machine without cgo: from the repository's own notes; the
  machine was not examined.
- That `FuzzGatewayREST` can run without a database by registering stub services behind the real interceptors: a design to be
  confirmed in ST2. If the gateway cannot be built that way, the target takes the tag `integration`.
- That every versioned table lets `CP-V2` compare neighbouring versions (a fingerprint or the content itself): to be checked per
  table in ST3.
- The status of the eval slices is taken from the proposal's own text and from commit subjects; that code was not run or reviewed.
- Anything about Agent Substrate, Kubernetes pools or a live cluster is unverified, as `AGENTS.md` requires, and no slice of this
  plan depends on it.
- For sections 7.4 to 7.9, read and not run: on the eval branch at `a69cbf64` the files `protocol/discovery.go`,
  `runtime/internal/evalkit/e2ecli/verify.go`, `codes.go` and the flags of `e2ecli.go`, `runtime/cmd/robotelos/testcmds.go`, the two gateway
  settings and the two lines of `devstack.go`; on `main` `runtime/internal/cliconfig/config.go`, the inspection's count names,
  the RPC lists of Accounts, PlatformAdmin, Models and McpServers, and `deploy/helm/README.md`. The budgets file and the report key
  were seen by name and line only.
- Not found for those sections: a statement of environment or of build by the control plane; a rate limit in the Control API
  server; an export of Go runtime metrics; a marker for test traffic; a design for machine tokens; any chart, job or policy for
  runners.
- Assumed for those sections: how the owner's dev, stg and prod are laid out and whether they share a control plane; that a
  production gateway offers a mock or scripted agent; that a platform administrator's test user may exist in each environment;
  that `traceparent` sent by the runner reaches the environment's trace backend; what retention deletes for a test account; that
  a second local gateway stating `stg` is enough to accept ST10. Runner placement in clusters and cluster faults are unverified.
- For sections 8.6 to 8.9, checked by reading on 2026-11-26: `runtime/dataplane/models/telemetry.go` (the two metrics, the two
  `gen_ai` attributes, no content), that no `gen_ai.usage` and no token field is read anywhere in `runtime/dataplane/models`, that
  no pgx tracer is set, the line on runtime metrics in `observability.md`, the `latest` tag in two places, `modelstest` (answers
  at once, no token fields, takes a `*testing.T`), the call counts asserted in `goal_path_integration_test.go`, and with `gh`
  that pull requests 72, 73 and 74 are open.
- Not verified for those sections: every Grafana, `mcp-grafana`, OpenTelemetry and licence fact of 8.9 (handed over, pages not
  opened by me); the token field names of the providers' answers; whether the model client streams; that Grafana's proxy gives
  Tempo and TraceQL the way the telemetry test uses it for Prometheus; whether log lines hold content; how well an AI agent finds
  a cause, which ST16 measures with seeded regressions before anyone relies on it.
- `fault-injection-strategy.md` says "nothing is built" in its header and lists built phases below; this plan follows the phase
  notes. `test-pyramid.md` says the coverage gate counts unit tests only; `AGENTS.md` says it counts integration tests too. Neither
  was corrected here.


<!-- file: docs/architecture/voice-quality-test-plan.md -->

# Plan: continuous quality tests of the whole system over WebRTC

> Status: PLAN | 2026-11-30 | Executed in part: Q0 to Q3 are built, by its own status paragraphs; verified by existence (2026-11-25): `evals.Agree`, `evals.Gates`, the citations in `.github/workflows/ci.yml` and the Makefile. Q6 is not passed (2026-11-30, see its status line). The other slices were not checked.

Status: plan for agreement, 2026-11-19. Nothing in sections 3 to 9 is built except where it says "exists". It builds on `voice-livekit-integration.md` (sections 5.3, 5.6, 5.7), `test-pyramid.md`, `protocol-slice-multimodal.md` and `voice-e2e-plan.md`.

## 1. Goal

While the system is developed, a developer or the pipeline can answer with one command, within minutes, whether a change made the system better or worse, for every way a customer reaches it:

- **voice** (speech in, speech out),
- **data**: what the agent expects of the data channel and the protocol (captions, state, surfaces, answers),
- **visual widgets** (A2UI) that the customer operates by **voice or by tap**, or by both at once,
- **durable work** that outlives the call.

Step 2 (later, section 10): the same machinery as a test automation product for the tenants of Robotelos.

## 2. Principles

1. **The journal is the oracle.** What happened is judged from the conversation's committed events and the inspection of the engine, not from the agent's words. Audio is measured (latency, recognition), never trusted as proof of an outcome. A grounded outcome is the state of the backend (τ-bench, τ-Voice).
2. **One spec, many channels.** A scenario is data. The same spec runs as text, as voice, with taps, with noise. The differences between the runs are the result.
3. **Deterministic first, models second.** Level A runs with a verbatim fake recognizer and scripted models, so a red result is a bug. Level B runs real speech and a real model and reports rates against a baseline.
4. **Negative controls.** The suite must fail on a known-bad system. Every check ships with a deliberately broken agent or lane that it has to catch (section 8). A green suite that cannot go red proves nothing.
5. **Test first, also for the test tools.** Each slice below states the tests that come first; the tools get mutation checks like any code.
6. **Cost and time are budgets.** The inner loop is minutes and free of cloud costs; costly runs are scheduled.

## 3. The ladder

| Tier | What runs | Speed | Cloud | When | Exists |
|---|---|---|---|---|---|
| **T0** unit | pure logic: word error rate, entity matching, binder, validators, surface builders, grants | seconds | no | every save | partly |
| **T1** component | voice session, worker, caller, gateway with fakes | seconds | no | every save | yes |
| **T2** lane conformance | the protocol conformance suite over the LiveKit data lane, with fault injection (drop, reorder, duplicate, reconnect) | under a minute | no (local server in a container) | every change to the lane | no (T2 needs slice Q4) |
| **T3** local chain | LiveKit server, mock or real Robotelos target, fake speech, gateway, caller, `robotelos-e2e` over text and voice | 1 to 3 min | no | every pull request, and `make voice-check` | **yes** (`voice/scripts/chain-e2e.ps1`: text and voice pass, voice against the text baseline shows no regression) |
| **T4** browser WebRTC | a real Chromium with fake media devices and the console's voice pane and A2UI renderer, driven by Playwright | 3 to 10 min | no | nightly and before a release | partly (Playwright exists for the console; no WebRTC) |
| **T5** live | real speech services and a real model, k runs per spec, perturbations, baselines, judges | 10 to 60 min | yes | nightly and weekly | no |
| **T6** outer loop | LiveKit Agent Simulations, vendor suites, replay of real calls, production monitoring | continuous | yes | after launch | no |

T3 is the workhorse of the development loop; T5 is where quality is optimized.

## 4. Simulating the customer

The simulated customer is an actor with three ways to act and one way to look:

| Act | How it is done | Which path it exercises |
|---|---|---|
| **say** | words are synthesized (or verbatim in tier T3) and played into the room as a microphone | audio, recognition, turn taking, the voice binder |
| **tap** | `SelectOption` / `AnswerObligation` with `source: ui` over the customer's own protocol connection, exactly as the console's `Hub.SurfaceAction` does after an A2UI action | the answer command, the version check, `STALE` |
| **type** | `submit_message` as text | the text path |
| **look** | the actor reads the current surface and open obligations of the conversation (A2UI messages and their plain-text fallback) before it decides | what the customer is shown |

**Hybrid and race.** A step may act in two ways at once, with an offset, to test "the first valid answer wins":

```json
{
  "id": "choose-table-time",
  "channel": "voice",
  "start": {"say": "Ich möchte einen Tisch für zwei Personen"},
  "branches": [
    {"id": "pick", "when": {"agent_raised": "choice"},
     "then": {"race": [
        {"say": "die zweite", "after_ms": 0},
        {"tap": {"option": "19:30"}, "after_ms": 400}]}}
  ],
  "success_criteria": [
    {"kind": "surface_shown", "component": "ChoicePicker", "options_at_least": 2},
    {"kind": "obligation_answered", "option": "19:30", "source": "voice"},
    {"kind": "answers_recorded", "n": 1},
    {"kind": "state_equals", "key": "reservation.time", "value": "19:30"}
  ]
}
```

The new utterance kinds are `tap`, `type`, `race`, `hangup`, `rejoin`, `barge_in` (speak at t ms into the agent's audio), `pause` and perturbation modifiers. Today a spec only has `say`. The criteria `surface_shown`, `obligation_answered` and `answers_recorded` are new; `state_equals` exists. The criterion on `source: voice` needs the protocol to record whether a message was spoken, which it does not yet (`protocol-slice-multimodal.md`, "Not built"). As of 2026-11-30 the runner has no `barge_in` kind; `voice/caller` can talk over the agent (`talk_over_ms`, [design-voice-barge-in.md](design-voice-barge-in.md), section 6), but no spec uses it.

**What is asserted about the widget.** Structure, not pixels: the A2UI messages are valid against the catalog, the components and option ids match the obligation, a button carries only the obligation id and option id (never a digest), the plain-text fallback numbers the options, and after the answer the surface is revised (selection shown, buttons off). Pixels and accessibility are tier T4.

**Real click in a browser (T4).** A Playwright test opens the console, joins the room with the fake microphone, waits until the widget is rendered, clicks a real button, and then reads the result from the journal through the same oracle. This is the only tier that proves that the renderer, the action bridge and the lane work together.

**Model-played customers (T5).** A persona with a goal speaks and decides to tap or speak, from the same "look" input. Their conversations are checked for simulator errors and regenerated when the simulator, not the agent, went wrong (EVA-Bench).

### 4.1 Personas, customers and mock accounts

**Personas** are taken over from the earlier version (`job-metadata.ts`: a persona snapshot with name, description, tone, knowledge level, emotional state, behaviour modifiers, TTS voice and spoken language; a mock user; a goal per conversation). In the spec: `persona` is the reusable character (its name is a label such as "Frustrated customer", not a person), `customer` is who it is cast as in this scenario (a mock user with name, user id and description), and `goal` stays the one thing that changes per conversation. The persona's `tts_voice` and `spoken_language` steer the simulated caller; a scripted user ignores the character traits, a model-played one uses them.

**Mock accounts and seed data.** A scenario in which the planner has to store or retrieve something needs an account that has something in it. The design (extends `test-pyramid.md` 3.4):
- every run uses a **synthetic account** created for it (row level security keeps it apart from real accounts), with the mock user as its principal;
- a spec can declare `fixtures`: records the account holds before the scenario starts (for example an existing booking to move, a reminder to list, a contact to look up);
- fixtures are written through a **diagnostic seeding capability** of the target, granted only to a principal with a diagnostic scope on an environment that enables it (like the inspection capability); never by writing to the database;
- the grounded outcome (`state_equals` and, later, records criteria) is read through the inspection, and the account and its data are removed by the run's cleanup or the retention job;
- persona, customer and fixtures together are the "test data set" that tenants will manage in step 2.

## 5. The data channel contract

What the agent and clients may expect, as a table that is also the test list. Where an item is only designed, the test is written first and stays red until the slice lands.

| Item | Direction | Content and rules | Test (T2/T3) |
|---|---|---|---|
| Captions | agent to room | Today topic `robotelos.caption`, JSON `{role, text, final}`; target `lk.transcription` with `lk.segment_id`, `lk.transcribed_track_id`, `lk.transcription_final` | schema; interim then final share a segment id; the final text equals the journal's message text |
| Agent state | attribute | `lk.agent.state`: listening, thinking, speaking, with `robotelos_role`; no account, no token | values follow a scripted turn; attributes of all participants are scanned for secrets |
| Progress | agent to room | ephemeral frame as lossy or reliable packet, text up to the packet limit | arrives only while a listener is present; never replayed after a reconnect |
| Surfaces | per D4 over the customer's own protocol connection; over the lane only for clients without one (slice L5) | `robotelos.surface`, A2UI messages and fallback | the same events reach a client on the protocol connection and on the lane; a view reduced from either is equal |
| Answers | customer to agent side | `answer_obligation` with `expected_version`; at most one wins | tap, voice and race scenarios; a second answer is `STALE`; a non-responder is refused |
| Text input | customer to agent | `lk.chat` or `submit_message` | arrives once; interrupts speech |
| Size | all | at most 15 KiB per reliable packet; larger content is paged or chunked | a surface of 40 KiB arrives complete and in order |
| Order and gaps | all | ordered per sender; a gap is detected by the contiguous sequence and repaired by `read_after` | drop and reorder faults; the view converges |
| Reconnect | all | a customer who reconnects resumes from the checkpoint; ephemeral frames are not replayed | kill the connection mid-turn; no duplicate message, no lost answer |
| Authority | all | the sender identity is set by the server and is evidence; data from a customer is never an agent's frame; attributes set by a client are not trusted | a customer publishes a forged `robotelos.surface` or caption on the agent's topic: it is ignored or rejected |

**Lane conformance (the idea that makes this cheap).** `protocol/conformance` already runs one set of scenarios on every transport and, with a fault store, on faults. The LiveKit data lane becomes a fifth transport of that suite. Every behaviour that is promised for WebSocket, gRPC and SSE is then promised and tested for WebRTC with no new scenario code.

## 6. The quality measures

Gates are first relative (no worse than the baseline of `main`, within a tolerance); absolute ceilings come from the research (`voice-livekit-integration.md` 5.7) and are replaced by our own measured values after the first baselines.

| Measure | Tier | Gate at the start |
|---|---|---|
| Spec pass rate, pass^k and pass@k with confidence interval | T3 (k=1), T5 (k≥5) | T3 all pass; T5 no worse than baseline |
| Grounded outcome (state of the backend) | T3, T5 | exact |
| Entity accuracy (names, numbers, dates arrive right) | T3 verbatim, T5 | T3 100%; T5 by baseline |
| Word error rate and its split by language | T5 | alert above 10% (research guide: under 5% is enterprise grade) |
| Failure attribution: asr-induced against agent behaviour | T5 (text vs voice) | reported, no gate |
| Latency by stage, P50, P95, P99: end of speech, final transcript, message committed, answer committed, first audio | T3 (trend), T5 | first audio P95 not above baseline by more than 20%; research ceiling: turn latency P95 above 1,500 ms is critical |
| Barge-in: time until the agent's audio stops, share of recovered interruptions, the journal holds what was played | T3, T5 | stop within 500 ms (first guess, measure it); recovery above 90% |
| Spoken equals shown (text recognized from the agent's audio against the journal's text) | T5 | word error rate of the agent's speech under 5% |
| Surface contract (valid A2UI, fallback, revision, no digest in buttons) | T2, T3 | exact |
| Lane faults: no loss, no duplicate, convergence | T2 | exact |
| Perturbation robustness: drop in pass rate per perturbation | T5 weekly | reported, alert on the worst drop growing |
| Call versus work: the result of work started before a hang-up is in the journal | T3, T5 | exact |
| Cost per run (tokens, speech seconds) | T5 | budget per run, run is aborted above it |

Barge-in row, as of 2026-11-30: the stop time and resume after noise (a synthetic tone, 20 of 20) were measured, locally with fake speech services ([design-voice-barge-in.md](design-voice-barge-in.md), "Measured"). It is not gated by the runner; the share of recovered interruptions is not established for real noise, and the journal does not hold what was played.

## 7. The development loop

- **Inner loop, minutes:** `make voice-check` starts the local stack once (LiveKit server, mock or real target, fake speech, gateway, caller), keeps it running, and runs T0 to T3 for the packages that changed, with the specs tagged `smoke`. A watch mode reruns on a file change. The same stack is reused by tests so a run does not start containers each time.
- **Pull request:** T0 to T3 in CI (the voice container job). A failing spec prints its transcript, the journal events and the stage timings; a latency report compares with `main`.
- **Nightly:** T4 and a small T5 (k=5, live models) against `main`; reports are stored as JSON next to the baselines and drawn as a trend per spec and per measure.
- **Weekly:** the perturbation suite, load steps, the judge calibration check.
- **After a release:** T6 replay of sampled real conversations as new specs, with personal data removed.
- **A baseline** is a report in the existing `e2e-report` format, with the channel, the profile, the evidence level and the versions of the system, the models and the voices. Moving a baseline is a reviewed change.
- **Flaky tests:** a spec that fails once and passes on rerun is reported as flaky and counted; a flake budget per suite is a gate. A flake is a bug in the test or the system, never silently retried.

## 8. Negative controls: known-bad systems the suite must catch

| Broken thing | Check that must go red |
|---|---|
| agent answers after 6 s | latency gate |
| agent keeps speaking after barge-in | barge-in stop time |
| agent speaks text that differs from the journal | spoken equals shown |
| surface without fallback, or with a digest in a button | surface contract |
| agent ignores a tap, or applies a second answer | answer scenarios |
| lane drops a packet, reorders two, duplicates a command | lane conformance |
| customer forges an agent frame | authority test |
| agent claims "booked" but no effect exists | grounded outcome |
| hang-up cancels the work | call versus work |
| recognizer mishears a name | entity criterion, attribution |

The broken agents and lanes are small test doubles next to the mock agent; each negative control is part of the suite and runs in T1 to T3.

## 9. Slices, each test first

| Slice | Content | Tests written first | Done when |
|---|---|---|---|
| **Q0** | Keep the local chain as the baseline: `chain-e2e.ps1` for Linux and macOS shells too (`make voice-check`), the stack kept running, a CI job | a test of the script's helper functions; the chain run itself | one command runs T3 and exits 1 on a regression |
| **Q1** | Spec kinds `tap`, `type`, `race`, `hangup`, `rejoin`, `pause`, per-utterance language; the user side gets `Tap`; criteria `surface_shown`, `obligation_answered`, `answers_recorded` | spec decoding and validation, a scripted user, the runner over a fake channel, a mock agent that raises a choice (exists) | a choice scenario passes by tap, by type, and fails on the negative controls |
| **Q1b** | Fixtures and mock accounts: spec `fixtures`, a `Seeder` seam in the runner, a seeding capability on the target (diagnostic scope), cleanup | spec validation of fixtures; a runner with a fake seeder; a target double that refuses an undiagnosed principal | a scenario that needs an existing booking passes against a seeded account, and a second run starts clean |
| **Q2** | The caller looks: it reads surfaces and open obligations from its own protocol connection and decides (scripted rules first) | the actor with a fake conversation; race with offsets | a race of voice and tap yields one canonical answer and one `STALE` |
| **Q3** (built) | Entities and attribution: spec `entities`, criterion `entities_heard`, failure attribution in the text against voice report | table tests on matching (numbers, dates, spellings), report tests | a run with one misheard name is labelled asr-induced |
| **Q4** | The LiveKit data lane as a transport of the conformance suite; fault injection on the lane | the conformance run against a fake lane, then the real one; drop, reorder, duplicate | the existing scenarios pass on the lane; faults converge |
| **Q5** | Stage timings: gateway spans, `traceparent` from the runner, per-stage percentiles in the report, regression gate with tolerance | span tests, report layout test, a delayed-stage double | a slowed stage is named in the failing report |
| **Q6** | Barge-in and interruption: caller `barge_in`, played-position marker in the journal, stop-time metric | needs W2 and V3 (V3a is built; the marker is V3b, designed in [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md), not built); double that keeps talking | the stop time is measured and gated |
| **Q7** | T4: Playwright with Chromium fake media against the console, A2UI click, journal oracle | page-object tests against the dev server | a button click and a spoken choice both end in the journal; a visual regression of the widget is caught |
| **Q8** | T5: live profile, k runs, pass@k and pass^k with intervals, perturbations (noise, microphone, packet loss, voice, speed), scheduled runs, trend store | statistics unit tests; perturbation doubles | the nightly report shows the drop per perturbation |
| **Q9** | Judges and calibration: human-labelled set, agreement (kappa), judges advisory until calibrated | agreement computation tests; a judge double with known verdicts | the judge's agreement is reported and gates nothing until it passes a threshold |
| **Q10** | Real conversations to specs: journal to spec with personal data removed | redaction tests; a known journal gives a known spec | a failing real call becomes a regression spec |

**Status of Q0 to Q2 (2026-11-19): built, test first.**

- **Q0:** `voice/scripts/chain-e2e.sh` (and the PowerShell twin) with `up`, `run`, `down` and `all`; Makefile targets `voice-check`, `voice-up`, `voice-run`, `voice-down`. One run of `make voice-check` is the native tests, the runner's tests and the whole chain. Not yet: a CI job that runs it.
- **Q1:** the spec has the utterance kinds `say`, `type`, `tap` (by option id or label, or by position), `hangup`, `rejoin`, `pause_ms` and `race` with `after_ms`, a `language` per utterance, and branches that wait for `agent_raised: choice|approval`. New criteria: `surface_shown` (component and number of options, judged on what was shown before the answer), `obligation_answered` (option and the source `ui`, `voice`, `text` or `command`) and `answers_recorded`. The persona carries what the earlier version has (description, tone, knowledge level, emotional state, behaviour modifiers, voice, spoken language) and the scenario a `customer` (mock user). The conversation projection now says how an obligation was answered (`Source`) and can be read in full (`Projection`). A step that cannot be done (no choice shown, no such option) is a finding about the system, not a technical error; a hang-up on the text channel is an unrunnable run that says it needs a call. Words are changed by modifiers, never a tap or a hang-up.
- **Q2 (scripted):** the simulated customer looks before it taps: it waits for a choice to be shown, resolves the option against it, and remembers the surface it saw. A race lets the server pick the first valid answer; the loser (stale) is no error. Voice and persona: the caller takes the persona's voice and language per call.
- **Run on the chain (mock agent, fake speech):** `choose-by-tap`, `choose-race`, `echo-book-table` pass over text and over voice with a word error rate of 0, `hangup-rejoin` passes over voice, and the voice run against the text report as the baseline shows no regression. Mutations of the tap tolerance, the label matching and the answered-choice rule are caught.
- **Q3 (built):** an utterance can name its `entities` (names, numbers, times, dates); `entities_heard` fails on the first one the system did not hear, matching them as words (case and punctuation ignored, numbers as digits or words in English and German, a time as `19:30`, `19 30` or `1930`; `2` is not found in `20`). A failed voice run is attributed: **recognizer** when an entity was misheard, **agent** when everything that mattered arrived, **unattributed** when speech was heard wrongly and the spec names no entity. The report counts them (`failed_recognizer`, `failed_agent`, `failed_unattributed`), the CLI prints them, and a comparison against a text baseline names who is to blame for a regression. The chain has a scenario for it (`book-with-entities`); the negative control (a recognizer that mishears 19:30) is a test of the runner. Mutations of the compact matching, the number words and the attribution are caught.
- **CI:** the workflow has a job `voice chain` that runs the worker and room tests against a LiveKit server (testcontainers) and `voice/scripts/chain-e2e.sh all`. It has not run on GitHub yet.
- **Not yet:** Q1b (fixtures and mock accounts), the criterion on `source: voice` against a real agent (the mock agent does not bind speech; the goal agent's binder does, but no modality marker is recorded), a model-played customer, Q3 onwards. The runner tests take about 37 s because of the waiting windows of the mock agent; a faster clock would shorten them.

### Status of Q1b, Q5, Q8, Q9 and Q10 (2026-11-23), the parts that need no media host

Built test first in `runtime/internal/evalkit/evals` and `runtime/internal/evalkit/e2e`; what needs LiveKit, native media libraries (the `voice` module does not build on the Windows development machine: no `pkg-config`) or a browser is not built.

- **Q1b (runner side):** a spec can name `fixtures` (kind, key, data; keys are unique). `e2e.Options.Seeder` seeds them before the conversation and returns a cleanup that runs once after it, also after a failed run. A spec with fixtures and no seeder is UNRUNNABLE before any contact (since slice B2); a failing seed and a failed cleanup are technical errors, never a pass. **Not yet:** a seeding capability on the target (diagnostic scope) and the seeder that uses it.
- **Q5 (client side):** the runner measures the time from sending a message to the first answer of the agent for every answered turn (`RunResult.ReplyMS`); the report has P50, P95 and P99 (`Metrics.Reply*`); `Compare` gates on the P95 with `Tolerance.ReplyP95Pct` (`--tol-latency-pct`). **Stages inside the system (built 2026-11-23, test first):** `voice.Timeline` (stamps in `voice.Session`: last recognized words, turn sent, first agent message, speaking begun, first audio, spoken), served by the gateway at `GET /v1/sessions/{id}/timings`; the caller adds `recognition_ms`, `turn_wait_ms`, `agent_ms`, `tts_first_audio_ms` and `speak_ms` to the metrics it already reports (`first_audio_ms`); the runner reports P50/P95/P99 per stage (`Metrics.Stages`, `StageNames`) and `--tol-stage-pct` fails a comparison and names the slowed stage (a move under 100 ms is noise). The stages of two processes are comparable only on one machine (the Docker chain). Decided with the owner: gateway timings and the caller, not OpenTelemetry spans. **Not yet:** spans with a `traceparent` from the runner, a baseline kept for the stages.
- **Environment and budgets (built 2026-11-23, test first; decided with the owner):** the report names its environment (`--environment local|dev|stg|prod`, written as `Report.Environment`); `Compare` refuses two reports of different environments; the store key's profile is `<profile>-<environment>` so that series are kept apart. `--budgets <file>` reads quality thresholds per environment (`e2e.ParseBudgets`, strict): ceilings for the P95 of each stage, for the time to the first answer, a lowest pass rate, a highest word error rate, and the relative tolerances that stand in for flags not given; a run over a ceiling of its environment fails with the number and the ceiling (`BUDGET (env): ...`). `voice/scripts/budgets.json` is the starter: `local` is derived from the measured CPU run with room to spare, `stg` is the research guide's numbers and **not measured**; `CHAIN_ENV` picks the environment of `chain-e2e.sh`. **Not yet:** capture of the speech provider and models that really ran (the label is the person's word), a baseline kept per environment in the repository.
- **Q6:** not passed (2026-11-30; V3b designed 2026-12-06, not built). Built: barge-in without a marker (V3a, off by default) and a caller that talks over the agent and reports `quiet_after_onset_ms` ([design-voice-barge-in.md](design-voice-barge-in.md)). Missing: the played-position marker in the journal (V3b) and the runner's `barge_in` kind, so the stop time is not gated. Status when written (2026-11-23): not built; it needs the interruption marker of the voice session (W2/V3) and a host that builds the voice module.
  **Gate (proposed 2026-12-06, [ADR 0038](../adr/0038-voice-heard-state-and-turn-detection.md)):** Q6 is passed when, on three consecutive CI `voice chain` runs on `main`, all of this holds: (1) `interrupt.json` passes `agent_quiet_within_ms` (500 ms) with `BARGE_IN=on`; (2) the same spec passes the criterion `agent_heard_marker`; (3) with `BARGE_IN=off` each barge-in spec that interrupts the agent fails on its own criterion only, and the open-choice spec still passes (F2 in [design-one-e2e-runner.md](design-one-e2e-runner.md)); (4) the unheard-choice spec passes; (5) the stop time appears in the report and is gated by `voice/scripts/budgets.json`. All numbers come from fake speech services, so they prove timing and not speech quality. The current margin of the stop time is about 85 ms (500 ms limit, 392 to 419 ms measured locally); a tight margin can make the gate flaky on slower CI machines.
- **Q8 (text side):** `evals.PassAtK`, `evals.PassHatK`, `evals.Wilson` and `evals.Percentile`; perturbations `chars`, `drop`, `repeat`, `nopunct`, `lower` beside `typos`, `filler` and `shout`, all of which leave the words that carry a value alone (the entities of the utterance and any word with a digit) and read no word of any language; `e2e.Sweep` runs the specs as they are and again with each perturbation and reports the pass rate with its interval, the fall, and whether the fall is more than luck; `robotelos-e2e --sweep [--sweep-out file]`. **Not yet:** acoustic perturbations (noise, microphone, packet loss, voice, speed), scheduled runs, the trend store view.
- **Q9 (measures):** `evals.Agree` (agreement and Cohen's kappa of a judge with people over labelled runs, with the counts of false passes and false fails; kappa undefined when only one verdict exists) and `evals.Gates` (a judge gates only with enough labelled runs and a kappa at or above the threshold). **Not yet:** a model judge as a criterion, the human-labelled set, the report of the agreement.
- **Q10 (text side):** `evals.Redact` (email, long numbers, the names the owner gives; the values of the work stay) and `evals.SpecFromTranscript` (the first message of the person starts the spec, later ones follow the agent message they answered, the owner adds the criteria). **Not yet:** reading a journal from the store and the command that writes the file.
- **Real-model measurement of the interpreter and the plan that waits as a whole:** `scenarios/live_edge_test.go` holds 26 cases for a real model (Ollama); the ledger has the results.

### Paired acceptance with real models

The current launcher uses LiveKit Cloud Inference. The [local voice implementation tasks](work-and-evidence-implementation-tasks.md#local-speech-services-and-shared-acceptance) add local speech adapters and retain the same paired runner and scenario files.

`TestLiveGoalSpecsOverTextAndVoice` loads the Goal agent JSON corpus once and runs it over Conversation Sync and over a call using the same `e2e.Run` driver and `evals.Spec` criteria. Both runs use the same real data plane and PostgreSQL test schema, with a separate conversation per trial. The caller synthesizes the scripted user's words and the runner records the recognized transcript and received audio. The test fails if a voice trial has no spoken exchange or if an applicable criterion was skipped.

Build the production voice binaries on a host with the native media dependencies described in [the voice README](../../voice/README.md). Run the test on that host so the binaries and data plane share loopback. Export the LiveKit Cloud settings (`LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`) and use Docker or set `ROBOTELOS_TEST_DATABASE_URL` for disposable PostgreSQL. Set the two binary paths to absolute paths.

```sh
go -C voice build -tags voice_native -o /tmp/robotelos-voice-gateway ./cmd/voice-gateway
go -C voice build -tags voice_native -o /tmp/robotelos-voice-caller ./cmd/voice-caller
ROBOTELOS_E2E_LIVE_VOICE=1 \
  ROBOTELOS_E2E_VOICE_GATEWAY_BIN=/tmp/robotelos-voice-gateway \
  ROBOTELOS_E2E_VOICE_CALLER_BIN=/tmp/robotelos-voice-caller \
  ROBOTELOS_EVAL_OLLAMA_URL=http://127.0.0.1:11434 ROBOTELOS_EVAL_MODEL=qwen3:8b \
  go test -tags=integration ./runtime/dataplane -run '^TestLiveGoalSpecsOverTextAndVoice$' -count=1 -v
```

Azure can supply all three language model roles as in the text test. Set `ROBOTELOS_E2E_SPECS` to use a different directory for both runs, `ROBOTELOS_E2E_K` to repeat each scenario, or `ROBOTELOS_E2E_REPORT` to write separate reports with `.text.json` and `.voice.json` suffixes. Opting in with missing configuration fails the test. CI's local chain remains available for deterministic transport coverage.

Both channels verify effects using the authenticated conversation inspection endpoint. The reminder scenarios require one persisted reminder, one successful provider operation, and one achieved Goal. The fallback scenario checks which branch succeeded. The test ride and walk run local fixtures rather than external providers. For external changes, the engine integration scenarios inject trusted `FactChange` commands and controlled provider outcomes. The paired JSON suite sees actual protocol events and persisted state. It does not yet inject external fact changes or verify effects at a third-party sandbox.

Order: Q0, Q1, Q2 first (they give the click-or-speak scenarios in the inner loop), then Q3 and Q4, then Q5 and Q6 as the matching features land, then Q7 to Q10.

## 10. Step 2: test automation for the tenants of Robotelos

What the tenant gets: write scenarios, run them against their own agents on every change or on a schedule, see pass rates, latency and failures, over a call, a chat or both, and use them as a release gate.

What step 1 must already have, so that step 2 is a packaging task and not a rewrite:
- **A stable scenario format and report format** with versions; the spec is the product's file format.
- **API first:** the runner is a library behind a Control API resource (`TestSuite`, `TestScenario`, `TestRun` as desired-state resources like the rollouts of ADR 0018; background work on rows, ADR 0017), with the CLI (`robotelos test run`), the MCP tools and the web UI as shortcuts over the same operations.
- **Managed runners and callers** per account: synthetic participants marked as test traffic (the traffic class that keeps tests out of production billing and analytics), per-tenant credentials, no tenant sees another's rooms or recordings, row level security on every row.
- **Safety:** effects only through sandbox providers, an environment declared by the target, `prod-safe` tags for what may run in production, rate limits, and a cost budget per run and per account (speech and model minutes), enforced before a run starts.
- **Data:** retention and erasure of recordings and transcripts as for conversations (ADR 0004); simulated customers and their audio are not personal data, but samples taken from real conversations are.
- **Quality of the product itself:** the quality gates of this plan run on the tenant offering too, because the tenant's confidence rests on the test tool being right (negative controls and calibration stay in).
- **Surfaces for results:** a report API, trend per spec, comparisons between two agent versions (the rollouts of ADR 0018 can use a suite as the gate of a promotion).

Not decided: pricing, the persona library, whether tenants bring their own speech keys, and how much of Level B (live) is included.

## 11. Risks

- **Speech services cost money and vary.** The verbatim profile and cached audio keep T3 cheap; T5 has a budget and a seed for every random choice.
- **Browser media tests are fragile.** T4 uses fake devices and a fixed audio file, a retry budget that is counted, and its own trace and video artefacts.
- **A simulator that is wrong looks like a bad agent.** Simulator checks, regeneration of faulty simulations, and the attribution of failures guard against it.
- **LiveKit specifics are unverified on Cloud.** Agent kind, room closing and the worker were shown on a local server only (`voice-livekit-integration.md` 5.5). T5 against Cloud is where this is checked.
- **Thresholds from vendors are self-reported.** They start the gates; our own baselines replace them.

## 12. Decisions

Decided by the owner on 2026-11-19:
- **Modality marker: yes.** A tap is recorded as `source: ui`, a spoken answer bound by the agent as `source: voice`. The protocol gets a way to say that a message was spoken (slice M, below).
- **First live runs (T5) use LiveKit Inference (Cloud)**, with the owner's project credentials from the environment.
- **The smoke and full set are the scenarios of the Goal Manager, the Task Planner and the Behavior Tree**, not a hand-picked few: the catalog (S1 to S50, `goal-planner-behavior-plan.md` 7) and the scenarios already built in `runtime/internal/scenarios` and `runtime/internal/evalkit/e2e/testdata/specs` run over the e2e suite as they are built (slice Q12).

- **Three test profiles, local first.** `verbatim` (fake speech, scripted model; exists), `local` (Ollama `qwen3:8b` and local speech models, no cloud) and `cloud` (LiveKit Inference and a cloud model). The `local` profile is the default for live runs. When a local run is too slow, the language model of that run is the Azure model, because it is less expensive than running a larger local setup; the profile name records which model ran, so reports of different models are never compared as one.
- **Clients that use WebSocket, gRPC or SSE see the widgets over that connection. A client that is connected through WebRTC/LiveKit gets the widgets and sends its answers through the data channel.** This makes the lane a first-class transport now (slice L5 moved up). It is built (see "Status of the lane").
- **Reports:** deterministic baselines in the repository; live reports and trends in object storage; the Control API in step 2. On AWS the object store is S3, behind a Robotelos abstraction (slice Q13).

Status of the lane (2026-11-19, built test first):
- `protocol/transport/lane` binds the protocol to any packet channel: a packet carries a version, a sequence number and flags; a message above one packet is split; a **gap or a reordered packet breaks the connection** (a disconnect, so the client resumes from its checkpoint) and a duplicate is ignored; a message above the limit is refused or breaks the receiver; keepalive packets (only after the first traffic, so that nothing is sent into a room the peer has not joined yet) make a packet lost at the end of a burst visible; a close packet ends a peer cleanly on a lane that has no signal for it, and an idle timeout finds a peer that crashed. Fault injection (`lanetest`): drop, duplicate, reorder, a lane that does not tell the end.
- The whole protocol suite of `protocol/e2e` (approvals, choices and widgets, ephemeral frames, streams and resume, the conformance suite with store faults) runs over the lane as a fifth binding, with packets of 1,200 bytes so that larger events are split. Follow through a lane that loses packets again and again sees every frame once; a command whose only packet is lost is noticed by a keepalive and retried once.
- `voice/bridge` relays the protocol unchanged between the customer's lane and the server connection opened as that customer; it adds no authority and ends both sides when one ends.
- `voice/datalane` is the lane over the reliable data packets of a LiveKit room: addressed to one identity, accepts only the sender identity that LiveKit sets, ends when the peer leaves. Against a real LiveKit server (container): a customer whose only connection is the room initializes, creates a conversation, receives the choice and its A2UI surface, taps, sends a 30 KB message that goes there and back in pieces; a third participant's forged packets are ignored; when the customer leaves the bridge ends and the conversation is still there.
- **Gateway side (built, test first):** `voice-gateway` serves the lane of a customer whose only connection is the room. Only the identity of the token that the gateway minted for the person has a lane (`voice.LaneProvider`; `livekit.Transport.Lane`), no other participant of the room does. The connection to the Robotelos server (`Config.DialUpstream`, `robotelos.Options` token of the person) is opened when the customer first speaks on the lane, so a customer who says nothing costs none and one who drops and comes back gets a new one (`bridge.RunLazy`; the router hands out a fresh lane after the old one ended); a server that cannot be reached ends the customer's connection and not the call; ending the session ends the bridge. A lane that fails at once is retried only after 500 ms. Container test with the real gateway, the LiveKit transport and the real server: a customer with only the minted token initializes (reporting that it cannot render widgets, and is sent text), subscribes, and answers a choice; a stranger with a token of his own in the same room gets no lane and no server connection. The raw connection needs a named transport (`ROBOTELOS_TRANSPORT`) or a `ws://` address.
- Not yet: the browser side of the lane (a small TypeScript lane for `livekit-client`, same framing, same capability report), the simulated customer of the eval suite over the lane, a limit of lane connections per room, and the mapping of several customers of one person (each identity has its own token and bridge today only for the one the session was started for).

Status of client capabilities (2026-11-19, built test first): a client reports whether it can draw a widget, and the server sends it accordingly, on every transport including the lane.
- **Report:** `capabilities.ui.surfaces` in `initialize` (the proposal's shape): a list with `a2ui` version `1.0` means it renders widgets; an empty list means it cannot; a client that says nothing about the UI is sent everything as before (the older behaviour, kept so that existing clients do not change; the proposal's rule "omitted means unsupported" is available as `Config.StrictCapabilities`). Typed in `protocol.ClientCapabilities`; `robotelos.Options.Capabilities` / `robotelos.WithCapabilities` set it, and it is reported again after every reconnect.
- **Reaction of the runtime:** a surface event reaches a client that cannot render as the same fact (same id, cursor and revision) with the plain-text fallback and without the A2UI messages, which are the bulk of it, in the snapshot, in live frames and in `read_after`. The sequence of the conversation is the same for everybody. The server answers `initialize` with `agreed.surface_format` (`a2ui/1.0` or `none`) and reports `surfaces_as_text` in `downgrades` (no silent downgrade).
- **`update_capabilities`:** a client changes what it can render while connected (a widget view mounted or closed). Sending follows at once; a client that can render now is told to read again (`resnapshot_required`, reason `capabilities_changed`), because what it holds of the surfaces was sent without their widgets.
- **Over the room:** a WebRTC/LiveKit client says the same in the same message; the bridge is transparent. Against a real LiveKit server a voice-only app and a web page of one person in one room were sent the text and the widget respectively.
- **Voice gateway:** reports itself as kind `voice` that cannot render, so it is no longer sent widget data it never used.
- **Eval:** the customer of a spec can name its client (`customer.client.kind`, `renders_widgets`); the runner reports it like a real client; a customer that cannot render cannot tap (a finding); the criterion `no_widget_shown` judges that no widget was sent to it.
- **Not yet:** the output profile for the narrator (slice O) from what the connected clients can render (the presence table can carry the output kinds), the browser side of the lane that reports it, and deriving a surface only when some client can render it (today it is always derived and committed, which is cheap, and only the delivery is reduced).

Open:
1. (decided above) widgets over the lane for WebRTC clients; ws, gRPC and SSE clients keep their connection.
2. (decided above) where reports live.

New slices from these decisions:
- **M** (protocol): a modality hint on a command from a client of kind voice or gateway, recorded on the message; the binder records `source: voice`; criteria `obligation_answered` with `key: voice` become judgeable. Test first: protocol conformance on all transports, schema, a client that is not a voice client cannot claim it. **Built:** `MessageContent.Modality` (`voice`), stamped by the server from the kind the sending connection declared at initialize (a command has no field for it, so a message cannot claim it per message; the kind itself is declared by the client, so it labels the connection and is no proof of identity); the binder records `source: voice` for an answer bound from such a message and `text` otherwise. Tests: `TestAnAnswerBoundFromASpokenMessageIsRecordedAsVoice` on all five bindings with a non-voice control; mutation (stamp every message) caught; schema regenerated. The runner's `obligation_answered` with `source: voice` is now judgeable against the goal agent; the mock agent does not bind.
- **Q11** (local profile): speech and language models without any cloud: Ollama (`qwen3:8b`) for the interpreter, planner and narrator, a local recognizer and synthesizer behind the `voice.STT` and `voice.TTS` ports (adapters for OpenAI-compatible speech endpoints), so that a developer can run a live profile on a laptop. Quality is measured against the cloud profile with the same specs, not assumed.
- **Q13** (report store): a `reportstore` interface in Robotelos (put, get, list, latest by suite, profile and channel) with a file implementation for the repository and local runs, an S3 implementation for AWS, an in-memory one for tests, and later the Control API; `robotelos-e2e --out` and `--baseline` read and write through it; a pointer file in the repository names the accepted baseline of each live suite. Test first: one conformance suite that every implementation passes (put and get round trip, list order, a missing key, concurrent puts, content-hash integrity). **Built (first part):** `runtime/internal/evalkit/reportstore`: `Store` (`Put`, `Get`, `List` newest first, `Latest`) over a `Key` of suite, profile and channel; an id of the form `suite/profile/channel/<time>-<hash16>.json`, so the same bytes at the same moment are one report, different ones never overwrite each other, and `Get` refuses bytes that no longer match the hash (`ErrCorrupt`); keys and ids that could leave the store are refused (`ErrBadKey`). Stores: `Memory` and `File` (temporary file, then rename, owner-only). One conformance suite, `reportstoretest.Run`, plus `Corrupt` for stores that can be damaged from outside; both stores pass; mutations (no hash check, wrong order) caught. `robotelos-e2e --store <dir> --suite <name> [--baseline-latest]` keeps every run and compares with the latest of the same suite, profile and channel before keeping the new one; the first run says there is nothing to compare with. `--out` and `--baseline` still work unchanged. **Not yet:** the S3 store (needs a decision on the AWS SDK dependency, which is Apache-2.0, and a MinIO container for its conformance run), the pointer file in the repository that names the accepted baseline of each live suite, trend views, and the Control API behind the same interface. A report is kept as the runner wrote it, so it must never contain a token (the runner already redacts them).
- **Q12** (scenario catalog): a manifest that maps every scenario id (S1 to S50 and the Go scenario tests) to its spec files, mechanism, tiers (`smoke`, `full`) and status (built, pending, in-process only because it needs crash injection), shared by the in-process harness and `robotelos-e2e`; every built black-box scenario runs over text and over voice, and the ones with approvals, inputs and choices also by widget. **Built (first part):** `runtime/internal/catalog` with the manifest `runtime/internal/catalog/testdata/catalog.json`: S1 to S50 by mechanism (the eight of `goal-planner-behavior-plan.md` 7.2; S22 and S23 sit under the first mechanism that lists them), plus eight `X-` entries for the scenarios built beside the catalog (greeting, clarify, unsupported, abandon, planner, progress, faults, admission). Status today: S1, S31 and S39 built, the other 47 pending, `X-faults` in process only (crash and freeze injection). `Parse` enforces the rules (every id once, known mechanism, status and tier, pending has no tests, in process only has a reason and no spec); `Verify` checks the manifest against the tree (each spec decodes, each test exists, each `TestS<n>_` test is listed under S<n>, each spec file is named by an entry), so a new scenario test or spec fails the build until it is catalogued. `robotelos-e2e --catalog <file> --tier smoke|full [--catalog-root runtime/internal]` runs the specs of a tier instead of `--specs`; an empty tier or a missing spec is a usage error. Smoke today: the S1, S31, greeting and clarify specs. **Not yet:** running the same entries in the in-process harness from the manifest (the harness still has its own list), a real goal agent behind the chain so the smoke tier runs over voice, widget variants for the entries with choices, and the 47 pending scenarios as they are built (each one adds its entry data, test and spec in the same change).


<!-- file: docs/architecture/benchmarks.md -->

# Benchmarks

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: the Makefile targets `bench-save` and `bench-compare`, `scripts/bench.ps1`. The baseline numbers are measurements of their date and were not rerun. Measurement of models and load: `docs/architecture/measurement-design.md`.

How to measure the delivery path, so that a change can show that it made things better. Status: the in-process benchmarks
exist; the PostgreSQL baseline is below, the load measurement is planned (last section). Background: `realtime-delivery-design.md`.

## What is measured, and why counts come first

A time moves with the load of the machine, the clock and the garbage collector. A count of what the code does does not. The
benchmarks therefore report counts next to time, and the counts are the main evidence:

| Metric | Meaning |
|---|---|
| `views/event`, `views/event/sub` | Store reads that one committed event costs, in total and per following connection. |
| `views/frame` | The same for one ephemeral frame. |
| `views/op` | Store reads of a command nobody follows. |
| `sec/op` | Time from the command to the last delivery (delivery benchmarks), or per command. |
| `p99-ns` | 99th percentile of that time per event. Only meaningful where the clock is fine (see limits). |
| `B/op`, `allocs/op` | Allocation of the whole process, the in-process test clients included. Compare before and after; do not read it as the server's own cost. |

A test, `TestDeliveryReadsStayWithinCeiling`, turns the read count into a gate: reads per event and subscription must stay
under a ceiling, and every follower must receive every event exactly once. The ceilings describe today's delivery with a
margin. When the delivery gets cheaper, **lower** them in the same change.

## Running

With `make`:

```bash
make bench                                  # run all, print
make bench-save NAME=before                 # run and keep bench/before.txt
make bench-compare OLD=before NEW=after     # benchstat of the two
make bench BENCH=DeliveryReads BENCHCOUNT=3 # a subset, fewer runs
```

On Windows without `make`:

```powershell
pwsh scripts/bench.ps1 -Save before
pwsh scripts/bench.ps1 -Save after
pwsh scripts/bench.ps1 -Old before -New after
```

`bench/` is ignored by git. The default is ten runs of one second each: `benchstat` needs at least six samples per benchmark to
state a confidence interval, and says "~" when a difference is within the noise. A run takes about a minute.

Rules for a comparison that holds up:

- Run `before` and `after` on the same machine, one after the other, with nothing else running.
- Use the same `-count`, and do not compare a run of 3 with a run of 10.
- Trust a difference only when `benchstat` shows a p-value below 0.05, and a count only when it moves by more than the
  ceiling of the test.
- Change one thing between the two runs.

## Reading a result

```text
                            │ before │            after             │
DeliveryReads/subs=100-20    669.8µ ± 15%   410.1µ ± 8%   -38.77% (p=0.002 n=10)
```

The first number is the median, `±` is the spread, `p` the chance that the difference is noise, `n` the runs. "~" means no
difference that can be told from noise.

## Profiling a benchmark

Profiles say why something costs what it costs. They are written by `go test` for one package:

```bash
go test ./protocol/server/ -run '^$' -bench DeliveryReads/subs=100 -benchtime 5s -cpuprofile cpu.out -memprofile mem.out -mutexprofile mutex.out -blockprofile block.out
```

```bash
go tool pprof -http=:8080 cpu.out
```

Use `mem.out` with `-sample_index=alloc_space` for allocation. The mutex and block profiles show where goroutines wait for a
lock or a channel; they matter most for the feed work. `-trace trace.out` and `go tool trace trace.out` show the goroutine
timeline and garbage-collection pauses. Keep profiles out of git.

## OpenTelemetry

Benchmarks do not export traces: a tracer changes the time it measures. What they share with production is the **metrics**:
the server records `robotelos.stream.delivery.lag`, `robotelos.store.operation.duration`, `robotelos.listen.wakeups` and others through
OpenTelemetry. A benchmark that needs one reads it from a `sdkmetric.ManualReader` (the pattern of `agentcall_test.go`) and
passes it on with `b.ReportMetric`, so that a benchmark and a production dashboard name the same quantity.

## Limits of the current benchmarks

- **memstore, one process.** The memstore wakes waiters by channel. The 2 s idle poll and the global notification of the
  PostgreSQL store are not measured. The read counts are the same code path as with PostgreSQL, but a read there costs a
  round trip.
- **Windows clock.** Go's monotonic clock on Windows advances in steps of about half a millisecond, so a single delivery of
  a few tens of microseconds reads as 0 or 0.5 ms. `sec/op` is an average and is fine; `p99-ns` is a tail estimate there.
  On Linux it is accurate.
- **In-process clients** share the process and the garbage collector with the server, which lifts allocations and times.
- **Exactly two reads per event and subscription** is the result of an event that arrives while the subscription waits: one
  read for the frames, one to look again at the head. Events that arrive faster than a subscription reads are batched, so a
  burst costs fewer reads. The benchmark waits for each delivery, which is the unbatched case.

## Baseline (2026-11-14, memstore, i5-13600K, 6 runs of 1 s)

| Benchmark | sec/op | views per event (or frame) | allocs/op |
|---|---|---|---|
| DeliveryReads, 1 connection | 124 µs ± 6% | 2 | 191 |
| DeliveryReads, 10 connections | 270 µs ± 15% | 20 | 531 |
| DeliveryReads, 100 connections | 670 µs ± 15% | 200 | 3 870 |
| EphemeralFanout, 1 connection | 7 µs ± 53% | 1 | 23 |
| EphemeralFanout, 10 connections | 35 µs ± 14% | 1 | 118 |
| EphemeralFanout, 100 connections | 235 µs ± 6% | 1 | 1 041 |
| SubmitMessage, nobody follows | 116 µs ± 12% | 0 | 150 |

Reading: a committed event costs two store reads for every connection that follows it, so reads grow linearly with
subscribers. An ephemeral frame costs one read, independent of the number of clients (the membership read of
`deliverLocal`). Allocation grows linearly with the connections. These are the numbers the feed (D1, D3) has to beat: the
target is reads per event that do not depend on the number of subscribers.

## Baseline on PostgreSQL (2026-11-15, postgres:17.6-alpine in Docker, i5-13600K, 2 runs of 100 events)

Benchmarks: `runtime/dataplane/conversations/postgres/delivery_bench_integration_test.go` (tag `integration`, database from
`ROBOTELOS_TEST_DATABASE_URL`). One server process, application pool of 60 connections, cross-process notification on. A pgx
tracer counts the statements the pool sends; a transaction is one `BEGIN`. Two runs only, so no benchstat interval.

| Benchmark | sec/op | statements | transactions |
|---|---|---|---|
| Delivery, 1 connection | 18 to 20 ms | 37 per event | 5.2 per event |
| Delivery, 10 connections | 48 to 49 ms | 219 per event (21.9 per connection) | 41.7 per event |
| Delivery, 100 connections | 141 to 171 ms | 2 016 per event (20.2 per connection) | 401 per event |
| Idle, 10 connections | | 1.6 to 2.0 per second per connection | 4 to 5 per second |
| Idle, 100 connections | | 2.0 per second per connection | 50 per second |
| Idle, 1000 connections | | 0.9 to 1.1 per second per connection | 213 to 281 per second |

Per event: exactly one `pg_notify` statement, and no wake-up had to be found by the 3 s poll (`poll-wakeups/event` is 0 in
all runs).

Reading:

- A committed event costs about 20 statements and 4 transactions for each connection that follows it, linear in
  subscribers. Each store read on PostgreSQL is a transaction of `BEGIN`, `set_config`, `SELECT` and `ROLLBACK`, which is
  why the two reads of the memstore baseline become four transactions here. At 100 connections one event is 400
  transactions on the database. This is the number the feed (D1, D3) must make independent of the subscribers.
- An idle connection costs one transaction (four statements) every 2 s, the poll. 100 idle connections are 50
  transactions per second, 1000 are about 500 per second in theory. The measured 213 to 281 at 1000 means the 60-connection
  pool did not keep up inside the window, so that figure is a lower bound, not a rate.
- Two processes on one database: the second process, with no subscriber for the conversation, is woken twice for each
  event (`wakeups/event` is 2.0). One wake-up is for the conversation channel and one for the turn channel, since both are
  on the single `robotelos` channel. Sharded, interest-based channels (D2) would take this to zero.
- Not confirmed: the earlier stall of one delivery with the poll off was not reproduced with a 3 s poll. The wake-up
  counter shows the poll never fired in 600 events, so a dropped notification is still a hypothesis, not a finding. Do not
  cite it as a defect.

Limits: one machine, the database and the clients share its CPU; the pool is fixed at 60; the Docker network adds a
fraction of a millisecond per statement, so `sec/op` is for comparison between changes only.

## Next measurements

1. **Several processes with subscribers in both.** The wake-up count above has no subscriber in the second process; measure
   the split of a conversation across two processes.
2. **A larger pool at 1000 idle connections**, to separate the pool limit from the poll rate.
3. **Load test over the real transport.** `robotelos-load` exists for the in-process server (below). It still has to run over
   WebSocket and gRPC against a deployed build and read the server's `robotelos.stream.delivery.lag`; it is the only measure of
   latency under contention. Design and plan: `measurement-design.md`.

## Load test (`robotelos-load`)

```bash
go run ./protocol/cmd/robotelos-load -followers 100 -events 300 -warmup 30 -interval 5ms -bench load.txt
```

It starts a server in this process on the memstore, subscribes the followers to one conversation, sends numbered events at a
fixed interval and writes a JSON result to stdout. Latency is taken from the **intended** send time, so a stalled command
shows in the events behind it. Every follower must see every event once and in order. `-bench` appends one line in Go
benchmark format, so that `benchstat` can compare runs: collect at least six runs per build and compare the two files.

| Exit | Meaning |
|---|---|
| 0 | Clean run, objective met (`-slo-p99`, if given). A run whose generator fell behind its schedule also exits 0, with a warning and `"usable": false`: its numbers are inconclusive. |
| 1 | An event was lost, repeated or reordered, a connection failed, the objective was missed, or the run could not be carried out. |
| 2 | Bad arguments. |

These are the codes without `-out`; with it see "Records, targets and exit codes" below.

### Records, targets and exit codes

`robotelos-load` is a developer tool: it has no parity in the CLI, MCP or UI.

With `-out DIR` (relative to the working directory; a suite always needs it) the tool writes a run record per case, or one for a
single run, as `DIR/<run_id>/` (`run.json`, `report.md`, `all.txt`, `runs/`), beside the suite's own files. The exit status is
then that of the record, not the table above:

| Exit | Record | Meaning |
|---|---|---|
| 0 | PASS | |
| 1 | FAIL | An event was lost, repeated or reordered, an error was counted, or `-slo-p99` was missed. |
| 2 | none | Bad arguments, including a token of under 8 bytes, which could not be redacted. |
| 3 | INCOMPLETE | The generator fell behind (single run), a suite case has under 3 usable runs, or the cleanup of an external server is unknown. |
| 4 | TECHNICAL_ERROR | The run could not be carried out. |
| 5 | cancelled | Ctrl-C. |

A suite returns its worst case, in the order cancelled, FAIL, technical error, incomplete, pass.

`-target NAME` reads a target from `~/.robotelos/stress-targets.yaml`, `ROBOTELOS_STRESS_TARGETS` or `-targets FILE`; the example is
`stress/targets.example.yaml`. The file holds no secret, only names of variables and token files. Flags override the file; with
another `-url` or `-grafana-url` than the file's, the token and `disposable` of the file are not used. Give the `-transport`
that matches the url. `-environment NAME` says what the target is expected to be (`kind` is its own name) and overrides the
file. `disposable: true` marks a throwaway server (local, kind): the run may leave its data there and still pass; it is refused
for `dev`, `stg` and `prod`. Without it a run against `-url` is INCOMPLETE.

A token goes over plain `http` or `ws` to a loopback address only, with or without `-out`; gRPC is plaintext, so a gRPC target
with a token must be loopback.

### Judging a run

`-judge` judges the run, or each case of a suite, by the queries of `stress/queries.json` and the baseline
`stress/baselines/<env>/<suite>/<case>.json` (for a single run both names are the scenario). It needs `-url`, `-out`, a
Grafana (`-grafana-url` or the target file) and an environment (`-environment` or the target file). `-stress-dir` (default
`stress`, from the working directory) holds the queries and baselines. Without a baseline the verdict is INCOMPLETE (3) and
the record still holds the values. A Grafana that cannot be asked is a technical error (4). The Grafana token comes from the
target file's `token-env` or `token-file`, or `ROBOTELOS_GRAFANA_TOKEN`; the local stack needs none.

The server must export its metrics to the Prometheus of that Grafana at least every 5 s and serve nobody else during the run.
Each case takes at least 105 s (a warm-up, 30 s quiet, a window of 60 s or the load if longer, 15 s quiet).

**Smoke send intervals.** `fanout-followers-2` and `many-conversations-2` send every 100 ms. The generator sends one command
at a time, so the interval must be longer than one send (about 25 ms on the machine used). At 2 ms and 3 ms every local run
was "generator not usable". Parameters are part of the benchmark name, so the names of these two cases changed and older
results do not compare.

**Usability limit.** A run is usable only if the generator stayed within 5 ms of its schedule, in every environment,
transport and suite. The earlier limit of 1 ms was close to normal timer jitter. Indicative figures (one Windows
development machine, single runs, 100 ms send interval, raw records not kept in the repository): on a quiet machine 3 of
80 paced runs were above 1 ms (max 1.37 ms, median 0.67 ms); with other builds and tests running, 9 of 40 fanout runs were
above 1 ms, 7 of them above 5 ms. Records judged under the 1 ms limit keep their recorded verdict: they are not judged
again, so rerun them. 5 ms is half of the default `-interval` of 10 ms and a full interval in the documented 5 ms runs, so
at such rates "usable" is a weak claim.

**Confirming a slow timing.** A timing query above its limit is not yet a FAIL. After all cases are judged, each case with such
a timing is run twice more as a whole (warm-up, quiet, annotation, the same `-runs`, its own window), so a slow case adds at
least 2 x 105 s. The timing is FAIL only when the median of the three values is above the same limit; otherwise it is PASS with
the reason "above the limit once, not confirmed" and the three values. A count is never confirmed. Only the slow timings are
re-judged; every other result keeps its first value.

- A repetition without a value for the timing leaves it NOT_JUDGED (INCOMPLETE); a query error or an unreachable Grafana in a
  repetition is a technical error.
- A repetition that fails or is cancelled, or a suite that ended early, ends all further confirmations. Every slow timing left
  unconfirmed is NOT_JUDGED, never FAIL; the records are still written.
- Lost, duplicated or failed messages, a missed objective, an unusable generator, an error or a cancel in a repetition count in
  the verdict of the case, with the reason prefixed "repetition N:".
- `run.json` holds `repetitions` (window, metrics, generator, cancelled, error) and `confirmation` (the repetition values and
  the median) on the query result; `value` stays that of the first run. The results of the repetitions are
  `runs/repeat<k>.<n>.json` in the record. They are in no `all.txt`, `-bench` file or stdout output, so every case keeps its
  number of benchmark samples. `-cpuprofile`, `-mutexprofile`, `-memprofile` and `-pprof-url` cover the first run only.

**Grafana links.** Every finding of a judged run, that is a result that is FAIL or NOT_JUDGED, gets links into the Grafana the
run was judged with, over the window of the first run. PASS and NOT_APPLICABLE results get none. They are in `run.json`
(`links.explore`, `links.run_traces`, `links.traces` on the query result), in the "Findings" of `report.md` and on stderr.

- `explore` is the query exactly as asked, in Explore, evaluated at the same time, so the instant value shown is the judged one.
- `run_traces` is a Tempo search for the request spans that carry the run id (baggage member `robotelos.load.run.id`, set per case by the load tool) and, below them, the spans of the series. It needs a valid run id. The store spans of a turn are in their own trace (issue 126) and are not found by it. The judge's warm-up is untagged; the warm-up events of a scenario are tagged. The link text is tested; the Tempo result is not verified live.
- `traces` is a Tempo search for the spans of the series over the time window, for queries that declare it in `queries.json`:
  `"trace": {"span": "robotelos.store.{robotelos_store_operation}", "except": ["claim_turn"]}` (`claim_turn` has no spans). A timing
  with a baseline it is compared with searches only spans slower than its limit. There is no trace link when a label of the span
  is missing (also for a series that only the baseline has), excepted or not a plain name (`A-Za-z0-9_.`). The `trace` block is
  not part of the query hash.
- Trace links need exactly one Tempo datasource; otherwise the record has a warning. Links change no verdict and no exit code,
  and baselines never hold them.
- The address is the Grafana address of the run without user, query and fragment.

A throwaway local stack, on Windows or with `pwsh` (needs Docker and Go; ports in the script's header):

```powershell
powershell -NoProfile -File scripts/judged-stack.ps1          # stays in the foreground; Ctrl-C ends the gateway
powershell -NoProfile -File scripts/judged-stack.ps1 -Stop    # removes the containers, data and generated tokens
```

It starts PostgreSQL and the pinned `grafana/otel-lgtm` (Compose project `robotelos-judged`), migrates, and runs the gateway with
the mock agent, `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
`OTEL_METRIC_EXPORT_INTERVAL=5000` and a generated token file. It prints the `robotelos-load` command to run in a second window.

**Slowing one store operation on purpose**, to see that a regression is found:

```powershell
powershell -NoProfile -File scripts/judged-stack.ps1 -StoreDelay "update=250ms"
```

The script then builds the gateway with `-tags devtools` and sets `ROBOTELOS_DEVTOOLS_STORE_DELAY=<view|update|create>=<duration>`
(above 0, at most 10 s; anything else stops the start, a set value is logged as a warning). The wait is inside the span and the
recorded duration of the operation, and a cancelled wait counts as a store error of kind `other`. A release build has no code
for it and ignores the variable. Without `-StoreDelay` the script builds as before and clears the variable.

**Give slowed runs their own `-out` directory** (`stress-runs-slowed`, which git ignores and the script prints), never one whose runs
become a baseline, nor one below it: `-accept-baseline` reads every `run.json` below its directories, and a record does not say
that its server was slowed.

**Accepting a baseline.** Run the same case six times or more, each as a **separate invocation** with `-judge` (`-runs 6` of a
suite gives one record per case, not six). Before there is a baseline each run is INCOMPLETE; that is expected. Then:

```bash
robotelos-load -accept-baseline stress-runs          # every flag before the directories; add -stress-dir if it is not ./stress
```

It reads every `run.json` below the directories, asks no server, groups the records by environment, suite and case, and writes
`<stress-dir>/baselines/<env>/<suite>/<case>.json`: per query and label set the median, minimum, maximum and number of runs,
with the query hash, the commit and the load. Review and commit the files like code. It takes no flag but `-stress-dir`.
Exit status: 0 written, 1 refused (or not readable or writable), 2 bad arguments.

The **load** is part of a baseline: scenario, scenario parameters, warm-up, `-runs` of the suite (1 for a single run) and
transport; not `-drain` or the seed. A run of another load, or a baseline without one, is INCOMPLETE.

When anything is refused, **no** file is written, and every refusal is printed with the path of the record:

- another schema, a duplicate run id, or fewer than six records of a case;
- records of one case with different loads, commits or sets of label sets;
- a record without a commit or from a dirty tree, or without load, window or queries (records older than this feature);
- an applicable query that is missing, whose hash is not that of the current `queries.json`, that has no value, that has an
  error or could not reach the backend, or that is FAIL;
- a slow timing that was not confirmed one way or the other (a confirmation whose status is not PASS), or a repetition that
  would not pass: metric failures, a missed or unmeasured objective, an unusable generator, an error or a cancel;
- a run with an error, cancelled, with an unusable generator, with the cleanup not done or leftovers, with a failed or not
  judged oracle rule, fuzz crashers, metric failures, or a missed or unmeasured objective;
- no usable environment, suite or case name.

A query that is NOT_JUDGED because there was nothing to compare with (no baseline, fewer than six runs in it, another load, a
changed query, a series the baseline lacks) does not block. A series that the old baseline has and the run lacks does: it has
no value.

A record whose slow timing was **not confirmed** (PASS) is accepted, because refusing it would cut off the high end of the
sample and let a baseline shrink. Only its first value enters the baseline, never those of the repetitions, and the command
prints a note naming each such record and query.

**Replacing a baseline.** Accepting overwrites the file. After an **intended** regression the runs are FAIL against the old
baseline and are refused: delete the old baseline file, run the six invocations again, and accept those. The same applies
after a series has disappeared on purpose.

Run the tool for runs that become a baseline with commit information: `go run -buildvcs=true ./protocol/cmd/robotelos-load ...`
(what `judged-stack.ps1` prints), or build it with `go build ./protocol/cmd/robotelos-load`. A plain `go run` records no commit,
and such a record is refused.

Before writing, accepting also refuses baseline paths that differ only in case, from each other or from a file or directory
below `<stress-dir>/baselines`. Each baseline is written to a temporary file beside its target; they are renamed only when all
are written. When a rename fails after others succeeded, the error names which baselines were replaced and which were not.

Known gaps:

- The commit is that of the load generator only. The server's tree is not checked (`Target.Build` is `unknown`).
- Duplicate rows of one query and series in a hand-edited record are not refused.
- Several baseline files are not replaced atomically.

### Scenarios, bindings and what a result holds

| `-scenario` | Shape | Flags | What it shows |
|---|---|---|---|
| `fanout` | one conversation, N followers, one sender at a fixed rate | `-followers -events -warmup -interval` | The cost of one event per subscriber; delivery latency. |
| `many` | C conversations at once, each with its own sender and followers | `-conversations -followers -events -interval` | What the server pays for the number of conversations. |
| `idle` | N connections subscribed and silent for `-hold`, then one probe event | `-followers -hold` | Whether idle connections survive (a drop is an error), and the cost of idling in the server numbers. |
| `reconnect` | every follower drops at once and returns with its old view; `-during` events were sent while they were gone | `-followers -before -during` | The catch-up time, resumed or by snapshot; the check is on each follower's final view. |

`-transport` is `pipe` (in process, default), `ws`, `grpc` or `sse`. Without `-url` the tool starts a server on loopback for
the chosen binding. With `-url` it dials a deployed server and reads the bearer token from `ROBOTELOS_LOAD_TOKEN`, never from a
flag. A result also holds `server` (what the server counted over the whole run, in the names of the dashboard; only for a
server the tool started) and `process` (cpu time of the run, goroutines and heap at its end; for an external server this is
the generator's own cost). `-cpuprofile`, `-mutexprofile` and `-memprofile` write pprof files; with a server in the process they
cover generator and server together, so read the server's part with `go tool pprof -focus=protocol/server`.

One run of each on the Windows development machine, 100 followers and 300 events at 5 ms unless noted. **These are single
runs for checking that the tool works, not baselines**: the generator and the server share the process, Windows' clock steps
by about half a millisecond, and a run marked "not usable" had a generator that fell more than 1 ms behind its schedule.

| Run | p50 | p99 | Lost | Usable |
|---|---|---|---|---|
| fanout, pipe | 0.59 ms | 1.5 ms | 0 | yes |
| fanout, WebSocket | 0.73 ms | 3.7 ms | 0 | yes |
| fanout, gRPC | 0.88 ms | 4.2 ms | 0 | no |
| fanout, SSE | 0.77 ms | 3.9 ms | 0 | no |
| many, 50 conversations of 2 followers, 10 ms | 0.37 ms | 2.4 ms | 0 | yes |
| idle, 500 connections held 3 s, then one probe | 1.9 ms | 7.4 ms | 0 | yes |
| reconnect, 200 followers back with 50 missed events (catch-up time) | 47 ms | 60 ms | 0 | yes |

Baselines are recorded only from a dedicated Linux host (slice M5), and only for runs that are usable.

### Before and after a change

A claim that a change made delivery cheaper or faster is shown in this order. The first is the strongest, because a count
does not drift.

1. **A count gate first.** If the change should make the server do less work (fewer store reads, fewer statements), the
   test `TestDeliveryReadsStayWithinCeiling` shows it. Run it before the change and note the reads per event and
   subscription; after the change **lower the ceiling in the same commit**, so that the gain cannot be lost unnoticed.
2. **Then a time comparison with `robotelos-load`**, for what a count cannot say (contention, scheduling, the binding). Use the
   same scenario, flags and machine for both sides, and nothing else running. Six runs per side is the least that lets
   `benchstat` state an interval.

Before the change, from the repository root (`bench/` is ignored by git):

```bash
mkdir -p bench && for i in 1 2 3 4 5 6; do go run ./protocol/cmd/robotelos-load -followers 100 -events 300 -warmup 30 -interval 5ms -bench bench/before.txt > /dev/null; done
```

On Windows without a Unix shell:

```powershell
New-Item -ItemType Directory -Force bench | Out-Null; 1..6 | ForEach-Object { go run ./protocol/cmd/robotelos-load -followers 100 -events 300 -warmup 30 -interval 5ms -bench bench/before.txt | Out-Null }
```

Make the change, then run the same command with `bench/after.txt`, and compare:

```bash
go run golang.org/x/perf/cmd/benchstat@latest bench/before.txt bench/after.txt
```

Rules for reading it:

- **A difference counts only with a p-value below 0.05.** `~` means no difference that can be told from noise: report it as
  "no difference", not as a small gain.
- **Check that the runs were usable.** `robotelos-load` writes `"usable": false` and a warning when the generator fell more than
  5 ms behind its schedule; such a run measured the generator. Rerun with a lower rate or fewer followers, on both sides.
  At send intervals of 5 to 10 ms this is a weak check (see "Usability limit").
- **Run `before` and `after` one right after the other**, and change one thing between them. The runs of one side follow each
  other, so a drift of the machine (heat, another process, a growing database) lands on the side that ran second. If the
  two sides disagree with what the count gate says, suspect the drift first and swap the order of the two sides.
- **Keep the flags identical**, the seed included. Do not compare a `-followers 100` run with a `-followers 200` run.
- **A Windows run is indicative.** Record a number in this document only when it comes from the dedicated Linux host and
  its runs were usable.

### Recording the baseline on a Linux host (M5)

Everything the run needs is built; the run itself is for a dedicated Linux host with nothing else on it, a PostgreSQL
instance and a data plane server with the gateway role (`runtime/dataplane/cmd/dataplane`, `ROBOTELOS_DATAPLANE_ROLES=gateway`). Setting up the database roles and migrations is described in
`db/AGENTS.md` and `runtime/cmd/migrate`; **this recipe starts from a working gateway, and the whole path was not run on a
Linux host when it was written.** What was tested is each piece: the suite against a server in the same process over all
three bindings, the metrics reader and the profile fetch against fake endpoints, and the diagnostics listener inside a gateway
on a real PostgreSQL.

Start the gateway with the exporter and, if profiles are wanted, the diagnostics listener:

```bash
ROBOTELOS_DATAPLANE_ROLES=gateway OTEL_METRICS_EXPORTER=prometheus ROBOTELOS_GATEWAY_DIAG_ADDR=127.0.0.1:6060 ./dataplane
```

The Prometheus exporter listens on `localhost:9464` unless `OTEL_EXPORTER_PROMETHEUS_HOST` and `_PORT` say otherwise (the
OpenTelemetry default; check it against the running gateway). Keep the diagnostics address on loopback and reach it through an
SSH tunnel when the generator runs on another machine: a profile holds memory and stacks. The gateway refuses a public address.

Put the token of the gateway in `ROBOTELOS_LOAD_TOKEN` from the environment of the shell, never on the command line. Then, on the
generator machine, one suite per binding:

```bash
go build -o robotelos-load ./protocol/cmd/robotelos-load
```

A token is not sent in plain text to another host (see "Records, targets and exit codes"), and the gRPC binding of the
generator is plaintext. So from another machine, forward the gateway's ports to the generator's loopback first (SSH tunnel, as
for the diagnostics listener), or use `wss` or `https` for `ws` and `sse`. Each suite also writes one run record per case and
exits with the code of its worst case; without a disposable target a run against `-url` is INCOMPLETE (3).

```bash
./robotelos-load -suite baseline -runs 6 -transport ws -url ws://127.0.0.1:8787/v1/ws -metrics-url http://127.0.0.1:9464/metrics -out bench/baseline-ws
```

```bash
./robotelos-load -suite baseline -runs 6 -transport grpc -url 127.0.0.1:8788 -metrics-url http://127.0.0.1:9464/metrics -out bench/baseline-grpc
```

Each suite runs the cases of `suiteCases("baseline")`: `fanout` with 1, 10, 100 and 1000 followers, `many` with 10 and 100
conversations, `idle` with 100 and 1000 connections held for 30 s, and `reconnect` with 100 and 1000 followers. The idle cases
alone hold 30 s per run, six minutes for both sizes. A suite writes:

| File | Content |
|---|---|
| `report.md` | One row per case: runs, usable runs, median p50, p99 and max over the usable runs, the fault counts and a status. |
| `all.txt` | One benchmark line per run, for `benchstat`. |
| `<run_id>/` | The run record of one case (see "Records, targets and exit codes"). |
| `runs/<case>.<n>.json` | The full result of each run, with the server's numbers (the change in the Prometheus metrics over the run) and the generator's own cost. |
| `environment.txt` | Machine, Go version, commit (with `-dirty` for a tree with uncommitted changes), transport, target. |

What counts and what does not:

- **Only the status `ok` gets a number in this document.** `inconclusive` means fewer than three usable runs, usually because
  the generator fell behind its schedule: lower the rate (`-interval` is fixed by the suite, so run that case alone with a
  longer interval) or give the generator its own machine. `FAILED` means an event was lost, repeated or reordered, or a
  connection failed; that is a finding, not a result to tune away.
- **Server numbers are in the exporter's names**, for example `robotelos_stream_frames_total`, and cover the whole run including
  set-up and drain. Divide by the events sent to get a cost per event. For PostgreSQL statements use the database's own counters
  (`pg_stat_statements`) over the same window.
- **A profile** of one case: run that scenario alone with `-pprof-url http://127.0.0.1:6060 -pprof-dir DIR -pprof-seconds N`,
  where N is about the length of the measured phase.

To compare two builds, run the suite for each on the same host, one after the other, and compare the two `all.txt` files:

```bash
go run golang.org/x/perf/cmd/benchstat@latest bench/before/all.txt bench/after/all.txt
```

Then add a section "Baseline on PostgreSQL, Linux host (date)" to this document with the table of `report.md` (the `ok` rows),
the contents of `environment.txt` and the PostgreSQL version and pool size, and lower the ceilings of the count gates that
the numbers justify.

## Delivery after the feed (F2, 2026-11-17)

The feed (`realtime-delivery-design.md`, section 10) reads a conversation once for all its followers in a process. Measured
before and after on the same machine (i5-13600K, Windows, Go 1.27.4), the "before" being the commit without the feed.

**What it saves: reads of the store.** These are counts, not times, and they do not vary.

| Followers | Store reads per event, memstore (`views/event`) | PostgreSQL statements per event | PostgreSQL transactions per event |
|---|---|---|---|
| 1 | 2 → 1 | 35.7 → 30.2 | 5.0 → 4.3 |
| 10 | 20 → 1 | 220.9 → 30.1 | 42.2 → 4.4 |
| 100 | 200 → 1 | 2 062 → 30.4 | 412 → 4.4 |

The memstore numbers are `benchstat` over 6 runs (`DeliveryReads`, p = 0.002). The PostgreSQL numbers are 3 runs of
`BenchmarkPostgresDelivery` against `postgres:17.6` in Docker, 100 events each; with 3 runs `benchstat` cannot state an
interval, but the counts are the same in every run. The remaining 30 statements and 4.3 transactions per event are the
commit itself and the wake-ups, not delivery; they do not grow with the followers. The gate `TestDeliveryReadsStayWithinCeiling`
now holds the cost per event, for all followers together, to 1.5 reads (it was 2.5 per follower, which is 25 for 10 followers
and 125 for 50).

**Time to the last delivery.** On PostgreSQL one event took 12 ms with 1 follower, 43 ms with 10 and 191 ms with 100 (2 runs);
after the feed it takes 9.7, 9.2 and 10.8 ms (single samples, 3 runs each: not a statistic, but a factor of 17 at 100 followers).
On the memstore, where a read is nearly free, the time per event falls by 9 %, 17 % and 21 % (1, 10, 100 followers, p = 0.002) and
allocations by 2 %, 11 % and 16 %.

**What it does not improve, and where it got worse.**

- The **p99 of the delivery time** on the memstore benchmark is *worse*: +14 % (1 follower), no difference (10), +63 % (100 followers: 5.4 to
  8.8 ms), and +32 % for the ephemeral frames at 100. The "before" figure was very noisy (±69 %), the "after" one is steady (±9 %), and
  the Windows clock steps by half a millisecond, so the tail is partly measurement. The cause is probably that one goroutine now
  hands each batch to 100 subscriptions in turn, where before 100 pumps woke at the same moment on 20 cores.
- With **`robotelos-load`**, real clients, 100 followers, 300 events at 5 ms, 8 runs of each build one after the other, the latency
  does not differ: p50 780 to 743 µs, p99 3.5 to 3.9 ms (both `~`, spread ±32 to 47 %), and the process uses the same cpu time
  (30 to 33 s in each run). Of the 8 runs, 6 of the old build and 3 of the new one were usable (the generator kept within 1 ms of its
  schedule); with so few runs that is not a finding, but it is not a gain either.
- So on the memstore the feed saves reads that cost nothing, and shows no gain in latency. Its value is on PostgreSQL, where a read is a
  transaction.

**A stall in the old code.** One of three runs of the old build with 100 followers on PostgreSQL ended with `delivery stalled at 557 of 600`.
That is the stall of a delivery that was suspected earlier and never reproduced. The new build did not stall in 3 runs. That is too few to say the
feed fixes it, and the cause of the stall was not found.

Not measured: 1 000 followers, more than one process, the effect on idle connections (that is D2 and F3, the next step), and
the latency of a follower in the middle of a burst that makes it fall back to pulling.

## Delivery after the notification changes (F3, measured as F4 on 2026-11-17)

Same benchmarks as the PostgreSQL baseline (`delivery_bench_integration_test.go`), same machine, `postgres:17.6-alpine`; delivery 3 runs of 100
events, idle 2 runs of 6 s. The "before" columns are the baseline and the F2 section above. The code now has the feed (F2), sharded commit
channels, one listening connection, the head in the notification, and a 30 s poll while the connection is up (F3).

| Measure | Baseline | After F2 | After F3 |
|---|---|---|---|
| Statements per event, 1 / 10 / 100 followers | 37 / 219 / 2 016 | 30.2 / 30.1 / 30.4 | 26.7 / 26.7 / 27.1 |
| Transactions per event | 5.2 / 41.7 / 401 | 4.3 / 4.4 / 4.4 | 3.5 / 3.5 / 3.6 |
| Time to the last delivery, 1 / 10 / 100 followers | 18 to 20 / 48 / 141 to 171 ms | 9.7 / 9.2 / 10.8 ms | 10.9 / 8.5 to 10.9 / 10.8 to 13.4 ms |
| Wake-ups of a second process that follows nothing, per event | 2.0 | not measured | 1.0 |
| Idle transactions per second, 10 / 100 / 1 000 followers | 4 to 5 / 50 / 213 to 281 | not measured | 0 / 0 / 0 in a 6 s window |

Reading:

- The count of statements per event no longer depends on the followers and fell by another 12 % (the commit's own work and the wake-ups: a woken
  waiter reads nothing when the notification carries the head).
- The time per event did not change from F2: 9 to 13 ms is the commit and its round trips; the two runs differ by more than the change
  (the F2 figures were single samples).
- **The second process is still woken once per event.** That is the turn channel (`robotelos`): a message queues an agent turn, and every
  process that runs workers listens to it, so each of them is woken. The wake-ups for the conversation itself are gone (the other one of
  the two). Taking the turn wake-up away needs the workers to be told by claiming interest in agent ids, which is not designed.
- **Idle:** the 6 s window cannot show a poll that happens every 30 s, so "0" means no poll in the window. The rate that follows from the
  design is one head read per followed conversation every 30 s, and all followers of one conversation share it. The old figure was one read
  per follower every 2 s. For 1 000 conversations with one follower each the rate is about 33 transactions per second (computed, as written in
  `realtime-delivery-design.md`, 10.8); that case, many conversations, is not a benchmark yet.

Not measured: 1 000 followers on several processes, a mix of slow and fast followers, the many-conversations idle case above, and the run on a
dedicated Linux host (M5).

## Fuzzing

Fuzz targets are not benchmarks, but they run from the same `make` file and share its rules. Every `Fuzz` function of every
root Go module is one entry of `FUZZ_TARGETS` in the `Makefile`, and `TestEveryFuzzTargetIsInAMakeTarget` fails when
one is missing or stale.

```bash
make test-fuzz-short                           # every target, FUZZTIME each (default 10s, about 10 minutes)
make test-fuzz-long                            # every target, FUZZTIME_LONG each (default 5m, about 3 hours)
make test-fuzz-short FUZZ_SKIP_TAGS=integration  # without a container engine: skips the target that starts PostgreSQL
```

A normal `go test` replays the committed inputs under `<pkg>/testdata/fuzz/<Name>/` (at most 50 per target, the smallest of a
short run). A failing run leaves its input in the same directory: commit it together with the fix. The recipes are POSIX sh;
on Windows `make` needs Git Bash's `sh` on `PATH`.


<!-- file: docs/architecture/fault-injection-strategy.md -->

# Fault-injection and chaos testing strategy

> Status: TARGET | 2026-11-25 | The five decisions of section 10 were taken on 2026-11-17. Built: phase 0, verified by existence: package `faultkit`, the fault targets of the Makefile, `.github/workflows/flake.yml`. Phases 1 to 3 are open. "Execution engine (not built)" under Scope is out of date: `runtime/dataplane/engine` exists. Path pinned by code.

- **Status when written:** Proposal (draft); the five decisions in section 10 were taken on 2026-11-17; nothing is built
- **Date:** 2026-11-17 (revised the same day: no fault hooks in production code by default)
- **Scope:** The durability layer and what it depends on: the Postgres conversation journal and agent turn queue (built), the
  Execution engine from [ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md) (not built), the Substrate host adapter, and
  the protocol transports that clients resume over.
- **Related:** [features/durable-substrate-slice.md](../../features/durable-substrate-slice.md) (Phase E crash matrix),
  [learnings-dbos-postgres.md](learnings-dbos-postgres.md) (chaos tests in DBOS), [observability.md](observability.md).

## 1. Purpose

Fault injection should answer one question: **does each durability claim still hold when something fails at the worst moment?** It is
not a way to add confidence in general. Every claim we make needs a fault test that could fail.

The claims under test, taken from ADR 0002 and the protocol invariants:

| Claim | Where it is decided |
|---|---|
| A command is applied at most once per `(sender, conversation, command_id)`; a retry returns the same receipt | Protocol command model, `protocol/server/storetest` |
| Events in a conversation form a contiguous sequence; a committed event is never lost or reordered | Journal, `db/migrations/20261113120100_conversations.sql` |
| Exactly one reply per turn, even if the worker dies mid-turn | Turn queue, `TestAgentTurnSurvivesAWorkerCrash` |
| Intent is committed before an external effect; a stable identity is reused on retry | ADR 0002 decisions 3 and 6 |
| A stale epoch cannot commit a decision; a decision made on superseded facts is discarded | ADR 0002 decision 4 |
| An ambiguous external outcome is `UNKNOWN`, never silently `FAILED` or `SUCCEEDED` | ADR 0002 decision 7, Substrate `CRASHED` mapping |
| Tenants cannot read each other's rows, including after a failed transaction | RLS, pgTAP suite |
| A fault after a provider commits but before Robotelos stores the response ends `UNKNOWN`, reconciles by idempotency or evidence, and cannot cause a duplicate effect | PRD acceptance scenario 6, ADR 0002 decision 7 |
| A process restart does not erase accepted work | PRD principle 7 |
| No exactly-once effect is claimed without evidence | AGENTS.md |

Fault tests do not prove the absence of bugs. A passing run means the injected faults in that run did not break an invariant.

## 2. Design rule: no fault code in production binaries

The strategy asks one thing of production code: **reach Postgres, hosts, providers, transports and time only through consumer-defined
interfaces.** AGENTS.md and ADR 0002 already require this, for replaceability. Faults are then injected from outside:

- by wrapping an interface in a test (Tier 0),
- by sitting between processes (proxy, signals, containers, the database itself) (Tiers 1 and 2),
- by acting on the cluster (Tier 3).

Why not a `Faults.Point(name)` hook compiled into the engine: it adds a branch to the commit path of every build, it can ship enabled by
mistake, and it scatters test concerns through the code. It is also less useful than it looks. ADR 0002 makes each step one Postgres
transaction, so the crash points that matter are the **boundaries between transactions**, and each boundary is a call on the store
interface. A hook *inside* a transaction tests nothing: atomicity there is Postgres's job and the integration and pgTAP tests cover it.

A hook is allowed only where no seam reaches the point (section 4, "What we avoid, and when a hook is still justified").

## 3. Fault model

Each class names the layer it attacks and the tiers that cover it (tiers in section 4).

| Fault class | Examples | Layer | Tier |
|---|---|---|---|
| Crash between transactions | Process dies after the decision commit and before dispatch; after dispatch, before the result is recorded | Engine, turn worker | 0 (decorator), 2 (real kill) |
| **Ambiguous commit** | `COMMIT` reaches Postgres, the acknowledgement is lost; the caller sees an error but the data is durable. Target today: `tx.Commit()` in `finish` (`runtime/dataplane/conversations/postgres/store.go`), reached by command handling and by the turn result commit in `protocol/server/server.go` | Store to Postgres | 0 (`after` mode), 1, 2 |
| Process kill | `SIGKILL` of the gateway, engine or worker; coordinator restart | Process | 2 |
| **Zombie worker** | A worker is frozen (`SIGSTOP`) past its lease, another takes over, the first resumes and tries to commit. Target today: the turn lease (`ClaimTurn`, `ExtendLease`, `CompleteTurn` returning `ErrLeaseLost`); target later: engine epochs | Fencing, leases | 2 |
| Database unavailable | Connection cut mid-transaction; Postgres container stopped and restarted; failover | Postgres | 1, 2 |
| Database slow or erroring | Lock wait, `lock_timeout` (`55P03`), constraint failure at commit, `fsync` latency, disk full | Postgres | 1, 3 |
| Network cut, latency, blackhole, reset | Engine to Postgres, client to gateway, engine to Substrate gateway | Transport | 1, 2 |
| Lost response from a provider | Provider completes the operation, the response is dropped | Engine to provider | 0, 1 |
| Provider crash | Substrate actor `CRASHED` or `LOST`; worker pod killed | Host | 3 |
| Clock skew or jump | Engine time vs database time; lease expiry | Time | 0 (fake clock), 3 |
| Duplicate delivery | Same command or same wake-up sent twice | Protocol, queue | 0, 1 |
| Slow consumer | Client stops reading; stream overflow; resume by cursor | Protocol | 1 |
| Resource exhaustion | No WorkerPool capacity; connection pool exhausted | Host, DB | 3 |

### Crash matrix (to be derived, not guessed)

The engine is not built, so the list of crash points below is derived from ADR 0002 and is a starting point, not a specification. Each
row is one transaction boundary and becomes one Tier 0 test, plus one Tier 2 test where a real kill adds something:

| Boundary | What must hold after recovery |
|---|---|
| After claim (epoch issued), before the decision | A new epoch takes over; the old one cannot commit |
| After the decision commit (intent recorded), before dispatch | The intent is dispatched once, under the same key |
| After dispatch (the provider may have committed), before the result is recorded. This is PRD acceptance scenario 6 | The Operation is not re-dispatched; after the deadline it becomes `UNKNOWN`; reconciliation finds the effect by its stable key; no second effect |
| After the result is recorded, before the wake-up is consumed | The execution progresses; the fact is not lost |
| After a fact is recorded while a decision is in flight | The decision is discarded and re-evaluated (`fact_seq` mismatch) |
| Stale epoch retries a commit it already made | `ALREADY_COMMITTED`, not `STALE_EPOCH` |

## 4. Injection mechanisms

Prefer the lowest tier that can reach the fault. Higher tiers are slower and less reproducible.

### Tier 0: decorators on existing seams (in-process, test code only)

A wrapper around the store, host adapter, agent port, `transport.Conn` or `Clock` interface, written in a `_test.go` file or a shared
`testsupport` package. It counts calls and, on a chosen call, does one of:

| Mode | Effect | Models |
|---|---|---|
| `before` | The call is not executed; an error is returned | Crash before the transaction |
| `after` | The call is executed, then an error is returned | Lost response, ambiguous commit at the interface level |
| `stall` | The call blocks until the context ends | Hung dependency, lease expiry |
| `error` | A fixed error (serialization failure, `55P03`) | Infrastructure failure vs business failure |

- Write each scenario once, against the store and provider interfaces, so it runs on the in-memory store, the Postgres store and the
  deterministic local provider (PRD acceptance scenario 7), the way `protocol/server/storetest` already runs one suite on both stores.
- A "crash" in this tier means the step stops and the engine instance is **rebuilt from the database**, which is what a restart does.
  In-process state in the old instance is dropped. It is not a process death; Tier 2 covers that.
- Keep the decision logic free of I/O (state and facts in, decision out). It can then be tested with random event sequences and no fault
  mechanism at all, and the decorators only need to cover the commit boundaries.

### Tier 1: network, database and time

- **Proxy.** A shared test helper, extracted from `chaosProxy` in
  [resilience_integration_test.go](../../runtime/dataplane/conversations/postgres/resilience_integration_test.go), with `cut`, `latency`,
  `blackhole` (accept, never answer) and `reset`, plus a **one-way cut**: forward the client's bytes, drop the server's reply. The Tier 0
  `after` mode covers the logical ambiguous commit (the transaction is durable, the caller gets an error). The one-way cut covers what a
  wrapper cannot: how the real driver, pool and store classify a connection lost during `COMMIT`, which must be a retryable infrastructure
  error, never a rejection (see [learnings-dbos-postgres.md](learnings-dbos-postgres.md)). Triggering on `COMMIT` needs a small reader for
  the Postgres wire protocol (or a trigger by byte count); how the driver sends `COMMIT` has to be checked first.
- **Postgres-level faults, set up from a second session in a test schema** (never in a migration):
  - a deferred constraint trigger that raises at `COMMIT`, to test a failed commit at the real transaction boundary;
  - `pg_terminate_backend` on the engine's session, to kill a connection mid-transaction;
  - a second session holding a row lock, to force `lock_timeout` (`55P03`).
  These need the owner role in the test schema, which `pgtest` already provides (`Schema.Admin` is the superuser URL); not yet tried
  against the RLS roles (`robotelos_app`, `robotelos_worker`).
- **Time.** Fake clocks through an injected `Clock` interface where a time-based rule matters (lease expiry, retry backoff). Use
  `testing/synctest` (standard library; present in the pinned Go 1.27.4 toolchain, checked with `go doc testing/synctest`) for code that
  only waits on timers and goroutines. Its documentation says to avoid the network and external processes in a bubble, so tests that
  touch real sockets or Postgres stay on the proxy.

### Tier 2: real process and container faults (integration tag)

- **Kill at an observed state.** Run the engine or worker as a subprocess (`os/exec`). The test waits for a journal row, receipt or turn
  state that marks the boundary, then sends `SIGKILL`. Timing comes from the data, so no code inside the engine is needed.
  `TestAgentTurnSurvivesAWorkerCrash` currently calls `srv.Close()`, which is a clean shutdown, not a crash; the subprocess variant is the
  honest version of the same test.
- **Zombie worker.** `SIGSTOP` a worker holding a lease, wait past the lease, let a second worker take over and commit, then `SIGCONT`
  the first. It must not commit a decision (stale epoch), and facts it recorded after waking must still be accepted (ADR 0002 decision 4).
- **Postgres faults.** Stop, kill and restart the Postgres container through Testcontainers, keeping the host port stable (the DBOS
  "chaos monkey" pattern, see [learnings-dbos-postgres.md](learnings-dbos-postgres.md)). Pause (`docker pause`) simulates a hung database
  without closing connections, which is a different failure from a cut.
- **Network faults between processes.** Toxiproxy (section 7) or the Tier 1 proxy in front of the subprocess.

### Tier 3: cluster faults (opt-in, Kubernetes)

- Chaos Mesh in a dedicated kind cluster for the Substrate crash matrix (Phase E in `features/durable-substrate-slice.md`): PodChaos on the
  coordinator, actor host and WorkerPool; NetworkChaos between engine, Postgres and the Substrate gateway; IOChaos on the Postgres pod;
  TimeChaos for clock skew.
- Runs only against a cluster the test owns. It never runs against the shared `ate-system` cluster without an explicit decision, and it
  is never part of `make check`.

### What we avoid, and when a hook is still justified

- **Runtime failpoint calls in shipped code** (a `Faults` interface, or `pingcap/failpoint` markers): see section 2.
- **Runtime patching libraries** (such as `gomonkey`): they depend on compiler and inlining behavior and break across Go versions.
- **Chaos Mesh for logic faults:** random timing rarely hits a commit boundary. Use it for infrastructure faults only.
- **A hook is justified** only for a point inside a step that no interface, signal or database fault reaches (for example between writing
  a file and calling `fsync`). Then use a build-tagged pair: a production file with a no-op, and a file with `//go:build faulthooks` (tests need no tag of their own: Tier 2 tests use the `integration` tag) that
  replaces it, so release binaries contain no hook. Each use names the crash-matrix row that needs it in a comment.

## 5. Test tiers and where they run

| Tier | Command (proposed) | Runs in | Must be |
|---|---|---|---|
| Unit and Tier 0 | `make check` (`go test -race ./...`) | Every PR | Deterministic, under a second per test |
| Tier 1 (proxy, fake clock) | `go test -race ./...`, integration tag for Postgres faults | Every PR | Deterministic; no sleeps |
| Tier 2 (subprocess, container) | `make test-faults` (tag `integration`, Docker required; the `SIGSTOP` and `SIGKILL` process tests are not built on Windows) | Nightly and on demand | Seeded; failures keep artifacts |
| Tier 3 (Chaos Mesh) | `make test-chaos-k8s` (opt-in) | Manual, against a test cluster | Documented runbook; evidence bundle |

Each Tier 2 and Tier 3 test takes a seed. The seed, the fault schedule and the event journal are written to the test's output directory on
failure, so a failing run can be replayed.

## 6. Oracles: what to assert after a fault

A fault test passes when the invariants hold after recovery, not when the operation succeeded. Shared checks, written once and used by every
fault test:

1. **Journal shape.** Sequence numbers are contiguous from 1; no gaps and no duplicates per conversation.
2. **Exactly-once replies.** For each turn key, at most one reply event, and the turn is `done` once the reply is committed.
3. **Receipts.** A retried command returns the same disposition and event ids as the first attempt, including after an ambiguous commit.
4. **Operations (once ADR 0002 lands).** Every Operation is terminal or `UNKNOWN` with an open reconciliation wait; no two rows share an
   effect identity with different inputs; no execution completes while an `UNKNOWN` write is open.
5. **Fencing.** A commit with an older epoch is rejected unless it is a replay of its own receipt (`ALREADY_COMMITTED`).
6. **Isolation.** Each tenant's view is unchanged by another tenant's faults (existing pgTAP suite, rerun after a fault).
7. **Linearizability of command outcomes.** Record each client's invocations and responses (including timeouts and resets as "info", not
   failures), then check the history against a sequential model of the conversation with porcupine (section 7). This catches a
   duplicated command that both clients observe as accepted.

## 7. Go libraries

Licenses were checked against third-party listings, not the upstream `LICENSE` files, so each row needs a confirmation before its first
import. `scripts/dependency-licenses.ps1` allows only permissive licenses (Apache-2.0, BSD-2/3, ISC, MIT, 0BSD, Unlicense, Zlib); anything else
needs a recorded decision.

| Library | What it does | License (verified how) | Recommendation |
|---|---|---|---|
| `testing/synctest` (standard library) | Fake time and deterministic goroutine scheduling in a bubble | Go standard library | **Use** for Tier 1 timer and lease logic |
| `testing.F` fuzzing (standard library) | Coverage-guided fuzzing; already used in `protocol/` | Go standard library | **Use** for random operation sequences, with the oracles in section 6 |
| `testcontainers-go` (already a dependency) | Starts and stops containers, including Postgres | MIT (already in use) | **Use** for Tier 2 Postgres faults; add `Stop`/`Start` and `pause` helpers |
| `go.uber.org/goleak` | Fails a test that leaks goroutines | MIT (pkg.go.dev and licenses.dev listings; confirm with the license script before importing) | **Adopt** in integration tests for the engine, turn worker and proxy |
| `github.com/anishathalye/porcupine` | Linearizability checker over a recorded history with a sequential model | MIT (pkg.go.dev listing; `LICENSE.md` in the repo) | **Adopt in Phase 2** for section 6, item 7 |
| `github.com/Shopify/toxiproxy/v2` | TCP proxy with toxics (latency, bandwidth, timeout, reset, slicer); Go client in `.../v2/client`. The server is a separate process (`toxiproxy-server`) with an HTTP control API; no supported in-process server API was found | MIT (licenses.dev and aggregator listings) | **Maybe in Phase 2**, only if the in-house proxy lacks toxics we need; test-only, run as a container (`testcontainers-go` has a toxiproxy module) |
| `github.com/pingcap/failpoint` | Compile-time failpoints rewritten by `failpoint-ctl` | Apache-2.0 (multiple registries; PingCAP copyright per Debian review) | **Do not adopt.** Decorators and kill-at-state cover the matrix without a code generator or production markers. Snyk rates it inactive |
| `pgregory.net/rapid` | Property-based and state-machine testing | **MPL-2.0** (module page and Guix packaging); a third-party advisor marks it non-permissive | **Do not adopt without a decision.** It is outside the allowed list. `testing.F` with the oracles covers the same ground |
| Chaos Mesh (not a Go library) | Kubernetes fault injection (Tier 3) | Apache-2.0 (CNCF TOC proposal and project mirrors); CNCF Incubating since 2022-02-16 (CNCF blog); confirm the upstream `LICENSE` | **Adopt only for Tier 3**, as a test-cluster tool, not a Go dependency |

Not evaluated in this draft: fake-clock packages such as `benbjohnson/clock` (the in-house `Clock` interface is enough at the start).

## 8. Stabilizing the existing tests

The fault tests will only be useful if the tests are stable. Current tests show three sources of flakiness:

- **Sleeps and polls.** `TestAgentTurnSurvivesAWorkerCrash` ends with `time.Sleep(600 * time.Millisecond)` to show that a duplicate would
  appear, and `waitFor` polls with a deadline. Replace the sleep with a wait for an explicit condition (for example "the turn row is
  `done` and the journal has been read again at the same sequence") and keep one bounded poll as a fallback.
- **In-process close used as a crash.** `srv1.Close()` shuts down cleanly. Keep it as a unit-level test, and add the subprocess variant
  (Tier 2) so the crash case is actually tested.
- **Shared state between tests.** Schemas are per test (`newSchema`), which is good. Confirm that every integration test also runs under
  `goleak` so leaked goroutines from proxies and listeners fail the run.

CI today runs `go test -race -count=1 ./...` and the integration job (`.github/workflows/ci.yml`). Add a **flake job** that runs the
integration and fault packages with `-count=20` nightly and records failures, so a test that fails one run in twenty is found before it is
trusted. A test that is found flaky is fixed or quarantined with an issue; it is never simply retried.

## 9. Phases

| Phase | Work | Needs | Exit evidence |
|---|---|---|---|
| 0 (now, no new dependencies) | Extract the proxy into a stdlib-only package at the repository root (first `internal/faultnet`, now `faultkit/proxy`), and add the one-way cut. The location matters: `protocol` tests may not import `runtime` (enforced by `internal/architecture`) and `runtime/internal/...` is not visible outside `runtime`, so a package under either could not serve the Phase 2 protocol tests. Production code never imports it; add `goleak`; replace the worker-crash test's sleep; add a subprocess kill and a zombie-turn-worker test against the **existing** turn queue (lease, heartbeat, `ErrLeaseLost`); add an `after`-mode ambiguous-commit test on `Store.Update`; add the nightly flake job | Nothing new | The existing integration tests pass 20 times in a row in CI; the new tests fail when the lease check or the receipt lookup is removed (mutation check) |
| 1 (with the Execution engine slice) | Store decorators for each boundary in the crash matrix; the Phase 0 kill and zombie tests repeated for engine epochs; shared invariant checks in section 6. Consider a small model of fencing and `fact_seq` before the code is written | Engine slice behind interfaces | Every matrix row has a passing oracle; one bug found or a recorded "no bug found" |
| 2 (protocol and gateway) | **Amended 2026-11-17:** no `porcupine` for now. The sequential specification of a conversation's commands is a set of idempotent command ids, and the guarantees it would check (an acknowledged command is in every later snapshot, exactly once, and a snapshot's head never goes back) are checked directly in `faulttest`'s random scenario by a reader that snapshots while writers fail, at less cost than a dependency. Revisit when a richer model appears (ordering across participants, the approval state machine). Toxiproxy for resume tests if the in-house proxy lacks a toxic | Phase 1 harness | The reader check fails when an acknowledged command is not applied (mutation: report a failed commit as accepted: it fails at once) |
| 3 (Substrate) | Chaos Mesh on a local kind cluster for the Phase E crash matrix (E2 to E6); first, a `make` target that brings up kind and runs the existing Kubernetes tests locally | kind running Substrate locally (not yet verified), Chaos Mesh installed in that cluster | Runbook and evidence bundle, per `features/durable-substrate-slice.md` |

**Phase 0 status (2026-11-17).** Built:
- `faultkit/proxy` (first built as `internal/faultnet`): cut, latency, one-way reply drop, and a one-shot cut triggered by a client statement (`CutAfterClientBytes("commit", ...)`); tested, under `goleak`.
- The Postgres chaos test uses it and no longer shares one `rand.Rand` between goroutines (a data race `-race` found).
- The worker-crash test no longer sleeps.
- `protocol/e2e/ambiguous_commit_test.go`: Tier 0 `after` mode on `Store.Update`.
- `process_faults_integration_test.go`: a real worker process killed with `SIGKILL` (`TestTurnSurvivesASigkilledWorkerProcess`); a real worker frozen with `SIGSTOP` past its lease whose late commit must be rejected (`TestFrozenWorkerCannotCommitAfterItsLeaseIsTaken`); a `COMMIT` lost on the wire between the store and Postgres (`TestCommitLostOnTheWireDoesNotDuplicateTheCommand`).
- `.github/workflows/flake.yml`: nightly, `-count=20`.

Mutation checks done (each change reverted afterwards): with the owner check removed from `CompleteTurn` the zombie test fails with two replies; with expired leases never claimable the `SIGKILL` test times out waiting for the reply; with the receipt lookup in `protocol/server/commands.go` disabled, the store-wrapper test fails with two messages in the journal and the lost-`COMMIT` test fails (it times out in its retry).
Also built: database-side faults in `pgfaults_integration_test.go` (a deferred constraint trigger that refuses `COMMIT`, after which nothing of the transaction remains and the retry is applied once; `pg_terminate_backend` of the engine's connections while clients write); failure evidence (`keepEvidence`: seed, journal and turns, written to `t.ArtifactDir()` and uploaded by the flake workflow, whose `upload-artifact` version was not checked against this repository's pinning style); `make test-faults`; `goleak`'s licence read from the module cache (MIT). `proxy.DropRepliesFor` (a fault that ends by itself) and `Proxy.Active()` (a fault test waits for `false` before asserting invariants, like Chaos Mesh's `AllRecovered`); `goleak` runs for the whole `protocol/e2e` and Postgres integration suites (it found test clients that were never closed in `protocol/e2e`, now closed).
The zombie worker's heartbeat is made blind in the child (a test-only store wrapper), because otherwise the server cancels the late commit itself and the test would not reach the owner check.

**Store fault scenarios (2026-11-17).** `protocol/server/faulttest` is the fault companion of `storetest`: `faulttest.Store` decorates any
`store.Store` (modes `Before`, `After`, `Stall`; ops update, create, claim, extend, release), `faulttest.Run(t, newStore)` runs four scenarios on a
real server over the store you give it (ambiguous command commit, ambiguous turn-result commit, refused command, seeded random faults, with
`FAULTKIT_SEED` to replay), and `faulttest.CheckJournal` is the shared oracle (contiguous sequence, no duplicate event or command, expected
outcome count). It runs on the in-memory store (`memstore_test.go`) and on Postgres (`TestFaultScenarios`). The earlier memory-only e2e test was
removed: a scenario that only the in-memory store runs proves little. Mutation checks: with the receipt lookup disabled, the ambiguous-command
and random scenarios fail on both stores; with `CompleteTurn` dropped from the turn commit, the turn-result scenario fails on both stores
(two replies).

**Lease timing under a fake clock (2026-11-17).** `protocol/server/lease_time_test.go` runs the turn lease in a `testing/synctest` bubble, so half a minute of lease and four minutes of turn cost no real time: a live worker keeps its turn with heartbeats while a second worker polls for eight lease periods (it never takes it), and a stopped worker loses its turn after its lease and not before, with one reply. No `Clock` seam was needed: the in-memory store reads `time.Now`, which the bubble replaces. Mutation checks: with the heartbeat's `ExtendLease` removed, the first test fails (the rival takes the turn); with expired leases never reclaimed, the second fails. The bubble cannot reach PostgreSQL, which decides expiry with the database clock; those cases stay in the integration tests. A turn may not run past 5 minutes (the server's limit), which bounds the test.

Still open: the section 14 SDK decisions, Phase 1 to 3. The nightly workflow also runs once on a pull request that changes it (count 2), and `upload-artifact` is pinned to `v7.0.2`, the latest release. The
process tests are not built on Windows (`SIGSTOP`); they passed 20 repeats of all five process and database-side tests (100 runs, 324 s) locally.

**Phase 1 status (2026-11-17).** The engine of ADR 0002 is in `runtime/dataplane/engine` (epochs, `progress_version`, `fact_seq`, Operations with
intent before dispatch and `UNKNOWN` resolved by evidence). It has crash hooks (`Hooks.AfterIntent`, `Hooks.AfterDispatch`, nil in production) and
`runtime/internal/scenarios` already covers three single-crash rows with them (S1: after the intent, after the dispatch, during planning).
`runtime/internal/scenarios/fault_test.go` adds the rows those cannot show, against PostgreSQL:

| Crash-matrix row | Test | What it proves |
|---|---|---|
| Frozen engine wakes after its lease was taken | `TestEngineFrozenPastItsLeaseIsFenced` | the stale epoch's commit is refused; a finished Operation stays finished; no third send |
| Fact arrives while a decision is made | `TestDecisionOnSupersededFactsIsMadeAgain` | the commit is refused, the decision is made again; a non-retry-safe unknown Operation pauses and is never sent again |
| Dispatch mark committed, acknowledgement lost | `TestLostAcknowledgementOfTheDispatchMark` | no blind send; the next epoch asks for evidence, finds none, sends once |
| Result committed, acknowledgement lost | `TestLostAcknowledgementOfTheRecordedResult` | the durable result is found; nothing is sent again |
| Intent commit refused by the database | `TestRefusedCommitOfTheIntentLeavesNothingAndIsRetried` | nothing remains and nothing is sent; the retry creates the Operation once |
| Sessions terminated mid-run | `TestEngineConnectionsTerminatedDuringARun` | the run ends once |
| Real process killed after the effect | `TestEngineProcessKilledAfterTheProviderActed` | the evidence is found in the shared provider; the provider is called once |
| Whole process frozen (`SIGSTOP`), run finished by another, process resumed | `TestEngineProcessFrozenThenResumed` | the resumed process changes nothing: same epoch, same `fact_seq`, one invocation, one booking |
| Two engines poll the claim query | `TestTwoEnginesPollingTheSameRuns` (8 runs) and `TestIdleEngineDoesNotTakeARunThatIsBeingWorkedOn` (1 run, long lease) | every run is claimed by one engine at a time and each effect happens once; an idle engine never takes a leased run |

Mutation checks (by text pattern, each reverted): without the epoch fence in `commit` the zombie test fails; without the `progress_version`/`fact_seq`
check the stale-decision test fails; without the evidence lookup in `reconcile`, the zombie, stale-decision and real-kill tests fail; without the
state guard on recording a result, the frozen-process test fails (the resumed process bumps `fact_seq`); without the lease check in the claim
query, the idle-engine test fails 3 times in 3. The 8-run test alone did not catch that mutation reliably (both engines are usually busy with other
runs), which is why the one-run test exists.

On the hooks: section 2 says production code should carry no fault hooks. The engine's two hooks are an exception that already existed. They are what
lets a test stop the engine exactly between two transactions, and the Phase 1 tests use them only for the single crash before the zombie runs. The
remaining boundaries are reached without hooks (a provider that blocks, a proxy in front of the database, a trigger, session termination, a real
kill). Whether to keep the hooks or replace the last uses by those means is a decision for the engine's owner.

Not covered yet: several Operations in flight, and timers and waits (the engine has none yet; see section 16).

**The engine's invariants (oracle).** `runtime/internal/scenarios/engine_oracle_test.go` is the engine's counterpart of `faulttest.CheckJournal`. A rig starts it with
every test (`watchEngine`), and the scenario world of `scenario_test.go` too, so a new scenario is checked without writing the rules again:
- *Snapshot rules* (`engineViolations`, checked at the end of the test): a paused run has a reason; a completed run has no wake-up, only succeeded Operations (progress lines
  excepted) and an ACHIEVED goal; goal and plan come together; an owner comes with a lease; `fact_seq` is at least the number of succeeded Operations; no Operation was
  dispatched by a later epoch than the run's; a succeeded Operation has a result, a digest and at least one attempt; a DISPATCHING one has an epoch; the idempotency key is
  `run_id/op_key`; every fact comes from a succeeded Operation.
- *History rules* (the watcher, polling every 5 ms): epochs, `progress_version`, `fact_seq` and attempts never go back; a completed run never changes again; a succeeded
  Operation never changes again.
- The oracle is tested by corrupting a finished run in 13 ways and requiring each to be named, and a mutation that no other test sees (a result recorded without its digest)
  is caught by it, also in the older S1 scenarios. All existing engine scenarios pass under it.
- A finding on the way: when an engine's context ends just after a run completes, `process` returns from `load` without releasing the claim, so the row can keep its lease
  until it expires. That is safe (the lease is the liveness mechanism) and the owner/lease rule accounts for it.

A mutation check is part of each phase: remove the protection on purpose (the dedupe, the fence check, the `UNKNOWN` branch) and confirm the
fault test fails. A fault test that passes against broken code tests nothing.

## 10. Decisions

Decided by the project owner on 2026-11-17:

1. **`pgregory.net/rapid` (MPL-2.0): do not use.** The permissive-only rule stays; `testing.F` with the section 6 oracles covers the need.
2. **Chaos Mesh: use it, on a dedicated kind cluster owned by the test runner**, on the condition that the Kubernetes tests can also run
   locally with kind. Until local kind runs work, Tier 3 stays a plan. It never targets the shared `ate-system` cluster.
3. **Privileged chaos daemon: accepted for local test clusters.** Start using Chaos Mesh in local kind runs first; any shared or CI
   cluster needs its own decision.
4. **Toxiproxy: later**, at Phase 2, once the in-house proxy shows which toxics it lacks.
5. **Build-tagged hooks: accepted** only where no seam reaches the point, with a comment per use naming the crash-matrix row.

## 11. What this strategy does not do

- It does not make the engine correct; it checks whether the engine's stated invariants survive the faults we inject.
- It does not replace the protocol conformance suite, the pgTAP tests or the Substrate e2e test. It runs alongside them.
- It does not claim exactly-once effects. Where a fault leaves an outcome unknown, the test expects `UNKNOWN` and a reconciliation path.

## 12. What Chaos Mesh teaches us (from its documentation)

Read: [run a chaos experiment](https://chaos-mesh.org/docs/run-a-chaos-experiment/), [inspect chaos experiments](https://chaos-mesh.org/docs/inspect-chaos-experiments/), [workflows](https://chaos-mesh.org/docs/create-chaos-mesh-workflow/) and the documentation index (Dashboard, Schedule, StatusCheck). The Dashboard page itself returned 404, so Dashboard facts come from the index only.

| Chaos Mesh idea | What we take |
|---|---|
| An experiment is a declarative YAML resource (`kind`, `selector`, `mode`, `action`, `duration`); the spec cannot be edited after creation | A fault scenario is data: seed, fault schedule and target, written to the run's output and replayable. A failing nightly run is reproduced from its record, not from memory |
| Faults have a deadline (`duration`); omit it and the fault stays until someone pauses or deletes it, which the docs flag as needing oversight | Every `faultnet` fault needs a bound. `Cut` has one; `DropReplies` and `SetLatency` do not (they end with the test). Add an optional auto-heal deadline so a forgotten fault cannot outlive its step |
| One-shot faults (`pod-kill`, `container-kill`) ignore pause and duration | Classify our faults the same way: one-shot (kill, `CutAfterClientBytes`) and sustained (latency, drop replies). One-shot faults need no recovery step, sustained ones do |
| Status conditions `Selected`, `AllInjected`, `AllRecovered`; a long "Injecting" step means the selector matched nothing | A fault test must prove the fault happened (`Triggered() == 1`, as the new tests assert) and was recovered, **before** it checks invariants. A test whose fault never fired must fail, not pass |
| Workflows: serial and parallel nodes, per-node `deadline`, `StatusCheck` nodes, `abortWithStatusCheck` | Compose scenarios from steps (inject, wait, recover, check). The section 6 oracles are our status checks; a violated oracle aborts the run and keeps the evidence |
| Event timeline per experiment (`kubectl describe` Events; Dashboard shows only the main phase, details via `kubectl`) | Each run writes one timeline: faults injected and recovered, turn claims and lease losses, journal commits. Keep it as a test artifact on failure |
| Chaos Dashboard: web UI and HTTP API to design, run, pause and archive experiments; RBAC; admission webhooks validate resources | We should not build a dashboard. We already have OpenTelemetry (see [observability.md](observability.md)) and a Grafana stack for `make test-telemetry`. Emit faults as span events or annotations and chart the nightly job's pass rate and seeds there. Revisit only if people need to start experiments by hand |
| Selectors by namespace and label limit the blast radius; the daemon is privileged by default | Matches decisions 2 and 3: a dedicated kind cluster, targets chosen by label, nothing near shared clusters |

## 13. Is there something comparable for Go projects?

Nothing combines everything Chaos Mesh does for Go processes. The pieces are separate. This is based on one search and the documentation read above, not on trying the tools; licenses and maintenance need checking before any adoption.

| Need | Option | Fit |
|---|---|---|
| Cluster faults on Kubernetes | Litmus (CNCF, Apache-2.0 per the search) | Same class as Chaos Mesh. No reason to run both |
| Container faults without Kubernetes | Pumba (Docker containers, Apache-2.0 per a secondary listing) | Worth a look for local Docker-only runs, since decision 2 depends on kind working locally. Testcontainers already covers stop, kill and pause |
| Network faults | Toxiproxy (MIT), `faultkit/proxy` | Decision 4: Toxiproxy later |
| In-process fault wrappers for Go | `ag4r/chaotic` (wraps `http.RoundTripper`, `database/sql`, gRPC interceptors), `rom8726/chaoskit` (build-tagged failpoints, Toxiproxy integration) | Small projects, maturity unknown. Their approach is the one section 2 rejects (code in production paths), apart from wrappers around interfaces |
| Failpoints | `pingcap/failpoint`; etcd's `gofail` (not researched) | Section 2 and decision 5 |
| History checking | `porcupine` | Phase 2 |
| Deterministic simulation (FoundationDB style, Antithesis) | Not researched | Possible later for the engine's decision logic if it is written as pure state transitions |

The practical answer: the Go equivalent of "run a chaos experiment and inspect it" is a small harness of our own (processes, signals, a proxy, containers) plus the oracles, which is what this strategy builds; Chaos Mesh is added only for Kubernetes-level faults.

## 14. A reusable fault-injection SDK

Decided by the project owner on 2026-11-17: build it as proposed. Built the same day, as follows.

The pieces built in Phase 0 are not specific to one test. Someone who writes a store, a transport, or an agent on Robotelos needs to show that it
survives a lost acknowledgement or a killed worker. [sdk-strategy.md](sdk-strategy.md) names two homes: the Test SDK
(`protocol/protocoltest`) and the Conformance SDK. Three layers, so the generic part has no Robotelos dependency:

| Layer | Content | Depends on |
|---|---|---|
| `faultkit` (top level, standard library only; `internal/architecture` enforces both) | `proxy`: the TCP proxy (was `internal/faultnet`). `proc`: run the test binary as a child worker with `Kill`, `Stop`, `Continue`, `Send`, `Expect` (not `Stop` and `Continue` on Windows). `wait`: `Eventually` and `Consistently`. `record`: `Seed` (`FAULTKIT_SEED` replays) and `KeepOnFailure` (evidence in the artifact directory) | nothing of ours |
| Robotelos adapters (in `protocol`) | `protocol/server/faulttest`: `Store`, a decorator over `store.Store` (modes `Before`, `After`, `Stall`), the scenarios `Run(t, newStore)` and the `CheckJournal` oracle. `protocoltest.WithFaults()` and `Env.Faults()`: an application test breaks its own store | `faultkit/record`, `protocol/server/store` |
| Fault scenarios | `faulttest.Run` is the contract a new store must pass; it runs on the in-memory store and on Postgres. `protocol/conformance` has two more, seen by an application through the friendly client (`AmbiguousCommitIsAppliedOnce`, `RefusedCommandIsRetriedAndAppliedOnce`): they run when the target sets `Target.Faults` (a `faulttest.Store` under the server) and are skipped otherwise. `Target.Faults` is an interface (`LoseNextCommitAck`, `RefuseNextCommands`, `Fired`), so each target breaks its storage its own way: the in-memory server wraps its store (`faulttest.Store`), and the Postgres gateway reaches the database through `faultkit/proxy` (a lost acknowledgement is a connection cut right after the client's `COMMIT` is forwarded; a refusal is a short cut), so the gateway carries no fault code. They run on the in-memory server, the four transport bindings and the Postgres gateway over WebSocket and gRPC. Mutation check: with the receipt lookup disabled, `AmbiguousCommitIsAppliedOnce` fails on all five in-memory targets and on the Postgres gateway over both transports (`RefusedCommand...` is protected by atomicity, not receipts, and does not fail) | adapters |

Decisions: (1) top-level `faultkit`, with the architecture test forbidding any import of ours and any third-party import except `goleak` in its
tests. (2) **Public but experimental**: the package documentation says names and signatures may change until the engine's fault tests exist
(Phase 1); this replaces "internal first". (3) The process helper re-executes the test binary (Go workers only); a worker in another language or a
container needs another `proc`, later.

Traps found while building the conformance scenarios: counting copies right after the agent's reply misses a duplicate that commits later, so the scenarios send a barrier message and wait for its own answer (`Ask` returns the first message by anyone, which can be the earlier reply); and a mutation by line number silently stopped working after a rebase, so mutations are made by text pattern.

A trap found while building `protocoltest.WithFaults`: `protocoltest.WithFaults` needs a slow agent in a test that arms a fault on the next update, or the agent's reply commit
takes the fault instead of the command. The test uses `mockagent.Agent{Delay: time.Hour}` for that reason, and a mutation check (receipt lookup disabled)
confirms it fails when the protection is gone.

## 15. Chaos Mesh is already in a local kind cluster (found 2026-11-17)

Another session (branch `claude/robotelos-go-prd-plan-review-c5ae6c`, not merged) has built part of Phase 3 for the fleet sync, and Chaos Mesh is running in
`kind-robotelos-nonprod`:

- `scripts/k8s-e2e.sh chaos` installs Chaos Mesh 2.8.8 from the official chart into the `chaos-mesh` namespace (dashboard off, containerd socket set for
  kind). Observed: 3 controller managers, the daemon and the DNS server running, 23 `chaos-mesh.org` CRDs.
- `make k8s-chaos-up` and `make test-k8s-chaos` bring the clusters up and run `TestChaosFleetSyncSurvivesNetworkAndPodFaults` (build tags `integration k8se2e`):
  the fleet agent runs as a pod and Chaos Mesh cuts, slows and kills what lies between it and the control plane on the host. `platformtest/k8s/chaos.go`
  holds the helpers.

So decision 2's condition (Kubernetes tests run locally with kind) is met for that subsystem, and Phase 3 does not need its own install: reuse that script and
those helpers once the branch is merged. What it does not cover is this strategy's original Phase 3 target, the Substrate crash matrix (E2 to E6), which
needs Substrate on the cluster; the engine and the Postgres tests do not run in Kubernetes yet, so Chaos Mesh would have nothing of the durability layer to
attack. Two things to settle when that changes: the existing setup uses the shared local clusters `robotelos-nonprod` and `robotelos-prod` rather than a dedicated
one (decision 2 asked for a dedicated cluster owned by the test runner; for local kind clusters that is a small difference), and the `kubectl` context of a
developer's machine may point at a real cluster (here `dot-np`, an EKS cluster), so every command must name its `--context kind-...`.

## 16. Checklist for engine features that are not built yet

The engine does one Operation at a time and has no timers, waits or interactions (`engine/types.go`: they "come with the scenarios that need them"). A test written
before the feature would fix a guess, so these are the questions to turn into tests **together with** each feature, using `faultRig`, `engineViolations` and the
watcher. Extend the oracle first: a rule it cannot state is a rule nobody will notice breaking.

**Timers (a run that sleeps until a time)**
- A timer fires exactly once when the engine dies before, during or after the commit that fires it (kill at each point, as for an Operation).
- A timer set by one epoch is still due, neither earlier nor later, under the next epoch; it is durable, not in memory.
- Time is the database's (`now()` in the claim query). A skewed engine host must change nothing: check with Chaos Mesh `TimeChaos` once Phase 3 runs there, and with `UPDATE ... wake_at` in the past or future in a PostgreSQL test for the rest.
- Many timers due at once: each fires once, spread over the engines that poll (extends `TestTwoEnginesPollingTheSameRuns`).
- Cancel while the timer sleeps, and the timer firing after the cancel: nothing happens.
- Oracle rule to add: a RUNNING run with no `wake_at` and no open wait is stuck (a liveness rule, which the engine has no way to state today).

**Waits and interactions (a run that waits for a person or a provider)**
- The answer arrives while no engine runs: the run wakes after the restart and continues once.
- The answer arrives while a decision is being made: `fact_seq` discards the decision (extends `TestDecisionOnSupersededFactsIsMadeAgain`).
- The same answer twice, a late answer after cancel or expiry, an answer for a run another account owns: one answer wins, the rest are refused.
- While a run waits it holds no lease: an engine crash during the wait loses nothing, and no engine is occupied by a sleeping run.
- A lost wake-up (the notification, not the data): the poll still wakes the run.

**Several Operations in flight**
- Crash with two Operations dispatched: each is resolved on its own evidence; an UNKNOWN one does not hide the other's result.
- Two results recorded at once: both facts are recorded, in a defined order, and a decision computed between them is discarded.
- Idempotency keys are distinct per Operation and stable per Operation across epochs (the oracle already checks the form).
- The frozen-engine and real-kill tests with two Operations: the new epoch sends only what was not sent.

**Harness stream** (when it exists): a stream cut mid-step, resumed from `(last_op_key, chain)`, repeats nothing and loses nothing (ADR 0002 decision 8); the existing proxy (`faultkit/proxy`) and `proc` apply unchanged.


<!-- file: docs/architecture/observability.md -->

# Observability with OpenTelemetry

> Status: IMPLEMENTED | 2026-11-25 | Built, by its own status line; verified by existence: `otelsetup`, `runtime/internal/obs`. The SDK setup package is `otelsetup` (the text first named `runtime/internal/telemetry`; corrected). The engine, agent, model and inspection table was compared with the metric names registered in the code; the other tables were not compared instrument by instrument. Token usage per call (roles of the goal path and `react`) is built as `robotelos.model.tokens`; the histogram and ledger column for it and the trace shape of a run are decided and not built, see "Decided, not built". Metrics of model runs: `docs/architecture/measurement-design.md`. Path pinned by two migrations.

Status when written: **built**, 2026-11-13 (ADR 0006 records the API-in-core decision). The catalog below is what the code emits, with the deviations listed under "What differs from the first proposal". The engine metrics wait for slice 6. **Since then (checked 2026-11-25):** the engine metrics are built; they are the table "The execution engine, the agent and the model calls" below, and every metric name registered in `runtime/internal/{engine,goalagent,models,inspect}` is in that table.

Robotelos emits logs, metrics and traces through OpenTelemetry (OTel) and nothing else. The PRD asks for structured observability and OTel where tracing crosses process or provider boundaries (PRD section on observability); this makes it the one way.

## Principles

1. **Libraries use the OTel API, never the SDK.** `protocol`, the server, the client and the stores call `go.opentelemetry.io/otel` (metric, trace). Without an SDK these calls do nothing and cost almost nothing, so an SDK user who does not care is not charged. Only the processes (`runtime/cmd/*`) install the SDK and exporters.
2. **Standard configuration.** The deployment configures export with the standard `OTEL_*` variables (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME`, `OTEL_TRACES_SAMPLER`, `OTEL_SDK_DISABLED`, `OTEL_RESOURCE_ATTRIBUTES`). Robotelos adds none of its own, except what OTel cannot say.
3. **No content, no secrets.** No message text, tool arguments, tokens, JWTs or external identifiers in any span, metric or log. Ids (conversation, participant, turn) may appear in traces and logs, never as metric attributes.
4. **Bounded metric attributes.** Every attribute value comes from a small closed set (transport, operation, command type, disposition, error code, agent id from the server's configuration). Account, conversation and participant are never metric attributes: a tenant dimension is an opt-in view, off by default, because its cardinality is unbounded. Per-tenant questions are answered with traces and logs, linked by exemplars.
5. **Semantic conventions first.** Use OTel names where one exists (`db.client.*`, `rpc.*`, `http.server.*`, `service.*`, `error.type`); `robotelos.*` only for what is ours. Durations in seconds (`s`), sizes in bytes (`By`), counts as `{unit}`.
6. **A metric must answer a question someone asks at 3 a.m.** Each entry below says which.

## Metrics

Instruments are created once per process from a `Meter` named `github.com/robotelos/robotelos/protocol` (server, client) or `.../runtime` (stores, workers). Histograms use explicit bucket boundaries suited to the quantity (given per row when they differ from the default `0.005 … 10 s`).

### Connections and transport (gateway)

| Metric | Type, unit | Attributes | Question it answers |
|---|---|---|---|
| `robotelos.connections.active` | UpDownCounter `{connection}` | `transport` (ws, grpc, sse) | How many clients are connected, per transport? |
| `robotelos.connections` | Counter `{connection}` | `transport`, `result` (accepted, unauthenticated, draining) | Are clients being refused, and why? |
| `robotelos.auth.requests` | Counter `{request}` | `transport`, `provider` (static, jwt), `result` (ok, denied, error) | Is the identity provider down (`error`) or are tokens bad (`denied`)? |
| `robotelos.subscriptions.active` | UpDownCounter `{subscription}` | none | How many live conversation streams are open? |
| `robotelos.transport.bytes` | Counter `By` | `transport`, `direction` (in, out) | Traffic volume and cost. |

### Requests and commands (server)

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.request.duration` | Histogram `s` | `op` (initialize, command, subscribe, read_after, get_receipt, unsubscribe, refresh_auth), `result` (ok, error), `error.type` (the protocol error code) | Latency and error rate per operation. The main SLI. |
| `robotelos.commands` | Counter `{command}` | `command.type` (create_conversation, submit_message, answer_obligation, update_participant), `disposition` (ACCEPTED, REJECTED, CONFLICT, STALE), `error.type` | What do clients ask for, and what is refused? |
| `robotelos.commands.replayed` | Counter `{command}` | `command.type` | How often is a retry answered from a saved receipt? A jump means clients are retrying (network or overload). |
| `robotelos.request.size` | Histogram `By` | `op` | Are messages near the size limit? Buckets 256 B … 1 MiB. |

### Journal and streams

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.journal.events` | Counter `{event}` | `event.type` (conversation, participant, message, outcome, obligation, surface) | Write volume by kind. |
| `robotelos.stream.frames` | Counter `{frame}` | `transport` | Delivery volume. |
| `robotelos.stream.delivery.lag` | Histogram `s` | `transport` | **Freshness:** time from an event's `created_at` to being written to a stream. The user-visible "is chat live" signal. |
| `robotelos.stream.resnapshots` | Counter `{resnapshot}` | `reason` (cursor_expired, removed, gap) | Are clients falling behind or losing their cursor? |
| `robotelos.sessions.drained` | Counter `{session}` | none | How many streams a shutdown ended. |

### Store (PostgreSQL)

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.store.operation.duration` | Histogram `s` | `operation` (update, create, view, claim_turn, extend_lease), `outcome` (ok, error) | Where does request time go? |
| `robotelos.store.lock.wait` | Histogram `s` | none | How long do commands wait for the conversation lock? Rising means hot conversations. |
| `robotelos.store.errors` | Counter `{error}` | `kind` (lock_timeout, connection, serialization, other) | Is the database failing, or only contended? |
| `db.client.connection.count` | UpDownCounter `{connection}` | `db.client.connection.pool.name` (app, worker), `db.client.connection.state` (idle, used) | Pool saturation. From `sql.DBStats`. |
| `db.client.connection.wait_time` | Histogram `s` | pool name | Time spent waiting for a connection. |
| `robotelos.listen.wakeups` | Counter `{wakeup}` | `source` (notify, poll) | Is LISTEN/NOTIFY working, or are replicas surviving on the poll fallback? |

### Agent turns (the queue)

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.turn.queue.depth` | ObservableGauge `{turn}` | `state` (queued, running) | How much work is waiting? Read every 15 s by one query per process. |
| `robotelos.turn.queue.oldest_age` | ObservableGauge `s` | none | **The turn SLO signal:** how long has the oldest queued turn waited? |
| `robotelos.turn.wait` | Histogram `s` | `agent.id` | Enqueue to claim. Capacity and wake-up latency. |
| `robotelos.turn.duration` | Histogram `s` | `agent.id`, `outcome` (ok, failed, abandoned, lease_lost), buckets 0.05 … 120 s | How long do agents take, and how do turns end? |
| `robotelos.turn.claims` | Counter `{claim}` | `agent.id`, `attempt` (first, retry) | Retries mean crashes or lease expiry. |
| `robotelos.turn.dead_lettered` | Counter `{turn}` | `agent.id` | Turns that ended as failed after all attempts. Alert on any. |
| `robotelos.turn.lease_lost` | Counter `{event}` | none | Workers losing ownership: slow commits or short leases. |
| `robotelos.turn.faults` | Counter `{fault}` | `agent.id`, `reason` (panic, timeout, unavailable, server_panic) | Agent code that panicked or ran past its time limit (the turn ends as failed), an agent that said it is unavailable (`ErrAgentUnavailable`: the turn is given back to the queue and tried again after the worker's backoff), and server panics while running a turn (the turn is retried after its lease). Alert on any panic. |
| `robotelos.session.expired` | Counter `{connection}` | `transport` | Connections closed because their token expired and was not refreshed in time. A steady rate means clients do not call `refresh_auth`. |
| `robotelos.session.auth_refreshes` | Counter `{request}` | `result` (ok, refused, other_principal, malformed, unsupported) | `refresh_auth` requests. Refused ones are expiring tokens that the identity provider no longer accepts. |
| `robotelos.limit.rejected` | Counter `{request}` | `reason` (connections, subscriptions, commands) | A connection, subscription or command refused because a principal reached its limit. A steady count means the limit is too tight or a client misbehaves |
| `robotelos.feeds.active` | UpDownCounter `{feed}` | none | Conversation feeds in this process: one reader of the journal per followed conversation, kept for a second after its last follower. Follows the number of followed conversations, not of followers |
| `robotelos.feed.fallbacks` | Counter `{subscription}` | `reason` (overflow, gap, stopped) | Subscriptions that left the feed and read the journal themselves: overflow means its queue was full because the client reads slowly; gap, that it missed an event; stopped, that the feed ended. Nobody is disconnected for it. A steady count of overflow means clients that cannot keep up |
| `robotelos.workers.active` | UpDownCounter `{worker}` | none | Busy workers against `Workers`. |
| `robotelos.turn.model.calls` | Histogram `{call}` | `agent.id`, `outcome`, buckets 0 … 30 | Can a turn do with fewer model calls? Failed calls count. |
| `robotelos.turn.model.tokens` | Histogram `{token}` | `agent.id`, `outcome`, buckets 0 … 128000 | Can a turn do with fewer tokens? Input and output of the successful calls; per direction and role see `robotelos.model.tokens`. |

### Approvals

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.approvals.raised` | Counter `{approval}` | `agent.id` | How often do agents need a human? |
| `robotelos.approvals.answered` | Counter `{approval}` | `answer` (approve, reject, expired, stale) | Outcomes; `stale` means two devices raced or a digest changed. |
| `robotelos.approvals.open` | ObservableGauge `{approval}` | none | Waiting humans. |
| `robotelos.approval.time_to_answer` | Histogram `s` | `answer`, buckets 1 s … 15 min | Human latency; the TTL is 15 minutes. |

### Groups

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.participants.changes` | Counter `{change}` | `membership` (invite, join, leave), `kind` (member, agent) | Collaboration activity. |

### Client SDK

Emitted by `robotelos.Client` with the global meter provider; silent unless the application installs one.

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.client.reconnects` | Counter `{reconnect}` | `transport`, `result` (ok, failed) | Is the client's network stable? |
| `robotelos.client.request.duration` | Histogram `s` | `op`, `result` | Latency seen by the caller, retries included. |
| `robotelos.client.retries` | Counter `{retry}` | `reason` (retryable, connection) | How much are retries hiding? |

### The execution engine, the agent and the model calls (ADR 0002, built)

Instruments of `runtime/internal/{engine,goalagent,models,inspect}`. They share `runtime/internal/obs` (the providers, the attribute names and the
list `obs.Allowed` of attributes a metric may carry); the tests of every component use `obstest`, which records in memory and fails on a metric
attribute outside the list and on any word that a person said in a metric, a span or a span event. A new component ships with its telemetry in the same
change: the tests above are how it is checked.

| Metric | Type | Attributes | Question it answers |
|---|---|---|---|
| `robotelos.engine.runs` | counter `{run}` | `robotelos.outcome`: completed, cancelled, paused | Are runs ending, and how? |
| `robotelos.engine.run.duration` | histogram `s` | `robotelos.outcome` | How long does a request take to its end? |
| `robotelos.react.steps` | histogram `{step}` | `robotelos.outcome`: completed, paused, cancelled | How many model steps does a `react` run take? Recorded once per end of a `react` run; a resumed run records again, with the cumulative number. Buckets 0 … 50; any count above 50 (for example 51 at the cap of 50) lands in the overflow bucket. |
| `robotelos.react.tool.calls` | counter `{call}` | `robotelos.tool.kind` (mcp), `robotelos.outcome`: ok, error_result, unknown, refused, denied; `robotelos.reason` on `denied`: not_linked, not_allowed, invalid_arguments, no_tools_in_final_step | How do the tool calls of `react` runs end? Counts outcomes reached, not calls: a call that is unknown and later succeeds counts twice, a call settled without being sent counts `denied` once per stored row, and an unknown call that is then failed for lack of a provider counts `refused` after `unknown`. A cancelled call is not counted. Never a tool name, an argument or a result text. |
| `robotelos.react.stops` | counter `{stop}` | `robotelos.reason`: final_forced, max_steps | How often does the step limit end a `react` run? `final_forced`: the final step (no tools offered) answered and the run completed. `max_steps`: the run paused at the limit (a final step that only asked for tools). Counted after the committing transaction: a crash between the commit and the count loses one count and never adds one (not an exactly-once claim). A run resumed after a `max_steps` pause pauses again and counts again. `robotelos.engine.pause_reports` is counted in `stop()` before the commit of the report, so a `max_steps` stop in the log and the two counters can differ after a crash or a retry: `robotelos.react.stops` can lose one count and never adds one; `pause_reports` can add an extra one after a retry. A limit that was never set (`max_steps_unset`) counts nothing. Never an id or a text. |
| `robotelos.engine.operations` | counter `{operation}` | `robotelos.capability` (the catalog), `robotelos.state`: succeeded, failed, unknown, cancelled | Which capability fails? |
| `robotelos.engine.operations.unknown` | counter | `robotelos.capability` | An effect whose outcome nobody knows. Any increase is something a person must resolve; it must never be missing. |
| `robotelos.engine.late_results` | counter | `robotelos.capability` | Results that came after the person had stopped the run. |
| `robotelos.engine.commands` | counter | `robotelos.kind` (abandon), `robotelos.outcome`: applied, rejected | Do stop requests take effect? |
| `robotelos.waits` | counter `{wait}` | `robotelos.kind` (input, approval), `robotelos.state`: opened, resolved, cancelled, expired, superseded | Do people answer the questions and the approvals that are asked? |
| `robotelos.engine.replans` | counter | `robotelos.outcome`: applied, rejected, dismissed; `robotelos.kind`: replan (the person), fact_changed (a trusted source) | How often is a plan changed, by whom, and how often can it follow? A dismissed change named a fact that no step produces. |
| `robotelos.engine.pause_reports` | counter | `robotelos.reason`: refused, uncertain, not_allowed, internal | How often does a run stop by itself, and why? One count per run and reason. |
| `robotelos.engine.fallbacks` | counter | `robotelos.capability` | How often does a second choice take over after a refusal? A restart that decides again before the Operation exists may count it twice. |
| `robotelos.plan.rejected` | counter | `robotelos.reason`: the lower-case code of the planner's fault (`input`, `unknown_dependency`, `dependency_cycle`, ...), once per code | How often is the planner model sent back, and why? A restart that decides again may count a refusal twice. |
| `robotelos.agent.turns` | counter | `robotelos.outcome`: work, answer, cancel, amend, decision, question, chat, silent | What do people ask for? |
| `robotelos.agent.stops` | counter | `robotelos.outcome`: requested, nothing_running | |
| `robotelos.agent.work_resolutions` | counter `{wish}` | `robotelos.outcome`: single, chosen, asked | When several pieces of work are open and a wish is about one of them: was there one candidate, did the agent choose, or did it ask? (`goalagent/telemetry.go`, counted in `goalagent/agent.go`) |
| `robotelos.model.calls` | counter | `robotelos.model.role`: interpreter, chooser, planner, narrator, react (a ReAct step), `robotelos.model.provider`, `robotelos.result`, `error.type`: unavailable, canceled, request | Is a model failing? |
| `robotelos.model.duration` | histogram `s` | `robotelos.model.role`, `robotelos.model.provider` | Is a model slow? |
| `robotelos.model.tokens` | counter `{token}` | `robotelos.model.role`, `robotelos.model.provider`, `gen_ai.token.type`: input, output | What do the models cost, and which role spends it? As the provider states them, for successful calls only. |
| `robotelos.inspect.requests` | counter | `robotelos.result`: ok, unauthorized, error | |

Spans: `robotelos.run.process` (one claim of a run, kind CONSUMER, **a trace of its own linked to the request that made the run**: the run keeps its
`traceparent`, migration `20261118150000`), with the events `robotelos.plan.adopted` (`robotelos.plan.steps`, `robotelos.plan.edges`: the dependencies between the steps), `robotelos.goal.achieved`,
`robotelos.fallback.taken` (`robotelos.capability`, `robotelos.alternative.branch`), `robotelos.plan.revised` (`robotelos.plan.kept`, `robotelos.plan.cancelled`, `robotelos.plan.added`: numbers of steps), `robotelos.command.applied` and `robotelos.run.paused` (`robotelos.reason`, a code such as `unknown_outcome`, never the text); `robotelos.operation <capability>`
(kind CLIENT: the call to a provider, with the operation key and the attempt); `chat <model>` (kind CLIENT, GenAI conventions: `gen_ai.operation.name`,
`gen_ai.request.model`; never the prompt or the answer). A failed call says `error.type` and that it failed, not why: the text of an error can hold
what a person said. The agent adds the event `robotelos.turn.interpreted` to the span of the turn.

### Model usage per call and per turn

- **Per call.** The span `chat <model>` carries `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` when the call succeeded and the provider stated a number above zero.
- **Per turn.** `robotelos.turn` carries `robotelos.turn.model.calls` and `robotelos.turn.model.tokens`, and the two histograms of the same names record them when the turn ends. One observation per claim of a turn in which the agent was asked, zero included; a retried turn is observed again. The server puts an accumulator into the context of the turn (`protocol/telemetry.WithModelUsage`), and the models add to it, so it counts the calls made in the process that runs the turn, with that context or one derived from it.
- **Outside turns.** The planner calls (in `robotelos.run.process`) and the narrator calls of the engine role are not part of any turn. They are in `robotelos.model.calls`, `robotelos.model.tokens` and on their spans only; there is no second accumulator.
- **Request digest.** With `ROBOTELOS_MODELS_DIGEST_KEY` set (a secret of at least 32 characters), the span `chat <model>` carries `robotelos.model.request.digest`: HMAC-SHA256, cut to 128 bits, over the length-prefixed model, system message, user message, compacted schema and temperature. Equal requests share it, which shows what a cache would save; without the key nobody can confirm a guess of the text. Processes whose digests are to be compared need the same key. It is a span attribute only, never a metric attribute. Without the key there is no digest. One key serves all accounts, so whoever reads the telemetry and can also send requests can tell that another account sent the same text; telemetry is for operators only. A repeated digest across accounts is therefore not a case for a cache shared between accounts.

### What Genkit reports by itself

Genkit (ADR 0009) instruments its own calls on the global providers, content included. Two measures keep principle 3:

- **Spans.** Its spans (`generate`, `ollama/<model>`) carry the whole prompt and answer in `genkit:input` and `genkit:output`. `models.Open` gives Genkit a tracer provider that records nothing (`tracing.SetInstrumentation`, process-wide), so these spans do not exist; `chat <model>` and its parent are unaffected.
- **Metrics.** The meter `genkit` puts the text of an error into the attribute `errorMessage`. `otelsetup.Views()`, installed by `otelsetup.Setup`, drops that attribute and keeps no exemplars for this meter (an exemplar would keep the dropped attribute). A process that builds its own MeterProvider must pass `otelsetup.Views()` to it.

**Genkit's developer mode must stay off wherever real content flows.** `GENKIT_ENV=dev` or `GENKIT_REFLECTION_ENABLED=true` makes Genkit export its log records to the server named by `GENKIT_TELEMETRY_SERVER`; with that variable set, its Dev UI provider is also put first in the instrumentation chain, whatever Robotelos sets, and receives the content of every call. The reflection API can supply the server address later. Robotelos sets none of the three variables (a test in `runtime/dataplane/models` checks the repository); an operator must not set them in a deployment.

### Decided, not built (2026-11-25)

TARGET. Nothing in this subsection is in the code; each point names the document that decides it, and this document only points there.

1. **Token usage of a model call.** A histogram `gen_ai.client.token.usage` (unit `{token}`) with one new allowed attribute key, `gen_ai.token.type` (input, output), next to `robotelos.model.role` and `robotelos.model.provider`. In the ledger the usage of a model Operation is kept in a nullable column `usage` of `robotelos_engine_operations`, not inside `result`: the planner's result is decoded strictly (`taskplanner/answer.go`, `DisallowUnknownFields`), so a member added to `result` would break planning (final review of the consolidation, finding B1). Authority: [`measurement-design.md`](measurement-design.md) and ADR 0028. Today `runtime/dataplane/models` counts tokens only in `robotelos.model.tokens` and on the spans (see "Model usage per call and per turn").
2. **Trace shape of a run.** Built today: every claim of a run is a trace of its own, linked to the request that made the run (the paragraph above). Decided by the owner on 2026-11-25: one trace per run. A run-level trace context is created at submit, each claim's span is a child of it, and each Operation attempt records its span context so that a retry links to the attempt before it. This needs an additive nullable column for the span context on `robotelos_engine_operations`; the run row's `traceparent` stays the link to the request trace. Authority: ADR 0024.
3. **Unchanged rule.** No tool, server, model or account name as a metric attribute (owner decision of 2026-11-25, with point 2). As built: a metric attribute outside the list `obs.Allowed` fails the component's `obstest` check.

### Go runtime (built)

Where metrics are exported, `otelsetup` starts `go.opentelemetry.io/contrib/instrumentation/runtime`, so every process reports
the Go runtime metrics of the OTel semantic conventions (`go.goroutine.count`, `go.memory.used`, `go.memory.allocated`,
`go.processor.limit` and the others of that library). With telemetry off, or `OTEL_METRICS_EXPORTER=none`, nothing is registered.

### Engine role: probes and profiler (built)

Both are off by default. `ROBOTELOS_ENGINE_HTTP_ADDR` serves `GET /healthz` (the work loop runs and the current pass is within
`ROBOTELOS_ENGINE_PASS_LIMIT`) and `GET /readyz` (both databases answer and the schema is new enough; the model is not checked).
`ROBOTELOS_ENGINE_DIAG_ADDR` serves pprof on a loopback address. Settings: `deploy/gateway/README.md`.
The chart `robotelos-data` (`engine.enabled`) sets the probes, and with `profiling.enabled` the profiler with its sidecar
(`deploy/helm/README.md`, "The engine").

## SQL statements (built)

A `pgx.QueryTracer` of our own (`runtime/internal/obs`) makes a span per statement: name `postgresql`, kind CLIENT,
`db.system.name=postgresql` and `db.query.text` (the first 4096 bytes). A failed statement has `error.type` (the SQLSTATE, or
`_OTHER`) and an error status without a description.

- **No arguments, ever**, and not the server's error text, which can repeat one. The text is the statement as the code wrote it,
  so a value belongs in a parameter, never in the text. A statement that holds a password as a literal (`ALTER ROLE ... PASSWORD`)
  has its text withheld; no other literal is rewritten.
- A span is made **only under a valid parent span**: polls, heartbeats and listeners start no traces of their own.
- Traced: the pools of the control plane (web, control, fleet), of the gateway, the engine, the conversation and persistence
  stores and the retention process. (`robotelos db rotate-epoch` is wired too, but it runs with no parent span, so it records none.) A connection made from a copy of a pool's configuration
  inherits the tracer. Covered are `Query`, `QueryRow` and `Exec` (and what `database/sql` runs through them), not batches or
  `COPY`, which the code does not use.
- Not traced: the dedicated `LISTEN` connections opened with `pgx.Connect` (`conversations/postgres/listener.go`,
  `dataplane/configprovider/pointer.go`).
- **Gap:** the fleet agent (`operator/cmd/fleet-agent`, a separate module) cannot import `runtime/internal`, so the statements of
  its data database pool have no spans.

## Traces

One trace follows a user's action across processes and the queue.

- **Propagation on the wire.** A request carries W3C `traceparent` and `tracestate`. HTTP and gRPC use their headers; the protocol server reads them itself (it has no otelhttp or otelgrpc; the Control API and the fleet clients use them). WebSocket and SSE messages carry them in the envelope (`trace` field in the request, optional). The client sets them from the caller's context.
- **Server spans.** `robotelos.request <op>` (kind SERVER) per request, with `robotelos.op`, `robotelos.command.type`, `robotelos.conversation.id`, `robotelos.participant.id`, `robotelos.disposition`. Children: `robotelos.store.update` (with `db.system.name=postgresql`, `robotelos.lock.wait_ms`) and `robotelos.auth`.
- **The queue breaks the call stack.** An agent turn runs later, in another goroutine or process. The turn row stores the originating `traceparent`; the worker starts `robotelos.turn` (kind CONSUMER) as a **new trace linked** to the command span (a span link, not a parent), so a slow command does not make the turn look slow. Children: `invoke_agent <agent id>` (the agent port call, with the GenAI attributes `gen_ai.operation.name`, `gen_ai.agent.id`, `gen_ai.agent.name`, `gen_ai.agent.version`), `robotelos.commit`. When the engine runs tools and model calls it adds `execute_tool` and `chat` spans in the same convention; message and argument content stays off by default and will need an explicit switch.
- **Approvals.** `robotelos.approval.raise` and `robotelos.approval.answer` are linked, so the wait for a human is visible as the gap between two linked traces.
- **Streams.** Each pushed frame is not a span (too many). A long-lived `robotelos.stream` span per subscription is avoided too; stream health is the delivery lag metric. The subscribe request is a normal span.
- **Sampling.** Parent-based. The processes set no sampler of their own: with `OTEL_TRACES_SAMPLER` unset the OTel Go SDK (`sdk` v1.47.0) uses `parentbased_always_on`, so every new trace is sampled and `OTEL_TRACES_SAMPLER_ARG` is not read. To sample a share, set `OTEL_TRACES_SAMPLER=parentbased_traceidratio` and `OTEL_TRACES_SAMPLER_ARG` to the rate. Errors are meant to be kept by the collector (tail sampling), not by the process.
- **Client SDK.** `robotelos.client.<method>` spans around Start, Ask, Send, Join and reconnects, parented on the caller's context.

## Logs

- Code keeps using `log/slog` (already the interface of the server and gateway; `*slog.Logger` is injected). No second logging API.
- In the processes, the logger is the OTel bridge (`otelslog`): records go through the OTLP logs pipeline and carry `trace_id` and `span_id` of the active span. With `OTEL_LOGS_EXPORTER=none` or in development the handler writes JSON to stdout, still with `trace_id` and `span_id` added.
- Levels: Error = a person should look; Warn = the system recovered (a lease lost, a retried turn); Info = lifecycle (start, drain, config); Debug = off in production.
- Standard keys: `conversation.id`, `turn.id`, `participant.id`, `agent.id`, `error`. Never message text or credentials.

## Resource

`service.name` per process (`robotelos-gateway`, later `robotelos-engine`, `robotelos-control`), `service.version` (build info), `service.instance.id` (random per start, matches the server's worker id), plus `deployment.environment.name` from `OTEL_RESOURCE_ATTRIBUTES`.

A stress or load run tags its request spans with the run id as the span attribute `robotelos.load.run.id`: the load tool sends it as the W3C baggage member of the same name (the only baggage member the protocol accepts), and the server sets it on `robotelos.request <op>` only. It is no metric attribute and no log field. A run can also name itself as a resource, on a stack that the run starts:
`OTEL_RESOURCE_ATTRIBUTES=robotelos.load.run.id=<id>` on every process (no code of ours; `robotelos.run.id` is the engine's run and
means something else). It is a resource attribute, never a metric attribute. In Prometheus, resource attributes appear only on
`target_info` (beyond what becomes `job` and `instance`): join on those to select a run's series.

## Where the code goes

- `protocol/telemetry` (new): instrument names, attribute keys and constructors (`NewServerInstruments(meter)`), so names exist once. Imports only the OTel API.
- Instrumentation calls in `protocol/server`, `protocol/server/serve`, `protocol/client/robotelos`, the transports (spans for HTTP/gRPC via `otelhttp`/`otelgrpc`), and `runtime/dataplane/conversations/postgres`.
- `otelsetup` (top-level package; this text first named it `runtime/internal/telemetry`, which was never created): `Setup(ctx, Config) (*Telemetry, error)` installs the SDK (resource, OTLP or console exporters chosen from the `OTEL_*` variables, the logs bridge). Called from `runtime/cmd/*/main.go`; `gateway.Shutdown` flushes it last.
- Tests: an in-memory reader and span recorder (`sdk/metric/metricdata`, `tracetest`) assert the names, attributes, and cardinality (a test fails if a new attribute is not on the allowed list); the conformance suite does not change.
- Dev: `deploy/dev/docker-compose.yaml` has a pinned Grafana LGTM stack with an OTLP receiver behind the profile `telemetry`.

## How it is verified

- **Unit level (`go test ./...`).** An in-memory SDK checks the metric names and values of a full scenario, that every metric attribute is on the allowed list, that a trace runs from the client into the server and that the agent turn is a linked trace of its own, and that no message text reaches a span (`protocol/server/observability_test.go`). A fake OTLP collector checks that traces, metrics and logs are exported when an endpoint is set (`otelsetup`).
- **Against a real stack (`make test-telemetry`, opt-in).** `runtime/dataplane/gateway/telemetry_e2e_test.go` starts PostgreSQL and the pinned `grafana/otel-lgtm` (`dashboards.Image`) in containers, runs the gateway with OTLP export, drives a conversation with an approval and a refused login, makes one model call against a fake Ollama, counts the rare events (dead letters, lost leases, faults, resnapshots, feed fallbacks, store errors) directly on their instruments, and then queries through Grafana's datasource proxy: Prometheus must list the exact series of `dashboards.E2EMetrics` (and a value), Tempo must return the command trace with client, request, command and store spans and a separate turn trace, and Loki must return the gateway's log line. It was last run on 2026-11-26, with the exact name list and the pinned image, and passed (it records the rare counters itself, so for those it proves only the names). The kind installation has a smaller check of its own, `runtime/controlplane/internal/e2e/k8s_install_grafana_test.go`: Grafana refuses a request without credentials, holds the three dashboards and seven rules, and receives `robotelos.rollouts.applied` of the control plane and `robotelos.commands` of the gateway. On 2026-11-13 a deliberately wrong expectation made the test of that time fail, so those assertions do bite; this was not repeated for the new name list in this run.

To look at the same stack by hand: see "The local Grafana stack" below. The Grafana CLI `gcx` can query the same instance: its documentation says it supports Grafana OSS 12 or later, with PromQL, LogQL and TraceQL commands (`gcx metrics query`, `gcx logs query`, `gcx traces query`); point a context at `http://127.0.0.1:3330` with the login or a service-account token. That has not been tried here.

## The local Grafana stack

Start it with `pwsh scripts/grafana.ps1` (or `powershell -File`; stop with `-Stop`), or `docker compose --profile telemetry up -d otel-lgtm` in `deploy/dev`. Run the gateway with `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf` and open http://127.0.0.1:3330 (3300 is a registered origin of the web console). The image gives every visitor the administrator role (also admin / admin), so it is published on loopback only. The data goes with the container.

The kind installation runs the same stack from `deploy/helm/robotelos-observability-dev` (nonprod cluster, namespace `robotelos-observability`), with anonymous access off and an admin password; see `deploy/helm/README.md`. Only the control plane and the nonprod gateway export telemetry to it (the nonprod fleet agent and engine send profiles only). **The prod data plane exports nothing**, and neither do the operator, the MCP server and the UI.

- **Image.** `grafana/otel-lgtm` 0.41.0 pinned by tag and digest (Grafana 13.3.0, Prometheus 3.16.0), named in the compose file, in `dashboards.Image` and in the values of `deploy/helm/robotelos-observability-dev`; tests require all three to be equal, and the chart's copies of the dashboard and provisioning files to be byte-identical to `deploy/dev/grafana`. Its Grafana, Tempo, Loki and Pyroscope are AGPLv3 and run as a separate program, never linked into Robotelos. Its own data sources (`prometheus`, `tempo`, `loki`, `pyroscope`) and dashboards stay; ours are mounted beside them. Robotelos sends no profiles, with one exception: in the nonprod development installation on kind, a Grafana Alloy sidecar in each of the gateway, control plane, fleet agent and, where installed, engine pods sends theirs to Pyroscope (`deploy/helm/README.md`, "Profiles"). The compose stack receives none.
- **Profiles dashboard** ("Robotelos profiles", Pyroscope data source, in the chart only: `deploy/helm/robotelos-observability-dev/files/profiling`). It is rendered only with `profileSenders`; with `profiling.enabled` off in `robotelos-data` and `robotelos-control` it exists and is empty. Its `service` variable lists the values of `service_name`, and the replicas of a service merge: their values add up. It shows no run annotations. How to read its numbers: `deploy/helm/README.md`, "Profiles". `go test ./runtime/internal/dashboards` checks its data source, variable and queries; the kind install test `TestInstallProfilingDashboardShowsTheGateway` checks that every panel but CPU returns data.
- **Dashboards** (folder "Robotelos", `deploy/dev/grafana/dashboards`): delivery (with turns), store and database, model calls and duration. Written from scratch. Runtime and token panels wait for the signals that do not exist yet.
- **Alert rules** (folder "Robotelos alerts", `deploy/dev/grafana/provisioning/alert-rules.yaml`): Grafana-managed, for the live view of a load or soak run. Starting thresholds, not measured objectives; no contact point, so they notify nobody. No recording rules.
- **Names.** `runtime/internal/dashboards.SeriesNames` is how an instrument is named in Prometheus. `go test ./runtime/internal/dashboards` (no container) requires every metric of a dashboard or rule to be created by a constructor and to be in `dashboards.E2EMetrics`; it does not check label names or values. A new package that creates instruments adds a `CreateInstruments` to that test.
- **Run annotations.** `robotelos-load -grafana-url http://127.0.0.1:3330` writes an annotation (tag `robotelos-run`, with run id, suite, commit and target) at the start and the end of a run or suite; the dashboards show them. Off without the flag. A service account token is read from `ROBOTELOS_GRAFANA_TOKEN` (the local stack needs none) and is not printed; use https for a Grafana that is not local. A refused start annotation ends the command, a refused end annotation is a warning. With `-out` each case of a suite is annotated on its own, with the run id of its record, and a refused start annotation is recorded (exit 4). `-target` can name the Grafana and its token. A server that `robotelos-load` starts itself exports nothing to the stack: use `-url` to see a run in the panels. A token is sent over plain http to this machine only; any other host needs https.
- **Rates.** The data source assumes a 60 s export interval; for short runs set `OTEL_METRIC_EXPORT_INTERVAL=5000` on the server, and still expect rate panels to need a few minutes of range.

## Closing the gaps found against Mastra (2026-11-13)

Compared with the OpenTelemetry integration of Mastra (two pages read; see the conversation), these were added: backend settings for common vendors in the gateway README (not tried against the vendors); GenAI attributes (`gen_ai.operation.name`, `gen_ai.agent.*`) on the `invoke_agent` span; `telemetry.Config` options `Sampler`, `SpanFilter`, `SpanProcessors` and `ResourceAttributes`; and `traceparent` read from the headers of an SSE request, the handshake of a WebSocket and the metadata of a gRPC stream (the envelope still wins). Not added: a switch that records message and tool content (there is none to switch yet; the engine slice needs it, default off), and per-vendor presets in code.

## What differs from the first proposal

- `robotelos.auth.requests` has no `transport` attribute: the providers do not know the transport. Refused connections are counted per transport in `robotelos.connections` (`result=unauthenticated`).
- `robotelos.approvals.open` is an up-down counter, not a gauge read from the store. An approval that expired without anyone answering stays counted until someone tries to answer it.
- `db.client.connection.wait_time` is an observable counter (total seconds waited, from `sql.DBStats`), not a histogram.
- No `otelhttp` or `otelgrpc` instrumentation: the protocol carries trace context in the request envelope (`trace`) or, as a default for a connection, in the standard `traceparent` header or metadata; the server starts its own request, command, store and turn spans.
- Go runtime metrics are enabled since ST12 (see "Go runtime").
- The turn queue is read by a gauge callback (one query at most per second), only for stores that implement `store.StatsReader` (memory and PostgreSQL).
- Migration `20261113120600_turn_trace.sql` adds `robotelos_agent_turns.traceparent`.

## Decisions (taken)

All five were accepted by the project owner on 2026-11-13 ("Yes, build it"): the OTel API in the core packages (ADR 0006), `autoexport` for the standard `OTEL_*_EXPORTER` variables, trace context in the queue and the envelope, no tenant dimension on metrics, and the catalog as listed. The text that follows is the original discussion.

## Open decisions (original text)

1. **OTel API in the core packages.** The rule today says `protocol`, `server`, `client` are standard-library-only and third-party code belongs in bindings. The OTel API is small, stable and designed for libraries (a no-op without an SDK). *Recommendation:* allow `go.opentelemetry.io/otel` (API only, never the SDK) in the core and record it as an ADR. The alternative is a hand-written `Observer` interface in `server.Config` with an adapter package: purer, but it re-invents spans and metrics and drifts from the conventions.
2. **Exporter selection.** *Recommendation:* the `autoexport` package, so the standard `OTEL_*_EXPORTER` variables work (otlp, console, none) without our own switch.
3. **Trace context in the queue.** Needs a nullable `traceparent` column on `robotelos_agent_turns` (a new migration) and an optional `trace` field in the request envelope (a protocol addition, backward compatible). *Recommendation:* yes; without it the async half of every trace is lost.
4. **A tenant dimension.** *Recommendation:* none on metrics by default; an opt-in view later if an operator wants it.
5. **Metric list.** Review the tables above; anything you do not need now can be dropped before building, and the engine metrics wait for slice 6.
