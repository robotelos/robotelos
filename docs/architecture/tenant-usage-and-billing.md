<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Tenant usage and billing on the OpenMeter data model (design)

> Status: PLAN | 2026-12-04 | Design and task list for owner review; no code. Decided by the owner: sections 1 and 6. Proposed, not decided: [ADR 0041](../adr/0041-metering-and-billing-on-the-openmeter-data-model.md). Everything about the prototype was read in its tree on 2026-12-03 and 2026-12-04; everything about OpenMeter comes from its documentation (read 2026-12-04) and a laptop spike ([tenant-usage-spike-openmeter.md](tenant-usage-spike-openmeter.md)). Claims about this repository that were not run are marked **[unverified]**. This version replaces the one of 2026-12-03, which built the ledger, rollups and allowances inside Robotelos.

The tenant pages of the prototype that show what a workspace has used and what it will be billed are the next feature to migrate. They sit on a large metering and billing system that this repository does not have, and the owner does not want to build it. This document says which data model Robotelos adopts, where the data lives and how it reaches the tenant, what the first slice builds, and the later slices up to plans, subscriptions and invoices.

## 1. Decisions of the owner

| Date | Question | Decision |
|---|---|---|
| 2026-12-03 | First slice | The tenant **Usage page**: credits used against the allowance, per meter and traffic class. Read only. MCP and CLI parity as for every feature. |
| 2026-12-03 | Where usage is measured | **In the data database**, reported to the control plane. The engine never reads the control database (ADR 0013). |
| 2026-12-03 | Payment provider | A provider-neutral port, Stripe first. **Now:** through an OpenMeter billing app, once the self-hosted check of section 7 is done. |
| 2026-12-04 | Build or integrate | **Integrate OpenMeter.** Robotelos does not build usage rating, allowance arithmetic, balances, plans, subscriptions or invoices. |
| 2026-12-04 | Data model | **Follow OpenMeter's:** Subject, Meter, Feature, Customer, Entitlement, Grant, Plan, Subscription, Invoice. The prototype billing is migrated onto it (section 4). |
| 2026-12-04 | Balances and bills | **Per tenant and per user.** |
| 2026-12-04 | Who the user is | **Both, chosen per workspace** when it is created: **members** (B2B; the account is a department or a company that uses agents built by its colleagues) or **customers** (B2B2C; the tenant's own customers use the agents, as with a consumer assistant). In both the platform tracks the plans, subscriptions and costs of the account and of its users (section 4.1). |
| 2026-12-04 | Who runs OpenMeter | **The company that installs Robotelos**, with Kafka, ClickHouse and PostgreSQL. One OpenMeter per installation; central or per region is that company's choice. |

## 2. What the prototype has

The tenant pages are `workspace/[account]/usage` (5 files), `billing` (20 files, with `billing/plans` and `billing/return`), and the platform page `admin/pricing`. They read, through application services, these tables (about 6,400 lines of SQL in `apps/web/supabase/schemas`):

| Concern | Tables | Used by |
|---|---|---|
| Measurement | `billing_run_anchor`, `llm_usage_events` (one row per model call: tokens, provider, model, agent version, traffic class), `platform_usage_events` | the ledger, unique on `source_key` (ADR-0068: usage that feeds charging is never captured through telemetry) |
| Prices and credits | `model_pricing_catalog`, `platform_cost_catalog`, `credit_multiplier_catalog` (credits = quantity x numerator / denominator, with validity ranges) | rating |
| Rating and rollup | `billable_usage_events`, `billing_usage_rollups`, `llm_usage_rollup`, `platform_usage_rollup`, `product_usage_rollups` | the bill preview; the tenant-to-customer level has no cost column (ADR-0047) |
| Allowance | `usage_meters`, `plan_allowances`, `account_allowance_overrides`, `offering_quotas`, `allowance_buckets` | the **Usage page** (buckets: granted, used, remaining, state, validity, traffic-class targets). One allowance per unit, not one pot (ADR-0045); a bucket has identity, priority and a status of `pending`, `active`, `spent`, `suspended` or `expired` (ADR-0050) |
| Exhaustion | exhaustion behaviour per product and meter, `bill_overage` by default (ADR-0046); `allowance_holds` | the Billing page, admission |
| Commercial | `billing_customers`, `subscriptions`, `orders`, `product_offerings`, `products`, `product_orders`; the platform's own plans in the starter kit's configuration and Stripe | the Billing page, plans, checkout, portal |
| Control | `financial_budget_breaker`, `account_budget_policy`, `entitlement_authority` | budget controls on the Billing page |

The Usage page itself is small: one loader, one view model (with unit tests: label per meter and traffic class, used of granted, remaining, a progress percentage clamped at 100, unlimited when the grant is empty) and one table component. Meters: `ai_credits` (measured) and `voice_minutes` (not measured: no rating job writes it). Traffic classes: `live`, `control_plane`, `evaluation`, `authoring`, `test_playground`, `test_automation`, `test_workflow`.

## 3. What this repository has

- No usage, quota, allowance, billing, subscription or entitlement table, service, API or page. The PRD names quotas and budgets as resources, nothing more.
- A GenAI telemetry wrapper for every model call (`runtime/internal/models/telemetry.go`): the call, its duration and its input and output tokens as OpenTelemetry spans and metrics. Content is never recorded. It is not a ledger: nothing is persisted per call.
- The two-database split of ADR 0013 and the fleet agent that carries status upward (`fleetlink`, `fleetsync`).
- Customers (ADR 0036): people and organizations under one tenant that are not members, with limits and a retention of their own. They matter for the meaning of "user" (open point 1 of ADR 0041).
- The tenant surface rules: every UI feature is also an MCP tool and a CLI command with a parity test; credentials are references only; one list convention; optimistic locking where a resource is changed.

## 4. The data model

Robotelos names its usage and billing resources as OpenMeter does and keeps its own Go types. OpenMeter's types stay in one adapter package. The table says what each prototype concept becomes.

| Prototype | OpenMeter | Robotelos |
|---|---|---|
| `llm_usage_events`, `platform_usage_events`, `source_key` | CloudEvents: `id`, `source`, `subject`, `type`, `data` | `usage_events` in the data database (the outbox), forwarded; event id = `source_key`, source `robotelos` |
| `usage_meters`, `meter_key` (`ai_credits`, `voice_minutes`) | Meter (sum, count, group by) and Feature | one meter and one feature per unit; credits per model are applied before sending |
| `accounts` | Customer and subject key `acct:<account id>` | created with the account; reconciled |
| member of a workspace (audience: members) | Customer `member:<account>:<id>`, subject the same | an optional budget (entitlement) inside the account; never invoiced |
| customer (audience: customers, ADR 0036) | Customer `customer:<account>:<id>`, subject the same | the tenant's customer; the tenant's plans, subscriptions and, if level 2 lives in OpenMeter, invoices |
| `allowance_buckets`, `plan_allowances`, `account_allowance_overrides` | Entitlement (metered) with Grants (amount, priority, effective at, expiry, rollover, recurrence) | `SetAllowance` of an administrator creates a grant; one entitlement per feature and customer |
| `usage_targets[]` (traffic class) | none | event property; meter filter or feature per class (task U3.3) |
| bucket status `suspended` | none | stays in Robotelos |
| exhaustion behaviour (`bill_overage`, block) | `isSoftLimit` on the entitlement | display only at first; a hard stop needs a hold and is a later slice |
| `product_offerings`, the starter kit plans | Plan, Phase, Rate card (versioned: draft, scheduled, active, archived) | the platform catalog, slice 3 |
| `products`, `product_orders`, `subscriptions` | Subscription (a plan version, aligned billing, edit, change, migrate) | slice 4 |
| `billing_usage_rollups`, bill preview | Gathering invoice, Invoice | slice 5 |
| Stripe via the starter kit | Stripe app or external invoicing | after the check of section 7 |
| tenant-to-customer quota (ADR-0047, `product_usage_rollups`), `product_offerings` of a tenant | Entitlement and Plan of a customer of the tenant | level 2 (section 4.1); no cost column visible to the tenant |

Rules that follow from the model:

- The implementation plan ([tenant-usage-and-billing-plan.md](tenant-usage-and-billing-plan.md)) corrects this design in 17 places (section 1 of the plan: the database chain of `usage_events`, the report cursor, one event per call in the first slice, and others). Where the two differ, the plan names the correction and awaits the owner's answer.
- A subject belongs to exactly one customer. From the audience slice a call therefore emits **two events**, one with the tenant as subject and one with the user of the agent as subject (a member or a customer, by the audience), each with its own id (`<source_key>:tenant`, `<source_key>:user`).
- A customer has one currency and one billing profile, and subscribes only to plans of its currency. Accounts and customers are invoiced; members get balances, not invoices.
- A metered entitlement exists once per feature and customer.
- The self-hosted OpenMeter API puts every request into one default namespace (`StaticNamespaceDecoder`, read in the source on 2026-12-04). Both levels share one catalog and one customer list, so keys carry their owner: `acct:<id>`, `member:<account>:<id>`, `customer:<account>:<id>`, and a tenant's plan keys `t:<account>:<key>`. Isolation is the control plane's (section 5.3).

### 4.1 Audiences and the two billing levels

The prototype fixes this at workspace creation as `product_mode` (`workplace` or `publisher`; its plan `docs/b2b2c/product-modes.md` names a hybrid workspace a non-goal and says a company that needs both creates two workspaces). Robotelos has no such field (nothing found by searching the repository on 2026-12-04), so it is new.

| | Audience: members (B2B) | Audience: customers (B2B2C) |
|---|---|---|
| Who the account is | A department or a company | A publisher of agents |
| Who uses the agents | Members of the account (colleagues of the builders) | Customers: the tenant's customers (ADR 0036) |
| Level 1: platform bills the account | plan, subscription, invoice | plan, subscription, invoice |
| Level 2: below the account | optional budget per member (entitlement); no invoice | the tenant's plans and subscriptions for its customers; consumption and the tenant's prices visible to the tenant, never the platform's cost |
| Subject of the second event of a call | `member:<account>:<id>` | `customer:<account>:<id>` |
| Who masters level 2 plans | n.a. | Robotelos for a tenant without a business support system; the tenant's own system otherwise (a reference with a bounded lifetime, ADR-0047 of the prototype) |

Two open questions for level 2 are in ADR 0041: whether one customer, subscription and invoice per customer holds at consumer scale (if not, customers are metered in OpenMeter and invoiced by the tenant's system), and which payment provider a customer pays (the tenant's, not the platform's).

## 5. The design of the first slice

```
model call (engine / gateway)
   -> usage_events         data database, one row per call, append only, unique source_key   (the durable record)
   -> fleet agent reports rows with a per-fleet cursor
   -> usage inbox          control database, until OpenMeter accepts; acknowledged at commit
   -> forwarder            credits applied from the credit multiplier catalog; at least once;
                           event id = source_key, source "robotelos"; subject acct:<id> (a member or customer subject from the audience slice)
   -> OpenMeter            meter, entitlement, grant, balance
   -> Usage service        control plane; checks the caller's account; gRPC + REST, MCP tool, CLI
   -> Usage page           copied from the prototype, minimal edits
```

### 5.1 Measure (data database)

A table `usage_events` in the data chain: `id`, `account_id`, `source_key` (unique), `occurred_at`, `conversation_id`, `turn_id`, `attempt`, `agent_version_id` and release digest when known, `provider`, `model`, `input_tokens`, `output_tokens`, `cached_input_tokens`, `reasoning_tokens`, `traffic_class`, `status`. Row level security on `account_id` as for every data table; a role grant for the writer; a pgTAP test that fails without the policy. It stores no prompt, answer or fact.

The write happens where the model call is already wrapped (`callTelemetry.observe`, `runtime/internal/models/telemetry.go`), in the same path that records the token counts. Findings of spike M0 ([tenant-usage-spike-m0.md](tenant-usage-spike-m0.md)) that shape it:

- **`source_key` is (turn id, attempt, ordinal of the call in the attempt),** not a provider call identity: the seam never sees one, and a re-executed turn is a new billed call. "A retry writes once" means the same write repeated writes once.
- **A failed call is written with zero tokens and status `failed`,** not skipped: a provider can bill a call that failed on our side. A call whose provider returned no usage has status `unmetered`. The real consumption of both is unknown and the page says so.
- **The seam lacks account and origin.** They are carried in the context from the place the turn begins (the per-turn `ModelUsage` of `protocol/server`), together with the traffic class.
- **Cached and reasoning tokens** are recorded; the rating says which it uses.
- **There is no authoring-assistant call path** in this repository, so the traffic class `authoring` has no writer and is not defined until one exists.

Retention: 13 months by default (owner decision), in `retention.Config`, swept by `runtime/cmd/retention` (ADR 0004): a pass that deletes `usage_events` older than the period **and** at or below the cursor acknowledged by the control plane. Only the `robotelos_retention` role holds `DELETE`; a pgTAP test proves nobody else does. Rows hold no content and no personal data beyond `account_id`, so subject erasure does not touch them; deleting an account removes them.

### 5.2 Report (data database to control database)

A new unary call next to `ReportStatus` and `ReportPools` in `api/proto/robotelos/fleet/v1/fleet.proto`. It cannot reuse the observation stream: `FleetObserve` and `ReportStatusSeq` carry the whole current set with an epoch and a sequence and replace the previous one (`fleetsync/sequenced.go`), while usage is additive and must survive an agent restart.

The agent sends a batch of rows with a **monotonic cursor per fleet**; the control plane commits the batch to the inbox and acknowledges the cursor; a repeated or reordered delivery changes nothing (idempotent on `(fleet_id, source_key)`); a gap is visible, not guessed. A control plane outage delays usage and loses none.

**Change from the earlier design: raw rows, not hourly sums.** OpenMeter is append-only and deduplicates on event id, so a late event cannot replace an hour. Volume is two events per model call, which the spike's throughput covers many times over.

**[unverified]** how the fleet agent reads the data database (a read grant on a table, or a local endpoint of the data plane). To be decided in U0.2.

### 5.3 Forward and provision (control plane)

- **Forwarder.** Reads the inbox, applies the credit multiplier catalog (meter, provider or `*`, model or `*`, numerator, denominator, valid from and to; an exact match beats a wildcard; overlapping ranges of one key are refused), puts `credits` and the dimensions into the event, sends batches (`application/cloudevents-batch+json`) and deletes the inbox row after a 204. A failure keeps the row and retries with backoff; the **backlog is a metric and an alarm, not a log line**. Integer arithmetic only, rounded once per event with the remainder rule written and tested **[open: rounding rule]**.
- **Sink setting.** The quickstart's `sink.minCommitCount: 1` limits OpenMeter to 2 to 3 events per second. The deployment sets `minCommitCount: 500` and `maxCommitWait: 500ms` (about 700 events per second and 0.53 s to see one event on one node). `maxCommitWait` is the delay a user can see on the page.
- **Definitions as code.** Meters, features and later plans are applied idempotently at startup of the control plane from versioned definitions; a drift check reports a difference.
- **Customers.** A customer per account is created with the account and reconciled (a missing customer is a visible, retried failure; an event for an unmapped subject is accepted by OpenMeter and attributed to nobody, so the reconciler must catch it first). A member or customer of the tenant is created when the person first appears (membership, first exchange) and reconciled the same way.
- **Isolation.** The self-hosted OpenMeter API has no key and no tenant authorization. Only the control plane may reach it (network policy), and the Usage service checks the account before it asks for a customer.

### 5.4 Allowance and read (control plane)

A service `Usage` in the Control API: `GetUsage(account_id)` returns the account's entitlements per feature with granted, used, remaining and state (`active`, `exhausted`, `expired`, `suspended`) and the traffic-class breakdown. The state `suspended` is kept in Robotelos (a reason and a time, because it is a commercial act). The caller needs the permission `usage.read`, held by owner and maintainer (`role_permissions`, as `audit.read` in `db/control/migrations/20261118180000_audit_permission.sql`). `SetAllowance`, `ListAllowances` and the correction call require the platform administrator, so a tenant can never grant itself quota; they create and list grants. An empty grant is unlimited and is never a zero (the prototype had a bug of this kind; it gets a test).

**Saving an allowance (built, robotelos/robotelos#764).** `SetAllowance` holds no database transaction while the meter is called. It works in three steps:

1. A short transaction checks the version, writes the row under a new `apply_seq` and claims it (a token and an end time) unless another caller holds an unended claim.
2. With no transaction open, `usage.AllowanceApplier` brings the account's own grants to the new amount. It converges on the grants the meter holds.
3. A short statement records the result. It is fenced on the token, the claimed `apply_seq` and an unended claim.

The state is derived from the row and stored nowhere else:

- applied when `applied_seq = apply_seq`
- refused by the plan when `refused_seq = apply_seq`
- waiting for the meter otherwise

The API carries it as `UsageAllowance.meter_state`, and the admin card shows "Waiting for the meter" or "Refused: the plan manages this allowance".

What happens when the meter does not apply the save:

- **The meter is down, does not answer or fails otherwise:** the save stands and waits. The usage role's pass (`worker/allowances.go`) claims one waiting row at a time, applies it and records it, and backs it off from 5 s up to 5 minutes. It stops the pass at the first sign that the meter is down.
- **A plan manages the account's grants:** the request restores the previous credits, version and `updated_*` (or removes a row that did not exist) and fails with FailedPrecondition as before. The restore is fenced, so it brings back nothing a newer save or a `ClearAllowance` changed. The restored row waits, and the pass confirms it or marks it refused and stops.

`ReapplyAllowance` bumps `apply_seq` first, then claims, applies and records like a save. If it cannot do that, it leaves the row to the pass.

`apply_seq` only grows, so a value is never reused, and a caller that claimed before a newer save or re-apply cannot mark the row applied.

The claim lasts the apply deadline plus a 15 s margin. The apply deadline is 4 × the meter timeout: with the 15 s HTTP timeout that is 60 s, so the claim lasts 75 s. Records run under a 10 s bound.

Limit: a control plane older than this change never bumps `apply_seq` and ignores claims, so one meter changer per account holds only after every replica runs this code.

### 5.5 Surfaces and tests

- **UI:** `ui/app/workspace/[account]/usage` copied from `apps/web/app/workspace/[account]/usage` (page, loader on `controlApi`, view model and its unit test, table) with the minimal edits the other pages needed.
- **MCP:** `get_usage` (read only) and the administrator tools. **CLI:** `usage get <account>`, `usage allowance set` and `usage allowance list`. Parity tests in the three places (`authoring.Services()`, CLI table, MCP map).
- **Tests, red first, against real PostgreSQL and a real OpenMeter in the integration stack:** idempotent forwarding (same batch twice, reordered, a gap, OpenMeter down then back); the retried event with the same id counts once; the data-database policy and grants (pgTAP); another account's usage is refused; a grant of zero and an empty grant differ; clamp at 100; Control API over gRPC and REST; Playwright live spec; a test that every model call path writes a usage row.

## 6. Decisions on the open questions (owner, 2026-12-03)

1. **Traffic class:** derived from the origin of the run (production release = `live`, playground = `test_playground`, eval kit = `evaluation`) and stored on the usage row. The class list is code; a platform administrator cannot add classes.
2. **Currency:** credits only for now; the currency is decided with the plan catalog (slice 3).
3. **Permission:** `usage.read`, owner and maintainer.
4. **Retention:** 13 months in the data database, swept by the retention command. The owner named no legal constraint; the period must be confirmed by the data protection officer like the periods of ADR 0004. How long OpenMeter keeps events is a separate setting, to be aligned.
5. **Who sets allowances:** the platform administrator only (the owner left this blank; the proposal stands).
6. ~~Reported shape: hourly sums.~~ **Superseded 2026-12-04:** raw rows with a per-fleet cursor (section 5.2).

## 7. Open points and checks

The blocking points of ADR 0041: level 2 scale and shape, Stripe in the self-hosted build, production-shaped throughput, the audience field. Closed on 2026-12-04: who operates OpenMeter (the installing company) and which user (both, by workspace audience). The ones that cost least to answer and decide the most:

- **Stripe and invoicing, self-hosted.** OpenMeter's billing apps are Sandbox (test only, installed by default), Stripe (tax, invoicing, payments) and external invoicing (you write the integration). Their code is in the open-source repository (`openmeter/app/stripe`, `sandbox`, `custominvoicing`); the docs describe installing them through the cloud marketplace, and only the external invoicing page names a self-hosted route (the marketplace API). Install a self-hosted instance, install each app, and walk a subscription to an issued invoice (task U0.4). If Stripe does not work, invoices use the external invoicing app and a provider port of our own.
- **Level 2 at consumer scale.** Create many customers of the tenant, subscriptions and invoices and measure (task U0.8).
- **Does credit pay an invoice?** The docs describe grants as usage allowances against a feature, not as a money balance, and say nothing about applying them to an invoice. Credits are therefore not money; a prepaid money balance is not part of this design.

Other items: what happens to a call at the limit (display only first); compensating events for re-rating; the rounding rule; OpenMeter retention versus the 13 months; third-party image licenses (Kafka, ClickHouse, Redis, PostgreSQL, Svix) against `scripts/dependency-licenses.ps1`.

## 8. Plan, milestones and task list

Every task follows AGENTS.md: a failing test first, the smallest vertical slice, `make check` at the end of a milestone. One pull request per milestone. A task is done when its acceptance line holds and the named command passes.

### Milestone M0: ground the assumptions (no feature)

| Id | Task | Acceptance |
|---|---|---|
| U0.1 | Test that **every model call path** (engine turn, goal agent, evaluation) reaches the `callTelemetry.observe` seam, by counting spans against calls on a fake provider behind each of the three entry points (`Models.generate`, `Models.sendTools`, `Models.Complete`). | Fails if a path bypasses the seam. |
| U0.2 | Decide how the fleet agent reads usage from the data database and where the report call sits (`fleetlink`, `fleetsync`). | Section 5.2 names the package and the message. |
| U0.3 | Confirm the add-permission migration shape for `usage.read`. | The shape of U4.1 stated with a file reference. |
| U0.4 | **Spike:** a self-hosted OpenMeter with the Stripe app and with external invoicing; a customer, a plan, a subscription walked to an issued invoice. | A result document; section 7 and ADR 0041 point 6 updated. |
| U0.5 | Define the workspace audience (members or customers): name, where it lives, set at creation, enforcement (a customer cannot be admitted to a members workspace). Check whether the data plane knows the member for playground and evaluation calls. | Section 4.1 and ADR 0041 open point 4 closed; the member question answered by a test or a reading with file references. |
| U0.6 | Write the operator guide outline for the installing company: OpenMeter requirements, sink settings, health checks, upgrade notes; inform the data protection officer of what the instance holds. | Outline in this document; ADR 0041 can be accepted once U0.4 and U0.8 are done. |
| U0.7 | Decide the rounding rule. | Section 5.3 states it. |
| U0.8 | **Spike:** level 2 at scale: 100,000 customers of the tenant with a subscription each and a month of invoices on one node; and a billing app per tenant. | A result document; ADR 0041 open point 1 closed. |

### Milestone M1: measure (data database)

| Id | Task | Acceptance |
|---|---|---|
| U1.1 | pgTAP test (red): `usage_events` exists, RLS on `account_id`, the writer can insert and not update or delete, only `robotelos_retention` can delete, `source_key` is unique. | Fails before the migration, passes after. |
| U1.2 | Migration and grants; migration chain checksum updated. | pgTAP and the checksum test green. |
| U1.3 | Writer in the models seam: one row per call, status `ok`, `failed` or `unmetered`; a retry of the same write stores once. | Integration test on PostgreSQL; the test of U0.1 also counts rows. |
| U1.4 | Account and traffic class from the run's origin, carried in the context. | Table test per origin; an unknown origin fails the test and never defaults to `live`. |

### Milestone M2: report

| Id | Task | Acceptance |
|---|---|---|
| U2.1 | Cursor table per fleet in the data database. | Integration test; restart keeps the cursor. |
| U2.2 | Report call (proto, `make generate`), agent side with acknowledgement and backoff, control plane side into the inbox. | Same batch twice, reordered batches, a gap, control plane stopped and restarted: nothing lost, nothing doubled. |
| U2.3 | Retention pass in `runtime/internal/retention`: delete `usage_events` older than 13 months and at or below the acknowledged cursor. | An old unacknowledged row stays; two passes in parallel do not conflict. |

### Milestone M3: forward and provision

| Id | Task | Acceptance |
|---|---|---|
| U3.1 | Credit multiplier catalog with exact-beats-wildcard and an exclusion constraint against overlap; pgTAP. | Resolution tests green; integer arithmetic. |
| U3.2 | OpenMeter adapter package and forwarder: batch, retry, backlog metric, delete after 204, event id equals `source_key`. | Integration test against a real OpenMeter: the same event twice counts once; OpenMeter down then back loses nothing. |
| U3.3 | Meter and feature definitions as code, applied idempotently; decide traffic class as meter filter or feature per class. | A second start changes nothing; a drift is reported. |
| U3.4 | Customer per account, created with the account and reconciled. | An account without a customer is reported and fixed; an event for an unmapped subject is caught before it is sent. |
| U3.5 | Sink settings in the deployment (`minCommitCount`, `maxCommitWait`) and a throughput check. | A load test states events per second and time to visible, measured not assumed. |
| U3.6 | Compensating events for a corrected multiplier (re-rating). | A period's credits change, the token sums do not, an audit row exists. |

### Milestone M4: allowance and the read service

| Id | Task | Acceptance |
|---|---|---|
| U4.1 | Permission `usage.read` for owner and maintainer (migration). | Developer and reporter are refused. |
| U4.2 | Package `controlplane/usage`: `GetUsage`, `SetAllowance` (administrator only, `expected_version` and `force`), `ListAllowances`; state `suspended` kept in Robotelos. | Tests: empty grant unlimited and zero grant zero, clamp at 100, remaining never negative, another account refused. |
| U4.3 | Proto, REST and `make generate`; OpenAPI 3 and the TypeScript SDK. | `make generate-check` and `sdk-ts-check` green. |
| U4.4 | Wire into `platformapi.Services`, the test stack and the server main. | gRPC and REST tests over real PostgreSQL and OpenMeter. |

### Milestone M5: MCP and CLI parity

| Id | Task | Acceptance |
|---|---|---|
| U5.1 | MCP tools `get_usage`, `set_allowance`, `list_allowances`. | Parity test of the three places green. |
| U5.2 | CLI `usage get <account>`, `usage allowance set`, `usage allowance list`. | CLI tests with golden output. |

### Milestone M6: the page

| Id | Task | Acceptance |
|---|---|---|
| U6.1 | Copy `workspace/[account]/usage` into `ui/app/workspace/[account]/usage`; the loader calls `controlApi`. | The view model's unit tests pass unchanged. |
| U6.2 | Navigation entry only for a caller with `usage.read`. | Component test for both cases. |
| U6.3 | Playwright `live` spec: seed usage, open the page, see credits against the allowance; a reporter does not see the entry. | Spec green; results cited. |

### Milestone M7: close out

| Id | Task | Acceptance |
|---|---|---|
| U7.1 | A test over the whole path with no mocks between the model call and the page figure (call, report, forward, read). | Green on PostgreSQL and OpenMeter. |
| U7.2 | Docs: status of this document and ADR 0041, `docs/architecture/README.md` current work, the ADR 0004 retention table; `make docs-lint`. | Lint green. |
| U7.3 | `make check`; independent review by the `reviewer` agent; fix valid findings. | `make check` green, findings and their disposition reported. |

### Later slices, in this order

Each has its own design update, milestones and review before it starts. The data model of section 4 is fixed now; the work is not.

1. **Plan catalog (slice 3).** Features, Plans with Phases and Rate cards, versioned (draft, scheduled, active, archived), pricing models used (flat, per unit, tiered, package); the currency; platform administrator pages replacing the prototype `admin/pricing`; definitions as code with review.
2. **Subscriptions (slice 4).** Subscribe an account to a plan version; change at the next billing cycle or immediately; migrate to a newer version; the tenant plan page and the change preview (from the prototype `billing/plans`); entitlements and grants created from the plan.
3. **Invoices (slice 5).** Gathering invoice as the bill preview; invoice states from Draft to Paid or Void; a billing profile and app per the result of U0.4; the tenant Billing page; a provider port if the external invoicing app is used.
4. **Audiences and level 2 (slice 6).** The workspace audience at creation. Members workspace: a budget per member. Customers workspace: the tenant's plan catalog and customer subscriptions, the customer page of the tenant (consumption, the tenant's price, no platform cost), and the choice between level 2 in OpenMeter and in the tenant's own system (after U0.8).
5. **Hard stop and budget controls (slice 7):** a hold or breaker in Robotelos before the call, `suspended` buckets, the financial breaker and budget pages of the prototype.
6. **FOCUS export (slice 8).** Version 1.4 is the current release (a 1.5 candidate exists, not ratified). Its cost columns need money and a billing currency, so it follows invoices. Mapping struct from the spec's `columns.json`, CSV writer from the standard library, and the Python `focus-validator` as a CI check only (the only Go package found, `baselinehq/focus-exporter`, is AGPL-3.0 and must not be used). Not yet verified against the spec: the meaning of 13 columns, file formats, credit or negative charges, and the release year of 1.4.
7. **Voice minutes,** when the voice path reports usage.

## 9. Verification plan

Per task: a failing test first, then the code; integration tests on PostgreSQL through Testcontainers and, from M3, a real OpenMeter in the integration stack; `go vet` and golangci-lint on the touched packages; the migration chain checksum and the pgTAP suite for both chains; the Control API, MCP and CLI parity tests; the Playwright `live` spec; `make generate` with the local plugin drift reverted; `make check` before each pull request, and the CI result cited. Claims about OpenMeter, Substrate or the fleet link that are not run stay marked **[unverified]**.
