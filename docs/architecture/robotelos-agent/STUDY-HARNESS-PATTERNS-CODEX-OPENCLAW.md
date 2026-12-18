# Study: harness and proactivity patterns from Codex and OpenClaw

> Status: PROPOSED | 2026-12-18 | STUDY, decides nothing. Input to epic https://github.com/robotelos/robotelos/issues/592. Evidence: two read-only passes over shallow clones of `openai/codex` (`codex-rs`) and `openclaw/openclaw` (docs release about 2026.12) made on 2026-12-18 by delegated agents; only the cited paths were spot-checked to exist (16 of 16), function bodies were mostly not read, nothing was run. Robotelos facts were read from `main` at `b414737` on 2026-12-18, not run.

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
| 1 | One job table for `at`, `every`, `cron` (with zone), `event` triggers; heartbeat is only a default job | OpenClaw `src/cron/*`, `default-proactive-job.ts`; heartbeat retired into jobs (`docs/gateway/heartbeat.md`) | `robotelos_schedules` plus occurrences, claimed with `SKIP LOCKED` by whoever advances `next_run_at` in the same transaction (the design already in `queues-and-schedulers.md`). OpenClaw's in-process loop, which does not replay missed slots, is the thing to replace. | adapt |
| 2 | Gates before the model: active hours, idle-only, skip-if-scratch-empty, read-only condition check, no-model command payloads | OpenClaw `docs/automation/cron-jobs/*` | Cost control: most ticks should spend zero tokens. A gate is an engine decision recorded as an Operation outcome `skipped(reason)`. | adopt |
| 3 | Typed result and silence: `record_result` enum (`no_change`, `progress`, `done`, `blocked`, `needs_attention`), a visible/silent/empty disposition, a revision-checked job scratch fed into the next run | OpenClaw `docs/automation/cron-jobs/payloads.md`; reply `NO_REPLY` token | Use a typed field the engine reads, not magic strings in text. Scratch is a row with an expected revision. | adapt |
| 4 | Run isolation: targets `main`, `isolated` (fresh session), `current` (bounded read of the creating chat), `session:<key>`; an ended run accepts no more turns | OpenClaw `docs/automation/cron-jobs/*`, session keys in `src/routing/session-key.ts` | A proactive run is its own AgentExecution with a parent link and a bounded context read, never a turn inside the user's conversation. Fits the Goal, AgentExecution and Conversation identities. | adopt |
| 5 | Run as the requester, revalidated on every fire; the tool policy is stored with the job | OpenClaw `docs/concepts/multi-user.md`; Codex re-checks the account owner at queued turns | The engine re-authorizes at fire time (ADR 0029 delegated identity). A revoked member's schedule stops. | adopt |
| 6 | Durable per-thread input queue, drained when the thread goes idle, under a dispatch lock; `Started`, `Steered`, `Accepted`, `NotSubmitted` outcomes; `turn_trigger` and lineage ids | Codex `ext/queue/src/service.rs`, `protocol/src/turn_input.rs`, `cloud-client/src/turns.rs` (`StartIfIdle`) | Generalize `robotelos_agent_turns`: every input (user, schedule, event, goal) is a queued row with a `trigger` and a parent id; dispatch is a fenced claim. | adopt |
| 7 | Goal continuation on idle with a budget; the objective is injected as untrusted context | Codex `ext/goal/src/runtime.rs`, `steering.rs`, `accounting.rs` | The engine, as the only Goal authority (ADR 0030), decides the next continuation; a token and call budget bounds it. | adopt |
| 8 | Heartbeat provenance and coalescing of duplicate scheduled inputs | Codex `history/src/heartbeat.rs`, `reconciled_retained_context.rs` | A unique key on `(schedule, slot)` already prevents a duplicate occurrence; keep the trigger tag for the transcript. | adapt |
| 9 | Standing intents: event-conditioned triggers with a cooldown, a fire budget and an expiry, matched by a cheap prefilter before any model call | OpenClaw `docs/concepts/standing-intents.md` | A tenant-scoped table; the prefilter runs in the gateway. Cheap, bounded, good first proactive feature after schedules. | adopt |
| 10 | Webhook and event ingress: a dedicated token or HMAC per tenant, an `Idempotency-Key`, accept then wait, an allowlist of agent ids, an isolated session by default | OpenClaw `docs/automation/cron-jobs/webhooks.md`, `extensions/mcp-events` | The gateway persists the event as a fact in the same transaction as its wake-up (ADR 0002 decision 4). The ledger is the dedupe store. | adopt |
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

### 4.6 Skip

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
