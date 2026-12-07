# Allowance admission: issue drafts (slice S9)

> Status: PLAN | 2026-12-07 | Twenty issue drafts (16 to build S9, 17 to 20 added by the product review and gated by decisions) for slice S9, derived from [allowance-admission-plan.md](allowance-admission-plan.md) and the Proposed [ADR 0042](../adr/0042-allowance-exhaustion-and-turn-admission-against-a-lease.md). None is filed. Code facts were read in this worktree on 2026-12-07; nothing was run. Labels are taken from the repository's label list (`gh label list`, read 2026-12-07); no issue about allowances or usage limits was open or closed then (`gh issue list --state all --search usage`).

Each draft follows the repository's issue shape (`.claude/skills/issue-writing`): the value first, one outcome, acceptance someone else can run, at least one negative case, dependencies and size stated. A draft names a mechanism only where ADR 0042 decides it; the plan's design is a suggestion the builder may change with a reason. The "Plan tasks" line points at the task table of the plan, section 4.

## Product notes (review of 2026-12-07)

The [product review](usage-and-billing-product-review.md) added these rules for every draft. They change no scope; where a decision is needed it is an open point (O10 to O13 of the plan, Q18 to Q27 of the usage plan).

- **Actors.** A draft that changes what a person sees names which of these it serves: the platform operator, the owner or maintainer of a `members` workspace (B2B), a member, the owner of a `customers` workspace (B2B2C), and the tenant's end customer. The table of what each sees is section 2.19 of the plan and section 9.3 of the usage plan.
- **A positive case.** Every draft that can refuse also has an acceptance in which the same setup with enough allowance is admitted, so a gate that refuses everything cannot pass.
- **Authority.** Robotelos decides `block` or `bill_overage`; OpenMeter's `hasAccess` is never read for admission (plan section 2.1).
- **Money.** No draft sells a `block` or priced plan before U11 (included credits invoiced or not) is measured in issue 1 and Q18 and Q19 of the usage plan are answered.

## Recommended order

Implement in the order of the numbers. Each issue ships on its own; nothing refuses a customer before issue 10, and issue 10 refuses only accounts whose plan says `block`, which no plan says until an administrator sets it.

| # | Title | Size | Depends on |
|---|---|---|---|
| 1 | metering: the pinned OpenMeter's hard limit, balance lag and reset are measured | M | none |
| 2 | docs: ADR 0042 is accepted with the buffer, bound, fleet split and wording decided | S | 1 |
| 3 | voice: a voice call records its minutes per segment, so a crash loses at most one segment **[gateway built; pgTAP and integration checks not run]** | M | none |
| 4 | billing: a plan says per feature whether it blocks or bills overage at zero, and how large its buffer is | M | 2 |
| 5 | billing: a plan grants voice minutes | M | 4 |
| 6 | usage: a platform administrator can override an account's exhaustion behaviour and buffer | M | 4 |
| 7 | usage: the control plane publishes the balance, buffer and reset of every blocking account | M | 4, 6 (5 for voice) |
| 8 | fleet: the allowance state reaches the data database of every fleet that serves the account | M | 7 |
| 9 | runtime: a turn's bound is computed from the agent's profile and the output cap reaches the provider | M | 2 |
| 10 | runtime: a turn that the allowance cannot cover is refused before it starts | M | 8, 9 |
| 11 | runtime: concurrent turns of one account cannot all pass on one balance | M | 10 |
| 12 | runtime: a finished turn counts what it spent until the published balance has it | M | 11 |
| 13 | engine: an engine run is admitted against the allowance at the claim that starts its work | M | 9, 11 |
| 14 | voice: a voice call that the allowance cannot cover does not start | M | 3, 5, 8, 11 |
| 15 | voice: a call whose next lease cannot be taken ends after a spoken notice | M | 14, 2 |
| 16 | ui: the Usage page, the CLI and the chat say what a blocking allowance promises and why a turn was refused | S | 4, 10 |
| 17 | usage: owners are warned at 80 % and 100 % of an allowance or a member budget *(decision-gated: Q23)* | M | 7 |
| 18 | usage: the person refused by a suspension or a member budget is told why *(S6 gap)* | S | 16 |
| 19 | usage: a member budget blocks on an account that has no entitlement *(review gap 8)* **[built]** | S | none |
| 20 | billing: the account lifecycle decisions are taken: trial, unpaid invoice, closure *(decision only, Q24 to Q26)* | S | 1 |

## Dependency graph

An arrow reads "is needed by".

```
 1 ──> 2
 2 ──> 4, 9, 15
 3 ──> 14
 4 ──> 5, 6, 7, 16
 5 ──> 7 (voice row), 14
 6 ──> 7
 7 ──> 8
 8 ──> 10, 14
 9 ──> 10, 13
10 ──> 11, 16
11 ──> 12, 13, 14
14 ──> 15
```

Issues 17 to 20 come from the product review: 17 needs Q23 answered, 18 follows 16, 19 is independent, 20 produces decisions and an ADR note, no code. Issues 1 and 3 can start at once; issue 9 can start once 2 is closed and run beside 4 to 8. Issue 3 depends only on slice S8 and is worth shipping even if S9 stops: it fixes the S8 gap "a crashed gateway loses its running calls".

---

## 1. metering: the pinned OpenMeter's hard limit, balance lag and reset are measured

**Labels:** enhancement, control-plane, go · **Size:** M · **Depends on:** none · **Plan tasks:** A0.1

### In plain words

Before Robotelos stops a customer at the end of an allowance, we need to know what the metering service itself does at that point, and how late it tells us. Today nobody has tried: the spike read the numbers of an exhausted soft limit and never tested a hard one, and the delay between an event and a moved balance was measured on an unpinned image. This issue measures, on the version we pin, the few behaviours slice S9 relies on, and writes the answers down. Its value is that every later issue builds on measured facts, not on guesses about the meter.

