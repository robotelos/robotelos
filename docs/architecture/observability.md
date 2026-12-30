# Observability with OpenTelemetry

> Status: IMPLEMENTED | 2026-11-25 | Built, by its own status line; verified by existence: `otelsetup`, `runtime/internal/obs`. The SDK setup package is `otelsetup` (the text first named `runtime/internal/telemetry`; corrected). The engine, agent, model and inspection table was compared with the metric names registered in the code; the other tables were not compared instrument by instrument. Token usage per call (roles of the goal path and `react`) is built as the histogram `gen_ai.client.token.usage` (2026-12-13, replacing the counter `robotelos.model.tokens`); the ledger column for it exists (migration `20261214095158`) but nothing writes it yet, and the trace shape of a run is decided and not built, see "Decided, not built". Metrics of model runs: `docs/architecture/measurement-design.md`. Path pinned by two migrations.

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
| `robotelos.auth.requests` | Counter `{request}` | `transport`, `provider` (static, jwt, end_user, admission), `result` (ok, denied, error) | Is the identity provider down (`error`) or are tokens bad (`denied`)? `admission` is the decision about the whole request: `denied` there while `static` or `jwt` says `ok` means a gateway without its end user, or an identity token beside a credential that nobody marked. |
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
| `robotelos.store.errors` | Counter `{error}` | `robotelos.reason` (lock_timeout, connection, serialization, caller_gone, other). `caller_gone` is a caller that left (its context was cancelled): shown on the store dashboard, ignored by the alert "The store reports errors". A passed deadline is still `other`. | Is the database failing, or only contended? |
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
| `robotelos.turn.model.tokens` | Histogram `{token}` | `agent.id`, `outcome`, buckets 0 … 128000 | Can a turn do with fewer tokens? Input and output of the successful calls; per direction and role see `gen_ai.client.token.usage`. |

### Approvals

