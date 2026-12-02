# Study: robustness of task-oriented dialogue, and public benchmarks for Robotelos

> Status: HISTORICAL (record) | 2026-11-25 | Research note of 2026-11-23; every backlog item in it is a proposal. Measurement decisions: `docs/architecture/measurement-design.md` and ADR 0028.

Status: research note, 2026-11-23, second revision. Nothing here is built or agreed. Every backlog item is a proposal and goes
through the usual order: design agreed, failing test, code, scenario. Repository statements come from reading the code and
the documents of this repository. I did not rerun any proof.

**How the papers were read.** All ten papers in section 1 were read in full, every page, from their arXiv PDFs. The Read tool
could not render PDF pages on this machine (`pdftoppm` is missing), so each PDF was converted to text with `pdftotext -layout`
and the text was read. Tables whose layout broke in conversion were matched by hand and checked by arithmetic where possible
(section 7). The τ-bench and τ²-bench repositories were read file by file at the state of 2026-11-23. No code from any paper
or repository was run.

**A note on attribution.** The task named LAUG as "Zhu et al., ConvLab-2 / Is Your Goal-Oriented Dialog Model Performing Really
Well?". These are three different works:

- LAUG is Liu, Takanobu et al., "Robustness Testing of Language Understanding in Task-Oriented Dialog" (ACL 2021).
- ConvLab-2 is Zhu et al. (ACL 2020, a toolkit).
- "Is Your Goal-Oriented Dialog Model Performing Really Well?" is Takanobu et al. (SIGDIAL 2020), on system-wise evaluation.

All three are used here, and the two papers are read in full.

## 0. Summary

1. **Robotelos's split matches what the papers found.** The model proposes, code validates, and the engine owns progress. The papers
   agree on where the weak point is:
   - LAUG and RADDLE find that understanding and state tracking break first under noise, while policy and generation hold.
   - Hudeček and Dušek find that LLMs track state poorly. ChatGPT reached a joint goal accuracy of 0.13 zero-shot on MultiWOZ,
     against 0.60 for the supervised state of the art. Given the correct state, the same LLMs succeed far more often.
   - Takanobu et al. and DarwinTOD's ablation favour a modular pipeline.

   Robotelos's weak point is the same: the interpreter and the values it proposes.
