# Allowance admission: implementation plan (slice S9)

> Status: PLAN | 2026-12-07 | How and in what order slice S9 of [tenant-usage-and-billing-plan.md](tenant-usage-and-billing-plan.md) builds the Proposed [ADR 0042](../adr/0042-allowance-exhaustion-and-turn-admission-against-a-lease.md). Nothing of it is built. Code facts were read in this worktree on 2026-12-07 (branch `feat/tenant-usage-and-billing`, after commit `f316ad70`); nothing was run. Claims about OpenMeter that the spike or the contract tests did not measure are marked **UNVERIFIED**. The issue drafts are in [allowance-admission-issues.md](allowance-admission-issues.md).

This document says how a plan's allowance stops spending: which state travels from the control plane to the data plane, how a turn, an engine run and a voice call are admitted against a lease before they start, how the lease ends, and in which order the pieces ship. It does not repeat ADR 0041 or 0042; "ADR 0042 point 4" means point 4 of that decision.

## 1. Goal, scope, non-goals and what exists

### 1.1 Goal

A plan that says `block` for a feature stops new spending of that feature when the allowance cannot cover it, before the work starts, with a code the channel can turn into a sentence. A plan that says `bill_overage` (the default) never refuses. Concurrent turns of one account cannot all pass on one balance. A voice call ends with a spoken notice, not mid-sentence. Every overshoot is bounded and stated: the allowance, plus the buffer, plus the lag between the meter and the data plane (ADR 0042 point 7).

### 1.2 Scope

- The exhaustion behaviour per plan and feature (`block`, `bill_overage`), with an account override, for `ai_credits` and `voice_minutes`.
- A plan that grants voice minutes (S8 left this out: there is no voice rate card and no voice entitlement today).
- The allowance state published per account and feature: behaviour, balance, buffer, reset time; the multiplier catalog beside it.
- The bound of a turn computed from the agent's profile and priced with the published catalog.
- Admission of a gateway turn and of an engine run claim against an allowance lease; release by usage rows; expiry; fencing by attempt.
- A voice call's lease in minutes at start, renewed per segment row, and a graceful end.
- Periodic voice segment rows (the S8 gap "a crashed gateway loses its running calls"), because the lease renews on them. *Built in commit `66a3110b` (A1.1); its pgTAP and report acceptance (A1.2, A1.3) have not run.*
- The refusal on the wire, the surfaces (Usage page, CLI, MCP, chat), metrics, alerts and the rollout.

### 1.3 Non-goals

- `degrade` and `alert` behaviours, the spending-rate breaker (ADR 0042, "not adopted" and point 2 table).
- Quotas of a tenant's own customers (slice S5, `customers` kind).
- A price for a tool call. No tool is priced today; section 2.8 says what changes when one is.
- Narrowing the bound with an agent's observed history (ADR 0042 consequence 2; open point 4 below recommends it as a later slice).
- Reading OpenMeter from the data plane (ADR 0041 point 2 stays).
- Per traffic class or per environment allowances (plan question U3.3 and Q15 stay open).

### 1.4 What exists today

Verified by reading the code at the path named; line numbers are those of this worktree.

| Area | What exists | Where | Gap for S9 |
|---|---|---|---|
| Refusal vocabulary | `ReasonSuspended`, `ReasonAllowance`, `ReasonMemberBudget`; `ErrLimitReached`; `LimitError{Reason}`; the `Gate` port, which must not do I/O | `protocol/usage/gate.go:12-38` | `ReasonAllowance` is set nowhere. `LimitError` carries no feature and no reset time. There is no port for a turn admission that holds a lease. |
| Origin | `Origin{AccountID, ConversationID, TurnID, Attempt, AgentID, MemberID, TrafficClass}` and the per-attempt call ordinal | `protocol/usage/usage.go:28-48` | Enough to key a lease by turn and attempt. |
| Gate in memory | `usagegate.Table` holds suspended accounts and blocked members; `Admit` refuses on them, fails open on no state or a state older than ten minutes | `runtime/dataplane/usagegate/usagegate.go:30-116` | No balance, no behaviour, no feature. |
| Loader | copies the stored state every 5 s; `Start` exports `robotelos.usage.gate.state_age` | `runtime/dataplane/usagegate/loader.go:21-64`, `start.go:23-54` | Reads only the S6 snapshot. |
| Model-call check | `callTelemetry.admit` asks the gate before the provider; a `LimitError` is counted in `robotelos.usage.refused`, any other error in `robotelos.usage.gate_failed` and the call runs | `runtime/dataplane/models/telemetry.go:84-149` | Per call only; stays as the backstop (ADR 0042 point 5). |
| Turn start (gateway) | `Server.runTurn` sets the origin from the claimed turn and calls the agent; a heartbeat extends the turn's claim lease | `protocol/server/server.go:576-660`, `:795`, `:841` | No admission before `callAgent`. |
| Turn start (engine) | `withRunUsageOrigin` sets the origin per claim with `Attempt = Epoch` | `runtime/dataplane/engine/usageorigin.go:16-24` | No admission per claim. |
| Refusal handling in the engine | a model step refused by a limit is final, not retried | `runtime/dataplane/engine/stepper_model.go:45`, `engine.go:915` | Keeps working for the backstop. |
| Tool call | `invokeTool` authorizes, checks arguments and commits the intent as an Operation before it is sent | `runtime/dataplane/engine/stepper_invoke.go:23-69` | No price, no usage row for a tool. |
| Profile maxima | `MaxSteps` read from the release (1 to 50, default 10); react's final step is `MaxSteps + 1` | `runtime/dataplane/internal/configprovider/config.go:39-40`, `:144`, `:289-295`; `runtime/dataplane/react/budget.go:17-25` | `settings.maxOutputTokens`, `model.maxOutputTokens` and `model.contextWindow` are compiled into the release (`runtime/internal/controlplane/releases/compile.go:377-382`, `:508-513`) but `configprovider` does not read them, and no model call sends an output cap to the provider (no use of either name under `runtime/dataplane/models`). |
| Control-side state | `Service.Limits` computes suspensions and blocked members; the comment says an exhausted allowance stops nothing | `runtime/internal/controlplane/usage/limits.go:36-137` | No balance, behaviour or buffer. |
| Publishing | `Worker.PublishLimits` replaces `usage_limit_state` and `usage_limit_meta` whole under an advisory lock, stamped with the control database clock; a pass runs every second by default | `runtime/internal/controlplane/usage/worker/worker.go:113-199`; `runtime/internal/controlplane/server/usage.go:40`, `:108` | Add the allowance table to the same transaction. |
| Fleet read | `Coordinator.GetUsageLimits` returns the state of the fleet's granted accounts (row-level security) | `runtime/internal/controlplane/fleetsync/usage.go:114-140`; proto `api/proto/robotelos/fleet/v1/fleet.proto:42-46`, `:229-240` | Additive fields needed. |
| Fleet copy | `LimitsLoop` copies every 15 s; the sink is `usagestore.LimitsWriter.Replace` (newer state wins, advisory lock) | `fleet/limits.go:27-81`; `operator/app/fleetagent/main.go:211`; `usagestore/limits.go:51-102` | Writes only accounts with a reason or blocked members; `validate` refuses any reason but `suspended` (`usagestore/limits.go:41`). |
| Data tables | `robotelos_usage_limits`, `robotelos_usage_limits_state`, the definer function `robotelos_usage_limits_snapshot()` granted to `robotelos_app`, `robotelos_engine`, `robotelos_usage_reader` | `db/migrations/20261206130000_usage_limits.sql` | `robotelos_voice` cannot read it. |
| Usage outbox | `robotelos_usage_events` keyed by `source_key`, with `turn_id`, `attempt`, `reported_at`; voice rows carry `voice_seconds` | `db/migrations/20261204100000_usage_events.sql`, `20261207110000_usage_voice.sql` | The row already carries the turn's identity, which is what the lease release needs. |
| Rating | integer credits = (input + output + reasoning) x num / den, half up once per call | `runtime/internal/controlplane/usage/rating.go:68-91` | The catalog lives only in the control plane; the data plane cannot price a bound. |
| Meter port | `Value{Balance, Usage, Overage, Granted, HasAccess, PeriodStart, PeriodEnd}`; `Grant{Priority, Monthly, Key}`; entitlements are created soft (`isSoftLimit: true`) | `metering/meter.go:61-125`; `metering/openmeter/client.go:191-194` | No hard entitlement is ever created. |
| Features | `ai_credits` and `voice_minutes` features are ensured; an entitlement is ensured for `ai_credits` only | `runtime/internal/controlplane/usage/worker/worker.go:206-212`, `:265`; `members.go:196` | No voice entitlement. |
| Plan model | one phase, base fee, `IncludedCredits`, `CreditPrice`; the credits rate card is always `IsSoftLimit: true` | `metering/billing.go:23-39`; `metering/openmeter/plans.go:76-89` | No behaviour, no buffer, no voice minutes. |
| Voice call | `Gateway.Start` mints `voice/<128 random bits>` as the source key and records a segment row every `SegmentEvery` (default 60 s) and the rest when the session ends, as `voice/<128 random bits>/<n>` (built, commit 66a3110b); the account is the caller's word (`StartRequest.AccountID`) | `voice/gateway/gateway.go:158-162`, `:194-198`, `:208-268`, `:449-464`; `voice/session.go:323`; `voice/callusage/callusage.go:43-62` | No check before the call, no lease. (Periodic rows exist since `66a3110b`; this row was first written before them.) |
| Voice role | `robotelos_voice` inserts voice rows of the account in `robotelos.account_id` and nothing else | `db/migrations/20261207110000_usage_voice.sql` | Needs execute on the allowance functions, limited to its account. |
| Allowed imports | `voice` may import `protocol` and `usagestore` only | `internal/architecture/components.yaml:57-59` | Lease code that voice uses must live in `usagestore` (store) and `protocol/usage` (types). |
| Wire | `OutcomeContent{Status, Parts}`; the schema has `additionalProperties: false` | `protocol/wire.go:343-346`; `protocol/schema/robotelos-protocol-v1.schema.json` | A new field is a schema change; a data part is not (section 2.18). |
| Metric catalog | dashboard metric names are listed and tested | `runtime/internal/dashboards/dashboards.go:69`, `catalog_test.go` | New metrics must be added there. |
| Alert | `robotelos-usage-gate-stale` in both alert-rule files | `deploy/dev/grafana/provisioning/alert-rules.yaml:318`, `deploy/helm/robotelos-observability-dev/files/alert-rules.yaml:318` | New rules beside it. |