| Metric | Type, unit | Attributes | Question |
|---|---|---|---|
| `robotelos.approvals.raised` | Counter `{approval}` | `agent.id` | How often do agents need a human? |
| `robotelos.approvals.answered` | Counter `{approval}` | `answer` (approve, reject, expired, stale) | Outcomes; `stale` means two devices raced or a digest changed. |
| `robotelos.approvals.bind.refused` | Counter `{answer}` | `reason` (not_heard, no_question) | Spoken answers an agent bound to a choice that the server refused because the speaker has no heard marker of the question (ADR 0038 M8). Counted once after the commit. A rise after a gateway rollout means markers are missing. |
| `robotelos.approvals.reasked` | Counter `{question}` | `robotelos.outcome` (`reasked`, or `rejected_` and one of not_voice, resume, combined, version, cap, heard, not_raiser, not_responder, closed, expired, newer_question, no_text) | Requests of agents to ask an unheard choice again (ADR 0038 M9, issue #201). Counted once after the commit. Many `rejected_` outcomes point to an agent that asks without reading `UnheardChoices`; `rejected_cap` points to audio that never reaches the person. |
| `robotelos.approvals.open` | ObservableGauge `{approval}` | none | Waiting humans. |
| `robotelos.approval.time_to_answer` | Histogram `s` | `answer`, buckets 1 s … 15 min | Human latency; a question stays open until its matter, at most 24 hours, and 30 minutes where no time is known (`engine.DefaultApprovalTTL`, set per engine with `ApprovalTTL`), so answers after 15 minutes fall into the last bucket. |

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
| `robotelos.react.tool.calls` | counter `{call}` | `robotelos.tool.kind` (mcp), `robotelos.outcome`: ok, error_result, unknown, refused, denied; `robotelos.reason` on `denied`: not_linked, not_allowed, invalid_arguments, no_tools_in_final_step, no_revision | How do the tool calls of `react` runs end? Counts outcomes reached, not calls: a call that is unknown and later succeeds counts twice, a call settled without being sent counts `denied` once per stored row, and an unknown call that is then failed for lack of a provider counts `refused` after `unknown`. A cancelled call is not counted. Never a tool name, an argument or a result text. |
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
| `robotelos.agent.turns` | counter | `robotelos.outcome`: work, answer, cancel, amend, decision, status (a question about the goals), spoken_yes_heard, spoken_yes_unheard, spoken_yes_gave_up (a yes that was not typed: approved after a question heard in full, asked again, or told that nothing was approved after two re-asks; #522), question, chat, silent | What do people ask for? |
| `robotelos.agent.stops` | counter | `robotelos.outcome`: requested, nothing_running | |
| `robotelos.agent.spoken_guesses` | counter `{guess}` | `robotelos.outcome`: heard, unheard, gave_up | A guessed value a spoken answer took without its words showing it (#522, part 3b): taken after the question that asked it was heard in full, not taken and asked again, or not taken and the person asked to type it after two spoken replies. Counted apart from the spoken yes of an approval (`robotelos.agent.turns`); a message with both counts both. (`goalagent/heardguess.go`) | How often does a spoken answer meet a guess the person did not hear? |
| `robotelos.agent.work_resolutions` | counter `{wish}` | `robotelos.outcome`: single, chosen, asked, all (a question about the goals that names none, answered with all) | When several pieces of work are open and a wish is about one of them: was there one candidate, did the agent choose, or did it ask? (`goalagent/telemetry.go`, counted in `goalagent/agent.go`) |
| `robotelos.model.calls` | counter | `robotelos.model.role`: interpreter, chooser, planner, narrator, contacts (which contact details the person asked for), react (a ReAct step), `robotelos.model.provider`, `robotelos.result`, `error.type`: unavailable, canceled, request | Is a model failing? |
| `robotelos.model.duration` | histogram `s` | `robotelos.model.role`, `robotelos.model.provider` | Is a model slow? |
| `gen_ai.client.token.usage` | Histogram `{token}` | `robotelos.model.role`, `robotelos.model.provider`, `gen_ai.token.type`: input, output; buckets the powers of 4 from 1 to 67108864 | What do the models cost, which role spends it, and how large is one call? One value per successful call and direction, as the provider states it; a direction stated as zero is not recorded. The name, unit and buckets follow the OpenTelemetry GenAI conventions; the attributes do not: role and provider use this project's bounded keys instead of `gen_ai.provider.name`, and there is no `gen_ai.operation.name` or `gen_ai.request.model` (no model name as a metric attribute). |
| `robotelos.inspect.requests` | counter | `robotelos.result`: ok, unauthorized, not_found, error | not_found: the conversation does not exist, is of another account, or the caller has not joined it (robotelos/robotelos#410) |
| `robotelos.research.requests` | counter | `robotelos.provider` (the configured name), `robotelos.outcome`: answered, rejected, rate_limited, failed | Do the sources of `web.search` and `offers.compare` answer? One count per attempt |
| `robotelos.research.cost` | counter `{microdollar}` | `robotelos.provider` | What did the answered requests cost at list price? |

Spans: `robotelos.run.process` (one claim of a run, kind CONSUMER, **a trace of its own linked to the request that made the run**: the run keeps its
`traceparent`, migration `20261118150000`), with the events `robotelos.plan.adopted` (`robotelos.plan.steps`, `robotelos.plan.edges`: the dependencies between the steps), `robotelos.goal.achieved`,
`robotelos.fallback.taken` (`robotelos.capability`, `robotelos.alternative.branch`), `robotelos.plan.revised` (`robotelos.plan.kept`, `robotelos.plan.cancelled`, `robotelos.plan.added`: numbers of steps), `robotelos.command.applied` and `robotelos.run.paused` (`robotelos.reason`, a code such as `unknown_outcome`, never the text); `robotelos.operation <capability>`
(kind CLIENT: the call to a provider, with the operation key and the attempt); `chat <model>` (kind CLIENT, GenAI conventions: `gen_ai.operation.name`,
`gen_ai.request.model`; never the prompt or the answer). A failed call says `error.type` and that it failed, not why: the text of an error can hold
what a person said. The agent adds the event `robotelos.turn.interpreted` to the span of the turn.

### Model usage per call and per turn

- **Per call.** The span `chat <model>` carries `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` when the call succeeded and the provider stated a number above zero.
- **Per turn.** `robotelos.turn` carries `robotelos.turn.model.calls` and `robotelos.turn.model.tokens`, and the two histograms of the same names record them when the turn ends. One observation per claim of a turn in which the agent was asked, zero included; a retried turn is observed again. The server puts an accumulator into the context of the turn (`protocol/telemetry.WithModelUsage`), and the models add to it, so it counts the calls made in the process that runs the turn, with that context or one derived from it.
- **Outside turns.** The planner calls (in `robotelos.run.process`) and the narrator calls of the engine role are not part of any turn. They are in `robotelos.model.calls`, `gen_ai.client.token.usage` and on their spans only; there is no second accumulator.
- **Request digest.** With `ROBOTELOS_MODELS_DIGEST_KEY` set (a secret of at least 32 characters), the span `chat <model>` carries `robotelos.model.request.digest`: HMAC-SHA256, cut to 128 bits, over the length-prefixed model, system message, user message, compacted schema and temperature. Equal requests share it, which shows what a cache would save; without the key nobody can confirm a guess of the text. Processes whose digests are to be compared need the same key. It is a span attribute only, never a metric attribute. Without the key there is no digest. One key serves all accounts, so whoever reads the telemetry and can also send requests can tell that another account sent the same text; telemetry is for operators only. A repeated digest across accounts is therefore not a case for a cache shared between accounts.

### What Genkit reports by itself

Genkit (ADR 0009) instruments its own calls on the global providers, content included. Two measures keep principle 3:

- **Spans.** Its spans (`generate`, `ollama/<model>`) carry the whole prompt and answer in `genkit:input` and `genkit:output`. `models.Open` gives Genkit a tracer provider that records nothing (`tracing.SetInstrumentation`, process-wide), so these spans do not exist; `chat <model>` and its parent are unaffected.
- **Metrics.** The meter `genkit` puts the text of an error into the attribute `errorMessage`. `otelsetup.Views()`, installed by `otelsetup.Setup`, drops that attribute and keeps no exemplars for this meter (an exemplar would keep the dropped attribute). A process that builds its own MeterProvider must pass `otelsetup.Views()` to it.

**Genkit's developer mode must stay off wherever real content flows.** `GENKIT_ENV=dev` or `GENKIT_REFLECTION_ENABLED=true` makes Genkit export its log records to the server named by `GENKIT_TELEMETRY_SERVER`; with that variable set, its Dev UI provider is also put first in the instrumentation chain, whatever Robotelos sets, and receives the content of every call. The reflection API can supply the server address later. Robotelos sets none of the three variables (a test in `runtime/dataplane/models` checks the repository); an operator must not set them in a deployment.

### Decided, not built (2026-11-25)

TARGET. Each point names the document that decides it, and this document only points there. Nothing in this subsection is in the code except the histogram of point 1.

1. **Token usage of a model call.** Built (2026-12-13): the histogram `gen_ai.client.token.usage` (unit `{token}`, buckets the powers of 4 from 1 to 67108864) with the attribute keys `gen_ai.token.type` (input, output), `robotelos.model.role` and `robotelos.model.provider`. This deviates from the OpenTelemetry GenAI conventions, which name the provider `gen_ai.provider.name` and add `gen_ai.operation.name` and `gen_ai.request.model`: the project keeps its own bounded keys and no model name as a metric attribute (point 3). In the ledger the usage of a model Operation is kept in a nullable column `usage` of `robotelos_engine_operations` (it exists since migration `20261214095158`; nothing writes it yet), not inside `result`: the planner's result is decoded strictly (`taskplanner/answer.go`, `DisallowUnknownFields`), so a member added to `result` would break planning (final review of the consolidation, finding B1). Authority: [`measurement-design.md`](measurement-design.md) and ADR 0028. Today `runtime/dataplane/models` records tokens only in `gen_ai.client.token.usage` and on the spans (see "Model usage per call and per turn").
2. **Trace shape of a run.** Built today: every claim of a run is a trace of its own, linked to the request that made the run (the paragraph above). Decided by the owner on 2026-11-25: one trace per run. A run-level trace context is created at submit, each claim's span is a child of it, and each Operation attempt records its span context so that a retry links to the attempt before it. This needs an additive nullable column for the span context on `robotelos_engine_operations`; the run row's `traceparent` stays the link to the request trace. Authority: ADR 0024.
3. **Unchanged rule.** No tool, server, model or account name as a metric attribute (owner decision of 2026-11-25, with point 2). As built: a metric attribute outside the list `obs.Allowed` fails the component's `obstest` check.

### Assistants in phone calls (built; exported by `robotelos-participation`, which nothing deploys yet)

Instruments of `runtime/participation/participationmetrics`, which imports only the OpenTelemetry API and the attribute names of `runtime/internal/obs`. `New` creates all seven, `Watch` registers the callback of the two gauges, and `Sweep()` and `Search()` give the interfaces that `participation.SweepConfig` and `LeftoversConfig` need. **Only `robotelos-participation` creates them:** it runs the sweep and the search, reads the activations for the gauges, and exports through the standard OTEL_* settings (OTEL_METRICS_EXPORTER). Nothing deploys it yet (no image, no chart), so these metrics appear in no deployment. The dashboard "Robotelos assistants in phone calls" and six alert rules exist for them (below). The test of the catalog (`runtime/internal/suites/dashboards`) knows the names.

| Metric | Type, unit | Attributes | Question it answers |
|---|---|---|---|
| `robotelos.participation.activations` | ObservableGauge `{activation}` | `robotelos.state` (reserved, active, closing, written_off) | How many assistants are open, and how many cannot be proven gone (`closing`, `written_off`)? All four states are reported each time, also with zero, so that a series does not vanish. |
| `robotelos.participation.closing.oldest_age` | ObservableGauge `s` | none | How long has the oldest closing activation been closing? The signal for an alarm. Zero without one. |
| `robotelos.participation.reads` | Counter `{read}` | `robotelos.result` (ok, error) | Can the two gauges be trusted? |
| `robotelos.participation.sweep.looks` | Counter `{look}` | `robotelos.result` (ok, error) | Does the sweep see the database? Each look counts, and none after the context of the sweep ended. |
| `robotelos.participation.sweep.visits` | Counter `{visit}` | `robotelos.outcome` (cleaned, failed, not_claimed, taken_over) | Does the sweep get calls clean? One outcome for each visit. `cleaned`: the call was given back (also when the process ends meanwhile); its assistant is proven gone, or an operator wrote it off during the visit. `taken_over`: another process has the call. `not_claimed`: the claim failed. `failed`: the sweep owned the call and the try ended without a confirmed release. A visit that the end of the process cut short before it was given back has none. |
| `robotelos.participation.leftovers.looks` | Counter `{look}` | `robotelos.result` (ok, error) | Does the search see the media server and the database? |
| `robotelos.participation.leftovers.removals` | Counter `{removal}` | `robotelos.result` (ok, error) | Does the search have to remove anything, and does that work? One count for each request to the media server; `ok` is no proof that the resource is gone. |

- **Same number in each process, so use `max`.** Every process that registers the gauges reads one database, so each reports the same count. A panel takes `max` over the processes, never `sum`.
- **A failed read leaves a gap in the export.** Both gauges report nothing, never an old value, and `reads{result=error}` grows. The callback returns no error, because the SDK joins the errors of the callbacks into the error of the collection, and the periodic reader exports nothing when a collection fails (`sdk/metric` v1.47.0, `pipeline.go` `produce`, and `periodic_reader.go` `collectAndExport`). The cause is logged once when reads begin to fail (Error) and once when they work again (Info).
- **The read has a limit of 2 s** of its own: a Prometheus scrape brings none, and a database that hangs must not hold the export of the process.
- **Two collections at once** are safe: one read for each collection, no cache.
- **Limit: the age is that of `closing` only.** A reserved or active activation of a process that died counts as reserved or active until a sweep claims it and closes it. While no sweep runs, these gauges do not show it as stuck.
- No account, call, activation, resource, media server or operator is an attribute.
- Tested on PostgreSQL with the real sweep and a media server that is gone (`participationmetrics/chain_integration_test.go`): reserved, then closing with an age, then written off.

**Dashboard and alert rules.** The dashboard (uid `robotelos-participation`, `deploy/dev/grafana/dashboards/participation.json`) has seven panels: open assistants by state, the age of the oldest closing assistant, and the looks and visits of the sweep, the looks and removals of the search, and the reads of the gauges. The six rules are a second group, `robotelos-participation`, in the same file as the others (`deploy/dev/grafana/provisioning/alert-rules.yaml`). It is not for a run. The rules notify nobody (no contact point). The thresholds are starting values.

| Rule | What it means | First step |
|---|---|---|
| `closing-age` (above 120 s for 1 m) | An assistant cannot be proven gone. | `robotelos-migrate stuck-participations` lists it. `write-off-participation` only after a person has decided. |
| `sweep-silent` | Nobody takes over the calls of a stopped owner: the process is gone or its looks fail. | Is the process running? Is `/readyz` ready? Read its log. |
| `search-silent` | Nobody looks for assistants without a row. | The same. |
| `reads-silent` | The state panel and the closing age cannot be trusted. | The same; check the database login. |
| `not-claimed` (10 m) | The sweep finds calls and cannot take them. The closing age does not show it, because such a call can be reserved or active. | Read the log of the sweep; check the database. |
| `leftovers-stay` (10 m) | The search keeps removing: the requests fail, or the media server answers ok and the assistant stays. | Check the database, its `search_path` and the installation ID of the process. Stop the process when one is wrong: it may be removing live assistants (the accepted limit). Then look at the media server. |

- **Silent rules.** A process that is gone exports nothing, and `noDataState: OK` would hide that. So the three silent rules ask: was a look seen within a day, and was no successful look counted for 5 minutes? That holds when the process is dead and when it only fails. An installation that never ran the process stays quiet. They use `for: 3m`. With several processes, one healthy one keeps them quiet.
- **Limits of the silent rules.** They go quiet after a day without the process. A process removed on purpose alarms for a day. They need an export interval of at most 1 minute (the default of the SDK), and `SWEEP_EVERY` and `SEARCH_EVERY` of at most 2 minutes. Nothing refuses longer ones; a healthy process can then fire them.
- **Limits of the other rules.** A failed read or a dead process exports nothing, but Prometheus shows the last value for up to 5 minutes, so `closing-age` can persist that long after a successor has cleaned up. `SWEEP_RETRY_MOST` above about 4 minutes keeps `not-claimed` quiet. A long `SWEEP_ATTEMPT` with all places full stops the looks and can fire `sweep-silent`. A few removals of the search stay below `leftovers-stay`. A first deployment that fails its start proof exports no look, so all rules stay quiet; the exit status and `/readyz` show it. A recreated Grafana container loses the day of history. With a wrong `PROVIDER` or installation the sweep finds nothing, with the result ok. The rows stay in the state panel, and a closing one still raises `closing-age`; a reserved or active one raises no rule. When `PROVIDER` is right and the ARI address is that of another server, the answer "not found" ends a row while its assistant is still in the call, and no metric shows it (the open limit of C1a).
- **No rule for `written_off` and `failed`.** A person decided the write-off, and the design ends the alarm with it; the panel shows the count. `failed` visits are covered by `closing-age`.
- **Proof.** `go test ./runtime/internal/suites/dashboards` (no container) checks the uids, the counts, the metric names, and the label names and values of these queries against the real instruments. `make test-telemetry-participation` starts `runtime/participation/participationapp/telemetry_e2e_test.go`, which runs the process against the pinned stack: Grafana loads the dashboard and the rules, every panel query returns data, and the expression of each rule stays below its threshold while the process is healthy and shows its trouble when that is made. Two shortcuts: the silent rules are asked with 15 seconds instead of 5 minutes, and the closing age is only seen to grow, not to pass 120 s. It does not show `for`, the real windows, that Grafana itself raises an alarm, or a notification. It passed on 2026-12-21, and it failed when the part after `unless` was removed from `sweep-silent`.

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
  stores and the retention process. (`robotelos-control-plane rotate-epoch` is wired too, but it runs with no parent span, so it records none.) A connection made from a copy of a pool's configuration
  inherits the tracer. Covered are `Query`, `QueryRow` and `Exec` (and what `database/sql` runs through them), not batches or
  `COPY`, which the code does not use.
- Not traced: the dedicated `LISTEN` connections opened with `pgx.Connect` (`conversations/postgres/listener.go`,
  `dataplane/configprovider/pointer.go`).
- **Gap:** the fleet agent (`cmd/robotelos-fleet-agent`) cannot import `runtime/internal`, so the statements of
  its data database pool have no spans.

## Traces

One trace follows a user's action across processes and the queue.

- **Propagation on the wire.** A request carries W3C `traceparent` and `tracestate`. HTTP and gRPC use their headers; the protocol server reads them itself (it has no otelhttp or otelgrpc; the Control API and the fleet clients use them). WebSocket and SSE messages carry them in the envelope (`trace` field in the request, optional). The client sets them from the caller's context.
- **Server spans.** `robotelos.request <op>` (kind SERVER) per request, with `robotelos.op`, `robotelos.command.type`, `robotelos.conversation.id`, `robotelos.participant.id`, `robotelos.disposition`. Children: `robotelos.store.update` (with `db.system.name=postgresql`, `robotelos.lock.wait_ms`) and `robotelos.auth`.
- **The queue breaks the call stack.** An agent turn runs later, in another goroutine or process. The turn row stores the originating `traceparent`; the worker starts `robotelos.turn` (kind CONSUMER) as a **new trace linked** to the command span (a span link, not a parent), so a slow command does not make the turn look slow. The turn row also stores the validated load run id of the request (`run_id`, empty when there was none), and `robotelos.turn` carries it as the span attribute `robotelos.load.run.id`, so a Tempo search by run id finds the turns of a run (issue #126). It is never a metric attribute or a log field. Children: `invoke_agent <agent id>` (the agent port call, with the GenAI attributes `gen_ai.operation.name`, `gen_ai.agent.id`, `gen_ai.agent.name`, `gen_ai.agent.version`), `robotelos.commit`. When the engine runs tools and model calls it adds `execute_tool` and `chat` spans in the same convention; message and argument content stays off by default and will need an explicit switch.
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
- **Against a real stack (`make test-telemetry`, opt-in).** `runtime/dataplane/gateway/telemetry_e2e_test.go` starts PostgreSQL and the pinned `grafana/otel-lgtm` (`dashboards.Image`) in containers, runs the gateway with OTLP export, drives a conversation with an approval and a refused login, makes one model call against a fake Ollama, counts the rare events (dead letters, lost leases, faults, resnapshots, feed fallbacks, store errors) directly on their instruments, and then queries through Grafana's datasource proxy: Prometheus must list the exact series of `dashboards.E2EMetrics` (and a value), Tempo must return the command trace with client, request, command and store spans and a separate turn trace, and Loki must return the gateway's log line. It passed on 2026-11-26, with the exact name list of that time and the pinned image (it records the rare counters itself, so for those it proves only the names). **On 2026-12-21 it failed:** nine `robotelos_usage_*` series that joined the list since do not arrive, because the test never makes such an event. So their names are not proven against a real stack (robotelos/robotelos#851). Until 2026-12-21 a quoting mistake in the Makefile kept the target from starting. The kind installation has a smaller check of its own, `runtime/controlplane/internal/e2e/k8s_install_grafana_test.go`: Grafana refuses a request without credentials, holds the four dashboards and every rule of the file (at least one), and receives `robotelos.rollouts.applied` of the control plane and `robotelos.commands` of the gateway. With the four dashboards and the rules of today it has not been run yet. On 2026-11-13 a deliberately wrong expectation made the test of that time fail, so those assertions do bite; this was not repeated for the new name list in this run.

To look at the same stack by hand: see "The local Grafana stack" below. The Grafana CLI `gcx` can query the same instance: its documentation says it supports Grafana OSS 12 or later, with PromQL, LogQL and TraceQL commands (`gcx metrics query`, `gcx logs query`, `gcx traces query`); point a context at `http://127.0.0.1:3330` with the login or a service-account token. That has not been tried here.

## The local Grafana stack

Start it with `pwsh scripts/grafana.ps1` (or `powershell -File`; stop with `-Stop`), or `docker compose --profile telemetry up -d otel-lgtm` in `deploy/dev`. Run the gateway with `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf` and open http://127.0.0.1:3330 (3300 is a registered origin of the web console). The image gives every visitor the administrator role (also admin / admin), so it is published on loopback only. The data goes with the container.

The kind installation runs the same stack from `deploy/helm/robotelos-observability-dev` (nonprod cluster, namespace `robotelos-observability`), with anonymous access off and an admin password; see `deploy/helm/README.md`. Only the control plane and the nonprod gateway export telemetry to it (the nonprod fleet agent and engine send profiles only). **The prod data plane exports nothing**, and neither do the operator, the MCP server and the UI.

- **Image.** `grafana/otel-lgtm` 0.41.0 pinned by tag and digest (Grafana 13.3.0, Prometheus 3.16.0), named in the compose file, in `dashboards.Image` and in the values of `deploy/helm/robotelos-observability-dev`; tests require all three to be equal, and the chart's copies of the dashboard and provisioning files to be byte-identical to `deploy/dev/grafana`. Its Grafana, Tempo, Loki and Pyroscope are AGPLv3 and run as a separate program, never linked into Robotelos. Its own data sources (`prometheus`, `tempo`, `loki`, `pyroscope`) and dashboards stay; ours are mounted beside them. Robotelos sends no profiles, with one exception: in the nonprod development installation on kind, a Grafana Alloy sidecar in each of the gateway, control plane, fleet agent and, where installed, engine pods sends theirs to Pyroscope (`deploy/helm/README.md`, "Profiles"). The compose stack receives none.
- **Profiles dashboard** ("Robotelos profiles", Pyroscope data source, in the chart only: `deploy/helm/robotelos-observability-dev/files/profiling`). It is rendered only with `profileSenders`; with `profiling.enabled` off in `robotelos-data` and `robotelos-control` it exists and is empty. Its `service` variable lists the values of `service_name`, and the replicas of a service merge: their values add up. It shows no run annotations. How to read its numbers: `deploy/helm/README.md`, "Profiles". `go test ./runtime/internal/suites/dashboards` checks its data source, variable and queries; the kind install test `TestInstallProfilingDashboardShowsTheGateway` checks that every panel but CPU returns data.
- **Dashboards** (folder "Robotelos", `deploy/dev/grafana/dashboards`): delivery (with turns), store and database, model calls and duration, and the assistants in phone calls. Written from scratch. Runtime and token panels wait for the signals that do not exist yet.
- **Alert rules** (folder "Robotelos alerts", `deploy/dev/grafana/provisioning/alert-rules.yaml`): Grafana-managed. The first group is for the live view of a load or soak run, the second for `robotelos-participation`. Starting thresholds, not measured objectives; no contact point, so they notify nobody. No recording rules.
- **Names.** `runtime/internal/suites/dashboards.SeriesNames` is how an instrument is named in Prometheus. `go test ./runtime/internal/suites/dashboards` (no container) requires every metric of a dashboard or rule to be created by a constructor and to be in `dashboards.E2EMetrics` or `dashboards.ParticipationMetrics` (the second list is proven by the test of `robotelos-participation`, because the gateway's test cannot produce those series). For the participation queries it also checks label names and values against the real instruments; for all other queries it does not. A new package that creates instruments adds a `CreateInstruments` to that test.
- **Run annotations.** `robotelos-load --grafana-url http://127.0.0.1:3330` writes an annotation (tag `robotelos-run`, with run id, suite, commit and target) at the start and the end of a run or suite; the dashboards show them. Off without the flag. A service account token is read from `ROBOTELOS_GRAFANA_TOKEN` (the local stack needs none) and is not printed; use https for a Grafana that is not local. A refused start annotation ends the command, a refused end annotation is a warning. With `--out` each case of a suite is annotated on its own, with the run id of its record, and a refused start annotation is recorded (exit 4). `--target` can name the Grafana and its token. A server that `robotelos-load` starts itself exports nothing to the stack: use `--url` to see a run in the panels. A token is sent over plain http to this machine only; any other host needs https.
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