2. **The eval SDK has the right skeleton, and most cross-cutting measures are already planned.** pass^k with intervals,
   acoustic perturbations (Q8), judges (Q9), model-played customers, the catalog (Q12) and the inspection capability are all in
   `voice-quality-test-plan.md` and `test-pyramid.md`. The papers add four things that are not planned:
   - text-level noise generators (LAUG word perturbation, disfluency, repairs; RADDLE's mixed levels);
   - scorers for obligation and value handling;
   - trajectory metrics computed from the durable ledger (TRACER);
   - schema-variant tests of the capability descriptions (SGD-X).

   Section 4 marks every backlog item as already planned, partly covered, or new.
3. **TRACER's useful lesson is to measure the trajectory, not to add a learned trigger.** The ledger already holds commands,
   versioned waits, plan revisions and operations. TRACER-style features (oscillation, coverage, conflicts, re-asks) can be
   computed there with SQL. TRACER's template recovery beat a learned generator by far, which supports Robotelos's rule that code
   chooses what to confirm and the narrator only words it.
4. **DarwinTOD's self-evolution conflicts with pinned releases and versioned prompts. Its scores do not transfer to Robotelos.** In
   the main experiments it answers gold user turns from the dataset. It checks the test set after every 10% of training. Its
   evolution critic and its mutation operator see the gold user goal. What transfers is an offline prompt-candidate loop with
   a human gate, judged on a held set and pass^k.
5. **For a public score, do τ-bench first (τ²/τ³, repository `sierra-research/tau2-bench`, MIT licence). Robotelos would be a
   *custom* submission.** These facts are verified:
   - Tasks are graded by end state. The reward is the product of the components the task names (database, assertions,
     communication).
   - pass^k is computed with the same formula as `evals.PassPowK`.
   - The agent interface is one Python method. The orchestrator executes the tool calls the agent returns, so a Go bridge can
     keep every call in τ's trajectory.

   Two constraints follow:
   - Half-duplex turn passing means Robotelos's interim narrator messages must be held back.
   - The submission rules classify any planner or changed control flow as "custom".

   The prerequisite is still a read-then-act loop (ReAct, open in the ledger, or replanning after reads). The defensible claim
   is a same-model comparison: the same model and simulated user, with and without Robotelos, reported as pass^k with intervals
   and the full configuration.

## 1. Sources and how they were read

| Work | arXiv | Pages | Read |
|---|---|---|---|
| LAUG (Liu et al., ACL 2021) | 2012.15262v3 | 14 | in full |
| RADDLE (Peng et al., ACL 2021) | 2012.14666v1 | 12 | in full; Table 2 matched by hand |
| TRACER, early failure detection (Nourbakhsh et al., 2026) | 2607.03974v1 | 22 | in full, appendices A to J |
| TRACER, trajectory-aligned user simulation (Chen et al., 2026, under review at ICLR 2027) | 2609.28690v2 | 39 | in full, appendices A to K |
| DarwinTOD (Zhang et al., ACL 2026) | 2601.07248v2 | 38 | in full, appendices A to H |
| τ-bench (Yao et al., ICLR 2025) | 2406.12045v1 | 50 | in full, appendices A to D |
| τ²-bench (Barres et al., ICML 2026) | 2506.07982v1 | 47 | in full, appendices A to E |
| SGD-X (Lee et al., AAAI 2022) | 2110.06800v3 | 13 | in full |
| Is your goal-oriented dialog model performing really well? (Takanobu et al., SIGDIAL 2020) | 2005.07362v1 | 14 | in full |
| Are LLMs all you need for task-oriented dialogue? (Hudeček and Dušek, SIGDIAL 2023) | 2304.06556v2 | 13 | in full |

Page counts are from the extracted text. The PDFs and text are in the session scratchpad
(`.../scratchpad/papers/` and `.../scratchpad/papers2/`), not in the repository. Repository files read are listed in the
source list at the end.

**Which TRACER.** Two 2026 papers carry the name. The one used for the study's question is "TRACER: Early Failure Detection for
Task-Oriented Dialogue", because it evaluates task-oriented dialogue from the trajectory of the belief state. The
user-simulation TRACER informs only the question of how valid a simulator is.

## 2. The works (A)

### 2.1 LAUG: Language Understanding Augmentation

**What.** LAUG is a model-agnostic, black-box toolkit (Apache-2.0, `thu-coai/LAUG`). It perturbs task-oriented dialogue data to
test, and to train, language understanding (LU): recognizing dialogue acts from a user turn with two turns of context (§3,
m = 2).

**Method.** Robustness is split into three aspects: language variety, speech characteristics and noise perturbation (§2,
Table 1). Four augmentations cover them:

- **Word perturbation (SC-EDA).** EDA's synonym replacement, insertion, swap and deletion, only outside slot values, so the
  label stays. Slot-value replacement changes the value and the label together. In CheckList terms, the EDA operations are
  invariance tests and slot-value replacement is a directional test (Table 2). The rate is 0.1 of the words (App. A.1).
- **Text paraphrasing.** SC-GPT, conditioned on the dialogue act, with a marker that allows co-reference and ellipsis. Bad
  paraphrases are repaired by fuzzy matching or dropped.
- **Speech recognition.** gTTS, then DeepSpeech2. It produces similar sounds ("leicester" to "lester"), liaison ("for 3
  people" to "free people") and spoken numbers (Table 4). A changed value is allowed.
- **Speech disfluency.** Filled pauses, repeats, restarts and repairs ("Liverpool, sorry I mean Cambridge"). Interruption
  points come from a tagger trained on Switchboard, and nothing is inserted inside a slot span (Table 5).

**Metric and data.** Dialogue-act F1 on Frames and MultiWOZ 2.3, one augmented test set per kind of noise (§4, Table 6).
Human checks of 1,000 MultiWOZ samples rated 95 to 99% of them appropriate (Table 7).

**Results.** All results are averages of five runs (§5.1).

- **Every model drops.** On MultiWOZ, MILU falls from 91.33 to 84.28 on average over the noisy sets, and BERT from 93.40 to
  86.95 (Table 8b).
- **Speech recognition hurts most.** MILU drops to 77.98 on that set and BERT to 82.35 (Table 10).
- **Inside disfluency, repairs dominate.** Without repairs, MILU loses 5.8 points less and BERT 5.07 less (Table 11b).
- **The augmentations are nearly orthogonal** (Table 10).
- **Real users are much harder.** On 240 real spoken utterances, F1 is 63.55 (MILU) and 65.22 (BERT). Augmented training
  lifts these to 66.77 and 69.12 (Table 12).
- **Real errors are mostly robustness errors, and they combine.** More than 70% of BERT's real-user errors are robustness
  errors, 43.8% language variety, and 25% combine issues (Table 13).

**Limits.**

- LU per turn only: no policy and no task success.
- Pre-LLM models, and tooling from 2020.
- English only.
- One kind of noise per test set, although the paper's own real data shows the kinds co-occur.
- The real-user set is small (240 utterances).

### 2.2 RADDLE: robust task-oriented dialogue benchmark

**What.** A benchmark and online platform that favours generalization from little data, with a robustness "diagnostic
checklist" (§1).

**Tasks and metrics** (§3, Table 1).

- Dialogue state tracking: joint goal accuracy (JGA).
- End-to-end: Inform, Success, BLEU, and Combined = (Inform + Success) × 0.5 + BLEU.
- Unseen entities: intent accuracy.
- Out-of-domain detection: F1.

**Data** (§4).

- Four MultiWOZ 2.0 domains plus Reminder, 50 training dialogues each.
- Variations written by Mechanical Turk workers: paraphrase, verbosity, simplification, typos.
- Speech errors: TTS, then background noise, then ASR, at about 30% word error rate (20% also in Table 5).
- Unseen entities: Reminder dialogues from a simulator with replaced values, rewritten by workers.
- Out-of-domain: DSTC plus Stanford, Reddit and Twitter utterances.

**Platform.** Hidden test data scored by macro average at `aka.ms/raddle` (§5).

**Results.**

- **Best model.** SOLOIST averages 59.09 against 47.46 for fine-tuned GPT-2 (Table 2).
- **Typos are the worst variation.** They cost 10 to 20 points (§6.2). SOLOIST's JGA falls from 53.17 to 22.73.
- **Small mixes already hurt.** With only 10% of turns varied (Env-1), performance drops clearly (Tables 3 and 4).
- **The loss is in state tracking.** BLEU holds while Success falls (§6.3).
- **Speech errors at 20 to 30% WER hurt SOLOIST less than language variations** (Table 5).
- **Unseen entities are not solved.** SOLOIST reaches 69.05 JGA. The authors note that string matching would get near 100%
  (§6.3).
- **Out-of-domain detection works.** SOLOIST reaches 96.18 F1 (Table 2).
- **Corpus evaluation overstates human-judged quality.** DSTC8 and DSTC9 show a gap between the two (Figure 3).

**Limits.**

- The few-shot fine-tuning setting does not fit a prompted LLM system.
- End-to-end evaluation is corpus-based.
- English only.
- **The platform is gone.** `aka.ms/raddle` redirects to the Bing home page (checked 2026-11-23). The Wayback Machine has no
  snapshot of it. A GitHub search finds no repository. The Microsoft Research page links only the paper and a BibTeX file.

### 2.3 TRACER: early failure detection

**What.** TRACER predicts from a prefix of a dialogue whether the whole dialogue will fail. It then fires a recovery action when
the risk passes a threshold (§1, §3).

**Method.**

- **Training examples.** Every prefix is one example, labelled with the dialogue's final outcome (§3).
- **Stream A: five trajectory features per turn, from the belief state** (§3.1):
  - oscillation: slots with more than two consecutive distinct values;
  - coverage: the share of the domain's required slots filled;
  - conflict count: an overwritten value whose utterance is semantically far from "the {slot} is {old}", cosine below 0.3;
  - fill velocity;
  - distinct domains.

  A small Transformer encodes the feature sequence.
- **Stream B:** RoBERTa encodes the serialized belief state.
- **Prediction:** a fused MLP. The loss rewards correct early warnings (§3.3).
- **Threshold:** chosen on the development set for the best earliness at a false-positive rate of at most 0.15, then frozen
  (τ = 0.7788, App. C.2).
- **Recovery:** two methods. A template chosen by the dominant feature (oscillation at 2 or more, coverage below 0.4, conflicts
  at 2 or more, at least 3 domains), or a fine-tuned T5-small (App. I).
- **Generated belief states** come from Qwen3-30B-A3B (App. J.2).

**Metrics** (App. H).

- AUC-ROC, and F1 at the threshold.
- Early Detection Score: (T − t)/T at the first correct trigger.
- Mean detection turn, false-positive rate, detection rate.
- Offline recovery proxies (H.3). These are substring and keyword checks: "grounded" means a belief-state slot or value
  appears in the text; "clarification" means a question mark or an English keyword.

**Data.** MultiWOZ 2.4. SGD and ABCD are zero-shot transfer only. Success labels are rules (App. B):

- MultiWOZ: a confirmed booking, or a final state that meets the goal;
- SGD: transaction notifications;
- ABCD: at least 80% of the required actions done in order.

**Results.**

- **Main result** (Table 1):

  | Setting | AUC-ROC | F1 |
  |---|---|---|
  | Oracle belief states | 0.741 | 0.463 |
  | Generated belief states | 0.617 | 0.370 |
  | Prompted 7 to 8B models, given oracle states | about 0.52 to 0.53 | |

- **Earliness alone misleads.** Heuristics that fire on everything score high on earliness. A feature-threshold ensemble
  reaches EDS 0.864 at AUC 0.535 (Table 1).
- **Most of the signal is there early** (Table 6):

  | Visible prefix | 25% | 50% | 75% | 100% |
  |---|---|---|---|---|
  | AUC-ROC | 0.666 | 0.722 | 0.811 | 0.819 |

- **At the frozen threshold:** false-positive rate 0.141, detection rate 0.540, mean detection turn 3.70 (Table 5).
- **Transfer is mixed.** ABCD reaches AUC 0.771, SGD only 0.494 (Table 4).
- **Template recovery beats T5 by far** (Table 7): grounded 0.669 against 0.374, targets the cause 0.376 against 0.011. T5
  sometimes outputs raw feature strings (App. E.6).

**Limits** (Limitations, App. G.5).

- Recovery is evaluated offline only.
- The failure taxonomy is not gold. Information incompleteness and state instability overlap.
- Transfer is inconsistent.
- AUC of about 0.74 is modest even with oracle state.

### 2.4 TRACER: trajectory-aligned user simulation (supporting)

**What.** A 7B (and 4B) user simulator for Chinese customer-service sales chats, trained in two stages (§4):

1. Supervised fine-tuning on real dialogues annotated with a rationale and an intent level from 0 to 5.
2. Multi-turn reinforcement learning (GRPO). The reward combines the agreement of the final intent with a dynamic-time-warping
   alignment of the intent trajectory against the real session. Each turn's advantage is scaled by how far it deviates.

**Data** (§5.1, App. B). 8,040 training and 3,866 test sessions, the test sessions in 762 groups of similar users. The
annotations are weak labels from Claude 4.5 Sonnet, with Cohen's κ = 0.71 against the human majority (Table 4).

**Results.**

- **General LLM simulators misjudge real behaviour.** Their conversion rates run from 5.8 to 79.7% against a real 51.24%;
  their F1 tops out at 68.2. TRACER-7B reaches F1 79.6 (Table 1).
- **Annotators can tell general LLMs from people.** In a Turing-style test they identified general LLMs more than 98% of the
  time, and TRACER at 49.5% (§5.3.1).
- **Why LLM simulators look machine-made** (Table 6):
  - "lack of human imperfection" in 93.8 to 98.8% of their sessions;
  - information overload in 78 to 87%;
  - excessive cooperativeness.
- **Response quality does not predict outcomes.** In the derived marketing benchmark, response quality and conversion rank
  models differently (Spearman 0.57, p = 0.18, n = 7; Table 10).

**Limits.** One domain family and one language. The labels come from an LLM. The study is not causal (App. D, G.2).

### 2.5 DarwinTOD: lifelong self-evolution

**What.** A task-oriented dialogue framework that starts zero-shot and improves its own natural-language strategies without
fine-tuning (§1).

**Method.**

- **Strategy bank.** Per agent (state tracking, policy, generation, and a user-simulator critic) and per domain, an Evolvable
  Strategy Bank holds strategies. Each has a fitness from positive and negative feedback, with an age penalty (Eq. 2).
- **Online.** Boltzmann sampling over fitness, with temperature 1.0 (Eq. 3, Table 5). The agents run in a pipeline and each
  critiques the previous one.
- **Offline, after each dialogue** (§3.2, App. F, G.8):
  - Genesis: K = 10 new strategies for a new domain.
  - Mutation: rewrite a strategy that was in a failure or was criticized.
  - Consolidation: merge strategies above 0.8 similarity.
  - Pruning: keep the top M = 10 per domain.

**Theory.** Appendix A argues that expected fitness rises, but only under conditions it observes empirically: fewer strategies
need mutation, and mutations improve over time. It is not a proof that holds independently.

**Metrics.** Inform, Success, BLEU and Combine on MultiWOZ 2.0 to 2.4. GLEU on SGD and SGD-X (§4.1, App. B.3).

**Results.** Combine is (Inform + Success) × 0.5 + BLEU.

| Setting | Source | Inform | Success | BLEU | Combine |
|---|---|---|---|---|---|
| Qwen3-8B, MultiWOZ 2.0 | Table 6, Table 2 | 98.34 | 92.86 | 21.74 | 117.34 |
| GPT-5.1, MultiWOZ 2.0 | Table 6 | 99.10 | 96.20 | 22.94 | 120.59 |
| AgentTOD (Llama3-8B), previous state of the art | Table 6 | 94.84 | 87.21 | 21.97 | 113.00 |
| GPT-5.1, MultiWOZ 2.4 | Table 11 | 99.81 | 98.30 | 22.22 | 121.28 |
| Qwen3-8B, SGD zero-shot | Table 12 | 81.29 | 74.06 | 19.03 (GLEU) | 96.71 |
| Qwen3-8B, SGD-X zero-shot | Table 12 | 80.10 | 70.01 | 18.89 (GLEU) | 93.95 |

- **Ablations** (Table 2): without evolution Combine falls to 92.28 (−25.06), with one end-to-end agent to 95.54 (−21.80), and
  without peer critique to 99.03 (−18.31).
- **Online variants cost latency** (Table 15): online arbitration reaches 120.89 at about +385% latency; mutation
  re-evaluation reaches 118.91 at about +990%.
- **Cost per turn** (Table 16): 3.22 s online and 4.14 s offline for Qwen3-8B, about 940 tokens each.
- **Human study** (Table 17): 10 evaluators, 30 dialogues each. From the first half to the second half, success rose from
  89.10 to 92.61.

**Validity concerns** (my reading, beyond the authors' own limits of simulation, no function calling and latency).

- **Not interactive.** In the main experiments the next user turn comes from the dataset, not from the simulator (§3.2.2,
  App. B.4).
- **The test set is used for monitoring.** It is evaluated after every 10% of training (App. B.4). The paper does not say how
  the reported point was chosen.
- **The success signal for evolution comes from LLMs that see the gold user goal.** The simulator prompt holds the goal and
  decides `goal_achieved` (App. G.5), and the mutation prompt includes the goal (G.8.2). The final evolved policy strategy
  tells the agent to "pre-populate belief states" from the "full user goal context" (App. H.1). The state-tracking, policy and
  generation prompts shown in G.1 to G.3 have no goal field, so whether that instruction can act at test time is not stated.
- **Baselines are copied from their papers** (Table 1), which Nekvinda and Dušek showed is not comparable for MultiWOZ.
- **Contamination is not discussed.**
- **The human study is small and within-subject.**

### 2.6 τ-bench and τ²-bench

**τ-bench.**

- **Setup.** An agent with Python tools over JSON databases and a Markdown policy talks to a user simulated by gpt-4-0613.
  Each task has hidden instructions written so that only one database outcome is possible (§3, §4).
- **Reward.** r = r_action × r_output: the final database must equal the unique gold database, and the agent's messages must
  contain the required outputs as substrings. The authors state that r = 1 is necessary but not sufficient. For example, the
  reward does not check that the agent obtained the explicit confirmation the policy requires (§3, p. 4).
- **Policy.** Both domains require the agent to "list the action details and obtain explicit user confirmation (yes)" before
  any database write (App. B.1, pp. 15 and 17).
- **pass^k** is the mean over tasks of C(c, k)/C(n, k) (§3).
- **Scale** (Table 1): retail has 115 tasks and airline 50.
- **Settings:** at most 30 agent actions, at least 3 trials, temperature 0 for the agent and 1.0 for the user (§5).
- **Results.**
  - gpt-4o with function calling reached pass^1 61.2 in retail and 35.2 in airline (Table 2), and pass^8 below 25% in retail
    (Figure 4).
  - Failures of the gpt-4o agent in retail: about 55% wrong arguments or information, 25% wrong decisions, 19% compound
    requests solved only in part (§5.2).
  - Removing the policy costs gpt-4o 22.4 points in airline (Table 3).
  - Cost: $0.38 per task for the agent and $0.23 for the user, about $200 for one retail trial (§5.1).

**τ²-bench.**

- **Setup.** Dual control: in the new telecom domain the user also has tools, modelled as a Dec-POMDP (§3.1). Tasks are
  composed from atomic subtasks: 15 groups and 3 intents give 2,285 tasks, of which 114 are sampled (§3.2).
- **Success criteria** (§3.3): database check, status assertions, natural-language assertions, communicated information, and
  action matching. Telecom uses assertions only.
- **Settings:** a gpt-4.1 user simulator, 4 trials, temperature 0 (§4.1).
- **Results.**
  - gpt-4.1 reaches pass^1 74 in retail, 56 in airline and 34 in telecom (§4.2).
  - Guiding a user instead of acting alone costs gpt-4.1 18 points and o4-mini 25 (§4.2).
- **The simulator itself errs** (Table 2):

  | Domain | All errors | Task-critical errors |
  |---|---|---|
  | Airline | 47% | 13% |
  | Retail | 40% | 12% |
  | Telecom | 16% | 6% |

  Most critical errors are missing constraints or a premature stop (App. E).
- **Cost:** $0.086 per task for the agent and $0.059 for the user, about $40 for one trial of all domains at 2025 prices
  (§4.1).

**The repository today** (`sierra-research/tau2-bench`, main, read 2026-11-23). MIT licence.

- **Version.** "τ-bench 2.0" (the README).
- **Released benchmark `text-v1`:** 6 languages (en, es, pt, hi, zh, ko; no German) × 3 domains × 50 frozen tasks, which is
  900 calls at one trial. Scored at one trial (pass@1).
- **Comparability.** 2.0 is not comparable with 1.x. 1.x text submissions should have at least 4 trials.
- **Defaults.** The user simulator is `openai/gpt-5.5` (reasoning low). The communication check is a semantic LLM judge
  (gpt-5.5). Natural-language assertions are judged by `gpt-5.4-mini-2026-03-17` (`docs/running-the-benchmark.md`, "Defaults").
- **Reward** (`docs/evaluation.md`, `src/tau2/data_model/tasks.py`). The reward is the product of the components in each
  task's `reward_basis`, by default `[DB, COMMUNICATE]`. The listed `actions` are one reference trajectory that defines the
  target database, not a requirement.
- **Agent and tools** (`src/tau2/agent/README.md`, `src/tau2/orchestrator/README.md`, `src/tau2/metrics/agent_metrics.py`).
  - A custom text agent subclasses `HalfDuplexAgent` and implements `generate_next_message(message, state)`.
  - Tool calls are embedded in the returned assistant message, and the orchestrator executes them on its environment.
  - `pass_hat_k` is `comb(c, k) / comb(n, k)`, the same as `evals.PassPowK`.
- **Submission rules** (`docs/leaderboard-submission.md`). Using a planner, router, extra agent, custom tool or changed control
  flow makes a submission **custom**. It must say so and describe the method.
- **Splits.** Airline has a train split of 30 tasks and a test split of 20 for the gym interface (`split_tasks.json`).

### 2.7 SGD-X, Takanobu et al., Hudeček and Dušek

**SGD-X.**

- **Method.** For each of SGD's 45 schemas, five variants of every intent and slot name and description. They were written
  "blind" by more than 400 crowd workers and ordered from close to far by edit distance (§ SGD-X Dataset). Names seen in
  training drop from 65% (slots) and 71% (intents) to 8% and 2% (Table 1).
- **Schema sensitivity** is the mean, over turns, of the coefficient of variation of a metric across the five variants
  (Eq. 1 to 3).
- **Results.** Joint goal accuracy falls from 60.5 to 49.9 for SGP-DST (−17.6% relative) and from 72.6 to 64.0 for T5DST
  (−11.9%) (Table 2). The worst variants cost −28% and −19%.
- **Mitigation.** Training on back-translated schemas recovers 8 to 11% and lowers sensitivity by 16 to 17% (Table 3). Random
  word corruption of schemas did not help.

**Takanobu et al.**

- **Setup.** 16 system configurations on MultiWOZ, run against ConvLab's agenda-based simulator on 1,000 user goals (328, 549
  and 123 with one, two and three domains), with a 20-turn limit (§2).
- **Results.**
  - The modular pipeline with BERT NLU and rule-based state and policy reaches 80.9% success. Word-level state trackers reach
    17 to 28% (Table 1).
  - Component metrics disagree with system metrics. TRADE beats SUMBT on joint accuracy but loses as a system (22.4% against
    27.8%). SC-LSTM has much higher BLEU (51.6 against 33.1) yet 43.0% success against 80.9% (§3.2).
  - Against 100 crowd workers per system, success drops (for example from 40.4% to 14%). Simulator and human scores correlate
    at Pearson 0.46 to 0.72 (Table 5).

**Hudeček and Dušek.**

- **Setup.** An LLM pipeline: domain detection, then state updates, then a database query, then the response. Zero-shot, or
  with two retrieved examples, on MultiWOZ 2.2 and SGD with five LLMs (§3, §4).
- **Results.**
  - ChatGPT's joint goal accuracy is 0.13 zero-shot and 0.27 few-shot, against 0.60 for the supervised state of the art.
    Success is 0.31 with its own states and 0.68 with oracle states and examples (Table 2).
  - In about 10 to 20% of the inspected failed dialogues, models offered entities that are not in the database (§6.2).
  - Contamination cannot be excluded (§8).

## 3. What Robotelos can learn (B)

What Robotelos does today, for the comparison:

- **Interpreter** (`interaction`): one bounded model call proposes acts and values.
- **Planner** (`planning/taskplanner`): admission, provenance labels with a quote that code checks (P26), and open slots.
- **Behavior tree** (`planning/behavior`): `AwaitInput`, and a plan waits as a whole (P29).
- **Engine** (`engine`): it owns progress, checks values with `Accept` and `Fill`, applies an answer and its changes in one
  decision (`withAnswer`), keeps obligations as versions, and lets a question lapse.
- **Narrator** (`narrator`): writes only from facts, and code checks every claim.

| Idea from the papers | Evidence | Robotelos today | Gap or conflict | What to do |
|---|---|---|---|---|
| Understanding and state break first under noise | LAUG Tables 8 and 10; RADDLE §6.3; Hudeček Table 2 (JGA 0.13 to 0.27) | Values are checked by code, not trusted from the model | No measure of the drop per kind of noise | P2 |
| State tracking belongs to code; a model given the right state does much better | Hudeček Table 2 (success 0.31 to 0.68 with oracle state); TRACER Table 1 (oracle 0.741 against generated 0.617) | **Fits**: plan revisions and obligations in PostgreSQL are the state, changed only by engine decisions | none | Keep. Report value errors (P3) separately from dialogue errors |
| Repairs ("X, sorry I mean Y") are the most damaging disfluency | LAUG Table 11b | Hand-written live cases "four, no wait, five" and "the last word counts" | No generator; not in the fixture or `evalkit` sets | P1 |
| Recognition noise hurts most; numbers are spoken and misheard | LAUG Tables 4 and 8; RADDLE Table 5 | Voice lane: WER and entity attribution (Q3) | No recognition noise in the text and component lanes | P5, built on Q8 and Q11 |
| A misheard word can pass a check that looks for it in the text | LAUG Table 4 ("free people") | The quote rule (P26) accepts a number that the request shows | "for" heard for "four" is still a quote of the text | P3 (homophone cases); consequential fields keep `CONFIRM` |
| Unseen entities and value replacement | LAUG slot-value replacement; RADDLE Table 7 | Values are strings checked by schema | No test with unseen values or contract edges | P6 |
| Schema wording changes results | SGD-X Table 2 (−11.9 to −17.6%), Table 3 | Capability descriptions come from owners and MCP servers | Nothing tests the planner against paraphrased descriptions | P7 |
| Failure shows in the trajectory early | TRACER Table 6 (AUC 0.666 at 25%) | The ledger holds commands, waits, plan revisions, operations | No trajectory metrics; failures diagnosed by hand | P4, P11 |
| Recovery must target the cause | TRACER Table 7 | Code decides what to ask; the narrator words it | **Fits.** A runtime trigger, if ever added, must open an obligation through the engine | No runtime trigger now |
| Component metrics can disagree with system metrics | Takanobu §3.2 | evalkit (component) and scenarios (system) both exist | Nobody correlates them | Report both for each prompt change (P2, P4) |
| Lower slot error matters more than BLEU | Takanobu §3.2 (SC-LSTM) | The narrator is judged by claim checks, not BLEU | **Fits** | Never adopt BLEU for the narrator |
| A pipeline beats one monolithic model | DarwinTOD Table 2; Takanobu Table 1 | Separate interpreter, planner, engine, narrator | **Fits** | Keep |
| Online critique and arbitration cost latency | DarwinTOD Table 15 (+385% for arbitration) | Code critics only: admission, `narrator.Decode`, `Accept`/`Fill` | **Fits** | Use model critics offline only (P13) |
| Lifelong self-evolution of strategies | DarwinTOD §3, App. G.8 | Prompts are versioned and pinned; cassettes miss on change | **Conflict**: online mutation breaks pinning, replay and review | P13, offline, with a human gate |
| Simulated users are too cooperative and too fluent | TRACER-sim Table 6; τ² Table 2; LAUG Table 12; Takanobu Table 5 | Scripted users; persona user planned | Persona simulators would overstate quality without validation | P10 must add validity checks |
| The benchmark reward ignores whether the agent asked for confirmation | τ-bench §3 p. 4 | Approval obligations are durable and required | **Mismatch**: on τ, a confirmation costs turns and earns nothing | Say so in any τ comparison |
| Benchmarks expect one message per turn | τ² orchestrator README (half-duplex); MultiWOZ corpus evaluation | Turns are short, the run is durable, the narrator posts later | Interim narrator messages would hand the turn to the simulated user | The τ adapter holds them back (section 5.2) |

Two places where a paper's idea conflicts with Robotelos on purpose:

- **A learned belief state as the source of truth** (TRACER's input, DarwinTOD's state-tracking agent). In Robotelos the state is
  the plan and the obligations. Compute TRACER-style features from those. Hudeček's and TRACER's oracle results say cleaner
  state gives better outcomes and better forecasts.
- **Strategy selection by sampling** (DarwinTOD Eq. 3). Sampling makes behaviour depend on chance by design. That defeats
  replay, cassettes and the "same input, same decision" property of the fixture lane. Compare variants offline as candidates.

## 4. The eval and test SDK: coverage, plans and backlog (C)

### 4.1 What exists and what is already planned

| Piece | Where | State |
|---|---|---|
| Scenario spec, scripted user, modifiers `typos`, `filler`, `shout` | `runtime/internal/evals` | built |
| Utterance kinds (tap, type, race, hangup, rejoin, pause), per-utterance language, criteria on surfaces and obligations | `evals`, `voice-quality-test-plan.md` Q1 | built |
| Entities, `entities_heard`, recognizer-or-agent attribution | Q3 | built |
| pass@1, pass^k (no interval), verdicts, evidence levels, cassettes | `evals` | built |
| Component evals with dev and held sets, baselines, graders | `runtime/internal/evalkit`, `cmd/robotelos-eval` | built (interpreter about 110 cases, 47 held; planner; narrator) |
| End-to-end runner over the network, inspection, effect read-back, report store, catalog tiers | `runtime/internal/e2e`, `cmd/robotelos-e2e`, Q12, Q13 | built in part |
| Fixture lane, and live lanes on Ollama (`TestLive*`, `TestLiveEdge` with 26 cases, 24 answer-value turns) | `runtime/internal/scenarios`, `models` | built |
| The same specs over text and voice | `dataplane` `TestLiveGoalSpecsOverTextAndVoice` | built (opt-in) |
| pass^k and pass@k **with confidence intervals**, k ≥ 5, baselines, trend | `voice-quality-test-plan.md` §6, Q8 | planned |
| **Perturbations**: noise, microphone, packet loss, voice, speed; "drop in pass rate per perturbation" | Q8; §6 | planned (acoustic) |
| **Judges** with a human-labelled set and κ, advisory until calibrated | Q9; `test-pyramid.md` §5 step 6, §7 | planned |
| Real conversations to specs, with personal data removed | Q10; `agent-playground-plan.md` P4 ("save as test") | planned |
| Model-played customers with simulator checks (EVA-Bench) | `conversation-model-plan.md` Epic 3; voice plan §4 (T5) | planned |
| Inspection snapshot: planning calls, operation ledger, Goal criteria, interpreter decision per turn | `test-pyramid.md` §3.3 | partly built (counts) |
| Grader interface: code, expectation and judge graders | `test-pyramid.md` §7 | partly built (`evalkit` graders) |
| Named durable barriers; record duplicates, UNKNOWN resolution, API verification | `ROBOTELOS-AGENT-E2E-SCENARIOS.md` | specified |
| Modifiers for corrections, interruptions, contradictions, intent change | `conversation-model-plan.md` Epic 1 and "User" | planned |

### 4.2 Coverage against the dimensions of the papers

| Dimension | Paper | Covered or planned | Not covered |
|---|---|---|---|
| Character and word noise | LAUG word perturbation, RADDLE typos | `typos` (letter swap) | deletion, insertion, swap of words; keyboard noise |
| Paraphrase, verbosity, simplification | LAUG, RADDLE | hand-written cases | paired clean and varied sets; a generator |
| Recognition noise | LAUG, RADDLE | voice lane, Q3, Q8 (live acoustic) | replay of recognized text in the text and component lanes |
| Disfluency, repairs | LAUG | `filler` prefix; corrections planned (Epic 1) | repairs, restarts, repeats with protected entities |
| Unseen entities | LAUG, RADDLE | none | values in no prompt; contract edges |
| Out-of-domain | RADDLE | a few cases, graders | heterogeneous sources, mixes |
| Mixed noise levels | RADDLE Env-1 to Env-3 | none | the curve |
| Schema variation | SGD-X | none | capability-description variants |
| Trajectory | TRACER | inspection counts; barriers specified | oscillation, re-asks, refused answers, coverage per turn |
| Simulator validity | τ², TRACER-sim, Takanobu | simulator checks planned (voice plan §4) | outcome agreement with real sessions; error taxonomy |
| Self-evolution | DarwinTOD | none (by design) | an offline candidate loop |

### 4.3 Backlog

Rules for every item:

- **The code holds no word of any language** (ledger, 2026-11-23). Generators change characters and word order. Words they add
  (fillers, edit terms, spellings, paraphrases) come from the spec or a data file.
- **Entity spans are protected**, as LAUG protects slot spans (`Utterance.Entities`).
- **In the fixture lane** a perturbation tests plumbing (determinism, entity protection, labels kept, reports). **The live lane
  (Ollama: qwen3:8b, gemma4:12b, qwen3.8:27b) measures quality**, with k trials and the drop against clean input.
- **Status** says whether the item is already planned (with the slice), partly covered, or new. "Papers add" says what is
  beyond the plan.

| # | Item | Status | Papers add | Package or file | What it does | Effort | Fixture lane | Live lane |
|---|---|---|---|---|---|---|---|---|
| P1 | Text-noise modifiers | Partly planned: `conversation-model-plan.md` Epic 1 (corrections, interruptions, contradictions); voice plan §4 names "perturbation modifiers"; Q8 is acoustic only | LAUG's word operations, repairs, restarts and repeats, entity-span protection, invariance against directional labelling | `evals/spec.go`, `evals/user.go`, `evals_test.go` | Kinds `char_drop`, `char_dup`, `word_swap`, `word_drop`, `repeat`, `restart`, `repair`, `filler_inside`, `no_punct`, `lower`. Seeded; never inside an entity; spec text required where words are added | S to M | same seed gives same text; entities intact; intent kept; mutation of the protection caught | specs with modifiers via `robotelos-e2e --profile live`, pass^k per kind |
| P2 | Component-level noise sweep and drop report | Partly planned: voice plan §6 "drop in pass rate per perturbation" at the scenario level (Q8) | The same drop at component level, cheap and per kind, reported like LAUG Table 8 | new `evalkit/perturb.go`, `evalkit/report.go`, `cmd/robotelos-eval` | Derive cases per kind (`d05~word_drop@3`); one group per kind with exact rate, false work, unusable, and the drop; `Compare` gates per group; `--perturb` | M | a fake model that fails on perturbed text gives the expected groups | dev to tune, held to judge, baseline per model; first table of drops as an L proof |
| P3 | Answer-value dataset and obligation/slot scorers | New (the grader interface of `test-pyramid.md` §7 exists; this target does not) | Homophones and misheard numbers (LAUG Table 4), repairs, unseen values; value scorers separate from dialogue scores (Hudeček) | new `evalkit/values.go`, `testdata/values.json`, `cmd/robotelos-eval` | Move the 24 `answerCases` into dev and held sets; graders `right-values`, `no-invented-value`, `not-an-answer`, `right-field`, `change-applied` | M | fake model, grader tests | `robotelos-eval values`; P2 applies |
| P4 | Trajectory metrics from the ledger | Partly planned: `test-pyramid.md` §3.3 (inspection snapshot), E2E scenarios (barriers, duplicates, UNKNOWN) | TRACER's features on durable state: oscillation, re-asks, refused answers, open-slot coverage per turn, lapsed obligations, turns to the Goal; an offline early-failure analysis | `evals/check.go` (`Trajectory`), `evals/spec.go` (`questions_at_most`, `reasks_at_most`, `revisions_at_most`), a reader in `scenarios`, the inspection | Computes the features per run and puts them in the report | M | exact counts gate the open-slot scenarios | P50 and P90 against baseline; which early features predict failed live runs |
| P5 | Recorded recognition noise for text lanes | Partly planned: Q8 (live acoustic perturbations), Q11 (local speech) | Record the hearings of Q8 and Q11 once, at two noise levels as RADDLE did, and replay them in text and component lanes | `evals/spec.go` (`asr` modifier), new `evals/heard.go`, a tool next to the voice stack | Recorded set keyed by text, voice, recognizer and version; replay only; a missing hearing is an error | M | replay | interpreter, planner and narrator on heard text; Q8 stays the live audio test |
| P6 | Unseen entities and contract edges | New (Q1b fixtures seed data; they do not vary values) | LAUG slot-value replacement; RADDLE unseen entities | `evals/spec.go` (`variants`), `e2e`, `scenarios` | Directional variants: unseen values, party size 1, 12, 13, times in words; expected effects follow | S to M | `Fill` refuses 13, accepts 12, and the person hears it | pass^k per variant |
| P7 | Capability-description variants | New | SGD-X: five human-reviewed variants from close to far; sensitivity as the mean per-case coefficient of variation; random word corruption is not a substitute | `evalkit/planner.go` (catalog override), new `testdata/catalog-variants.json` | Planner graders per variant, plus sensitivity | M | override and metric tests | `robotelos-eval planner --catalog-variants` |
| P8 | Out-of-domain set | Partly covered (interpreter cases, planner graders, `unsupported-mail.json`) | RADDLE: heterogeneous sources at mix levels | `evalkit/testdata/interpreter.json`, `planner.json` | Held cases from other domains, social-media style, mixed languages | S | decoding | false work per source |
| P9 | Mixed noise levels | New | RADDLE Env-1 to Env-3; LAUG's co-occurring issues | `e2e` `Options`, `cmd/robotelos-e2e` | `--perturb-mix 0.1\|0.5\|0.8`, combinations | S after P1 | runner test | the curve for Robotelos |
| P10 | Model-played persona user | Already planned: `conversation-model-plan.md` Epic 3; voice plan §4 (T5, EVA-Bench regeneration); playground D3 | Validity before use: simulator errors classed critical or benign (τ² App. E); outcome agreement with real sessions and a blind human-or-simulator test (TRACER-sim); constrain the simulator with its own tools and state (τ² §1); terse, imperfect, incremental behaviour (TRACER-sim Table 6) | as planned | as planned, plus the checks | L | fake model-played user | k trials; simulator model named in the report |
| P11 | Failure attribution beyond recognition | Partly built: Q3 (recognizer or agent) | Text-level causes from P4 and the recorded interpreter lines; TRACER's taxonomy as a starting vocabulary | new `evals/attribution.go`, `e2e` report | Classes: interpreter label, invented value, question-first path, silent refusal, recognizer, simulator | M | table tests | counts per cause nightly |
| P12 | Intervals on pass^k | Already planned (voice plan §6, Q8) | Nothing new. τ's `pass_hat_k` equals `evals.PassPowK` (verified), so results are directly comparable | as planned | Build with Q8 | S | | |
| P13 | Offline prompt-candidate loop | New | DarwinTOD's mutation and consolidation, offline, judged on held data and pass^k; a stronger model for proposals (DarwinTOD Figure 8) | new `cmd/robotelos-eval/evolve.go` | Proposes prompt variants from failing dev cases; runs dev; runs held once; outputs a diff for review; never writes the prompt store | L | fake model; held read once per candidate set | Ollama |
| P14 | `TestLiveEdge` as specs | Already planned in principle (Q12: built scenarios run over the e2e suite) | Nothing new | `e2e/testdata/`, `scenarios` | Turn the 26 edge cases into specs | M | scripted where possible | `robotelos-e2e --profile live` |

Judges (Q9) stay as planned. None of the dimensions above needs a judge; the durable state and deterministic checks can judge
them.

## 5. Public benchmarks (D)

### 5.1 Candidates

| Benchmark | What it scores | Metrics | Status | Fit for Robotelos |
|---|---|---|---|---|
| τ-bench family (`sierra-research/tau2-bench`, MIT) | Agent with tools and a policy against an LLM-simulated user; airline (50 tasks), retail (114), telecom (2,285; 114 in the paper); 2.0 adds 6 languages and voice | Reward = product of the task's `reward_basis`; pass^k (`pass_hat_k`); 2.0 leaderboard at one trial | Active (taubench.com); 2.0 not comparable with 1.x | **Best fit.** End-state grading, pass^k, confirmation policies. A custom submission. Needs a tool bridge and read-then-act |
| MultiWOZ, corpus-based (mwzeval) | Response per turn given gold history | Inform, Success, BLEU, Combined | Standard scripts (Nekvinda and Dušek, not read) | **Poor.** Gold system turns would have to enter Robotelos's durable state. BLEU penalizes the narrator (Takanobu §3.2). LLMs are weak at the delexicalized form (Hudeček Table 2) |
| MultiWOZ, simulator-based (ConvLab) | Whole dialogues against a simulator on 1,000 goals | Success, inform F1, match rate, turns | ConvLab-3 maintained | **Medium.** Interactive; needs the MultiWOZ database as capabilities and an adapter. Simulator scores overstate human results (Takanobu Table 5) |
| SGD and SGD-X | State tracking on schemas | JGA, schema sensitivity | Data public (licence not checked) | **Poor as a score** (no per-turn belief state); **good as a method** (P7) |
| BFCL v4 | Function calls of the model | Accuracy per category | Active; rated "Flawed" by Epoch AI (not read in full) | **Poor.** Scores the model, not Robotelos |
| ABCD | Action state tracking and cascading success on fixed transcripts | Accuracy | Public (paper not read) | **Poor.** No interactive evaluator |
| RADDLE | Few-shot state tracking and end-to-end with a checklist | JGA, Combined, accuracy, F1 | Platform and data unreachable (section 2.2) | **None as a score.** Use the checklist internally |
| LAUG data | Dialogue-act F1 on perturbed MultiWOZ 2.3 | F1 | Toolkit Apache-2.0; data licence not checked | **Poor as a score.** Possible seed utterances after a licence check |

### 5.2 What a τ adapter needs (verified against the repository)

The agent interface and tool flow are confirmed (section 2.6):

- A text agent is a `HalfDuplexAgent` whose `generate_next_message` returns an assistant message.
- Tool calls go inside that message, and the orchestrator executes them on its own environment.
- Only one party acts at a time: agent to user, agent to tool, tool back to agent.

The adapter has four parts:

1. **A thin Python agent**, registered through a factory (`create_agent(tools, domain_policy, **kwargs)`). It opens a Robotelos
   conversation and passes each user message to it.
2. **A Go bridge provider in Robotelos** for each τ tool. When the engine dispatches an operation, the bridge hands the call to the
   Python agent. The agent returns it as a tool call, the orchestrator executes it, and the result comes back as a tool message.
   The agent posts the result to the bridge, which completes the operation. The calls stay in τ's trajectory and change τ's
   database, which the end-state check needs. Idempotency keys and the UNKNOWN rule stay Robotelos's: a call that never returns is
   UNKNOWN, never retried blindly.
3. **Holding back interim narrator messages.** In half-duplex mode, any text the agent returns passes the turn to the simulated
   user. Robotelos's acknowledgement ("on it") would therefore end the agent's turn before the tools run. The agent must return
   text only when Robotelos waits for the person (an open obligation) or the work is finished, and must merge the messages of that
   stretch into one.
4. **The domain policy as agent instructions, and the tools in the catalog.** Approvals stay on. The τ policies require an
   explicit "yes" before writes (τ-bench App. B.1), so Robotelos's approval obligations are the expected behaviour. The reward does
   not check them (τ-bench §3, p. 4).

**Prerequisite.** τ tasks interleave reads and writes. The Goal strategy plans first; it needs replanning after read results,
or the ReAct strategy, which is still open in the ledger.

**Effort** (my estimate). About 2 weeks for parts 1 to 3 (M), once read-then-act exists (L, the larger part).

**Classification.** Under the submission rules, Robotelos is a **custom** submission, because it adds a planner and its own
control flow. It must declare that and describe its method.

**Cost.** The paper's price points are $0.059 per task for the gpt-4.1 user simulator and about $40 for one trial of all
domains with a gpt-4.1 agent (τ² §4.1). With the agent on Ollama, the API cost is the simulator and the judges. The 2.0 defaults
(gpt-5.5 user, gpt-5.5 communication judge, gpt-5.4-mini assertion judge) have no published cost; the repository's "Cost and
time" section is still a TODO.

**Which scoring rules apply.** The repository's documentation and its task files disagree.

- **Documentation** (`docs/evaluation.md`): rewards default to `[DB, COMMUNICATE]`, and airline, retail and telecom never use
  action matching.
- **Task files on main:**
  - airline: all 50 tasks are `[DB, COMMUNICATE]`;
  - retail: all 114 tasks have `DB`, and 112 of them add `NL_ASSERTION`, an LLM-judged component;
  - telecom: all 2,285 tasks have `ENV_ASSERTION`, and 32 add `ACTION`.

The 2.0 frozen subsets bind their own task replacements. Record the exact release, the reward basis and the judge models with
any result.

### 5.3 Validity warnings and defensible claims

- **The model dominates the score.** Report the model, version, quantization, temperature, prompt references, strategy and
  hardware. A score is "Robotelos with model X".
- **The user simulator errs and is too cooperative.**
  - In retail and airline, τ²'s gpt-4.1 simulator made errors in 40 to 47% of annotated conversations; 12 to 13% were critical
    (τ² Table 2).
  - Fluent LLM simulators are easy to tell from people and misjudge outcomes (TRACER-sim Tables 1 and 6).
  - Real users lower scores sharply. LAUG's F1 falls from about 91 to 93 to about 64 to 65 (Table 12). Takanobu's success
    falls, for example, from 40.4% to 14% (Table 5).

  Use the leaderboard's simulator for a leaderboard claim, and say that it is simulated.
- **Judges sit inside some rewards.** τ 2.0 checks communication with a semantic judge, and retail tasks on main include
  judge-scored assertions. The score depends on those judge models.
- **Contamination.** MultiWOZ and SGD are years old; Hudeček et al. cannot exclude exposure (§8). τ tasks are public on GitHub,
  with a train/test split only for the gym interface. Check by perturbation: a large drop under SGD-X-style or LAUG-style
  variation on a public set, against a small drop on Robotelos's own held set, points to memorization.
- **Versions.** τ 2.0 and 1.x are not comparable. τ-bench's original repository marks its tasks as outdated. Name the release
  and the frame.
- **Test discipline.** Tune on τ's train split or on Robotelos's own sets, never on the scored frame. Run the final configuration
  once. DarwinTOD's repeated test evaluation is the example to avoid.
- **Variance.** pass^1 hides inconsistency (τ-bench: pass^8 below 25% in retail for gpt-4o). Report pass^k with intervals.
  The 2.0 leaderboard itself is pass@1, so add pass^k in the write-up.

**Defensible claims, strongest first:**

1. "With the same model and the same simulated users, Robotelos's agent reached pass^4 of a ± c, against b ± d for τ's default
   tool-calling agent, on τ-bench release r, domain retail, n tasks, k = 4, on date D, configuration published." This isolates
   what the architecture adds, and it is the most honest marketing claim.
2. "τ-bench leaderboard entry (custom): Robotelos with model X, text-v1." Valid as stated. Avoid "state of the art".
3. "Under LAUG and RADDLE-style noise, Robotelos's understanding loses x points" (P2, P9). It is an internal benchmark, so publish
   the method and the data.

Claims to avoid:

- MultiWOZ numbers next to papers that used other scripts;
- BFCL scores as Robotelos's;
- "robust" without a measured drop;
- any claim of exactly-once effects.

### 5.4 Which first

**τ-bench first.** Start in-house on the 1.x-compatible English domains (airline 50, retail 114) with k = 4, then the 2.0
`text-v1` frame. It matches pass^k and Robotelos's evidence rule, it rewards policies and durable effects, and buyers of LLM agents
recognize it. The step before it is read-then-act.

If that step is months away, the fallback is a simulator-based MultiWOZ run through ConvLab. It needs no read-then-act but
carries less weight.

## 6. Roadmap (E)

**Next two weeks.**

1. P1: text-noise modifiers with entity protection, test first.
2. P3: the value dataset and scorers.
3. P8: out-of-domain cases.
4. P2: the component sweep, then the first live robustness baseline on three Ollama models, recorded as an L proof.
5. A one-page τ adapter design for agreement, based on section 5.2: the bridge, holding back narrator messages, custom
   classification, reward basis per release.

**Next two months.**

1. P4 and P11: trajectory metrics and attribution, then the offline early-failure analysis.
2. P6, P7 and P9: unseen values, capability-description variants, mixed noise levels.
3. Join the planned slices rather than duplicate them: intervals and acoustic perturbations with Q8 (P12, P5), the persona user
   with its validity checks (P10), and the edge cases into the Q12 catalog (P14).
4. Read-then-act (ReAct or replanning after reads). Then the τ adapter and the in-house same-model comparison. Decide on a
   custom submission from that result.
5. P13 only after held-set discipline and the noise baselines exist.

## 7. What I could not verify

- **Garbled tables.** Some tables broke in text extraction: RADDLE Table 2, DarwinTOD Table 1, Hudeček Table 3. Numbers quoted
  from them were matched by hand. DarwinTOD's rows were checked by recomputing Combine. Hudeček's human-study table is cited only
  qualitatively.
- **Not read in full:** BFCL, ABCD, ConvLab-3 and Nekvinda and Dušek. Their statements here come from abstracts or search
  summaries.
- **τ-bench.** I did not verify:
  - that the bridge works end to end;
  - the cost of 2.0 runs with its default models;
  - which reward basis the 2.0 frozen subsets use. Documentation and task files on main disagree (section 5.2).
- **Licences of the MultiWOZ, SGD/SGD-X and LAUG data:** not checked.
- **Code of DarwinTOD and both TRACER papers:** not inspected. Whether DarwinTOD's agents see the user goal at test time is not
  stated in the paper.
- **No repository test was run.** The results of `TestLiveEdge` are not in the ledger's proof table.

## Sources

Papers read in full (arXiv):

- LAUG: Liu, Takanobu, Wen, Wan, Li, Nie, Li, Peng, Huang. ACL-IJCNLP 2021. https://arxiv.org/abs/2012.15262 ;
  https://github.com/thu-coai/LAUG
- RADDLE: Peng, Li, Zhang, Zhu, Li, Gao. ACL-IJCNLP 2021. https://arxiv.org/abs/2012.14666 ; platform link (dead)
  https://aka.ms/raddle ; https://www.microsoft.com/en-us/research/publication/raddle-an-evaluation-benchmark-and-analysis-platform-for-robust-task-oriented-dialog-systems/
- TRACER, early failure detection: Nourbakhsh, Slavin, Yang, Rios. 2026. https://arxiv.org/abs/2607.03974 ;
  https://github.com/erfan-nourbakhsh/TRACER
- TRACER, user simulation: Chen et al. 2026. https://arxiv.org/abs/2609.28690 ; https://github.com/ChenGeng0102/TRACER
- DarwinTOD: Zhang, Liu, Wang, Zhang, Zhu, Li. ACL 2026. https://arxiv.org/abs/2601.07248 ; https://github.com/carsonz/DarwinTOD
- τ-bench: Yao, Shinn, Razavi, Narasimhan. ICLR 2025. https://arxiv.org/abs/2406.12045 ;
  https://github.com/sierra-research/tau-bench
- τ²-bench: Barres, Dong, Ray, Si, Narasimhan. ICML 2026. https://arxiv.org/abs/2506.07982 ;
  https://github.com/sierra-research/tau2-bench ; https://taubench.com
- SGD-X: Lee, Gupta, Rastogi, Cao, Zhang, Wu. AAAI 2022. https://arxiv.org/abs/2110.06800 ;
  https://github.com/google-research-datasets/dstc8-schema-guided-dialogue
- Takanobu, Zhu, Li, Peng, Gao, Huang. SIGDIAL 2020. https://arxiv.org/abs/2005.07362
- Hudeček, Dušek. SIGDIAL 2023. https://arxiv.org/abs/2304.06556

Repository files read (`sierra-research/tau2-bench`, main, 2026-11-23): `README.md`, `LICENSE`, `docs/evaluation.md`,
`docs/running-the-benchmark.md`, `docs/leaderboard-submission.md`, `docs/task-subsets.md`, `src/tau2/agent/README.md`,
`src/tau2/orchestrator/README.md`, `src/tau2/data_model/tasks.py`, `src/tau2/metrics/agent_metrics.py`, and
`data/tau2/domains/{airline,retail,telecom}/tasks.json` and `split_tasks.json`. Also `sierra-research/tau-bench`: `README.md`,
`LICENSE`.

Read as abstract or search summary only:

- Nekvinda and Dušek, GEM 2021. https://arxiv.org/abs/2106.05555
- Zhu et al., ConvLab-3. https://arxiv.org/abs/2211.17148
- Chen et al., ABCD, NAACL 2021. https://arxiv.org/abs/2104.00783
- BFCL. https://gorilla.cs.berkeley.edu/leaderboard ; https://epoch.ai/benchmarks/berkeley-function-calling-leaderboard/review
- Sierra, τ³-bench. https://sierra.ai/blog/bench-advancing-agent-benchmarking-to-knowledge-and-voice

Repository documents and code read in this repository:

- `AGENTS.md`.
- This folder: `ROBOTELOS-AGENT-PROGRESS.md`, `DESIGN-TASK-CONTRACT.md`, `ROBOTELOS-AGENT-E2E-SCENARIOS.md`.
- `docs/architecture/`: `voice-quality-test-plan.md`, `test-pyramid.md`, `voice-e2e-plan.md`, `agent-playground-plan.md`, and
  `conversation-model-plan.md` (searched).
- `runtime/internal/`:
  - `evals/*`;
  - `evalkit/{evalkit,report,planner,narrator}.go` and `testdata`;
  - `e2e/e2e.go`;
  - `scenarios/{scenario_test,fakes,live_edge_test,live_openslots_test}.go`;
  - `interaction/{interpretation,interpreter,router}.go`;
  - `models/live_interpreter_test.go`;
  - `dataplane/live_voice_integration_test.go`;
  - the package comments of `engine`, `planning/behavior`, `narrator`, `goalagent`.
- `runtime/cmd/robotelos-eval`.
