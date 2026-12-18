# Study: harness and proactivity patterns from Codex and OpenClaw

> Status: PROPOSED | 2026-12-18 | STUDY, decides nothing. Input to epic https://github.com/robotelos/robotelos/issues/592. Evidence: two read-only passes over shallow clones of `openai/codex` (`codex-rs`) and `openclaw/openclaw` (docs release about 2026.12) made on 2026-12-18 by delegated agents; only the cited paths were spot-checked to exist (16 of 16), function bodies were mostly not read, nothing was run. A third pass read the OpenClaw proactivity code (section 4.6); it corrected the first pass in six places, all fixed below. A fourth pass, an independent review against the Goal Manager, Task Planner and Behavior Tree and against robotics practice, changed several verdicts; section 4.7 sorts every pattern into a `react` track, a `goal_task` track and a track both share, and it wins over the "fit" columns of sections 4.1 to 4.5 where they differ. Robotelos facts were read from `main` at `b414737` on 2026-12-18, not run.

## 1. Question

Epic #592 asks for a persistent personal assistant with durable proactive updates, ongoing responsibilities and memory. Can the Robotelos harness and engine be improved by what Codex and OpenClaw do, so that Robotelos becomes cloud native, multi-tenant and **proactive** (acts on schedules, events and webhooks, not only on user turns)?

## 2. Where Robotelos stands (read from `main` at `b414737`, 2026-12-18)