Two facts from the S3 status row change what the ADR assumes: an entitlement that a plan manages refuses manual grants, and a cancelled account has no entitlement and is shown as unlimited ([tenant-usage-and-billing-plan.md](tenant-usage-and-billing-plan.md), S3 row). So "recovers with a top-up grant" (ADR 0042 point 2 table) is not possible on a plan today, and a cancelled `block` account would become unlimited. Both are open points O6 and O7 in section 6.5.

## 2. Design

### 2.1 Words

- **Allowance state**: per account and feature, the behaviour, the published balance, the buffer and the reset time, with the time the control plane computed it.
- **Lease** (allowance lease): a quantity of one feature of one account that the data plane holds for work that is about to run. It is not the turn's claim lease in `protocol/server` (the row lock a worker holds on a turn); where both appear this document says "claim lease" for the latter.
- **Bound**: the most a turn can spend, from the agent's profile, in the feature's unit.
- **Buffer**: a plan setting in the feature's unit; the effective buffer is `max(buffer, bound)` (ADR 0042 point 6, floor of one turn).
- **Local spend**: usage rows of the account that the published balance does not yet include.
- **Available**: published balance minus held leases minus local spend.

- **Behaviour authority** (product review 2026-12-07): Robotelos resolves and enforces the behaviour (override, then plan, then default). The plan's `isSoftLimit` in OpenMeter mirrors the plan's value so the meter's figures agree with it; OpenMeter's `hasAccess` (balance above zero unless soft, read in its source at the pinned revision) is never used for admission, and an account override is not written to the meter (a plan-managed entitlement may refuse the change, U12).

Units: credits are integers. Voice is counted in whole seconds everywhere inside the platform and shown in minutes; a balance in minutes is turned into seconds by `floor(minutes x 60)`, a bound by `ceil`. Rounding always favours refusal at admission and never changes what is billed.

### 2.2 Data flow

```
control plane (usage role, every pass)                 fleet agent (every 15 s)          data plane (gateway, engine, voice)
-----------------------------------------              --------------------------        ------------------------------------
meter Value per blocking account and feature  ─┐
inbox rows not yet seen by the meter (priced) ─┼─>  usage_limit_allowances  ──GetUsageLimits──>  robotelos_usage_allowances
behaviour: override > plan rate card > default ─┤    usage_limit_meta.computed_at   (granted     robotelos_usage_multipliers
buffer: override > plan > floor                ─┤    usage multiplier catalog        accounts)   robotelos_usage_limits_state
share when several fleets serve the account    ─┘                                                       │
                                                                                                         ▼
                                                                     take lease (definer function, one transaction,
                                                                     advisory lock per account and feature):
                                                                     available = balance - held - local spend
                                                                     admit if available >= bound + max(buffer, bound)
                                                                                                         │
                                                usage rows (turn id, attempt) ──report──> inbox ──forward──> meter
```

The data plane still never asks the meter. The decision happens in the data database in one transaction, so every replica of a fleet sees every other replica's leases. The in-memory `usagegate.Table` keeps the S6 role (the per-call backstop) and also holds the allowance state for reads that need no transaction (the reset time in a refusal, the figures a notice or a page shows).

### 2.3 What the control plane publishes

For every account whose resolved behaviour is `block` for a feature (an account on `bill_overage` publishes nothing new and is never refused for its allowance):

| Field | Source |
|---|---|
| `feature` | `ai_credits` or `voice_minutes` |
| `behaviour` | the account override (`usage_account_features`), else the plan's rate card (`isSoftLimit: false` is `block`), else `bill_overage` |
| `balance` | `floor(Value.Balance)` of the entitlement, minus the control plane's pending spend of the account (below), never below zero; in seconds for voice |
| `buffer` | the account override, else the plan's buffer (section 2.14), else zero (the floor of one bound applies at admission) |
| `resets_at` | `Value.PeriodEnd` (an instant in UTC) |
| `share` | 1, or the account's share for this fleet when several fleets serve it (section 2.11) |

**Pending spend in the control plane** is what the meter cannot show yet: inbox rows of the account not yet forwarded, plus rows forwarded less than the settle time ago (the measured meter lag, A0.1), priced with the current catalog. The usage worker already holds both (`usage_inbox.forwarded_at`). Counting these here and local spend in the data plane (section 2.4) closes the gap between "the fleet reported the row" and "the meter shows it". Where both sides count the same row for a moment, the overlap is conservative: a turn is refused a little early, never admitted wrongly.

**Cost.** Today the meter is read only for accounts with member budgets (`limits.go:98-125`). A `block` plan for many free accounts means one `Value` read per account and feature per pass. The worker refreshes an account's allowance when inbox rows of it were forwarded since its last read, when its `resets_at` has passed, when its plan or override changed, and at least every N minutes (a setting); between refreshes it republishes the last figure minus new pending spend. A meter that fails for an account marks it unknown and the last published allowance stays, as blocked members do now (`worker.go:150-185`).

### 2.4 The data plane's count

At admission, in one transaction under `pg_advisory_xact_lock` on (account, feature):

```
available = share x balance
          - sum over held leases L of the account and feature:  max(L.amount, spend of L's own turn rows that are local spend)
          - spend of the other rows of the account and feature that are local spend
local spend = rows with reported_at IS NULL, or reported_at > computed_at - skew
admit when   available >= bound + max(buffer, bound)
```

Rows are priced with the published multipliers (`robotelos_usage_multipliers`, a copy of the control plane's catalog that travels with the state). A row the catalog cannot price counts at the bound of its turn, if it has one, and is otherwise counted in a metric and ignored; the forwarder holds such a row too (`rating.go:41`). `skew` is a setting (default 30 s) that covers a data database clock behind the control database clock; `reported_at` is written by the fleet agent with the data database clock, `computed_at` comes from the control database clock (`WithDatabaseClock`).

An open turn counts the larger of its bound and what it has spent; a finished turn counts what it spent until the published balance has it. This is "released when the turn's usage rows are written" of ADR 0042 point 4, made exact: the held amount turns into spend row by row, and spend leaves the count only when the next published state covers it.

### 2.5 Lease life cycle

| Step | What happens | Identity and idempotency |
|---|---|---|
| **Take** | Before the work: the definer function reads the allowance state, computes `available`, and either inserts a lease (`held`, `amount = bound`, `expires_at = now() + ttl` on the data database clock) or refuses. A take of a key that exists returns that lease and its decision, so a retry after a lost answer holds nothing twice. | Key = `turn:<turn id>` for a gateway turn, `run:<run id>:<claim of a person's input>` for an engine run, `voice:<call key>:<segment>` for a voice call. The attempt is a column, not part of the key. |
| **Fence** | A take by attempt `n` of a key whose lease has attempt `m < n` marks the old one `superseded` and takes over without the admission check: the turn was admitted, it finishes (ADR 0042 point 4). Attempt `m` can no longer renew or close it. | `attempt` = `Origin.Attempt` (gateway) or `Epoch` (engine). |
| **Hold** | The claim lease's heartbeat (`server.go:795`) also extends `expires_at`; the engine's claim renewal does the same. | Renew by key and attempt; a stale attempt is refused. |
| **Release** | At commit of the turn (success, failure, approval wait) the lease is `closed`; its held amount is gone and only its turn's rows still count, as local spend, until the published state covers them. Release is idempotent and runs under `context.WithoutCancel` with a short timeout. | Close by key and attempt. |
| **Expire** | A lease whose `expires_at` passed counts no more as held. Its turn's rows, if any, still count as local spend. A crashed worker therefore frees its hold one ttl after its last heartbeat. | Expiry is read at take time (`expires_at > now()`), not by a sweeper. |
| **Remove** | Closed, superseded and expired rows are deleted after a retention period by the retention command. This is a deletion and needs the owner's exception in `db/AGENTS.md` first (open point O8). Until then rows stay; they also give the spent-to-bound ratio. | Retention deletes only rows that are not `held`. |

States: `held`, `closed`, `superseded`, `expired` (derived, not written). No state means "the outcome of the take is not known": the caller treats it as section 2.15 says.

### 2.6 A model call (gateway turn), end to end

1. A person's message creates a turn; a gateway worker claims it (`runTurn`, `server.go:576`) and sets the origin (`:589`).
2. **New:** the server asks a consumer-defined admission port (`protocol/usage`, beside `Gate`) with the origin and the turn's bound. The data plane's implementation takes the lease in the data database. A gateway with no admission configured behaves as today.
3. Refused (`allowance_exhausted`, feature, `resets_at`): the turn is committed at once with an outcome that carries the code, the feature and the reset time and no wording (section 2.18); no model is called; no usage row is written; `robotelos.usage.admission{decision=refused}` is counted.
4. Admitted: the agent runs. Each model call still passes the S6 gate (`telemetry.go:131`), which refuses only a suspension or a member's budget (ADR 0042 point 4: only a stop that cannot wait interrupts an admitted turn). Each call writes its usage row with the turn id and attempt (`usagestore.Row`), which is what turns held amount into spend.
5. Commit: the lease is closed in the same code path that completes the turn. If the worker dies first, the lease expires and the next attempt fences it.
6. The fleet agent reports the rows (every 2 s, `fleet/usage.go:101`), the control plane forwards them, the meter counts them, the next pass publishes a smaller balance, the fleet copies it (15 s), and the rows stop counting as local spend.

### 2.7 An engine run

An engine run can span many claims and waits (`engine/usageorigin.go`). A lease held during a wait for a person would block the account for nothing. So: admission happens at the claim that starts work after a person's input (the run's first claim, and the claim after an answer); a takeover of the same work by a later epoch fences and does not re-check. Which claims follow a person's input must be read in the engine before A7.1 is built (**UNVERIFIED**, U10). The bound is that of the remaining steps of the run's strategy. A refused claim stops the run with a code, through the existing stop path (`stopReact`, `stepper_invoke.go:24`), not as a failed model call.