### Detail

- Questions (plan section 6.2, U1 to U6): a hard entitlement (`isSoftLimit: false`) at zero: `balance`, `overage`, `hasAccess`, and whether ingest is refused; the delay from an accepted event to a moved balance (p50, p95, max) with `deploy/dev/openmeter/config.yaml`; the anchor and time zone of the monthly usage period and what `PeriodEnd` means; whether a subscription's entitlement carries the rate card's `isSoftLimit`, and what a new plan version does to a running subscription; whether a rate card keeps metadata; the burn order of two grants by priority. *(review)* Also U11 (does a rate card's grant reduce the invoiced quantity, or is every credit invoiced at the unit price) and U12 (does a plan-managed entitlement refuse a change of `isSoftLimit`). The source at the pinned revision already shows that `hasAccess` is `balance > 0` unless the limit is soft and that a rate card has `metadata` (plan section 6.2); the tests confirm both on the wire.
- The tests live beside the existing contract tests (`metering/openmeter/contract_openmeter_test.go`, build tag `openmeter`). The answers go into `docs/architecture/tenant-usage-spike-openmeter.md`.
- Out of scope: any change to the adapter or the services. If a measured answer contradicts the plan, the plan is changed in issue 2.

### Tests to write first

One `openmeter` test per question, each asserting the behaviour the plan expects, so a different behaviour fails loudly and is recorded.

### Files and packages likely touched

`metering/openmeter/contract_openmeter_test.go`, `docs/architecture/tenant-usage-spike-openmeter.md`.

### Acceptance

- [ ] Given the pinned stack (`docker compose -f deploy/dev/openmeter/docker-compose.yaml up -d --wait`), when `ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags=openmeter -count=1 -run 'HardLimit|BalanceLag|UsagePeriod|RateCard|GrantPriority|IncludedCredits' ./metering/openmeter/...` runs, then every test passes or its failure is the recorded answer.
- [ ] Given a hard entitlement with a grant of 10, when events worth 12 are sent and one more after that, then the spike document records the value read and whether the last event was accepted (HTTP status).
- [ ] The spike document records p50, p95 and max of the balance delay over at least 200 events, with the sink settings used.
- [ ] *(negative)* Given an event sent to a hard entitlement that is already at zero, the test asserts that the event is still counted (usage grows); if the meter refuses it, the test fails and the document says so.
- [ ] *(review)* Given a plan with 1,000 included credits and a unit price, a subscribed customer and 1,200 credits of events, the spike document records the quantity of the credits line on the gathering invoice (200 or 1,200).

Related: slice S9 row of `tenant-usage-and-billing-plan.md`; ADR 0042 open point 3.

---

## 2. docs: ADR 0042 is accepted with the buffer, bound, fleet split and wording decided

**Labels:** documentation · **Size:** S · **Depends on:** 1 · **Plan tasks:** A0.2, A0.3

### In plain words

ADR 0042 is Proposed: five questions decide how strict a blocking allowance is and what a customer hears when it runs out. Building before they are answered would build the wrong strictness. This issue gets the owner's answers, records them in the ADR and the plan, and marks the ADR Accepted. It also corrects one statement: with several fleets serving one account, the overshoot can grow by a whole balance per fleet, not by one turn, unless the balance is split.

### Detail

- The questions and the recommended answers are in the plan, section 6.5: the buffer's form (1), the lease across fleets (2), OpenMeter's hard limit (3, answered by issue 1), the bound's source (4), the customer's notice and its language (5), and O6 to O9 (top-up on a plan, a cancelled blocking account, keeping or deleting lease rows, the allowed age of the state). *(review)* O10 to O13: what a member or an end customer is shown when the account is stopped, `bill_overage` without a price and the overshoot at the reset, the warning before a stop, and the exit criterion of `shadow`; and, from the usage plan, Q18 and Q19 if issue 1 shows that included credits are invoiced.
- If O8 is "delete", the exception for closed lease rows is recorded in `db/AGENTS.md`, as the usage retention exception was.
- Out of scope: any code.

### Tests to write first

None (decision). The repository's document checks must stay green.

### Files and packages likely touched

`docs/adr/0042-allowance-exhaustion-and-turn-admission-against-a-lease.md`, `docs/architecture/tenant-usage-and-billing-plan.md`, `docs/architecture/allowance-admission-plan.md`, `docs/README.md`, `db/AGENTS.md` (only if O8 says delete).

### Acceptance

- [ ] Every open point of the ADR and O6 to O13 of the plan has an answer with a date.
- [ ] The ADR's status line says Accepted; its consequence on several fleets is corrected; the index row in `docs/README.md` matches.
- [ ] `GOWORK=off go test -count=1 ./internal/architecture` passes.
- [ ] *(negative)* If any point is still open, the ADR stays Proposed and the issues that depend on it (4, 9, 15) say which point blocks them.

Related: issue 1 (must be closed first).

---

## 3. voice: a voice call records its minutes per segment, so a crash loses at most one segment

> **Status:** the gateway part is built (commit 66a3110b: `SegmentEvery`, keys `voice/<call key>/<n>`, a pending segment is retried unchanged). Open: the pgTAP and integration acceptance criteria below, which have not run.

**Labels:** enhancement, voice, data-plane · **Size:** M · **Depends on:** none (slice S8) · **Plan tasks:** A1.1 to A1.3

### In plain words

Before commit 66a3110b a voice call's minutes were written once, when the last person left. If the voice gateway crashed during a long call, the whole call was lost from the usage and from the bill. After this issue, a running call writes its minutes in segments (one row per minute by default), so a crash loses at most the last segment. The rows of one call still add up to its length. It is also the rhythm at which a later issue renews a call's allowance.

### Detail

- Before 66a3110b: `Gateway.Start` minted the call's key and `recordCall` wrote one row after `sess.Run` returned (`voice/gateway/gateway.go:208-268`, `:449-464`); `Session.Length` is read once (`voice/session.go:323`).
- Each segment row keeps the existing rules: seconds rounded up, idempotent by key, written as `robotelos_voice`, the account named by the start request. A segment's key is derived from the call's key, so a retry stores it once.
- The Usage report still shows a call's minutes; a call that crosses the end of a period counts each segment in its own period.
- Out of scope: any allowance check (issues 14 and 15).

### Tests to write first

A gateway test with a fake clock and a fake recorder: a 150 s call writes 60, 60 and 30 seconds; a call stopped after 70 s has its 60 s row written; a call nobody joined writes nothing.

### Files and packages likely touched

`voice/gateway/gateway.go`, `voice/session.go`, `voice/callusage/`, `runtime/internal/controlplane/usage/` (report), `db/tests/usage-events.test.sql`.

### Acceptance

- [ ] `go test -count=1 ./voice/...` passes with the tests above.
- [ ] Given three segment rows of one call in the inbox, when the usage worker forwards them, then the Usage report shows the call's total minutes (`go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...`).
- [ ] The pgTAP suite accepts a segment row from `robotelos_voice` (`go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap`).
- [ ] *(negative)* A segment row written twice with the same key is stored once; a voice row with tokens is still refused by the policy.

Related: slice S8 status row ("periodic segment rows are the fix").

---

## 4. billing: a plan says per feature whether it blocks or bills overage at zero, and how large its buffer is

**Labels:** enhancement, control-plane · **Size:** M · **Depends on:** 2 · **Plan tasks:** A2.1, A2.3

### In plain words

A free plan must be able to say "stop at the end of the allowance", and a paid plan "keep going and invoice the rest". Today every plan bills overage: the credits rate card is always written as a soft limit (`metering/openmeter/plans.go:82`), and a plan has nowhere to say anything else. After this issue a platform administrator can set, per plan and per feature, `block` or `bill_overage`, and the plan's buffer in the feature's unit. Nothing is enforced yet; the setting is stored, shown to administrators, and read back exactly.

### Detail

- ADR 0042 point 3: two values, default `bill_overage`, kept on the plan's rate card for the feature, which is where OpenMeter keeps it (`isSoftLimit`). Point 6: the buffer is a plan setting in the feature's unit.
- Where the buffer is stored depends on issue 1 (rate-card metadata) and is the builder's choice; the plan suggests a control table if the meter keeps no metadata.
- An existing plan reads as `bill_overage` with no buffer. A plan version that changes the behaviour is a new version, as every plan change is.
- *(review)* Actors: the platform operator sets it; an owner of either kind sees it on the plan page (read only). Robotelos is the authority for the behaviour; the rate card's `isSoftLimit` mirrors it so the meter's figures agree (plan section 2.1).
- Out of scope: voice minutes on a plan (issue 5); the account override (issue 6); enforcement.

### Tests to write first

`plans_test.go`: a `block` plan round-trips through the adapter; an old plan document reads as `bill_overage`; the fuzz target covers the new fields; a negative buffer is refused.

### Files and packages likely touched

`metering/billing.go`, `metering/openmeter/plans.go`, `metering/meteringtest/catalog.go`, `runtime/internal/controlplane/billing/`, the plan admin surfaces (`plans.proto`, CLI `robotelos plan ...`, MCP plan tools, `ui/app/admin/plans/`).

### Acceptance

- [ ] `go test ./metering/... ./runtime/internal/controlplane/billing/...` passes.
- [ ] Against the pinned meter, a `block` plan is read back as `block` (`ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags=openmeter -count=1 ./metering/openmeter/...`).
- [ ] `make generate && make generate-check && make openapi-check && make sdk-ts-check` is clean if the API changed.
- [ ] *(negative)* A plan with a buffer below zero, or a behaviour other than the two values, is refused with `InvalidArgument` and nothing is written to the meter.
- [ ] *(review, pending Q19 of the usage plan)* A plan with `bill_overage` and no credit price is refused with `InvalidArgument`, unless the owner names unbilled overage as a behaviour of its own; the test asserts whichever is decided.

Related: issue 2 (open point 1 decides the buffer's form).

---

## 5. billing: a plan grants voice minutes

**Labels:** enhancement, control-plane, voice · **Size:** M · **Depends on:** 4 · **Plan tasks:** A2.2

### In plain words

Voice minutes are counted and shown (slice S8), but no plan can include any and no account has a voice allowance: only the credits feature gets an entitlement (`runtime/internal/controlplane/usage/worker/worker.go:265`). ADR 0042 point 1 says voice and text have separate allowances ("Free gets 100 voice minutes"). After this issue a plan can include voice minutes per month, with a price beyond them and the behaviour of issue 4, and every account has a voice entitlement that the Usage page reads.

### Detail

- A `voice_minutes` rate card beside the credits one; an account without a plan gets a voice entitlement like the credits one.
- Seconds stay the physical unit of a voice row; minutes are the allowance's unit (ADR 0042 point 1).
- Out of scope: enforcement; an invoice line for voice beyond what the meter produces (S7 left its pricing unit open).

### Tests to write first

A worker test with the fake meter: an account gets both entitlements; a plan with 100 minutes shows "used of 100" in `GetUsage`.

### Files and packages likely touched

`metering/billing.go`, `metering/openmeter/plans.go`, `runtime/internal/controlplane/usage/worker/worker.go`, `runtime/internal/controlplane/usage/service.go`, the Usage page.

### Acceptance

- [ ] `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...` passes with the new test.
- [ ] The `openmeter` contract test creates a plan with voice minutes and reads it back.
- [ ] `robotelos get usage` shows voice minutes used of granted for an account on such a plan.
- [ ] *(negative)* An account on a plan without voice minutes shows voice minutes as unlimited, not as zero granted.

Related: issue 4; slice S8 status row ("a plan price for voice minutes ... not built").

---

## 6. usage: a platform administrator can override an account's exhaustion behaviour and buffer

**Labels:** enhancement, control-plane, cli, mcp, ui · **Size:** M · **Depends on:** 4 · **Plan tasks:** A2.4

### In plain words

Sometimes one account must behave differently from its plan: a trial that must stop at zero, or a key customer who must never be stopped. ADR 0042 point 3 says the behaviour resolves as account override, then plan, then default. After this issue a platform administrator can set and clear that override, per feature, through the API, the CLI, MCP and the admin account page, and every change says who made it and when.

### Detail

- Only platform administrators (the check of `usage.Service`, `runtime/internal/controlplane/usage/service.go:165`). Tenants cannot change their own behaviour.
- The override can set the behaviour, the buffer, or both; clearing it returns to the plan's.
- Out of scope: enforcement; tenant-facing display (issue 16).

### Tests to write first

Service tests: a non-administrator is refused before any write; the override wins over the plan; clearing restores the plan's; the audit row names the administrator. Parity tests of CLI and MCP fail until both exist.

### Files and packages likely touched

`api/proto/robotelos/controlplane/v1/usage.proto`, `runtime/internal/controlplane/usage/`, a control migration with pgTAP, `runtime/app/cli/usagecmds.go`, `runtime/internal/mcpapi/usage.go`, `ui/app/admin/accounts/`.

### Acceptance

- [ ] `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...` and `go test ./runtime/internal/mcpapi/... ./runtime/app/cli/...` pass.
- [ ] `go test -tags=integration -count=1 -run TestPgTAPControlDatabase ./runtime/internal/pgtap` passes with the new table's policies.
- [ ] `make generate && make generate-check && make openapi-check && make sdk-ts-check` is clean.
- [ ] *(negative)* A workspace owner calling the override gets `PermissionDenied` and the stored override is unchanged.

Related: issue 4.

---

## 7. usage: the control plane publishes the balance, buffer and reset of every blocking account

**Labels:** enhancement, control-plane · **Size:** M · **Depends on:** 4, 6 (5 for the voice row) · **Plan tasks:** A3.1 to A3.3

### In plain words

The data plane decides fast and never asks the meter (ADR 0041 point 2), so the control plane must tell it what is left. Today it publishes only who is suspended and which members are over budget (`Service.Limits`, `runtime/internal/controlplane/usage/limits.go:44`). After this issue it also publishes, for every account whose behaviour is `block`, per feature: the balance, the buffer and the time the allowance resets, beside the existing state. A balance already accounts for usage the control plane holds but the meter does not show yet, so a burst is not invisible for a few seconds.

### Detail

- ADR 0042 point 4, first bullet. An account on `bill_overage` publishes nothing new.
- A meter that fails for one account keeps that account's last published allowance and does not stop the others, as blocked members work today (`worker.go:150-185`).
- When an account is served by several fleets, each fleet gets its share, as decided in issue 2 (open point 2).
- The plan's section 2.3 suggests a refresh rule so that many free accounts do not cost a meter read each per pass; the builder states the rule chosen and its cost.
- Out of scope: the copy to the data plane (issue 8).

### Tests to write first

Integration tests with the fake meter: `bill_overage` publishes nothing; `block` with balance 100 and 30 credits pending publishes 70; balance never below zero; a failing meter for account A leaves B computed and A's last allowance in place; an account on two fleets gets two shares.

### Files and packages likely touched

`runtime/internal/controlplane/usage/limits.go`, `runtime/internal/controlplane/usage/worker/worker.go`, a control migration and `db/control/tests/usage-limit-state.test.sql`, `runtime/internal/controlplane/fleetsync/usage.go`.

### Acceptance

- [ ] `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...` passes with the tests above.
- [ ] `go test -tags=integration -count=1 -run TestPgTAPControlDatabase ./runtime/internal/pgtap` passes: a fleet reads allowances of its granted accounts only.
- [ ] *(negative)* A state computed before the published one never replaces it, allowances included (worker test).
- [ ] *(review)* A cancelled account whose plan said `block` (no entitlement, S3 finding) is published as the owner decided in O7 (recommended: `block` with balance zero), and its member budgets still block; the test asserts the decision.

Related: issues 4, 5, 6.

---

## 8. fleet: the allowance state reaches the data database of every fleet that serves the account

**Labels:** enhancement, data-plane, control-plane · **Size:** M · **Depends on:** 7 · **Plan tasks:** A3.4 to A3.7

### In plain words

What the control plane publishes is useless until each fleet holds it next to its turns. Today the fleet agent copies only suspensions and blocked members, and its writer refuses any other reason (`usagestore/limits.go:41`). After this issue the allowances and the credit multiplier catalog travel the same way: the fleet reads them, the agent writes them into the data database in the same transaction, and the gateway, the engine and the voice gateway can read their own account's figures. An older agent or an older control plane changes nothing: the data plane then sees no allowance and runs as today.

### Detail

- The fleet proto gains additive fields; the HTTP transport carries them.
- The data database gains the tables and a read function; `robotelos_voice` may read only its own account's allowance.
- The multiplier catalog travels with the state so the data plane can price a bound.
- Out of scope: any decision on a turn.

### Tests to write first

pgTAP: platform roles cannot read the new tables directly; voice reads only its account. Integration test: an older state does not replace a newer one. A whole-path test from `Service.Limits` on the fake meter to the data database.

### Files and packages likely touched

`api/proto/robotelos/fleet/v1/fleet.proto` and generated code, `runtime/internal/controlplane/fleetsync/`, `fleetlink/`, `fleet/limits.go`, `operator/app/fleetagent/main.go`, `usagestore/limits.go`, `db/migrations/<ts>_usage_allowances.sql`, `db/tests/usage-limits.test.sql`, `runtime/dataplane/usagegate/`.

### Acceptance

- [ ] `make generate && make generate-check` is clean.
- [ ] `go test ./fleet/... ./fleetlink/... ./operator/... ./runtime/dataplane/usagegate/...` passes.
- [ ] `go test -tags=integration -count=1 ./usagestore/... ./runtime/internal/controlplane/fleetsync` and `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap` pass.
- [ ] Given a blocking account on the fake meter, when one pass and one copy run, then its balance, buffer and reset are in the data database (whole-path test).
- [ ] *(negative)* A fleet not granted the account receives none of its allowance.

Related: issue 7.

---

## 9. runtime: a turn's bound is computed from the agent's profile and the output cap reaches the provider

**Labels:** enhancement, data-plane, go · **Size:** M · **Depends on:** 2 · **Plan tasks:** A4.1 to A4.4

### In plain words

To admit a turn before it starts, the platform must know the most it can cost (ADR 0042 point 4: "the most steps the agent's profile allows, each with its largest output and the context budget, priced by the credit multiplier catalog"). Two pieces are missing. The data plane reads only the step limit of a release: the output cap and the context window are compiled into it but not read (`runtime/dataplane/internal/configprovider/config.go:144`). And no model call sends an output cap to the provider, so "largest output" is not a limit today. After this issue a turn has a bound in credits, and the provider is held to the cap the bound assumes.

### Detail

- The bound's source follows issue 2 (open point 4). The plan's section 2.13 gives a formula and a worked example (341 credits for a ten-step react agent with a 32k window); it rounds up.
- The number of model calls of one `goal_task` turn and of one engine claim must be counted, not assumed (plan U9).
- A model with no multiplier has no bound; the caller decides what that means (issue 10).
- Out of scope: using the bound to decide anything.

### Tests to write first

Table tests of the bound: the worked example, zero steps, no context window, a missing multiplier, values near the integer limit. A fake provider records the output cap it received. A counting fake model asserts the calls of one turn stay at or below the step count.

### Files and packages likely touched

`runtime/dataplane/internal/configprovider/config.go`, `runtime/dataplane/models/` (`react.go`, `models.go`, `azure.go`), `protocol/usage/` (the bound), `runtime/dataplane/engine/`, `runtime/dataplane/goalagent/`.

### Acceptance

- [ ] `go test ./protocol/usage/... ./runtime/dataplane/internal/configprovider/... ./runtime/dataplane/models/...` passes.
- [ ] `go test ./runtime/dataplane/engine/... ./runtime/dataplane/goalagent/...` passes with the call-count test.
- [ ] A release with `maxOutputTokens` 512 sends 512 to both providers in tests.
- [ ] *(negative)* A release with a negative or non-integer `maxOutputTokens` lists it in `Unreadable`, and the bound uses the next source, not the bad value.

Related: issue 2 (open point 4).

---

## 10. runtime: a turn that the allowance cannot cover is refused before it starts

**Labels:** enhancement, data-plane · **Size:** M · **Depends on:** 8, 9 · **Plan tasks:** A5.1 to A5.4

### In plain words

This is the first issue a customer can notice. An account whose plan says `block` and whose allowance cannot cover a turn's bound plus the buffer gets an answer at once, before any model is called: a refusal with a code (`allowance_exhausted`), the feature, and the time the allowance resets, and no wording of the server's own; the channel decides the sentence. An account on `bill_overage` is never refused. A state that is missing or too old lets the turn run and is counted, as the S6 stop does. An operator can run it in a mode that only counts what it would refuse.

### Detail

- ADR 0042 points 3, 4 and 7: admit when the balance can cover `bound + buffer`, with the buffer's floor of one bound; a stale state is not trusted either way.
- This issue checks one turn at a time and holds nothing; concurrent turns are issue 11. The refusal is exact against the published balance; with concurrency it can overshoot, which this issue states.
- The refusal must reach clients without breaking one that validates the current protocol schema (`OutcomeContent` forbids extra fields); the plan's section 2.18 suggests a data part. The choice is recorded in the protocol document.
- The model-call gate of S6 stays as it is.
- Metrics: admissions by feature, decision and reason; failures to decide; the dashboard catalog lists them; one alert on the rate of unchecked admissions.
- *(review)* Actors: in a `members` workspace the person refused is a member; in a `customers` workspace, the tenant's end customer. Both meet the **account's** allowance; what each is shown is issue 16 and O10.
- Out of scope: engine runs (13), voice (14), how a channel words the refusal (16).

### Tests to write first

A server test with a fake admission: zero agent calls, one outcome carrying the code, the feature and the reset; the counting mode runs the turn. A table test of every row of the plan's section 2.12 (no allowance, stale, reset passed, store error, short).

### Files and packages likely touched

`protocol/usage/` (the port), `protocol/server/server.go` (`runTurn`, `:576`), `runtime/dataplane/usagegate/`, `usagestore/`, `runtime/dataplane/gateway/gateway.go`, `runtime/internal/dashboards/dashboards.go`, both alert-rule files, `docs/architecture/protocol-v1-proposal.md` (if the wire changes).

### Acceptance

- [ ] `go test ./protocol/... ./runtime/dataplane/usagegate/... ./runtime/internal/dashboards/...` passes.
- [ ] `go test -tags=integration -count=1 ./runtime/dataplane/gateway/... ./usagestore/...` passes.
- [ ] Given a blocking account with 100 credits and a turn whose bound is 341, when the turn is claimed, then the conversation shows the refusal with feature `ai_credits` and the reset time, and no usage row exists for the turn.
- [ ] `make helm-check` passes with the new alert rule in both files.
- [ ] *(negative)* Given the same account on `bill_overage`, the turn runs. Given a state older than the allowed age, the turn runs and `decision=unchecked` is counted.
- [ ] *(review, positive)* Given a blocking account with 1,000 credits and a turn whose bound is 341 (buffer 0, so 682 are needed), the turn runs and `decision=admitted` is counted; with exactly 682 it runs, with 681 it is refused.
- [ ] *(review)* The refusal's data part says whether the stop is the caller's own or the account's (`scope`, plan section 2.19); for an allowance refusal it is `account`.

Related: issues 8 and 9; S6 status row.

---

## 11. runtime: concurrent turns of one account cannot all pass on one balance

**Labels:** enhancement, data-plane · **Size:** M · **Depends on:** 10 · **Plan tasks:** A6.1 to A6.3

### In plain words

Ten turns that start together all read the same balance, so issue 10 alone lets all ten pass when the allowance covers three. After this issue each admitted turn holds a lease of its bound, and every replica of the fleet sees the leases of the others before it admits the next turn: on a balance that covers three turns, three pass. A crashed worker's hold goes away by itself shortly after its last heartbeat, and a retried take never holds twice. A turn that was admitted and is taken over after a crash finishes without being checked again.

### Detail

- ADR 0042 point 4: hold a lease of `bound` for the turn; concurrent turns see each other's leases; an admitted turn finishes.
- Identity and fencing: the lease is keyed by the turn and fenced by the attempt; the later attempt takes over without a new check. A take whose answer was lost is retried by its key.
- The lease is held as long as the turn's claim, and closed when the turn commits, also on failure or on an approval wait.
- The plan's section 2.5 suggests one transaction under a lock per account and feature in the data database; the builder may choose another way that passes the same tests.
- Out of scope: release by usage rows (issue 12); engine runs (13).

### Tests to write first

pgTAP: a take repeated with the same key is one lease; attempt 2 supersedes attempt 1 without the check, and attempt 1 can no longer renew or close; an expired lease no longer holds; platform roles cannot read the table. A PostgreSQL test with 20 concurrent takes on a balance for 5 turns.

### Files and packages likely touched

`db/migrations/<ts>_allowance_leases.sql`, `db/tests/allowance-leases.test.sql`, `usagestore/leases.go`, `runtime/dataplane/usagegate/`, `protocol/server/server.go` (heartbeat, commit).

### Acceptance

- [ ] `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap` passes; applying the migration twice works (`go test ./runtime/internal/migrate/...`, `go test -tags=integration -count=1 ./runtime/internal/migraterace`).
- [ ] `go test -race -tags=integration -count=1 ./usagestore/...` passes: exactly 5 of 20 concurrent takes succeed.
- [ ] `go test ./protocol/...` passes: the lease is closed on success, failure and approval wait, renewed by the heartbeat, and not closed by a worker that lost its claim.
- [ ] *(negative)* A worker whose claim was taken over cannot close or extend the new attempt's lease.

Related: issue 10.

---

## 12. runtime: a finished turn counts what it spent until the published balance has it

**Labels:** enhancement, data-plane, control-plane · **Size:** M · **Depends on:** 11 · **Plan tasks:** A6.4, A6.5

### In plain words

When a turn ends its lease goes, but its usage reaches the meter and comes back as a smaller balance only seconds later. In that gap the account looks richer than it is. After this issue a turn's spend keeps counting against the account from the moment its usage rows are written until the published balance includes them, and a running turn counts the larger of its bound and what it has spent. ADR 0042 calls this "released when the turn's usage rows are written". Operators also see how far real spend is from the bound and get an alert when turns spend beyond the buffer.

### Detail

- Rows already carry the turn's identity (`robotelos_usage_events.turn_id`, `attempt`), so no new identity is needed.
- The two halves must not leave a gap: what the data plane stops counting, the published balance must already include; a short overlap that refuses early is acceptable. Clock skew between the data and control databases is covered by a margin.
- Metrics: units held, expired leases, the ratio of spend to bound per closed lease; alerts on expired leases and on spend beyond the buffer, in both alert-rule files.
- If issue 2 decided to delete old lease rows, the retention command does it under the recorded exception.
- Out of scope: narrowing the bound with history.

### Tests to write first

A PostgreSQL test: a turn that spent more than its bound counts its spend; spend stops counting once the rows were reported before the state was computed; a row reported 20 s "before" the state on a skewed clock still counts.

### Files and packages likely touched

The take function and its migration, `usagestore/`, `runtime/internal/controlplane/usage/limits.go`, `runtime/dataplane/usagegate/`, `runtime/internal/dashboards/dashboards.go`, both alert-rule files, `runtime/internal/retention/` (only if deletion was decided).

### Acceptance

- [ ] `go test -tags=integration -count=1 ./usagestore/... ./runtime/internal/controlplane/usage/...` passes.
- [ ] `go test ./runtime/internal/dashboards/...` passes with the new metric names; `make helm-check` passes.
- [ ] Given a closed turn that spent 300 credits on a balance of 1000, when another turn is admitted before the next publish, then it sees 700 available, and after the next publish it still sees 700.
- [ ] *(negative)* A held lease is never removed by retention.

Related: issue 11.

---

## 13. engine: an engine run is admitted against the allowance at the claim that starts its work

**Labels:** enhancement, data-plane, area:engine · **Size:** M · **Depends on:** 9, 11 · **Plan tasks:** A7.1, A7.2

### In plain words

Turns served by the gateway are admitted from issue 10 on; work that the engine runs is not. An engine run can wait hours for a person, so it should hold nothing while it waits and be checked when it starts work again after a person's input. After this issue a blocking account's engine run is refused at that claim with the same code, and a run that was admitted and is taken over after a crash finishes. A tool call inside an admitted run is never refused for the allowance: it may have an effect outside, and stopping between its intent and its send would leave an unknown outcome for no gain.

### Detail

- The origin is set per claim today (`runtime/dataplane/engine/usageorigin.go:16`), with the claim's epoch as the attempt.
- Which claims follow a person's input must be read in the engine first and stated in the test (plan U10).
- A refusal stops the run through the engine's stop path with the code, not as a failed model call.
- A suspension still stops the run at its next model call (S6), as today.
- Out of scope: a price per tool call.

### Tests to write first

Engine integration tests: a refused first claim calls no model; a takeover by the next epoch finishes the run without a check; a run waiting for input holds no lease; a tool call in an admitted run is sent although the balance reached zero meanwhile.

### Files and packages likely touched

`runtime/dataplane/engine/` (`usageorigin.go`, `engine.go`, `stop.go`, `stepper_invoke.go` tests), `runtime/dataplane/engine_role.go`.

### Acceptance

- [ ] `go test -tags=integration -count=1 ./runtime/dataplane/engine/...` passes with the tests above.
- [ ] The run's outcome carries the same code, feature and reset as a refused gateway turn.
- [ ] *(negative)* A suspended account's run is stopped at its next model call, and its tool call that was already sent is recorded with its real outcome, not refused.

Related: issues 9 and 11.

---

## 14. voice: a voice call that the allowance cannot cover does not start

**Labels:** enhancement, voice · **Size:** M · **Depends on:** 3, 5, 8, 11 · **Plan tasks:** A8.1

### In plain words

A customer on a plan that blocks at the end of its voice minutes should not be able to start a call that has nothing left. Today the voice gateway checks nothing before a call and records the minutes only afterwards. After this issue the gateway takes a lease of voice minutes for the first segment before it creates the room; when it cannot, the start answers with the code, the feature and the reset time, and no room is created. The gateway reads the same allowance state as the rest of the data plane and does not ask the meter (ADR 0042 point 5).

### Detail

- The voice module may import only `protocol` and `usagestore` (`internal/architecture/components.yaml:57-59`), so what it needs must be reachable there.
- The gateway connects as `robotelos_voice` and may act only for the account its start request names; isolation still rests on `GATEWAY_TOKEN` and the fleet's grants (S8 known gap).
- A store that cannot be reached lets the call start (fail open) and is counted.
- Out of scope: what happens later in the call (issue 15).

### Tests to write first

A gateway test with a fake lease store: a refused start creates no room and writes no row; a store error lets the call start and is counted; a gateway without a usage database behaves as today.

### Files and packages likely touched

`voice/gateway/gateway.go`, `voice/callusage/`, `usagestore/leases.go`, the engine migration grants for `robotelos_voice`.

### Acceptance

- [ ] `go test -count=1 ./voice/...` passes with the tests above.
- [ ] `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap` passes: `robotelos_voice` can take a lease for its own account only.
- [ ] *(negative)* A start request for another account than the one in the role's setting cannot take a lease.

Related: issues 3, 5, 8, 11.

---

## 15. voice: a call whose next lease cannot be taken ends after a spoken notice

**Labels:** enhancement, voice · **Size:** M · **Depends on:** 14, 2 · **Plan tasks:** A8.2 to A8.4

### In plain words

A call that started with minutes left can run out of them while people speak. ADR 0042 point 5: the call ends after a spoken notice, not in the middle of a sentence. After this issue the gateway renews its lease at every segment; when the next lease cannot be taken, or the account is suspended, it lets the current sentence finish, speaks a short notice in the call's language, and ends the call. The last minutes are still recorded. A model turn of the call that is refused for credits is spoken the same way.

### Detail

- The renewal follows the segment rows of issue 3; a row is written whether or not the renewal succeeds.
- The notice's wording and languages come from issue 2 (open point 5); the channel owns them, the server sends no text.
- A renewal whose answer is lost lets the call go on until the next segment and is counted.
- Out of scope: a degraded mode or a cheaper model.

### Tests to write first

A session test with a fake transport and clock: the notice is spoken once, after the current sentence; the call ends within the grace; the rows add up to the length; a suspension at a renewal ends the call the same way. A test with a fake conversation whose turn is refused for credits.

### Files and packages likely touched

`voice/gateway/gateway.go`, `voice/session.go`, `voice/agent/`, a small table of notices in `voice/`.

### Acceptance

- [ ] `go test -count=1 ./voice/...` passes with the tests above.
- [ ] A call in German hears the German notice; a call in another language hears the English one.
- [ ] *(negative)* A call whose renewal succeeds is never interrupted, and a lost renewal answer does not end the call.

Related: issues 2 and 14.

---

## 16. ui: the Usage page, the CLI and the chat say what a blocking allowance promises and why a turn was refused

**Labels:** enhancement, ui, cli, mcp · **Size:** S · **Depends on:** 4, 10 · **Plan tasks:** A2.5, A9.1, A9.2

### In plain words

A customer who is stopped needs to know why and until when, and an owner choosing a plan needs to know what "block" means. ADR 0042 point 7: `block` is the allowance plus the buffer plus the lag, and the Usage page and the docs say so. After this issue the Usage page, `robotelos get usage` and the MCP tool show, per feature, whether the plan blocks or bills overage, the buffer, and the reset time in the viewer's time zone; and the web chat and the CLI show a refused turn as a sentence of their own, built from the code, the feature and the reset.

### Detail

- The server sends a code, never wording; each channel has the sentence in its locale files (en, de).
- *(review)* What each actor sees follows plan section 2.19 (O10): owners and maintainers the feature and the reset; a member who meets the account's stop no reset and no plan; a tenant's end customer only the tenant's wording.
- *(review, scope flag)* The S6 gap "showing the blocked state to the member who is refused" (`suspended`, `member_budget`) has no issue. Recommended: render all three reasons here, since the channel code is the same; this widens the issue and needs the owner's yes in issue 2.
- Out of scope: the voice notice (issue 15); the admin override page (issue 6).

### Tests to write first

Vitest of the usage view model for `block` and `bill_overage`; a component test of the chat with a refusal outcome; golden CLI output.

### Files and packages likely touched

`runtime/internal/controlplane/usage/service.go`, `api/proto/robotelos/controlplane/v1/usage.proto`, `runtime/app/cli/usagecmds.go`, `runtime/internal/mcpapi/usage.go`, `ui/app/workspace/[account]/usage/`, `ui/app/workspace/[account]/chat/`, `ui/public/locales/{en,de}/common.json`.

### Acceptance

- [ ] `pnpm --dir ui test && pnpm --dir ui typecheck` passes.
- [ ] `go test ./runtime/app/cli/... ./runtime/internal/mcpapi/...` passes with golden output.
- [ ] Given an account on a blocking plan, the Usage page shows the promise sentence and the reset in local time.
- [ ] *(negative)* An account on `bill_overage` shows no "stops at zero" sentence, and a refusal of another account is never shown.
- [ ] *(review, negative)* A refusal with `scope=account` shown to a member or an end customer contains no reset time, no plan name and no feature name (component test).

Related: issues 4 and 10.

## 17. usage: owners are warned at 80 % and 100 % of an allowance or a member budget

**Labels:** enhancement, usage, notifications · **Size:** M · **Depends on:** 7 · **Decision first:** Q23 (thresholds, channel, who) · **Plan tasks:** to be added when Q23 is answered (plan O12)

### In plain words

An owner learns that the allowance is used up when the work stops. After this issue the owners and maintainers of an account, and the platform operator for a fleet-wide view, are warned once at 80 % and once at 100 % of a feature's allowance and of a member's budget, before enforcement of `block` is switched on.

### Detail

- Thresholds and the channel are Q23's answer; the recommended default is 80 % and 100 %, in the console and by e-mail to owners.
- OpenMeter has balance-threshold events in its source; their delivery needs a webhook service that the pinned stack does not run (UNVERIFIED for delivery). The alternative is that the usage worker compares the published balance with the thresholds, which needs no webhook and is the recommended first step.
- A warning is sent once per threshold and period (a reset re-arms it). It names the feature and the reset time; it is shown only to roles that may see the account's commercial state (plan section 2.19).
- Out of scope: warnings to the tenant's end customers (the tenant's own system, plan section 9).

### Tests to write first

Worker test with a fake meter: crossing 80 % sends one warning, crossing it again in the same period sends none, a reset re-arms it, 100 % sends the second.

### Acceptance

- [ ] Given a balance that crosses 80 %, when the worker runs twice, then exactly one warning exists.
- [ ] *(negative)* A member sees no warning of the account's allowance; a customers-workspace end customer sees none.
- [ ] *(negative)* An account on `bill_overage` without a block still gets the 100 % notice and nothing is refused.

## 18. usage: the person refused by a suspension or a member budget is told why

**Labels:** enhancement, usage, ui · **Size:** S · **Depends on:** 16

### In plain words

The hard stop of S6 refuses a model call when the account is suspended or a member used up the budget. The refused person sees a generic failure. After this issue they see a short reason by code (`suspended`, `member_budget`), in their language, with no commercial detail they may not see (plan section 2.19).

### Acceptance

- [ ] A refused call by a member whose budget is used up shows the member-budget sentence in en and de.
- [ ] *(negative)* A suspended account shows a member only "the account is paused", never the reason an administrator gave.

## 19. usage: a member budget blocks on an account that has no entitlement

> **Status: built** (test `TestAMemberBudgetBlocksOnAnAccountWithoutAnEntitlementOverTheCalendarMonth`, `usage/members.go` `breakdown`). Only the worker's path falls back to the calendar month; the page that lists budgets still reads a missing entitlement as no usage.

**Labels:** bug, usage · **Size:** S · **Depends on:** none

### In plain words

Member budgets run over the account entitlement's period. An account with no entitlement reads as "no usage", so a budget set on it can never block. After this issue the period of the budget falls back to the calendar month in UTC when the account has no entitlement, and a test says so.

### Acceptance

- [ ] Given an account without entitlement and a member with a budget of 100 credits who used 150 this month, the member is in the blocked set.
- [ ] *(negative)* A member under the budget is not blocked; a month boundary resets the count.

## 20. billing: the account lifecycle decisions are taken: trial, unpaid invoice, closure

**Labels:** documentation, billing · **Size:** S · **Depends on:** 1 · **Decisions:** Q24, Q25, Q26

### In plain words

Nothing says what happens at the end of a trial, when an invoice stays unpaid, or when an account is closed. After this issue the owner has decided each, and the usage plan section 9 holds the result. No code.

### Acceptance

- [ ] Q24 to Q26 each have an answer with a date and an owner in the usage plan; ADR 0042 names the resulting behaviour of a cancelled account (O7).
- [ ] *(negative)* No suspension for an unpaid invoice happens without an administrator's confirmation, as the recommendation of Q25 says.