| Area | State | Source |
|---|---|---|
| Engine, Operation ledger, fencing, `UNKNOWN`, `fact_seq` wake-ups | built | ADR 0002, `runtime/dataplane/engine` |
| Harness | prototype, `Start` and `Inspect` only; stream and message set (`Model`, `Invoke`, `Emit`, `Yield`) not built | `harness/`, ADR 0021 |
| `react` strategy and step executor | partial packages exist (`runtime/dataplane/react`: `next.go`, `budget.go`; `runtime/dataplane/steps`); ADR 0021 and 0024 still say "Implemented: no" and this study did not check whether production code calls them | ADR 0021, ADR 0024 |
| Turn queue | built (`robotelos_agent_turns`, lease, heartbeat, `SKIP LOCKED`; migrations `20261113120800`, `20261207100300`) | `queues-and-schedulers.md` |
| Delayed jobs, schedules | proposal only, no table; issues #294 (S34) and #597 depend on it | `queues-and-schedulers.md` |
| Inbound triggers (Slack events, webhooks) | none found | grep of `db/`, `runtime/` |
| Long-term memory | none found (epic child #596) | same |
| Open goals per conversation | five (`MaxOpenGoals`) | `runtime/dataplane/engine/submit.go:73` |
| Tenant isolation | row level security, tokens; workload isolation profiles are Proposed | ADR 0023, `rls-multitenancy.md`, ADR 0046 |

The proactive agent therefore needs five things the platform lacks: **triggers in, schedules, gating before the model, delivery out, memory.** The execution core it will stand on exists.

## 3. What the two systems are, and what does not transfer

- **OpenClaw** is one Node gateway per trust boundary; its own trust model says mutually adversarial users are unsupported (`docs/gateway/security/trust-model.md`). State is SQLite plus markdown files, the scheduler runs in the process, plugins are trusted in-process code, and `tools.sessions.visibility` defaults to `all`. The mechanisms transfer; these defaults must not.
- **Codex** is a single-user agent whose `Session` holds live state and a rollout writer as the source of truth. That conflicts with `harness/AGENTS.md` ("holds no authoritative state"). Its seams (`ThreadStore`, `QueueStore`, `SessionTask`, `TurnInput`) are what to copy: state moves behind the engine, and a step receives history and returns events and effect requests.
- **Codex has no scheduler in the tree.** It has the hooks a scheduler needs (heartbeat provenance, a durable input queue, idle dispatch). The scheduler belongs in the Robotelos engine.

## 4. Patterns, ranked, with the Robotelos fit

Fit: **adopt** (fits ADR 0002 as is), **adapt** (idea yes, mechanism changes), **skip**.

### 4.1 Proactivity core

| # | Pattern | Evidence | Robotelos mapping | Fit |
|---|---|---|---|---|
| 1 | One job table for `at`, `every`, `cron` (with zone), `event` triggers; heartbeat is only a default job | OpenClaw `src/cron/*`, `default-proactive-job.ts`; heartbeat retired into jobs (`docs/gateway/heartbeat.md`) | `robotelos_schedules` plus occurrences, claimed with `SKIP LOCKED` by whoever advances `next_run_at` in the same transaction (the design already in `queues-and-schedulers.md`). OpenClaw's single in-process loop is the thing to replace. It catches missed slots up in bounded form (5 at once, the rest staggered, agent jobs delayed 2 minutes; `cron.skipMissedJobs` turns it off), see section 4.6. | adapt |
| 2 | Gates before the model: active hours, idle-only, skip-if-scratch-empty, read-only condition check, no-model command payloads | OpenClaw `docs/automation/cron-jobs/*` | Cost control: most ticks should spend zero tokens. A gate is an engine decision recorded as an Operation outcome `skipped(reason)`. | adopt |
| 3 | Typed result and silence: `record_result` enum (`no_change`, `progress`, `done`, `blocked`, `needs_attention`), a visible/silent/empty disposition, a revision-checked job scratch fed into the next run | OpenClaw `docs/automation/cron-jobs/payloads.md`; reply `NO_REPLY` token | Use a typed field the engine reads, not magic strings in text. Scratch is a row with an expected revision. | adapt |
| 4 | Run isolation: targets `main`, `isolated` (fresh session), `current` (bounded read of the creating chat), `session:<key>`; an ended run accepts no more turns | OpenClaw `docs/automation/cron-jobs/*`, session keys in `src/routing/session-key.ts` | A proactive run is its own AgentExecution with a parent link and a bounded context read, never a turn inside the user's conversation. Fits the Goal, AgentExecution and Conversation identities. | adopt |
| 5 | Run as the requester, revalidated on every fire; the tool policy is stored with the job | OpenClaw `docs/concepts/multi-user.md`; Codex re-checks the account owner at queued turns | The engine re-authorizes at fire time (ADR 0029 delegated identity). A revoked member's schedule stops. | adopt |
| 6 | Durable per-thread input queue, drained when the thread goes idle, under a dispatch lock; `Started`, `Steered`, `Accepted`, `NotSubmitted` outcomes; `turn_trigger` and lineage ids | Codex `ext/queue/src/service.rs`, `protocol/src/turn_input.rs`, `cloud-client/src/turns.rs` (`StartIfIdle`) | Generalize `robotelos_agent_turns`: every input (user, schedule, event, goal) is a queued row with a `trigger` and a parent id; dispatch is a fenced claim. | adopt |
| 7 | Goal continuation on idle with a budget; the objective is injected as untrusted context | Codex `ext/goal/src/runtime.rs`, `steering.rs`, `accounting.rs` | The engine, as the only Goal authority (ADR 0030), decides the next continuation; a token and call budget bounds it. | adopt |
| 8 | Heartbeat provenance and coalescing of duplicate scheduled inputs | Codex `history/src/heartbeat.rs`, `reconciled_retained_context.rs` | A unique key on `(schedule, slot)` already prevents a duplicate occurrence; keep the trigger tag for the transcript. | adapt |
| 9 | Standing intents: event-conditioned triggers with a cooldown, a fire budget and an expiry, matched by a cheap prefilter before any model call | OpenClaw `docs/concepts/standing-intents.md` | A tenant-scoped table; the prefilter runs in the gateway. Cheap, bounded, good first proactive feature after schedules. | adopt Note: OpenClaw matches only on an incoming interactive user turn, so a standing intent never starts anything by itself; it is a reminder trigger, not a proactive one. |
| 10 | Webhook and event ingress: a dedicated token or HMAC per tenant, an `Idempotency-Key`, accept then wait, an allowlist of agent ids, an isolated session by default | OpenClaw `docs/automation/cron-jobs/webhooks.md`, `extensions/mcp-events` | The gateway persists the event as a fact in the same transaction as its wake-up (ADR 0002 decision 4). The ledger is the dedupe store. | adopt Note: OpenClaw's hook idempotency cache is process memory and is lost on restart (a retry after a restart can run twice); only its MCP-events plugin and its queue are durable. Robotelos must dedupe in the ledger. |
| 11 | Slack as a channel: dedupe by logical message identity, not delivery id; edit-in-place progress cards; approvals as interactive messages | OpenClaw `extensions/slack/src/*` (`events.ts`, `exec-approvals.ts`, `progress-blocks.ts`) | A channel adapter outside the engine; conversation key leads with the tenant. Needs a decision on how it relates to MCoP and the channels slice. | adapt |
| 12 | Binding-based routing (workspace, channel, user to agent). Routing never grants access; no match fails closed | OpenClaw `src/routing/resolve-route.ts`, `docs/concepts/agent-bindings.md` | A tenant-scoped rule table in front of ADR 0023 addressing. | adopt |

### 4.2 Delivery

| # | Pattern | Evidence | Robotelos mapping | Fit |
|---|---|---|---|---|
| 13 | Delivery states Delivered, Not delivered, **Unknown**; Unknown is not retried; an attempt fence; a separate destination for failure alerts | OpenClaw `src/cron/delivery-plan.ts`, `delivery-attempt-fence.ts` | Same shape as ADR 0002 decision 7. A message to Slack is an Effect with a stable idempotency key; an ambiguous send is `UNKNOWN` and resolves by evidence. | adopt |

### 4.3 Harness, sandbox, credentials

| # | Pattern | Evidence | Robotelos mapping | Fit |
|---|---|---|---|---|
| 14 | Brain and hands: a remote executor for processes and files, chosen per turn | Codex `exec-server/`, `environment_selection/` | Matches ADR 0001 and 0022. The engine is the brain; the execution host is replaceable. | adopt |
| 15 | Egress proxy with a credential broker: the sandbox holds placeholders; the proxy substitutes secrets at approved HTTPS destinations; per-request policy | Codex `network-proxy/src/credential_broker/`, `secret_substitution.rs`; OpenClaw `docs/gateway/cloud-workers.md` | A template for the Broker (ADR 0002 decision 5) and for ADR 0025 and 0036. The harness never holds a key. | adopt |
| 16 | Client-defined tools answered by the engine: the harness emits a call, the engine fulfils it | Codex `protocol/src/dynamic_tools.rs`, `item/tool/call` | This is the `Invoke` message of ADR 0021 under another name. Confirms the design. | adopt |
| 17 | Typed command log in, typed event stream out; a raw event log kept apart from a projected item view | Codex `protocol/src/protocol.rs` (`Op`, `EventMsg`), `thread_history_projection.rs` | Ledger rows are the raw log; the API serves a projection. Informs the build of the harness stream. | adopt |
| 18 | Three layers: sandbox, tool policy, elevated; an "explain the effective policy" call | OpenClaw `docs/gateway/sandbox-vs-tool-policy-vs-elevated.md` | The release pins the tool set (ADR 0013). An explain endpoint helps tenant admins and review. | adopt |
| 19 | Rules as data with built-in examples (`match`, `not_match`), `allow`, `prompt`, `forbidden` | Codex `execpolicy/`, `execpolicy-rules/` | A per-tenant, versioned rule set the engine owns; the examples run as tests. | adopt |
| 20 | Config layers with admin-enforced constraints (cloud, then tenant requirements, then user) | Codex `config/src/config_requirements.rs`, `cloud_config_layers.rs`, `constraint.rs` | The policy model for multi-tenancy: a tenant admin can lock a value a user cannot change. | adopt |
| 21 | Auto-reviewer for unattended escalations, run as an isolated child session | Codex `core/src/guardian/` | A scheduled run has nobody to approve. The review is an engine step with its own budget; high-risk classes still need a person (ADR 0036). | adapt |
| 22 | Turn suspension and recovery: record the input durably, flush, then hand to another worker | Codex `core/src/session/turn_suspension.rs`, `daemon_recovery.rs`; OpenClaw `docs/gateway/restart-recovery.md` (no replay, no exactly-once) | Robotelos is stronger: epoch fencing and replay from the transcript. Keep the rule "recover only what is durably recorded". | adapt |

### 4.4 Memory and context

| # | Pattern | Evidence | Robotelos mapping | Fit |
|---|---|---|---|---|
| 23 | Provenance columns the model cannot write: origin (`owner`, `agent`, `untrusted`, `system`) and session kind; unknown is never defaulted to `owner`; taint spreads after a network read | OpenClaw `docs/concepts/memory-architecture.md` | The strongest anti-poisoning pattern found. Required before any memory that a proactive run can write. | adopt |
| 24 | Hygiene: cron, heartbeat and subagent sessions never create durable memory candidates; recalled text is not re-extracted | same | Proactive runs read memory and write only job scratch and results. | adopt |
| 25 | Two-phase background memory: extract per idle thread, then consolidate; claims and caps in the state store | Codex `memories/README.md`, `ext/memories` | A ledger-claimed job per tenant. OpenClaw removed its own auto-promotion ("Dreaming") because writing is the hard part; add a reviewable proposal step. | adapt |
| 26 | Flush notes before compaction; compaction as a recorded step with retention marks | OpenClaw `docs/concepts/compaction.md`; Codex `core/src/compact*.rs` | ADR 0002 already lists compaction as an open question. Make it an Operation. | adopt |
| 27 | Tiers: instructions, curated core, episodic, prospective | OpenClaw `docs/concepts/memory-architecture.md` | Tenant-scoped Postgres rows (full text and vectors), never files. | adapt |

### 4.5 Operations and safety

| # | Pattern | Evidence | Robotelos mapping | Fit |
|---|---|---|---|---|
| 28 | Queue modes `steer`, `followup`, `collect` with debounce, a cap and bounded priority aging | OpenClaw `docs/concepts/queue.md` | The fairness item left open in `queues-and-schedulers.md`: per-tenant and per-conversation concurrency keys. | adopt |
| 29 | Per-provider backoff and failover order: bounded retry, credential rotation, model fallback | OpenClaw `docs/concepts/model-failover.md` | Quotas in Postgres per tenant and per provider route, not host memory. | adopt |
| 30 | Tool-loop guard: nudge on the 3rd identical call, block on the 20th | OpenClaw `docs/tools/loop-detection.md` | A cheap engine check on the operation keys of ADR 0002 decision 6. | adopt |
| 31 | Reader agent for untrusted content: tool-less, summarizes, never acts; external content wrapped | OpenClaw `docs/gateway/security/prompt-injection.md` | Needed because event-driven runs read content nobody reviewed. | adopt |
| 32 | Trace context on every submission; a metadata-only audit ledger | Codex `otel/src`; OpenClaw `docs/gateway/audit.md` | Fits `observability.md` and ADR 0006. | adopt |
| 33 | Subagents: nesting depth, per-spawner concurrency, a parked parent that wakes on child completion | OpenClaw `docs/tools/subagents.md`; Codex `core/src/agent/` | A child is an AgentExecution with a parent edge; the wait is a ledger wait (`Yield`). | adopt |

### 4.6 What makes OpenClaw proactive, verified in its code

A third pass read the implementation (`src/cron`, `src/gateway`, `extensions/memory-core`, `extensions/mcp-events`). Verdicts: 11 of 11 claim groups confirmed in substance, with the corrections already applied in the tables above and listed at the end of this section.

**The gate chain of one scheduled occurrence** (`src/cron/service/timer-execution.ts`), in order. Most ticks end before any model call:

1. active hours; outside the window the occurrence is `skipped` (a one-shot `at` waits instead);
2. idle-only; a busy agent defers the run with a retry after 30 s, doubling up to 5 min;
3. skip-if-scratch-empty; no model call and no delivery, recorded as `ok` with suppression reason `empty`;
4. tool-policy and human-owner checks;
5. **requester revalidation** (`cron/execution-context-admission.ts`, `gateway/operator-admission.ts`): the channel owner or linked profile is resolved again at every fire; lost access is a terminal refusal, and a missing parent conversation pauses the occurrence;
6. an optional read-only **condition script** (`trigger.script`, a 30 s budget, 5 tool calls, 16 KB state): `fire:false` ends the run with no model call;
7. a script or command payload runs with no model at all; otherwise the model runs.

Skipped runs are written to the run history and receipts, add no error backoff, and keep their own counter.

**Mechanisms to copy, with their data model**

| Mechanism | Data and rule | Failure handling | Robotelos mapping |
|---|---|---|---|
| Run receipts | `cron_run_receipts(receipt_id, job_id, config_revision, delivery_attempt_state, status, owner pid and start time)`; a partial unique index allows one `running` receipt per job | duplicate trigger rejected by the index; a crash leaves `interrupted`; a run finishes under the configuration it started with | one running AgentExecution per schedule by a unique index on `(schedule, status = running)`; the revision pinned on the run (ADR 0013, 0049) |
| Restart recovery | a finalized result is restored; otherwise `interrupted` and delivery `unknown`; one retry only if the config is unchanged, it is a time-scheduled agent turn and delivery had not started (`restartRetryConsumed`); command, script, event, on-exit and stream runs are never replayed | a possible earlier delivery means no retry; the agent is told to reconcile first | the same rule on the ledger: replay only what is durably recorded; `UNKNOWN` stays `UNKNOWN` (ADR 0002 decision 7) |
| Delivery fence | `markDeliveryStarted` is written durably before the send; a lost or timed-out response records `unknown` and is not retried; a failed route alerts a different destination | a crash after `started` and before the ack gives `unknown`; revoked access during the run withholds the message | the delivery Effect with a stable idempotency key; a separate failure destination |
| Scratch and typed result | `cron_job_scratch(content, revision)` written with `expectedRevision` (compare and set); `record_result{no_change, progress, done, blocked, needs_attention}`; only the last meaningful result and 2000 characters of scratch enter the next prompt; `blocked` stays flagged until `progress` or `done` | a lost update is impossible; recording is optional and does not replace a reply | a job row with a revision column and an outcome enum the engine reads |
| Pacing | the agent proposes its own next wake with `next_check`, clamped to `pacing.min` and `max`; proposals from a failed, timed-out or skipped run are discarded | bounded by the schedule | an engine-validated field of the result, bounded by tenant policy |
| Stream and on-exit schedules | a supervised command fires on a batch of lines (50 ms to 5 s window, at most 64 KiB) or on exit; five runs under 60 s put the job in error | coalescing counters; never replayed | a later slice; the batching and the error rule are worth copying |
| Event ingress | `channel_ingress_events` with `status`, `claim_token`, `attempts`; a claim moves atomically into a run receipt; events cannot choose session, agent, tools or credentials; `mcp-events` signs with a key per binding and acknowledges only after a durable write | unfinished queue rows are never evicted; revocation stops acceptance before the remote unsubscribe | the fact and the wake-up in one transaction (ADR 0002 decision 4) |
| Memory hygiene | provenance `origin_class` (`owner`, `agent`, `untrusted`, `system`) and `session_kind` (`interactive`, `cron`, `heartbeat`, `subagent`, `unknown`); only interactive sessions are ingested; a network-tainted tool result taints the rest of the turn | the flag `generatedByCronRun` carries the exclusion for cron runs in the main session | the same columns in a tenant-scoped table, written by the engine only |
| Provider-aware concurrency | 8 slots, one extra slot per queue drain when 1 GiB is free; a rate-limited provider loses its extra slots and regains one per quiet minute; condition checks take no slot | per provider, not global | per-tenant and per-provider quotas in Postgres |

**Further mechanisms found that the first pass missed**

- **Agent-created follow-ups:** one-shot `at` jobs aimed at a session ("recheck CI later"); a job may remove itself; a repeated job can be promoted to an automation.
- **Condition watchers** as the main cost control, for example the bundled session pull-request auto-fix, whose trigger compares GitHub observations and fires only when they change.
- **Wake on completion:** a backgrounded command that exits, a finished subagent and a `sessions_yield` wait each start a turn in the owning session; interrupted root runs get one "inspect state and continue" input after a restart.
- **Declarative system-owned jobs** (`declarationKey`) that plugins and the system keep across restarts, and a default proactive job that is created **disabled** and only for the owner agent.

**Corrections to the first pass**

1. Missed slots are not simply dropped; see row 1 above.
2. A failure alert fires from the first failure by default (cooldown 1 hour); only schedule-computation errors disable a job, after three.
3. The default proactive job is opt-in.
4. Heartbeat and Dreaming are retired (heartbeat became an ordinary job with scratch; Dreaming was removed). Do not list either as a live feature.
5. Standing intents are reactive (row 9).
6. Hook idempotency is not durable (row 10).

**Not verified in code:** the automatic disabling of a job after the requester's access ended (the docs say it disables; the code showed a terminal refusal), the carry-over fields of an isolated run, the exact watchdog values, the IMAP sender gating.

### 4.7 Three tracks: `react`, `goal_task`, and what both share

Sorted after an independent review (2026-12-18) that read the design documents and the engine code. Rules that bind the sort (`docs/architecture/robotelos-agent/README.md`, section 3; ADR 0020): the two strategies are separate and comparable; they share no provider, policy or binding type; what they share lies **below** them (engine, Operation ledger, release, approvals, protocol, observability); and a change to one must not change the measured behaviour of the other. A "both" item is therefore a platform service that starts a run of either strategy. It is not a shared type that either strategy imports.

Verdicts: **NOW** (needed for the first proactive slice), **LATER**, **ADAPT**, **REJECT**. Numbers are the rows of sections 4.1 to 4.5. Where the review disagrees with those tables, this section is the current view.

#### Track A: shared platform, below both strategies

| Item | Verdict | Why, and where it lands |
|---|---|---|
| 1 Schedule and occurrence | ADAPT, LATER | A schedule is one trigger source of a Responsibility (track B). A firing is a `Submit` whose slot is the trigger event id; `RunID` already hashes account, conversation and trigger, so a duplicate slot is idempotent (`runtime/dataplane/engine/submit.go`, `RunID`). No job-payload kinds. |
| 2 Gates before a run | NOW, as a rule | A gated occurrence creates **no run**; the skip is recorded on the occurrence, because an Operation outcome needs a run to hang on. Idle-only is rejected (runs are isolated). Order: authority first, not fifth. |
| 4 Isolated runs | NOW | Own run, own Goal or own loop. Open decision: `MaxOpenGoals` counts per conversation, so a background run either takes the person's five slots or escapes the cap. |
| 5 Requester revalidation | NOW, extended | At admission **and at every effect dispatch**, because a run can outlive a revocation. |
| 10 Event ingress | LATER (S34) | Observation intake with a machine principal. The fact and the wake-up in one transaction is what the engine already does. Adopt now as an invariant: an event cannot choose the session, agent, tools or credentials. |
| 11, 12 Slack adapter, routing | LATER | Adapters, not architecture. Routing never grants access; no match fails closed. |
| 13 Delivery | ADAPT | `conversation.post` is already an Operation with `MaxReportAttempts` and an evidence lookup. New work: an external notification provider and a failure destination. |
| 15 Brokered egress and secret substitution | LATER | Matters more unattended. For `react` it meets ADR 0024 decisions 6 and 7 and ADR 0025; for `goal_task` it is the capability providers. |
| 18 Explain effective policy | LATER | Recast as "explain why this Responsibility may or may not act". |
| 19, 20 Rules as data, config layers | ADAPT, LATER | The shape for an authority scope (data plus examples that run as tests), and a tenant cap on the maximum autonomy level. |
| 23, 24 Memory provenance, no memory from unattended runs | NOW | An origin class on facts is the prerequisite for observation facts. |
| 25, 27 Memory tiers, consolidation | LATER | "Prospective memory" is the Responsibility table, not memory. Memory (#596) is not a prerequisite of proactivity. |
| 28, 29 Fairness, provider backoff | ADAPT, LATER | `RunOnce` claims `ORDER BY r.wake_at LIMIT 1` with no class (`engine/engine.go:147`), so background work can starve interactive runs. Adopt the fairness part only; a background class yields first under a rate limit. |
| 32 Trace lineage | NOW | `traceparent` is already on the run; add the trigger lineage. |
| Budgets, e-stop, `UNKNOWN` circuit breaker | NOW | Firings per period, a per-run model-call and wall-clock budget, an account-level e-stop checked in the claim, and a rule that an `UNKNOWN` effect in an unattended run suspends the Responsibility. Exhaustion gets its own terminal reason, never ACHIEVED. |
| Default job created disabled | ADOPT | Opt-in principle. |
| 3 Typed result | ADAPT | See tracks B and C; the two strategies derive it differently. |

Rejected for both because the ledger and fencing already do it, and do it better: receipts as a running-run index (keep only an overlap policy: skip while the previous occurrence's run is open), restart recovery, the delivery fence, wake on completion, turn suspension (14 partly, 16 partly, 22), the dedupe cache (8), stream and on-exit schedules, and OpenClaw's standing orders as prose in the prompt (keep only their four fields, scope, triggers, approval gates and escalation, as typed data).

#### Track B: `goal_task` only (Goal Manager, Task Planner, Behavior Tree)

| Item | Verdict | Why |
|---|---|---|
| Responsibility as a **maintain goal** that spawns finite achieve Goals | design input for the S34 ADR (#294) | Do not reopen an achieved Goal: a Goal is one to one with a run, `Achieve` is final, the achievement report was already sent, and the revision cap is per run. A successor Goal linked to the old one keeps history true. This is this study's input to decision 2 of #294, which proposes the opposite default (an `ACHIEVED` to `ACTIVE` transition); the S34 ADR decides, and nothing is accepted. See `PROPOSAL-PERSONAL-AGENT-ORDER-OF-WORK.md`. |
| Code-derived `valid_until` on an achieved Goal registers a system Responsibility | design input | One mechanism covers "the table was cancelled" and "every Friday"; a violation spawns a successor seeded with the old plan and its invalidation (`taskplanner.Invalidate`). |
| A frozen plan per Responsibility, re-run without a planner call | design input | A quiet tick makes zero model calls. The planner runs only to create or change the Responsibility. |
| Condition watcher as a read-only `QUERY` step | design input | Rung 1 of the PI-14 ladder: re-run the query, keep the plan, make no model call. |
| A `CONDITION` node over recorded facts, three-valued (UNKNOWN does not pass), latched by its leaf's outcome | LATER, only when S34 needs it (PI-13) | `Next(tree, outcomes, facts)` with a fact snapshot read under `fact_seq` keeps it pure. No clock, no model, no monitor or repeat decorators, no blackboard. |
| Time wait | NOW as an Operation | A platform timer capability; the engine sets `wake_at` and records the outcome when due. `Next` still reads outcomes only. |
| Typed result | REJECT `record_result` and scratch | `goals.Evaluate` over the criteria is already the typed result; silence means "no fact changed", decided by code. A model self-report is rejected by owner decision N6, and scratch is the blackboard N3 rejects. |
| 7 Goal continuation on idle, 30 loop guard | REJECT | A plan is finite and `behavior.Next` already says what is next; the real loop is effect, then observation, then trigger, then effect. |
| 9 Standing-intent prefilter | REJECT the prefilter, keep cooldown, fire budget and expiry | A cheap prefilter over user text is word matching in code, which O12 forbids. |
| 31 Untrusted content | ADAPT | The matcher reads typed fields only; untrusted text must never ground an ACTION input. |
| Pacing | ADAPT, LATER | Code derives the cadence from a typed horizon; the model does not propose it. |
| 21 Model guardian | REJECT | The judge model of N6. Unattended escalation is a deferred approval or a denial. |

Defects on this path, read in the code and to be fixed before proactivity multiplies them: `step` compares the input deadline with process time (`engine/engine.go:470`) while claims use the database clock; `factPayload.Words()` builds English sentences in Go (`engine/factchange.go:45`, an O12 deviation); `RequestFactChange` targets the newest running run by a free-text fact name, where perception needs typed, resource-keyed observations. The review also reported that `usagegate` fails open and should fail closed for unattended work; this was not verified (a search for it found nothing). `DefaultInputTTL` is 30 minutes (`engine/waits.go:23`), so a question asked at 03:00 ends an unattended run.

#### Track C: `react` only (the model loop of ADR 0020, 0021, 0024)

The review judged the patterns against `goal_task`. This track is this study's own reading of ADR 0024 and `REACT-STRATEGY-PLAN.md`; it has **not** had an independent review. Treat it as the weaker half.

| Item | Verdict | Why |
|---|---|---|
| 17, 26 Compaction as a recorded step, flush before compaction | ADAPT, likely NOW for long-lived assistants | A `react` run replays its transcript from the ledger, and ADR 0002 lists compaction as open. `goal_task` has no transcript to compact. |
| 30 Tool-loop guard (nudge at the 3rd identical call, block at the 20th) | ADOPT | The model loop is unbounded in principle; `maxSteps` bounds length, not repetition. Keys `m<k>/t<i>` make the check cheap. |
| 3 Typed final disposition | ADAPT | A `react` run has no code-derived criteria, so its answer needs a typed disposition (`no_change`, `needs_attention`, and so on) that code validates and that decides delivery. Check it against N6 before building; do not use a magic string. |
| Parallel tool calls by a per-tool flag (Codex `supports_parallel_tool_calls`) | LATER | Read-only calls may run in parallel; the ledger keys already allow several tool calls per model response. |
| Deferred tool discovery (Codex `ToolExposure`, tool search) | LATER | Large MCP catalogs: expose a search first. `goal_task` has its own selection (PI-10). |
| Tool policy stored per Responsibility | ADOPT | The tool set of a proactive run is a subset of the release's pins, narrower than the person's. |
| Condition probe | ADAPT | A pinned read-only tool call made by code before any model call, the analogue of the `QUERY` step in track B. |
| 14, 16, 17 Brain and hands, typed command and event stream | ADOPT when ADR 0021's stream is built | Confirms the `Model`, `Invoke`, `Emit`, `Yield` design; no `goal_task` use, since it has no harness loop. |
| 31 Reader agent for untrusted content | ADOPT | A tool-less step that summarises a tool result or an event, so the acting step never reads it raw. |
| Steering a running loop (queue mode `steer`) | ADAPT | A person's new message joins the loop between steps. |
| Instruction layers (tenant, workspace, user) and skill precedence | LATER | Phase G skills exist in the plan; add layering with the tenant constraints of track A. |
| Prompt cache lifetime per submission | LATER | A cost control for a loop that repeats a long prefix. |
| 21 Guardian, 33 Subagents, agent-authored skills | REJECT for now | Same reasons as above; `AGENTS.md` forbids multi-agent work unasked. |

#### Autonomy and the goal lifecycle (both tracks)

- **Autonomy level per Responsibility and capability class:** 0 record, 1 notify, 2 propose and ask (the default, the epic's "read-only default"), 3 act within a scoped grant and then inform. Never "act unless vetoed": a lapsed approval is a failure.
- **Scoped grant:** a typed object with capability, pinned version, input bounds, audience, count and expiry. It generalises the exact-input approval fingerprint. It is data, never prose.
- **Supervisor outside the planner and outside the model:** checks at admission and at every effect dispatch (principal still authorised, grant not revoked, budget left, e-stop off).
- **Three stops, kept distinct:** pause the Responsibility; abandon the run (exists); revoke the grant.
- **Names:** "concern" is used for two things. PRD rule 3 means a standing caution that is never promoted to a hard constraint; issue #294 means a trigger plus a goal template. Use **Responsibility** for the second.

#### What the review says about the three components

The Behavior Tree already shows state growth: `evalRoot`, `AfterRefusal`, `Declined`, `Skipped` and `RootFailed` are special-case flags inside the evaluator (`runtime/dataplane/internal/planning/behavior/behavior.go`). Every proactive feature added to the tree compounds it, so the rule is one node (`CONDITION`) and only when S34 needs it. From robotics practice (recalled from memory, not re-checked): three layers with no model in the loop, a monitor that reads typed facts with a freshness bound, maintain goals separate from achieve goals, a safety supervisor outside the planner, hysteresis on monitors, and a slow reconciliation read behind every event source. The planner stays the deliberator that the executive calls, never the loop itself.

#### Order of work, by track

1. **S34 ADR (track B and the shared Responsibility):** maintain goal, successor Goal, autonomy levels, the three stops. Accept the named scenarios S34a to S34c, Q1 and Q2 as skipped deterministic scenarios first.
2. **Bounds (track A):** the PI-4 retry limit and a per-run model-call budget with its own stop reason.
3. **Timer Operation, trigger kind and parent on a run (track A, tested in track B first):** a scripted clock, an engine restart during the wait, exactly one post after the time, none before, and zero model calls while waiting.
4. **Observation intake and a no-model matcher at autonomy level 1 (track A):** a duplicate event gives one notification; another account's token is refused by row level security; an event after the horizon gives zero runs and zero model calls.
5. **Responsibility with a schedule trigger and a scoped grant, then the successor Goal (track B).** In parallel, once ADR 0021's stream exists: the loop guard, compaction and the reader step (track C).

Three risks: feedback loops and storms (own effects retrigger monitors, `UNKNOWN` outcomes repeat every slot, background load starves interactive claims); authority creep (a bounded grant replaces an exact-input approval, and an observation is an injection channel); and architecture drift (a scheduler becoming a second progression authority) on top of a small-model hypothesis that is still unmeasured.

**Cut from the first draft of this study:** patterns 7, 8, 21, 22, 30 for `goal_task`, 33, scratch, idle-only, stream schedules and the standing-intent prefilter. **Cut from the epic's order:** memory (#596) as a dependency of proactivity, and the reopen option of S34.

### 4.8 Skip

Local nodes, devices and canvas, voice and meeting extensions, code mode (V8), in-process trusted plugins, JSONL or SQLite as state, the default of cross-session visibility, public transcript links.

## 5. What this implies for the harness

1. **The harness stays stateless.** Every Codex pattern that needs session state (queue, goals, recovery) moves into the engine. The harness gets history, goal, queue and world state as input and returns events and effect requests.
2. **Build the ADR 0021 message set with Codex's shape in mind:** a typed command and event pair, an idempotency key and a trigger tag on every submission, and a projected item view for clients.
3. **Triggers are not harness work.** Schedules, ingress, gates and delivery are engine and gateway work. A proactive run is an ordinary AgentExecution that begins with a recorded trigger fact.
4. **The Broker is the one place for secrets and egress,** with substitution at the proxy.

## 6. Proposed slices (smallest vertical first; nothing here is agreed)

| Slice | Delivers | Epic #592 child | Needs |
|---|---|---|---|
| P1 | `robotelos_schedules` and occurrences; a claimed `every` and `cron` schedule starts one run with `trigger = schedule` and a unique slot key | #597 (after S34, #294) | the design in `queues-and-schedulers.md`; a migration and a pgTAP test |
| P2 | Gates (active hours, idle-only, skip-if-empty) and the typed result with silence | #597 | P1; a decision on the result enum |
| P3 | Delivery as an Effect with the three states and a failure destination | #595 | P1; the Effect model of ADR 0026 |
| P4 | Webhook ingress with per-tenant HMAC and idempotency; the fact and the wake-up in one transaction | #597, #595 | ADR 0002 decision 4 |
| P5 | Slack adapter: events in, progress card and approval out | #598 | P3, P4; a decision on the channel model |
| P6 | Memory with provenance, then the standing intents table | #596 | P1 to P3 |
| P7 | Run-as-requester revalidation and tenant quotas | #593, #594 | ADR 0029, ADR 0036 |

The epic already owns the issues. #593 and #594 (stable identity, activities) have no pattern in this study and are the epic's first slices, so P1 to P7 do not replace them. Each study slice would need its own issue or an existing child (skill `issue-writing`) and a test at the boundary it affects: idempotency under repeated claims, fencing, cancellation, `UNKNOWN` delivery, and tenant isolation.

## 7. Limits of this study

- OpenClaw's memory design and its Slack plugin were read at document level; the TypeScript runtime (`src/agents`, the embedded runner) was not read. Its multi-tenant Postgres support (`docs/gateway/postgresql.md`) was not read.
- The Codex claims rest on module headers and type comments. `network-proxy` and `ext/goal` should be read in full before a design copies them.
- The epic's children (#593 to #598) were read by title only, so their acceptance criteria are not yet mapped. ADRs 0046, 0048, 0049 and 0050 (Proposed, or newer than the first draft) were not mapped against the patterns. The research notes of the earlier TypeScript implementation were not available.
- Both repositories are third-party. Copy no source; check the licence before reusing any text or asset (`AGENTS.md`, "Licensing").