### 2.8 A tool call

No tool has a price and a tool call writes no usage row, so a tool call under an admitted turn needs nothing new: its cost is the model steps around it, which the bound covers. It is never refused for the allowance mid-turn: a tool call can have an external effect, and refusing between the intent and the send would leave an `UNKNOWN` behind for no gain. A suspension still stops the turn at its next model call, as today.

When a tool gets a price (a feature of its own), its call takes a lease of the tool's price before the Operation is sent, keyed by the Operation key, and the tool's usage row releases it; an outcome that is `UNKNOWN` counts as spent. That is a later slice and is not planned here.

### 2.9 A voice call

1. **Start.** Before `Gateway.Start` creates the room (`voice/gateway/gateway.go:208`), the gateway takes a `voice_minutes` lease of one segment (default 60 s, a setting) under the key `voice:<call key>:0`, through `usagestore` as `robotelos_voice`, for the account of the start request. Refused: the start answers with the code, the feature and the reset time; no room, no row.
2. **Segments.** Every segment length, the gateway writes a segment row (`voice/<call key>/<n>`, the seconds since the last row; the last row at the end) and takes the lease of the next segment. A row is written whether or not the lease renews: the time was spoken.
3. **Cannot renew.** The gateway speaks a fixed notice in the call's language (`StartRequest.Language`), waits for the end of the current sentence, and ends the call (ADR 0042 point 5). The notice and the wait spend into the buffer. A suspension seen at a renewal ends the call the same way.
4. **End.** The last segment row is written, the held lease is closed, and the remainder of the segment returns.
5. The model turns of the call are gateway turns and are admitted against `ai_credits` on their own (section 2.6). A refused turn reaches the voice gateway as an outcome with the code; the gateway speaks the same kind of notice.

The voice gateway reads the same allowance state; it does not ask the meter (ADR 0042 point 5).

### 2.10 Concurrent turns

Ten turns of one account that start together are serialised by the advisory lock on (account, feature) inside the take. Each sees the leases of the ones before it, so at most `floor((available - buffer) / bound)` pass, give or take the floor rule. The lock is held for one short transaction per turn, not for the turn. The lock is per data database: replicas of one fleet share it; fleets do not (next section).

### 2.11 Several fleets per account

An account can be granted to several fleets (`fleet_account_grants`), each with its own data database. Leases are local to one database. If every fleet sees the whole balance, each can lease up to all of it, so the overshoot grows by up to one **balance** per extra fleet, not by one bound as ADR 0042's consequences say. This plan corrects that statement (A0.2 amends the ADR).

Recommended for open point 2: when an account is granted to more than one fleet, the control plane publishes to each fleet a share of the balance: equal shares first, with a floor of one bound per fleet; a share by each fleet's usage of the last day later (the inbox already records the fleet of every row, `by_fleet` in the report). An account on one fleet, the usual case, is exact. The number of accounts served by more than one fleet is a metric, so the owner sees whether the split matters.

### 2.12 Stale state and fail-open

| State at admission | Decision | Counted as |
|---|---|---|
| no allowance row for the account and feature | admit, no lease (`bill_overage`, unlimited, or not yet published) | `decision=admitted, reason=no_allowance` |
| `computed_at` older than the allowance bound (a setting; recommended 2 min, ten times the normal path) | admit, take the lease without the check | `decision=unchecked, reason=stale` |
| `resets_at` has passed (data database clock) | admit, take the lease without the check: the allowance has renewed and the new figure is not here yet | `decision=unchecked, reason=reset_passed` |
| the data database cannot be reached, or the take times out | admit, no lease | `robotelos.usage.admission_failed` |
| state fresh, `available` short | refuse | `decision=refused` |

"Not trusted in either direction" (ADR 0042 point 7): a stale state neither refuses nor stops counting. The existing alert on `robotelos.usage.gate.state_age` covers the feed; a new alert covers the rate of unchecked admissions.

### 2.13 The bound

Computed by the data plane before the take, from the release the turn runs, in tokens, then in credits:

```
S   = model steps a turn can make: react MaxSteps + 1 (configprovider.go:144, react/budget.go:24);
      goal_task: the calls of one pass (interpreter, planner, narrator), counted in A4.4 (UNVERIFIED, U9)
O   = output cap per step: settings.maxOutputTokens, else model.maxOutputTokens, else a platform default;
      a cap only once it is sent to the provider (A4.2)
R   = reasoning allowance per step where the provider does not count reasoning inside O (per provider, UNVERIFIED, U7)
I0  = input of the first step, estimated from the stored history and the instructions: ceil(bytes / 3) (UNVERIFIED ratio, U8)
T   = cap on the tool results added per step (none exists today, so T is unbounded and W decides)
W   = context window: model.contextWindow, else a platform default
in_n   = min(W, I0 + (n - 1) x (O + T))
tokens = sum for n = 1..S of (in_n + O + R)
bound  = ceil(tokens x num / den) with the published multiplier of the agent's provider and model
```

A model with no multiplier has no bound: the turn is admitted unchecked and counted (`reason=no_multiplier`), because the forwarder would hold its rows anyway.

Worked example (react, `MaxSteps` 10, `O` 1024, `R` 0, `W` 32768, `I0` 2000, one credit per thousand tokens): with `T` unbounded, `in_1` = 2000 and every later step is at `W`: tokens = 2000 + 10 x 32768 + 11 x 1024 = 340,944, bound = 341 credits. With `T` = 4096: inputs 2000, 7120, 12240, 17360, 22480, 27600, 32720, then 32768 four times; tokens = 252,592 + 11,264 = 263,856, bound = 264 credits. With the floor rule an account then needs at least 528 credits available to start one turn. This is why open point 4 matters: the maxima are safe and wide.

### 2.14 The buffer

A plan setting per feature, in the feature's unit (ADR 0042 point 6). Recommended form for open point 1: a number (credits, minutes) with the floor of one bound applied at admission, because a share of the allowance is zero on a zero allowance and the bound of one more turn is already the floor. Where it is stored depends on A0.1: on the plan's rate card if OpenMeter keeps metadata there (**UNVERIFIED**, U6), else in a control table keyed by plan key and feature (`usage_plan_features`). An account override sits in `usage_account_features`. The Usage page states the promise: "`block` stops new work when the allowance cannot cover it; a turn that started may use up to the buffer more, and usage reaches the meter after a short delay".

### 2.15 Failure and ambiguity

| Situation | Outcome |
|---|---|
| The take committed and the answer was lost | The retry with the same key returns the lease. If no retry succeeds, the turn runs (fail open, `admission_failed`), and the lease, if it exists, expires one ttl later. The decision is recorded on the turn's span as `unknown`, not guessed. |
| The release failed | The lease expires; it never stays held for longer than one ttl after the last heartbeat. |
| A usage row write failed (`robotelos.usage.write_failures`) | That spend is missing locally and in the meter; the overshoot is that call. Already counted and alerted by S1. |
| A worker lost its claim lease mid-turn | The next attempt fences the lease and finishes the turn without a new check. Rows of both attempts are real spend and count. |
| A voice renewal's answer was lost | The call goes on until the next segment (fail open for one segment), counted. |
| The control plane cannot compute an account's balance | That account keeps the allowance published last (as blocked members do today); the others are computed. |
| The meter's balance lags more than the settle time | The published balance is too high by the late rows; bounded by the buffer plus the lag, as ADR 0042 point 7 states. |

The lease is written before the external call (the model, the voice room), as the platform's dispatch rule requires. A refusal records nothing that is billed.

### 2.16 Tenant isolation

- The control plane publishes a fleet only its granted accounts (row-level security in `GetUsageLimits`, as today); the new allowance and multiplier rows take the same path.
- In the data database the allowance and lease tables have row-level security forced and no policy for the platform roles; they are reached only through definer functions that take the account from the caller and return one account's decision, never a list. This is the pattern of `robotelos_usage_limits_snapshot()`, narrowed: the snapshot of allowances returns figures, not member identities.
- `robotelos_voice` may take, renew and close leases only for the account in `robotelos.account_id`, as its insert policy does today (`20261207110000_usage_voice.sql`). The account of a call is still the caller's word; isolation rests on `GATEWAY_TOKEN` and the fleet's grants (S8 known gap, unchanged).
- A refusal says the feature and the reset time of the caller's own account and nothing about another account.
- No lease leaves the data plane.

