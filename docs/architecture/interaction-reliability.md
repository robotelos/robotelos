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