### 2.17 Migrations

Forward-only and additive. New files only; no applied file changes. Timestamps after the newest of each chain (engine `20261207110000`, control `20261207120000`).

| Chain | File (name indicative) | Adds |
|---|---|---|
| control | `<ts>_usage_exhaustion.sql` | `usage_account_features` (account, feature, behaviour or null, buffer or null, who, when), `usage_plan_features` (plan key, feature, buffer) if A0.1 rules out rate-card metadata; RLS; grants to `robotelos_control`; pgTAP |
| control | `<ts>_usage_limit_allowances.sql` | `usage_limit_allowances` (account, feature, behaviour, balance, buffer, resets_at, share), replaced with `usage_limit_state` in one transaction; fleet read under the same policy as `usage_limit_state`; pgTAP |
| engine | `<ts>_usage_allowances.sql` | `robotelos_usage_allowances`, `robotelos_usage_multipliers`; written by `robotelos_usage_reader`; a definer read function; execute for `robotelos_app`, `robotelos_engine`, `robotelos_voice`; pgTAP |
| engine | `<ts>_allowance_leases.sql` | `robotelos_allowance_leases` (key, account, feature, attempt, amount, state, taken_at, expires_at, closed_at); a partial index on held leases per account and feature; a partial index on `robotelos_usage_events (account_id)` for local spend; definer functions take, renew, close; RLS forced; execute grants as above, voice limited to its account; pgTAP |
| engine | `<ts>_voice_segments.sql` (only if needed) | nothing if a segment row fits the existing voice row; A1.1 decides |

An older agent writes none of the new tables, so a new data plane sees no allowance and admits as today. An older data plane ignores the new tables.

### 2.18 Wire changes

- **Fleet proto** (additive): `UsageLimits.multipliers`, `AccountUsageLimit.allowances` (feature, behaviour, balance, buffer, resets_at, share). An older agent drops the fields; an older control plane sends none.
- **The refusal on the conversation wire.** `OutcomeContent` has no code and its schema forbids extra fields. Two ways: (a) a data part (`mediaType` naming a refusal, `data` with `code`, `feature`, `resets_at`, and `scope` of section 2.19) inside `parts`, which the schema already allows, so no schema version changes and an old client shows the outcome without the part; (b) a new field, which is a schema change. Recommended: (a). A10 decides and records it in the protocol document.
- **Voice gateway control API**: the start answers a refusal with an HTTP status and a JSON body with the same three fields.
- **Control API**: the usage report gains, per feature, the behaviour, the buffer and the reset time; the admin API gains the override.

### 2.19 Who is refused and what each actor sees (product review, 2026-12-07)

The refusal is the account's; the person who meets it is often someone else. Recommended answer to O10 and Q22 of the usage plan, not decided:

| Who meets the stop | Kind | Reason | What the channel shows | Reset time shown |
|---|---|---|---|---|
| owner or maintainer | both | `allowance_exhausted`, `suspended` | the feature, the reason and, for the allowance, the reset; a link to the plan page | yes (allowance only) |
| member | members | `member_budget` (the member's own) | its budget is used up until the period ends | yes |
| member | members | `allowance_exhausted`, `suspended` (the account's) | "not available right now; the workspace owner has been told" | no |
| end customer | customers | the account's allowance or suspension | the tenant's own wording for "temporarily unavailable"; never the tenant's plan, allowance or reset | no |
| end customer | customers | its own quota (ADR 0036 decision 10, a later slice, Q21) | the tenant's wording with the customer's own reset | the tenant decides |
| voice caller | both | as the rows above | the spoken notice of 2.9, with the same split | no |
| platform operator | none | none | metrics and alerts of 6.4 | none |

The wire carries the code, the feature, the reset and whether the stop is the caller's own or the account's (`scope`: `caller` or `account`) in the same data part (2.18); the channel chooses what to show. A data part without `scope` is treated as `account`, the safe side. Owners learn of every account-level refusal that a member or an end customer met, through the notice of Q23 of the usage plan, not through the person who was refused.

## 3. Milestones

In delivery order. Each is one or two pull requests and is demonstrable by a test. Nothing refuses a customer before M5, and M5 refuses only accounts on a `block` plan, which no plan says until an administrator sets it.

| # | Milestone | A person or a test can | Acceptance (a test shows it) | Depends on |
|---|---|---|---|---|
| M0 | Live check and decisions | read, on the pinned meter, what a hard entitlement does and how late the balance moves; read the owner's answers | the `openmeter` test file of A0.1 passes and its numbers are in the spike document; ADR 0042 is Accepted with the answers of section 6.5 | none |
| M1 | Voice segment rows | lose at most one segment of a call when the voice gateway crashes | a unit test of the gateway with a fake clock writes one row per segment and the rest at the end; the rows of one call sum to its length | S8 |
| M2 | Exhaustion behaviour as a setting | as a platform administrator, set a plan to `block` per feature, give a plan voice minutes, and override an account; see the behaviour and buffer in the Usage report | service tests with the fake meter: the plan round-trips its behaviour per feature; the override wins; `bill_overage` is the default | M0 |
| M3 | The allowance state reaches the data plane | see in the data database, for a blocking account, the balance, buffer and reset of each feature, within one copy interval | an integration test from `Service.Limits` with the fake meter through `GetUsageLimits` and the fleet loop to `robotelos_usage_allowances`; an older agent and an older control plane change nothing | M2 |
| M4 | The bound | read a turn's bound for a release, and see the output cap sent to the provider | table tests of the bound (section 2.13 example, rounding, missing settings); a fake provider receives the cap | M0 |
| M5 | Refusal at admission (no lease) | start a turn on a blocking account with too little left and get a refusal with code, feature and reset, before any model call | gateway test: zero model calls, no usage row, the outcome's data part; `shadow` mode counts and does not refuse | M3, M4 |
| M6 | Leases | start ten turns at once on a balance that covers three and see three pass; see a crashed turn's hold go after one ttl; see spend stop counting once the balance has it | PostgreSQL integration tests of the take function (concurrency, fencing, idempotency, expiry, local spend) and a gateway test | M5 |
| M7 | Engine runs | see an engine run on a blocking account refused at its first claim and finished after a takeover | engine integration test: refused claim stops with the code; epoch 2 fences epoch 1 without a check; a tool call is never refused for the allowance | M6 |
| M8 | Voice admission | see a voice call refused at start, and a long call end after a spoken notice when its next lease cannot be taken | gateway tests with a fake lease store and a fake transport: no room on refusal; notice then end at renewal; the last row is written | M1, M3, M6 |
| M9 | Surfaces, alerts, rollout | see on the Usage page, the CLI and MCP what `block` promises; see the refusal in the web chat; get an alert on overshoot and on unchecked admissions | Vitest and golden tests; alert rules in both files; the metric catalog test | M5 to M8 |

## 4. Task lists

Conventions are those of the S1 plan (section 3 there): a task is done when its acceptance holds and its command passes; "Red first" names the test written before the code, which must fail before the change. Sizes: S up to a day, M two to three days, L a week. Every task with code ends with the affected package tests; every milestone ends with `make check` and the `reviewer` agent on the full diff.

### M0: live check and decisions (no feature code)

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A0.1 | Contract tests on the pinned meter for what S9 relies on: a hard entitlement (`isSoftLimit: false`) at zero (value, `hasAccess`, overage; whether ingest is refused); the time from an accepted event to a moved balance (p50, p95, max over 200 events, the `deploy/dev/openmeter/config.yaml` settings); the usage period anchor and the time zone of `PeriodEnd`; a subscription's entitlement made from a rate card with `isSoftLimit: false`; whether a rate card keeps metadata; grant priority order with two grants; *(review)* whether included credits are invoiced (U11) and whether a plan-managed entitlement refuses a change of `isSoftLimit` (U12). Record each answer in the spike document. | `metering/openmeter/contract_openmeter_test.go` (new tests), `docs/architecture/tenant-usage-spike-openmeter.md` | Each test states the expected behaviour of section 6.2 and fails if the meter does otherwise | Every UNVERIFIED item U1 to U6, U11 and U12 has a measured answer, or the dependent task is changed | `docker compose -f deploy/dev/openmeter/docker-compose.yaml up -d --wait`; `ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags=openmeter -count=1 -run 'HardLimit\|BalanceLag\|UsagePeriod\|RateCard\|GrantPriority\|IncludedCredits' ./metering/openmeter/...` | M | none |
| A0.2 | Owner decisions: open points 1 to 5 of ADR 0042 and O6 to O13 of this plan; amend the ADR's consequence on several fleets (section 2.11); set the ADR to Accepted; update the S9 row of the usage plan. | `docs/adr/0042-...md`, `docs/architecture/tenant-usage-and-billing-plan.md`, this plan | none (decision) | Each point has an answer with a date; the ADR status line changes | `GOWORK=off go test -count=1 ./internal/architecture` | S | A0.1 |
| A0.3 | If O8 says "delete": record the exception for closed lease rows in `db/AGENTS.md` (which rows, after how long, which role). | `db/AGENTS.md` | none | The exception is recorded with its date and limits, or O8 says "keep" | `GOWORK=off go test -count=1 ./internal/architecture` | S | A0.2 |

### M1: voice segment rows

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A1.1 | **Built (66a3110b), unit tests only.** The voice gateway writes a row per segment of presence (setting, default 60 s) and the rest at the end; source key `voice/<call key>/<n>`; a call nobody joined writes nothing. The session exposes the presence so far, not only `Length` at the end. | `voice/gateway/gateway.go`, `voice/session.go`, `voice/callusage/` | Gateway test with a fake clock and a fake recorder: a 150 s call writes 60, 60, 30; a crash after 70 s leaves 60 written | Rows of one call sum to `Length` rounded up; each row is idempotent by key | `go test -count=1 ./voice/...` | M | none |
| A1.2 | The control side counts segments: the forwarder sends one voice event per row (existing), the Usage report sums minutes over segments of the period; a call across the period end counts each segment in its own period. | `runtime/internal/controlplane/usage/worker/`, `runtime/internal/controlplane/usage/` | Integration test: three segment rows of one call are three events and one call's minutes; segments either side of a period end land in two periods | Report figures unchanged for a one-row call | `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...` | S | A1.1 |
| A1.3 | pgTAP: a segment row passes the `robotelos_voice` insert policy; a row with tokens is still refused. Add a migration only if the policy refuses segments. | `db/tests/usage-events.test.sql` | the new assertions | Green | `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap` | S | A1.1 |

### M2: exhaustion behaviour as a setting

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A2.1 | A plan states its behaviour per feature: `metering.Plan` gains a per-feature setting (behaviour; included amount; price) for `ai_credits`; the OpenMeter adapter maps `block` to `isSoftLimit: false` on the rate card and back. `bill_overage` stays the default; an existing plan reads as `bill_overage`. | `metering/billing.go`, `metering/openmeter/plans.go`, `metering/meteringtest/catalog.go`, `runtime/internal/controlplane/billing/` | `plans_test.go`: a `block` plan round-trips; an old plan document reads as `bill_overage`; `FuzzPlanValidate` covers the new field | Fake and real catalog agree (contract test) | `go test ./metering/...`; `ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags=openmeter -count=1 ./metering/openmeter/...` | M | A0.2 |
| A2.2 | A plan grants voice minutes: a `voice_minutes` rate card with included minutes, a price and the behaviour; the usage worker ensures a `voice_minutes` entitlement for an account without a plan as it does for credits (`worker.go:265`). | `metering/billing.go`, `metering/openmeter/plans.go`, `runtime/internal/controlplane/usage/worker/worker.go`, `runtime/internal/controlplane/usage/` | Worker test with the fake meter: an account gets both entitlements; a plan with minutes shows them in `GetUsage` | The Usage report shows voice minutes used of granted | `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...`; the `openmeter` command of A2.1 | M | A2.1 |
| A2.3 | The buffer per plan and feature, stored where A0.1 says (rate card metadata or `usage_plan_features`), with its unit; validation: not negative. | `metering/` or `db/control/migrations/<ts>_usage_exhaustion.sql`, `db/control/tests/usage-exhaustion.test.sql`, `runtime/internal/controlplane/billing/` | pgTAP or adapter test: a negative buffer is refused; the buffer survives a new plan version | Green | `go test -tags=integration -count=1 -run TestPgTAPControlDatabase ./runtime/internal/pgtap`; `go test ./runtime/internal/controlplane/billing/...` | S | A2.1 |
| A2.4 | An account override of behaviour and buffer per feature, for platform administrators only (`requireAdmin`, `service.go:165`): service, REST and gRPC on `UsageAdmin`, CLI `usage allowance set --behaviour --buffer`, MCP tool, the admin account page card. Logged with who and when. | `api/proto/robotelos/controlplane/v1/usage.proto`, `runtime/internal/controlplane/usage/`, `runtime/app/cli/usagecmds.go`, `runtime/internal/mcpapi/usage.go`, `ui/app/admin/accounts/` | Service test: a non-administrator is refused before any write; the override wins over the plan; clearing it restores the plan's; parity tests of CLI and MCP | Generated code clean | `make generate && make generate-check && make openapi-check && make sdk-ts-check`; `go test ./runtime/internal/mcpapi/... ./runtime/app/cli/...`; `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...` | M | A2.3 |
| A2.5 | The Usage report carries, per feature, the behaviour, the effective buffer and the reset time; the CLI, MCP and the Usage page show them read-only. | `runtime/internal/controlplane/usage/service.go`, `usage.proto`, CLI, MCP, `ui/app/workspace/[account]/usage/` | Golden CLI output; Vitest of the view model for `block` and `bill_overage` | Green | `go test ./runtime/app/cli/...`; `pnpm --dir ui test` | S | A2.4 |

### M3: the allowance state reaches the data plane

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A3.1 | `Service.Limits` computes per blocking account and feature: behaviour, balance (meter balance minus pending spend), buffer, reset, with the refresh rule of section 2.3; a meter failure for one account marks it unknown. | `runtime/internal/controlplane/usage/limits.go`, `limits_integration_test.go` | Integration test with the fake meter: `bill_overage` publishes nothing; `block` with balance 100 and 30 pending publishes 70; a failing meter for account A leaves B computed; the balance never goes below zero | Green | `go test -tags=integration -count=1 -run Limits ./runtime/internal/controlplane/usage/...` | M | A2.2, A2.4 |
| A3.2 | Control migration `usage_limit_allowances`; `PublishLimits` replaces it with the rest in one transaction; an unknown account keeps its last allowance. The multiplier catalog is published with it. | `db/control/migrations/<ts>_usage_limit_allowances.sql`, `db/control/tests/usage-limit-state.test.sql`, `worker/worker.go` | pgTAP: a fleet reads only granted accounts; worker test: an older state never replaces a newer one, allowances included | Green | `go test -tags=integration -count=1 -run TestPgTAPControlDatabase ./runtime/internal/pgtap`; `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/worker` | M | A3.1 |
| A3.3 | Shares for an account granted to several fleets (the answer to open point 2), with the floor of one bound per fleet; the metric of such accounts. | `runtime/internal/controlplane/fleetsync/usage.go` or `usage/limits.go` | Test: an account on two fleets gets half the balance on each; an account on one fleet gets all | Green | `go test -tags=integration -count=1 ./runtime/internal/controlplane/fleetsync` | S | A3.2, A0.2 |
| A3.4 | Proto: additive fields of section 2.18; `GetUsageLimits` fills them; the HTTP transport carries them. | `api/proto/robotelos/fleet/v1/fleet.proto`, generated `api/robotelos/fleet/v1/`, `fleetsync/grpc.go`, `fleetlink/gateway.go` | `buf lint`; a transport test that the fields arrive over gRPC and HTTP | `make generate-check` clean | `make generate && make generate-check`; `go test ./fleetlink/...`; `go test -tags=integration -count=1 ./runtime/internal/controlplane/fleetsync` | S | A3.2 |
| A3.5 | Engine migration `robotelos_usage_allowances` and `robotelos_usage_multipliers`; `usagestore.LimitsWriter.Replace` writes them in the same transaction; `fleet.LimitsLoop` and the agent's sink pass them; `validate` accepts them. | `db/migrations/<ts>_usage_allowances.sql`, `db/tests/usage-limits.test.sql`, `usagestore/limits.go`, `fleet/limits.go`, `operator/app/fleetagent/main.go` | pgTAP: platform roles cannot read the tables directly; integration test: an older state does not replace a newer one | An older agent leaves the tables empty and the data plane admits | `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap`; `go test -tags=integration -count=1 ./usagestore/...`; `go test ./fleet/... ./operator/...` | M | A3.4 |
| A3.6 | The data plane reads the allowances through the definer function into `usagegate.Table` (for notices and the turn's refusal details); `robotelos_voice` may execute it. | `usagestore/limits.go`, `runtime/dataplane/usagegate/`, the engine migration of A3.5 | Unit test of the table: a state with allowances ages like the rest; pgTAP: `robotelos_voice` reads only its account | Green | `go test ./runtime/dataplane/usagegate/...`; the pgTAP command of A3.5 | S | A3.5 |
| A3.7 | The whole path once: from `Service.Limits` over the fake meter to `robotelos_usage_allowances`. | `runtime/internal/controlplane/e2e/` or a new integration test beside `fleet/` | The test | Green on PostgreSQL | `go test -tags=integration -count=1 -run Allowance ./runtime/internal/controlplane/e2e` | S | A3.6 |

### M4: the bound

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A4.1 | `configprovider.Config` reads `settings.maxOutputTokens`, `model.maxOutputTokens` and `model.contextWindow`; an unreadable value is listed in `Unreadable`. | `runtime/dataplane/internal/configprovider/config.go` | Table test: each field present, absent, zero, negative, not an integer | Green | `go test ./runtime/dataplane/internal/configprovider/...` | S | none |
| A4.2 | The react step and the other model calls send the output cap to the provider (Ollama and Azure); a provider that ignores it is stated per provider. | `runtime/dataplane/models/react.go`, `models.go`, `azure.go` | A fake provider records the cap it was asked for | The cap reaches both providers in tests | `go test ./runtime/dataplane/models/...` | M | A4.1 |
| A4.3 | The bound function of section 2.13 (tokens, then credits with a multiplier), pure, in `protocol/usage` so voice and the data plane share the types; ceiling rounding; overflow-safe like `rating.go`. | `protocol/usage/bound.go` (new) | Table test with the worked example (341 and 264 credits), a zero step count, no context window, a multiplier missing, values near `MaxInt64` | Green, fuzzed | `go test ./protocol/usage/...` | S | A4.1 |
| A4.4 | Count the model calls of one `goal_task` turn and of one engine claim (interpreter, planner, narrator, react steps), and give each strategy its step count `S`. | `runtime/dataplane/engine/`, `runtime/dataplane/goalagent/`, a note in this plan | A test that runs a turn with a counting fake model and asserts `calls <= S` | Each strategy has an `S` that a test holds | `go test ./runtime/dataplane/engine/... ./runtime/dataplane/goalagent/...` | M | A4.3 |

### M5: refusal at admission (no lease yet)

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A5.1 | The admission port in `protocol/usage` (consumer-defined, beside `Gate`): admit or refuse a turn for an origin and a bound; a refusal is a `LimitError` with `ReasonAllowance` plus the feature and the reset; the code `allowance_exhausted`. A mode setting: `off`, `shadow` (count, never refuse), `enforce`. | `protocol/usage/gate.go`, `protocol/usage/admission.go` (new) | Unit test: `errors.Is(err, ErrLimitReached)` holds for the new refusal; the reason, feature and reset survive wrapping | Green | `go test ./protocol/usage/...` | S | A4.3 |
| A5.2 | The data plane's implementation without a lease: read the allowance state, compute `available = share x balance - local spend`, compare with `bound + max(buffer, bound)`; the stale and reset rules of section 2.12. | `runtime/dataplane/usagegate/admission.go` (new), `usagestore/` (local spend query) | Table test of every row of the section 2.12 table; integration test of the local-spend query (unreported rows count; rows reported before `computed_at - skew` do not) | Green | `go test ./runtime/dataplane/usagegate/...`; `go test -tags=integration -count=1 ./usagestore/...` | M | A3.6, A5.1 |
| A5.3 | `Server.runTurn` asks the port before `callAgent`; a refusal commits the turn at once with the refusal as the outcome (the form decided in section 2.18) and calls no model; wired in the gateway (`runtime/dataplane/gateway/gateway.go:104`). | `protocol/server/server.go`, `protocol/server/` tests, `runtime/dataplane/gateway/gateway.go`, `docs/architecture/protocol-v1-proposal.md` if the wire changes | Server test with a fake port: zero agent calls, one outcome with code, feature, reset; `shadow` runs the turn and counts | A memstore test and a PostgreSQL gateway test | `go test ./protocol/...`; `go test -tags=integration -count=1 ./runtime/dataplane/gateway/...` | M | A5.2 |
| A5.4 | Metrics `robotelos.usage.admission` (feature, decision, reason) and `robotelos.usage.admission_failed`; added to the dashboard catalog. | `runtime/dataplane/usagegate/start.go`, `runtime/internal/dashboards/dashboards.go` | Catalog test fails until listed | Green | `go test ./runtime/internal/dashboards/... ./runtime/dataplane/usagegate/...` | S | A5.2 |

### M6: leases

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A6.1 | Engine migration: `robotelos_allowance_leases`, indexes, the take, renew and close functions of section 2.5 (advisory lock per account and feature, data database clock, fencing by attempt, idempotent by key); grants. | `db/migrations/<ts>_allowance_leases.sql`, `db/tests/allowance-leases.test.sql` (new) | pgTAP: take twice is one lease; attempt 2 supersedes attempt 1 without the check; attempt 1 cannot renew or close after that; an expired lease no longer holds; platform roles cannot read the table; `robotelos_voice` cannot take for another account | Green; applying twice works | `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap`; `go test ./runtime/internal/migrate/...`; `go test -tags=integration -count=1 ./runtime/internal/migraterace` | M | A0.2, A5.2 |
| A6.2 | `usagestore.Leases`: `Take`, `Renew`, `Close`, with the decision and the figures; errors wrapped; contexts honoured. | `usagestore/leases.go` (new) | Integration test: 20 goroutines take on a balance for 5 turns, exactly 5 succeed; a cancelled context leaves no lease | Green under `-race` | `go test -race -tags=integration -count=1 ./usagestore/...` | M | A6.1 |
| A6.3 | The admission of A5.2 takes a lease; `runTurn` holds it with the heartbeat and closes it at commit, also on failure and on an approval wait; a lost claim lease leaves it to expire. | `runtime/dataplane/usagegate/admission.go`, `protocol/server/server.go` | Server test with a fake lease store: closed on success, failure, approval; not closed on lost claim; renewed by the heartbeat | Green | `go test ./protocol/...`; `go test -tags=integration -count=1 ./runtime/dataplane/gateway/...` | M | A6.2 |
| A6.4 | Release by usage rows: a held lease counts `max(amount, spend of its turn)`; a closed lease's rows count until the published state covers them; control-side pending of section 2.3 (if not already in A3.1). | the take function, `usagestore/`, `runtime/internal/controlplane/usage/limits.go` | Integration test: a turn that spent more than its bound counts its spend; after `reported_at` passes `computed_at - skew` the spend stops counting | Green | `go test -tags=integration -count=1 ./usagestore/... ./runtime/internal/controlplane/usage/...` | M | A6.3 |
| A6.5 | Metrics `robotelos.usage.lease.held` (units, per feature, no account label), `robotelos.usage.lease.expired`, `robotelos.usage.lease.spent_ratio` (spend divided by bound per closed lease); the retention of closed rows if O8 says delete. | `usagegate`, `runtime/internal/retention/` (if O8), `dashboards.go` | Catalog test; retention test: a held lease is never deleted | Green | `go test ./runtime/internal/dashboards/...`; `go test -tags=integration -count=1 ./runtime/internal/retention` | S | A6.4, A0.3 |

### M7: engine runs

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A7.1 | Admission at the claims that start work after a person's input (U10 answered first); the bound of the remaining steps; a refused claim stops the run with the code through the stop path; a takeover fences without a check; the claim renewal renews the lease. | `runtime/dataplane/engine/usageorigin.go`, `engine.go`, `stop.go`, `runtime/dataplane/engine_role.go:262` | Engine integration test: refused first claim, no model call; epoch 2 finishes the run; a wait for input holds no lease | Green | `go test -tags=integration -count=1 ./runtime/dataplane/engine/...` | M | A6.3, A4.4 |
| A7.2 | A tool call under an admitted run is never refused for the allowance; a suspension stops the run at the next model call, not between a tool's intent and its send. | `runtime/dataplane/engine/` tests | The test | Green | `go test -tags=integration -count=1 -run Tool ./runtime/dataplane/engine/...` | S | A7.1 |

### M8: voice admission

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A8.1 | The voice gateway takes a `voice_minutes` lease of one segment before `Start` creates the room; a refusal answers the start with the code, feature and reset; without a usage database nothing changes. | `voice/gateway/gateway.go`, `voice/callusage/` (or a sibling using `usagestore.Leases`) | Gateway test with a fake lease store: refused start creates no room and writes no row; fail open when the store errors | Green | `go test -count=1 ./voice/...` | M | A1.1, A3.6, A6.2 |
| A8.2 | Renewal at each segment row; when it is refused (or the account is suspended), the notice, then the end of the call after the current sentence; the last row is written; the lease is closed. | `voice/gateway/gateway.go`, `voice/session.go` | Session test with a fake transport and clock: the notice is spoken once, the call ends within the grace, the rows sum to the length | Green | `go test -count=1 ./voice/...` | M | A8.1 |
| A8.3 | The notice text per language (en, de) as a small table owned by the channel; an unknown language uses English. | `voice/` | Table test | Green | `go test -count=1 ./voice/...` | S | A8.2, A0.2 (O5) |
| A8.4 | A model turn of the call refused for `ai_credits` reaches the voice gateway as the outcome's refusal and is spoken as the same kind of notice. | `voice/gateway/`, `voice/agent/` | Test with a fake conversation that answers a refusal | Green | `go test -count=1 ./voice/...` | S | A5.3, A8.3 |

### M9: surfaces, alerts, rollout

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A9.1 | The Usage page, `robotelos get usage` and MCP `get_usage` state the promise of section 2.14 for a `block` feature and show the reset in the viewer's time zone. | `ui/app/workspace/[account]/usage/`, `runtime/app/cli/usagecmds.go`, `runtime/internal/mcpapi/usage.go`, `ui/public/locales/{en,de}/common.json` | Vitest and golden output | Green | `pnpm --dir ui test && pnpm --dir ui typecheck`; `go test ./runtime/app/cli/... ./runtime/internal/mcpapi/...` | S | A2.5 |
| A9.2 | The web chat and the CLI chat show a refusal from its code (feature and reset), with no text from the server. | `ui/app/workspace/[account]/chat/`, `runtime/app/cli/` | Component test with a refusal outcome | Green | `pnpm --dir ui test` | S | A5.3 |
| A9.3 | Alert rules: unchecked admissions above a rate; expired leases above a rate; spend beyond the buffer (`spent_ratio` above `1 + buffer/bound`); in both alert-rule files; `docs/architecture/observability.md`. | `deploy/dev/grafana/provisioning/alert-rules.yaml`, `deploy/helm/robotelos-observability-dev/files/alert-rules.yaml`, `docs/architecture/observability.md` | `helm-check` with the new rules | Rules present in both files | `make helm-check` | S | A5.4, A6.5 |
| A9.4 | Docs: ADR 0042 `Implemented`, the S9 row and status of the usage plan, this plan's banner, the operator note on rollout and modes. | `docs/` | none | `GOWORK=off go test -count=1 ./internal/architecture` green | the command | S | all |
| A9.5 | `make check`; the `reviewer` agent on the full diff of each milestone; fix valid findings. | none | none | Green; findings reported with their disposition | `make check` | S | all |

### M10: follow-ups of the product review (decision-gated)

Issue drafts 17 to 20. None blocks M0 to M9. Each row is a task for the owner or an engineer once its decision is taken.

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| A10.1 | Owners are warned once per period at 80 % and 100 % of a feature's allowance and of a member budget; the usage worker compares the published balance with the thresholds; a reset re-arms them. | `runtime/internal/controlplane/usage/worker/`, `runtime/internal/controlplane/usage/` | Worker test with a fake meter: one warning per crossing | A member and an end customer see no account warning | `go test ./runtime/internal/controlplane/usage/...` | M | Q23, A2.x |
| A10.2 | The person refused by `suspended` or `member_budget` sees a coded reason in their language and no commercial detail. | `ui/app/workspace/[account]/chat/`, `ui/public/locales/{en,de}/common.json`, `runtime/app/cli/` | Component test of the refusal outcome | No admin reason is shown to a member | `pnpm --dir ui test` | S | A9.2 |
| A10.3 | **Built.** A member budget blocks on an account with no entitlement (calendar month, UTC). | `runtime/internal/controlplane/usage/members.go` | Test: no entitlement, 150 used of 100 | Month boundary resets the count | `go test ./runtime/internal/controlplane/usage/...` | S | none |
| A10.4 | Q24 to Q26 are decided and written into section 9 of the usage plan and ADR 0042 (O7). | `docs/` | none | Each has an answer, a date and an owner | `GOWORK=off go test -count=1 ./internal/architecture` | S | A0.1 |

## 5. Coverage and edge-case matrix

Each row is a test that must exist; the task that writes it is named.

| Case | Expected | Layer | Task |
|---|---|---|---|
| **Idempotency**: a take repeated with the same key | one lease; the same decision | pgTAP, PostgreSQL | A6.1, A6.2 |
| Idempotency: a voice segment row written twice | one row | unit, PostgreSQL | A1.1 |
| Idempotency: the allowance state published twice | no change | PostgreSQL | A3.2, A3.5 |
| **Retries**: the take's answer lost, then retried | the existing lease is returned; nothing held twice | PostgreSQL with a dropped connection | A6.2 |
| Retries: a refused turn is not retried by the worker | committed once, no second claim | unit | A5.3 |
| **Fencing**: attempt 2 takes the lease of a turn whose attempt 1 still holds it | attempt 1 superseded, no new check, attempt 1 cannot close or renew | pgTAP | A6.1 |
| Fencing: engine epoch 2 after a takeover | finishes the run without a new check | PostgreSQL | A7.1 |
| **Cancellation**: the context of the take is cancelled | no lease, or the lease the database committed is returned on retry; the turn is not refused | PostgreSQL | A6.2 |
| Cancellation: the claim lease is lost mid-turn | the allowance lease is not closed by the loser; it expires | unit | A6.3 |
| Cancellation: the voice call is stopped by its caller | last row written, lease closed | unit | A8.2 |
| **Stale state**: `computed_at` older than the allowance bound | admitted unchecked, counted | unit | A5.2 |
| Stale state: no state yet; an older agent that writes no allowances | admitted, no lease | unit, PostgreSQL | A5.2, A3.5 |
| Stale state: an older state arriving after a newer one | ignored, in both databases | PostgreSQL | A3.2, A3.5 |
| **Concurrent turns**: 20 takes on a balance for 5 | exactly 5 admitted | PostgreSQL, `-race` | A6.2 |
| Concurrent turns: two fleets of one account | each gets its share; the sum of what both can lease does not exceed the balance plus one bound per fleet | PostgreSQL | A3.3 |
| **Rounding**: balance 99.6 credits | 99 at admission | unit | A3.1 |
| Rounding: bound 340.944 credits | 341 | unit | A4.3 |
| Rounding: voice balance 1.99 minutes | 119 s | unit | A3.1 |
| Rounding: a segment of 0.4 s at the end | one second written, as `Length` rounds up | unit | A1.1 |
| **Time zones of the reset**: `resets_at` published in UTC; viewer in another zone | the page shows local time; the data plane compares instants only | unit, Vitest | A3.1, A9.1 |
| Reset passed before the next publish | admitted unchecked with `reason=reset_passed` | unit | A5.2 |
| Usage period anchor (calendar month or the entitlement's start) | as measured in A0.1; the published `resets_at` follows the meter | `openmeter` | A0.1 |
| **Plan change mid-period**: `block` to `bill_overage` | refusals stop at the next publish; held leases finish | PostgreSQL | A3.1 |
| Plan change: `bill_overage` to `block` with overage already used | balance 0; the next turn is refused; running turns finish | PostgreSQL | A3.1, A5.2 |
| Plan change: a new entitlement after a change (S3 finding) | the new balance replaces the old at the next publish | fake meter | A3.1 |
| **Suspension during a turn** | the turn stops at its next model call (S6 gate); its lease is closed at commit | unit | A6.3 |
| Suspension during a voice call | the call ends after the notice at the next segment | unit | A8.2 |
| Suspension during a tool call | the tool call is sent or not as before; the stop comes at the next model call | PostgreSQL | A7.2 |
| **Zero allowance** with `block` | every turn refused with the reset time | unit | A5.2 |
| **Unbounded allowance**: no entitlement, `bill_overage`, or no grant | admitted, no lease | unit | A5.2 |
| A cancelled account on a `block` plan (no entitlement) | as decided in O7; the test asserts the decision | fake meter | A3.1 |
| **Voice call that ends** normally | last row, lease closed, remainder returned | unit | A8.2 |
| Voice call that ends because the lease cannot be renewed | one notice, end within the grace, rows sum to the length | unit | A8.2 |
| Voice call nobody joined | no row, lease closed | unit | A8.1 |
| **Clock skew**: data database clock 20 s behind the control database | rows reported 20 s "before" `computed_at` still count (skew 30 s) | PostgreSQL with a stated `computed_at` | A5.2, A6.4 |
| Clock skew: control clock ahead of a gateway process | `Age` reads zero, never negative (existing); expiry uses the database clock | unit | A3.6, A6.1 |
| A turn spends more than its bound | it finishes; the spend counts; `spent_ratio` above 1 | PostgreSQL | A6.4, A6.5 |
| A model with no multiplier | admitted unchecked, counted | unit | A4.3, A5.2 |
| Another account's lease or allowance | never visible through the functions; voice cannot take for another account | pgTAP | A3.6, A6.1 |
| `shadow` mode | counts the would-be refusal, runs the turn | unit | A5.3 |
| **Admitted** *(review)*: `block`, balance 1000, bound 341, buffer 0 | admitted (1000 >= 341 + 341); a lease of 341 is held | unit, PostgreSQL | A5.2, A6.2 |
| Admitted at the edge: available exactly `bound + max(buffer, bound)` | admitted; one credit less is refused | unit | A5.2 |
| **Member meets the account's stop** (members kind) | the data part says `scope=account`; the web chat shows no reset and no plan | Vitest | A9.2 |
| Member meets its own budget | `scope=caller`, reason `member_budget`, the reset shown | Vitest | A9.2 |
| **End customer meets the tenant's stop** (customers kind) | no reset, no plan, no feature name in what the channel shows | Vitest, voice unit | A9.2, A8.3 |
| Overshoot at reset: a `block` account ends the period 40 credits over | the new period starts at the full grant (overage not carried, unless Q19 decides otherwise); nothing is invoiced for a plan without a price | `openmeter` | A0.1 |
| Account without an entitlement with member budgets (cancelled) | as decided in O7; a member budget still blocks | fake meter | A3.1 |

## 6. Risks, assumptions, rollout, observability, open points

### 6.1 Risks

| Risk | Containment |
|---|---|
| The bound from the maxima is far above real spend (section 2.13 example) and refuses free accounts that would have fitted | `shadow` mode first; `spent_ratio` from A6.5 tells how wide; open point 4 decides when to narrow it |
| Overshoot with several fleets is up to one balance per extra fleet without a split | Shares of A3.3; the metric of accounts on several fleets |
| Meter lag longer than the settle time lets a balance look larger | A0.1 measures it; the settle time is a setting; the buffer and the alert on `spent_ratio` |
| Per-account meter reads in every pass for many `block` accounts | The refresh rule of section 2.3; a load test before many free accounts exist |
| A lease table that grows by one row per turn | Retention of closed rows (O8) or keep them as the record of spend against bound |
| An admission outage refuses everyone | It fails open by design; the alert on unchecked admissions and on `admission_failed` |
| A wrong refusal on the wire breaks an old client | The data part of section 2.18 needs no schema change |
| Unattributed calls (planner or narrator outside a run, S1 status row M1) bypass admission | They are counted today (`robotelos.usage.unattributed`); a `block` account's unattributed spend is a stated gap until those paths carry an origin |
| A top-up is not possible on a plan-managed entitlement (S3 finding) | O6: the owner decides the top-up path before a `block` plan is offered |

### 6.2 Unverified assumptions

| # | Assumption | Why it matters | The live check |
|---|---|---|---|
| U1 | **UNVERIFIED** on the wire; partly read in the source (review 2026-12-07): at the pinned revision `hasAccess` is `balance > 0` unless `isSoftLimit` (`openmeter/entitlement/metered/connector.go:60-66`), and the ingest service has no reference to entitlements (`openmeter/ingest/service.go`). Still to measure: an entitlement with `isSoftLimit: false` at zero answers `hasAccess: false`, keeps accepting events (ingest does not refuse), and reports usage beyond the grant as overage | If ingest refused events, usage would be lost; if `hasAccess` stays true, the flag is useless for the published state | A0.1: create a feature, a customer and an entitlement with `isSoftLimit: false` and a grant of 10; ingest events worth 12; read the value (`balance`, `overage`, `hasAccess`); ingest one more and assert 204. `ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags=openmeter -count=1 -run HardLimit ./metering/openmeter/...` |
| U2 | **UNVERIFIED**: on the pinned version with `deploy/dev/openmeter/config.yaml`, a balance moves within seconds of an accepted event (the spike measured 0.26 to 3 s on an unpinned image) | The settle time of section 2.3 and the overshoot statement | A0.1: post 200 single events at one per 100 ms and poll the value every 50 ms; record p50, p95 and max of the delay; repeat with batches of 100. `... -run BalanceLag ...` |
| U3 | **UNVERIFIED**: a subscription's entitlement carries the rate card's `isSoftLimit`, and a new plan version with another value applies to an existing subscription only after it moves to that version | Where the behaviour is read from | A0.1: publish a plan with a `block` rate card, subscribe a customer, read the entitlement; publish a version with `bill_overage`, read again. `... -run RateCard ...` |
| U4 | **UNVERIFIED**: the anchor and the time zone of the monthly usage period, and that `PeriodEnd` is the instant the balance renews | `resets_at`, the refusal's reset time | A0.1: read `PeriodStart` and `PeriodEnd` of an entitlement created mid-month and of a subscription; compare with UTC month boundaries. `... -run UsagePeriod ...` |
| U5 | **VERIFIED in the documentation** (openmeter.io/docs/billing/entitlements/grant, read 2026-12-07): lower priority number first, then the grant nearest its expiry, then the oldest. **UNVERIFIED** on the pinned version: the same order, and that a top-up on a plan-managed entitlement is refused (S3 finding) | ADR 0042 point 2 and O6 | A0.1: two grants with priorities 1 and 5 on a standalone entitlement; ingest; read which burned. `... -run GrantPriority ...` |
| U6 | **VERIFIED in the source** (review 2026-12-07): the rate card type has `Metadata` (`openmeter/productcatalog/ratecard.go:81-82`). **UNVERIFIED**: the plan API accepts and returns it on the pinned version | Where the buffer lives (section 2.14) | A0.1: create a plan whose rate card has metadata; read it back. `... -run RateCard ...` |
| U11 *(review)* | **UNVERIFIED**: the entitlement grant of a rate card (`issueAfterReset`) reduces the quantity that the invoice charges at the rate card's unit price. The meter documents included usage on an invoice only as a usage discount or a free tier (openmeter.io/docs/product-catalog/pricing-models) | `bill_overage` means "the usage beyond the grant is invoiced"; if all usage is invoiced, every priced plan overcharges (usage plan C21, Q18) | A0.1: a plan with 1,000 included credits and a unit price, a subscribed customer, 1,200 credits of events, read the gathering invoice's line quantity. `... -run IncludedCredits ...` |
| U12 *(review)* | **UNVERIFIED**: an entitlement that a plan manages refuses a change of `isSoftLimit` (as it refuses manual grants) | Whether an account override could be mirrored to the meter; section 2.1 says it is not | A0.1: try to change `isSoftLimit` of a subscription's entitlement; record the answer. `... -run RateCard ...` |
| U7 | **UNVERIFIED**: how each provider counts reasoning tokens against an output cap (Ollama, Azure) | The `R` term of the bound | A4.2 records it per provider from a live call or the provider's documentation |
| U8 | **UNVERIFIED**: three bytes per token is an upper estimate of the input for the platform's models and languages | The `I0` term | A4.3 compares with stated input tokens of recorded usage rows |
| U9 | **UNVERIFIED**: the number of model calls in one `goal_task` turn | `S` for that strategy | A4.4 |
| U10 | **UNVERIFIED**: which engine claims follow a person's input, as opposed to a takeover or a resumed pass | Where an engine run is admitted | A7.1 reads the engine first and states it in the test |

### 6.3 Rollout and mixed-version order

1. **Control plane and its migrations** (A2, A3.1 to A3.4): it computes and publishes the allowance state; an older fleet agent ignores the new fields.
2. **Fleet agents and the engine migration** (A3.5): they copy the state; an older data plane ignores the new tables.
3. **Data plane with `admission=off`, then `shadow`** (A5, A6): it counts what it would refuse; the owner compares `spent_ratio` and the would-be refusals for at least one billing period of a test plan.
4. **A plan set to `block`** by an administrator (A2.1), first on a test account, then on the free plan.
5. **`admission=enforce`**. *(review)* Recommended exit criterion of `shadow`, for the owner to confirm in A0.2: over at least one billing period of the test plan, the p95 of `spent_ratio` and the share of turns that would have been refused although their real spend fitted (would-be refusals with `spent_ratio` below one) are reported, and the owner accepts that share for the free plan; the notice of usage plan Q23 is live before any account is refused.
6. **Voice gateway** (A8) last, after `VOICE_USAGE_DATABASE_URL` and the voice grants of the engine migration are applied; an older voice gateway never takes a lease, so its calls are not admitted but are recorded.

Rollback: set `admission=off`; nothing else needs to change. The new tables stay (forward-only).

### 6.4 Observability

| Name | Kind | Labels | Alert |
|---|---|---|---|
| `robotelos.usage.admission` | counter | feature, decision (`admitted`, `refused`, `unchecked`), reason | `robotelos-usage-admission-unchecked`: unchecked above 5 % of admissions for 10 min |
| `robotelos.usage.admission_failed` | counter | feature | `robotelos-usage-admission-failing`: any for 5 min |
| `robotelos.usage.lease.held` | gauge | feature | none |
| `robotelos.usage.lease.expired` | counter | feature | `robotelos-usage-lease-expired`: above 1 % of closed leases for 30 min |
| `robotelos.usage.lease.spent_ratio` | histogram | feature, strategy | `robotelos-usage-overshoot`: p99 above `1 + buffer/bound` for 1 h |
| `robotelos.usage.allowance.accounts_multi_fleet` | gauge (control plane) | none | none |
| `robotelos.usage.allowance.read_failures` | counter (control plane) | none | with the existing meter alarms |
| `robotelos.voice.call.ended_for_allowance` | counter | feature | none |
| `robotelos.usage.gate.state_age` | existing | none | existing `robotelos-usage-gate-stale` |

No metric carries an account or member label: cardinality and the rule that telemetry holds no customer identity beyond what is needed (`docs/architecture/observability.md`). An account's refusals are on its turn's span.

### 6.5 Open points with a recommended answer

Points 1 to 5 are ADR 0042's; O6 to O9 come from this plan, O10 to O13 from the [product review](usage-and-billing-product-review.md) of 2026-12-07. Each needs the owner's answer in A0.2.

| # | Question | Recommended answer | Needed from the owner |
|---|---|---|---|
| 1 | The form of the buffer | A number in the feature's unit per plan, with the floor of one bound at admission (section 2.14). A share is zero on a zero allowance; "one more turn" is already the floor. | The default buffer of the free plan per feature |
| 2 | A lease across fleets | Local leases, and the control plane splits the balance in equal shares between the fleets that serve an account, floor one bound per fleet; usage-weighted shares later. Amend ADR 0042's consequence: without a split the overshoot is one balance per extra fleet (section 2.11). | Accept the split and the corrected consequence |
| 3 | OpenMeter's hard limit on the pinned version | Run A0.1 before any code of M2. Robotelos does not rely on the meter to refuse: it reads the balance and the behaviour; the meter's flag matters for the invoice and the page only. | Nothing, once A0.1 has run |
| 4 | The source of the bound | The profile's maxima now (correct by construction), with `spent_ratio` recorded from day one; the agent's observed p95 as a later slice once enough turns exist, never above the maxima. | Whether refusing early on wide bounds is acceptable for the free plan during `shadow`, or whether p95 must come first |
| 5 | What a customer is told, in which language | The channel renders the code: the web and CLI from their locale files, the voice gateway from a small table in the call's language (en, de; English otherwise). | The wording in en and de, for text and voice |
| O6 | How an allowance recovers on a plan, since a plan-managed entitlement refuses manual grants | A top-up as a plan add-on or a custom plan per account (S3 open item), not a grant; until then `block` recovers only at the reset. | The top-up path, before a `block` plan is sold |
| O7 | A cancelled account on a `block` plan has no entitlement and reads as unlimited | Publish such an account as `block` with balance zero until it subscribes again. | Confirm, or say that a cancelled account may spend |
| O8 | Closed lease rows: delete after a period, or keep | Keep them for the usage retention (13 months) as the record of spend against bound, and delete them with the usage rows; record the exception in `db/AGENTS.md`. | Approve the deletion exception, or keep them for ever |
| O9 | The allowance bound on the state's age | Two minutes (ten times the normal path of pass, copy and poll), separate from the ten minutes of the S6 gate. | Confirm the figure |
| O10 *(review)* | What a member or an end customer is shown when the **account's** allowance or suspension stops them | The split of section 2.19: the caller's own limit with its reset, the account's without reset or plan; a `scope` field in the refusal's data part | Accept the split and the end-customer default (the tenant's wording) |
| O11 *(review)* | `bill_overage` on a plan without a price, and the overshoot of a `block` plan at the reset | Usage plan Q19: `bill_overage` needs a price; overage is not carried | Confirm, or name "free unlimited overage" as a behaviour of its own |
| O12 *(review)* | Who is warned before `block` refuses, and when | Usage plan Q23: owners at 80 % and 100 %, from the published state; live before `enforce` | Thresholds and channel |
| O13 *(review)* | The `shadow` exit criterion (section 6.3) | One billing period of the test plan with `spent_ratio` p95 and the share of early refusals reported | The share of early refusals acceptable on the free plan |
