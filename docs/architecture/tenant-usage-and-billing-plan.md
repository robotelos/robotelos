<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Tenant usage and billing: implementation plan

> Status: PLAN | 2026-12-04 | How and in what order the design in [tenant-usage-and-billing.md](tenant-usage-and-billing.md) and the Proposed [ADR 0038](../adr/0038-metering-and-billing-on-the-openmeter-data-model.md) are built. Code facts were read on `origin/main` at `9026a6b2` on 2026-12-04 (this branch is 21 commits behind it); nothing was run. Claims not read in the code or in the two spike documents are marked **[unverified]**. Slice S1 is built on branch `spike/usage-seam`; see the status section below.

The design says **what** is built. This document says **how and in what order**: slices, tasks, tests, pull requests and risks. It does not repeat the design; "design 5.2" means section 5.2 of the design document. Paths and line numbers are those of `origin/main`. Rebase this branch onto `main` before the first pull request of slice S1.

## Status of slice S1 (2026-12-04)

Built and tested on branch `spike/usage-seam` (not merged, not pushed). Tests ran against PostgreSQL and a fake meter; the client, the grants and the whole control-plane half also ran against a real, pinned OpenMeter (`deploy/dev/openmeter`, tests tagged `openmeter`; measurements in [the spike document](tenant-usage-spike-openmeter.md) section 5).

| Milestone | What exists | Not done |
|---|---|---|
| M1 outbox | `robotelos_usage_events` and the role `robotelos_usage_reader` (engine chain); `usagestore` (writer and reader); the origin and the recorder at the telemetry seam; the gateway and the engine role write | U0.11 partly: the gateway tags every turn `live`, and an engine run carries its origin per claim (class `live`, member from `Origin.Subject`; source key run id, claim, ordinal). Neither knows a test or an evaluation run, so those count as `live` (owner decision on test traffic needed). The planner and narrator outside a run still carry none and are counted as unattributed (`robotelos.usage.unattributed`). The member is unverified. |
| M2 report | `ReportUsage` over the fleet link; the loop of the fleet agent (`fleet.UsageLoop`); `usage_inbox` and `usage_report_state` (control chain); the coordinator; Helm for the agent's reader URL; the retention sweep of reported rows after 13 months and of forwarded inbox rows after 35 days | A refused row is dropped by the agent after ten refusals and counted; the control plane holds a row the meter rejects ten times (quarantine, metric `robotelos_usage_quarantined_total`, alarm). |
| M3 meter | `usage.Meter` and its OpenMeter client; the fake; rating (integer, half up once per event); the usage role (customers, forwarding with back-off, sweep); the role `usage` in the server and its own Deployment in Helm | U3.0: the CI job that runs the `openmeter` tests. The multiplier table, the drift check and the load test exist (the load test measured 27000 of 100000 events counted after two minutes on one node). The traffic class is a property of the event; the meter does not yet filter test traffic out of the allowance. |
| M4 allowance and API | `usage.read` (owners and maintainers); `usage_customers`, `usage_allowances`; `usage.Service` (read; set, increase only; suspend); `Usage` and `UsageAdmin` services; `Account.permissions` | A decrease voids the grants and issues one new grant; retries are idempotent through the grant key. The TypeScript SDK is generated; no OpenAPI contract run against a server. |
| M5 surfaces | `get usage` and `usage allowance show, set, suspend` in the CLI; `get_usage` in MCP | Setting an allowance has an MCP tool (`set_usage_allowance`) and the CLI; no page: platform administrators use those. |
| M6 page | the Usage page; the entry is hidden without `usage.read`; unit and stub Playwright specs | The page shows renewal and a breakdown by class and member; it was not run against a live stack (`usage.live.spec.ts` is not written). |
| S2 plan catalog (started 2026-12-05) | `billing` package (service, catalog port, fake); the OpenMeter plan client (list, create, update a draft, publish, archive, next version), checked against the real meter; service `PlanAdmin` (REST, gRPC), `robotelos plan ...`, MCP tools `list_plans` to `create_plan_version`; the admin page `/admin/plans` and the allowance card on the admin account page | A plan has one phase, a monthly fee, included credits and an optional price per credit; whether usage beyond the grant is invoiced at that price is **unverified** until the invoice slice. Multiplier editor and compensating events. Tenant plan page and subscriptions (S3). The plan feature `ai_credits` must exist in the meter (the usage role creates it). |
| S3 subscriptions (started 2026-12-05) | `billing.Subscriptions` (page with a fee and credit preview per plan, subscribe, change now or at the period end, cancel; permissions `billing.read` for owners and maintainers and `billing.manage` for owners, migration `20261205090000`); the OpenMeter subscription adapter checked against the real meter; the `Billing` service (REST, gRPC), `get billing` and `billing subscribe, change, cancel` in the CLI, four MCP tools; the tenant page `/workspace/<account>/billing`; `usage.Service` shows the plan's credits as the allowance and clears the administrator's allowance when a plan takes over | **Findings on the real meter:** a subscription cannot be created while a standalone entitlement exists (409), so subscribing releases it first and restores it with its credits if the subscription fails; an entitlement that a plan manages refuses manual grants, so an administrator cannot set an allowance for an account on a plan (FAILED_PRECONDITION: change the plan); a change at the period end leaves the current subscription as `canceled` with a future `activeTo`, which the adapter treats as running; a plan cannot be cancelled and its scheduled change cannot be withdrawn while a change is scheduled, so the service refuses both. A cancelled account has no entitlement and the Usage page shows it as unlimited. Changes across currencies are refused. Not done: proration is the meter's default (`prorate_prices`), not shown; no live-stack Playwright spec; the admin top-up for an account on a plan (a custom plan per account) is not built. |
| S4 invoices (started 2026-12-05) | `Invoices` on the Billing service (REST `GET .../billing/invoices`, gRPC, `get invoices`, MCP `list_invoices`): the bill preview first (the gathering invoice, marked `preview`, not final), then at most 24 past invoices newest first; the invoices card on the plan page; the invoice adapter on the real meter | Uses the meter's **sandbox billing app**: no payment is taken. The Stripe path (U0.4), tax and the handling of draft invoices are **not built**. A platform without a billing app answers 400 and the page says so. |
| S5 members (started 2026-12-06) | `accounts.audience` (members or customers, immutable); `usage.manage` (owners); `usage_member_budgets`; `usage.Service` set, clear, list of member budgets, and the report carries them with `CanManageBudgets`; REST, gRPC, CLI `usage budget list, set, clear`, MCP `list_member_budgets`, `set_member_budget`, `clear_member_budget`; the budgets card on the Usage page | A budget is stated, **not enforced** (that is S6). Every traffic class counts against it, test traffic included (Q15 revised). Not built: the audience is not yet a parameter of account creation (every account is `members`); the customers audience; per-class limits. The member is the unverified `Turn.Subject` (Q12). |
| Go SDK `metering` (2026-12-05) | The package `github.com/robotelos/robotelos/metering` (ports `Meter`, `Catalog`, `Subscriptions`, `InvoiceStore`; types; error kinds; stdlib only), the adapter `metering/openmeter` and the fakes `metering/meteringtest`. The control plane and the usage worker depend on the ports; `usage` and `billing` keep type aliases for now. | See `metering/README.md`. OpenMeter's own generated Go client (about 1.2 MB) is **not** wrapped: the adapter speaks the few endpoints it needs over `net/http`, behind the ports, and a contract test (`-tags openmeter`) checks it on a real meter. The aliases can be replaced by direct `metering.` references later. Fuzz target `FuzzPlanValidate`; the race tests of the services are in `make test-race-control`. |
| M7 whole path | one test from the data database to the page figure, with a replay at every step; Helm and the alarms (seven rules in both alert-rule files) | U7.4 the image licences of OpenMeter and its dependencies; the install guide for the operator of OpenMeter. |

## 1. Corrections to the design

Each item names the design section it affects and what this plan does instead. The owner confirms them with the open questions of section 8.

| # | Design | Gap or contradiction | What this plan does |
|---|---|---|---|
| C1 | 5.1, U1.1, U1.2 | The design puts `usage_events` in the **data chain** (`db/data/migrations`). On `main` the data chain holds only the release store, is applied only where a fleet has a data database (`db/README.md`, "The data database chain"; Helm `robotelos_data`), is not embedded in the binary (`db/embed.go:13`) and its pgTAP suite runs on its own migrations alone (`runtime/internal/pgtap/pgtap_integration_test.go`, `TestPgTAPDataDatabase`). The model callers write to the **conversation database** (engine chain): the gateway (`runtime/internal/gateway/agents.go:32`) and the engine role (`runtime/internal/dataplane/engine_role.go:232`). The gateway's data pool is optional (`runtime/internal/gateway/config.go:43`) and the engine role has none. `robotelos_retention` exists only in the engine chain (`db/migrations/20261113120900_retention_purge.sql:18`). ADR 0013 decision 9 calls the engine chain part of the data database. | Task U0.2 decides the chain. Recommended: the engine chain (`db/migrations`), because every writer already holds that pool and the retention command already runs there. Question Q1. |
| C2 | 5.2, U0.2 | The fleet agent reaches a data database only as `robotelos_release_writer`, and only when `ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE` is set (`operator/app/fleetagent/config.go:67`). ADR 0013 decision 5 says that role "cannot read conversations or touch engine tables". The agent cannot import `runtime/internal` (it lives in `operator/` and `fleet/`). | A new role `robotelos_usage_reader` (select on `usage_events`, update of `reported_at` only) and a second database URL file for the agent. The reader code is a top-level package `usagestore/`, as `releasestore/` is. |
| C3 | 5.2, U2.1 | A **monotonic cursor on row ids loses rows**: ids from a sequence commit out of order, so a row with a lower id committed after the cursor passed it is never reported, and the retention pass ("at or below the acknowledged cursor", design 5.1) then deletes it. | Acknowledgement per row: `reported_at` set by the reporter after the control plane commits the batch. Retention deletes only rows with `reported_at IS NOT NULL`. The per-fleet batch sequence stays for gap **visibility** (a metric), not for correctness. A test commits rows out of id order. |
| C4 | 5.3 | "Delete the inbox row after a 204" makes a late re-report of the same row (agent crash between the control plane's ack and its own `reported_at` update) a new inbox row, forwarded again. It is counted once only if it arrives inside OpenMeter's dedup window, whose length is **[unverified]**. | The inbox keeps forwarded rows (`forwarded_at`) and a sweep removes them after 35 days, so its unique key blocks a second forward. The 35 days follow from the dedup window measured in U0.13. |
| C5 | 5.1, 6.4, U2.3; `db/AGENTS.md` | Deleting `usage_events` after 13 months and sweeping the inbox are deletions. `db/AGENTS.md` ("Additive, forward-only migrations; do not delete data") allows only the ADR 0031 purge and names ADR 0004 purges an open owner decision. The design's owner decision of 2026-12-03 is not recorded there. | Task U0.12 records the exception in `db/AGENTS.md` (owner approval) before U2.4 and U3.3 delete anything. |
| C6 | 5.3, ADR 0038 point 4 | **Two events per call in slice S1 cannot work.** A user event needs a customer for its subject; an event for an unmapped subject is accepted and attributed to nobody (spike, section 1). Member and customers of the tenant come with slice S5. Customers are **not built**: ADR 0036 is "Implemented: no. TARGET. Nothing of it is built", so "the data plane knows the customer of a conversation" (ADR 0038 point 4) is not true today. | S1 sends **one event per call** (tenant subject) and carries the member as a data field (`user`). The per-member view of S1 is a meter query grouped by that field (**[unverified]**, U0.13). The second event per call starts in S5. |
| C7 | 4, 4.1, 5.3; ADR 0038 points 4 and 9 | Three key schemes: customer key "account id" with subject `tenant:<id>` (design 4 table), keys `acct:<id>` (design 4 rules, ADR point 9), subjects `tenant:<id>` and `user:<id>` (design 5 diagram). | One scheme, decided in U0.9. Recommended: customer key and subject key both `acct:<account_id>`; `member:<account>:<user>` and `customer:<account>:<customer>` later. Question Q3. |
| C8 | 5.1 (source key) | `source_key` = (turn id, attempt, ordinal) covers calls inside a turn only. The engine role calls the planner and narrator outside a turn (`engine_role.go:232`), with no turn id. `store.Turn` carries no account (`protocol/server/store/store.go:75`), although the turn row has `account_id` (`db/migrations/20261113120300_agent_turns.sql:12`). | U0.11 lists every call origin with its identity and account. U1.4 adds `AccountID` to `store.Turn`; the engine's key is (run or operation id, attempt, ordinal) once U0.11 names the ids **[unverified]**. |
| C9 | 5.5, U6.1 | "Copied with minimal edits; the view model's tests pass unchanged" is optimistic. The prototype view model imports the domain package `service-quota` (`USAGE_METERS`, `ConsumptionView`) and the domain package `traffic-class`; the components import `@kit/ui/*`. `ui/` on `main` has `badge`, `card` and `table` under `ui/components/ui/` but no `progress`. The loader reads Supabase. | U6.1 ports the two vocabularies, maps the Control API response onto `ConsumptionView`, adds a progress component, and keeps the test cases (their inputs change shape). Size M, not S. |
| C10 | U6.2 | "Navigation entry only for a caller with `usage.read`": the UI has no account permissions. `use-workspace-capabilities.ts` shows every control and lets the API refuse ("open item: Account.permissions"); `Account` carries only `account_role` (`accounts.proto:164`). | The owner chose to hide the entry (Q5, 2026-12-04). Task U4.5 adds the caller's permissions to the account in the Control API and to the capability hook first; U6.2 then hides the entry. It changes the capability check of every page, so it is its own pull request. |
| C11 | U1.2 | "Migration chain checksum updated": there is no committed checksum. The runner records each file's checksum at apply time (`db/README.md`, Migrations). What exists is the role-prefix test (`runtime/internal/migrate/baseline_test.go`, at least 80 files, every role `robotelos_*`), the parallel-chain race test (`runtime/internal/migraterace`) and pgTAP applying every file twice. | U1.2 runs those three. Nothing to update. |
| C12 | 5.3, U3.4 | "A customer is created with the account": accounts are created in three places (`runtime/internal/controlplane/accounts/accounts.go:134` personal, `:314` team, and the definer function in `db/control/migrations/20261124120000_platform_account_writes.sql:30`), all inside database transactions that cannot call OpenMeter. | A level-based reconciler over `accounts` and a mapping table `usage_customers`; no hook in the three paths. |
| C13 | 5.4, ADR 0038 point 5 | "The correction call" and U3.6 (compensating events) have no surface in S1, and the multiplier catalog has no editor until the plan catalog. | S1 loads the catalog from versioned definitions in code. Re-rating and an admin editor move to S2. |
| C14 | 5.5, 9 | "Tests against a real OpenMeter in the integration stack": `make coverage` runs every `-tags=integration` test (`Makefile:302`) on a 7 GB runner with a 60 minute limit (`.github/workflows/ci.yml:183`). Kafka, ClickHouse, PostgreSQL, Redis and Svix in that job is a cost nobody measured. | Real-OpenMeter tests get their own build tag `openmeter` and their own CI job. The gate counts unit tests against a fake built from fixtures recorded on the real stack (section 4). |
| C15 | 8 "Later slices" | Numbering: the design calls the plan catalog "slice 3" and has no slice 2; ADR 0038 point 7 has no numbers. | This plan numbers S1 to S8 in delivery order (section 2). |
| C16 | 5.1 | "Deleting an account removes them": no account deletion reaches the data database today (ADR 0013 decision 7 is open). | S1 does not delete usage rows on account deletion; retention removes them after 13 months. The gap is named in the operator guide. |
| C17 | spike, U3.5 | The spike ran `ghcr.io/openmeterio/openmeter:latest`; no version was recorded. | U0.10 pins a tag and digest before any test depends on it. |

## 2. Scope and slices

Each slice ships as one or more small pull requests, one per milestone. A slice starts only when the gating questions in its row are answered.

| Slice | Goal | A person can | Depends on | Leaves out |
|---|---|---|---|---|
| **S1** Usage | Every model call of the platform is recorded, reported, sent to OpenMeter and shown as credits against an allowance. | A workspace owner or maintainer opens **Usage** and sees credits used of granted per meter and traffic class, and per member (C6). A platform administrator sets an allowance with the CLI, MCP or the API. The same figures come from `robotelos usage get` and the MCP tool `get_usage`. | U0.1, U0.2, U0.7, U0.9 to U0.13; OpenMeter pinned | Plans, money, invoices, member budgets, customers, hard stop, re-rating, catalog editor, voice minutes |
| **S2** Plan catalog | Platform plans in OpenMeter (Plan, Phase, Rate card, versioned), defined as code and shown to administrators; re-rating with compensating events; multiplier editor. | A platform administrator lists plans and their versions and edits multipliers on an admin page replacing the prototype `admin/pricing`. | S1; currency decided (design 6.2) | Subscriptions, tenant pages |
| **S3** Subscriptions | An account subscribes to a plan version; entitlements and grants come from the plan. | A tenant owner sees the current plan and a change preview on the plan page (from the prototype `billing/plans`, about 780 lines with tests) and changes plan. | S2 | Invoices, payment |
| **S4** Invoices | Gathering invoice as the bill preview; invoices from draft to paid or void through the billing app chosen by U0.4. | A tenant owner opens **Billing** (from the prototype `billing`, 20 files, 2,774 lines) and sees the bill preview and past invoices. | S3; **U0.4** | Customer invoices, FOCUS |
| **S5** Audiences and level 2 | The workspace audience (members or customers) at creation. Members: a budget per member. Customers: the tenant's plans and customer subscriptions; the second event per call. | An owner of a members workspace sets a budget for a member and sees it on the Usage page. An owner of a customers workspace sees each customer's consumption at the tenant's price, never the platform's cost. | S1 for members; S3 for customers; **U0.5**, **U0.8**; customers built (ADR 0036 slices) | Hard stop |
| **S6** Hard stop and budgets | A hold or breaker in Robotelos before a model call; `suspended` enforced; budget controls of the prototype. | A call over a hard limit is refused with a stated reason; an owner sets a budget policy. | S1, S3 | FOCUS |
| **S7** FOCUS export | A FOCUS 1.4 file per billing period (design 8, item 6). | A tenant owner downloads a cost file that the `focus-validator` accepts. | S4 | Other export formats |
| **S8** Voice minutes | The `voice_minutes` meter, fed by the voice path. | A tenant sees voice minutes on the Usage page. | S1; a design of where the voice module (`voice/`) reports minutes | Speech provider billing |

### S2 to S8: first tasks and gating questions

| Slice | First tasks | Questions before it starts |
|---|---|---|
| S2 | Plan definitions as code beside the meter definitions of U3.4; `Plans` admin RPCs and their CLI, MCP and UI parity; compensating-event tool for a corrected multiplier (design U3.6) with an audit row. | Currency (design 6.2). Which pricing models (flat, per unit, tiered, package) the first plans use. Does an OpenMeter plan version map onto our definitions without drift **[unverified]**? |
| S3 | `Subscriptions` service (create, change at cycle end or now, migrate version); grants from the plan replace S1's admin grants; plan page copy. | How S1's manual grants coexist with plan grants (priority, or replace). Who may change a plan (owner only?). |
| S4 | Billing profile and app per U0.4; `Invoices` service; Billing page copy; a provider port if U0.4 rules out Stripe. | U0.4 result. Tax handling. What a tenant sees while an invoice is in draft. |
| S5 | Audience field (U0.5); member customers and the second event per call; member budget RPCs; customers of the tenant once customers exist. | U0.5 (name, where, enforcement). U0.8 (scale). Is the member known for every member-driven call (engine runs, evaluation) **[unverified]**? A billing app per tenant **[unverified]**. |
| S6 | Hold table and pre-call check in the data plane fed from the control plane (it never reads OpenMeter, ADR 0038 point 2); suspended enforcement. | How the data plane learns a limit without reading the control database (a fleet snapshot field?). Accepted overshoot. |
| S7 | Column mapping from FOCUS `columns.json`; CSV writer; `focus-validator` in CI only. | The unverified points of design 8 item 6. |
| S8 | Voice usage rows written by the voice gateway; a `voice_minutes` meter. | Where a call's minutes are final; whether the voice module can reach `usagestore`. |

## 3. Task list for slice S1

Conventions: a task is done when its acceptance holds and its command passes. "Red first" names the test written before the code; it must fail on `main`. Ids keep the design's numbers where the task is the same; new ids are marked *(new)*. Sizes: S up to a day, M two to three days, L a week. Timestamps of new migrations must be later than the newest on `main`: engine `20261125100000`, control `20261203090000`, data `20261119180000`.

### M0: gating spikes and decisions (no feature code)

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U0.1 | Seam coverage: a fake provider behind `Models.generate`, `Models.sendTools` and `Models.Complete`, one span per call; and a guard that fails when `genkit.Generate` appears outside an `observe` closure. | `runtime/internal/models/seam_test.go` (new), `runtime/internal/models/modelstest` | The guard on a test fixture with a bypass | The three sites (`models.go:193`, `tools.go:148`, `complete.go:56`) are listed and counted; a bypass fails the test. | `go test ./runtime/internal/models/...` | S | none |
| U0.2 | Decide the chain of `usage_events` and how the fleet agent reads it (C1, C2). | design 5.1, 5.2; ADR 0038 point 3 | none (decision) | Q1 answered and written into design 5.2 with file references. | `make docs-lint` | S | none |
| U0.3 | Permission shape for `usage.read`. **Done** by spike M0: one migration in the shape of `db/control/migrations/20261118180000_audit_permission.sql`. | none | none | Already met. | none | none | none |
| U0.4 | Spike: Stripe and external invoicing on self-hosted OpenMeter (design 7). **Gates S4, not S1.** | a result document | none | ADR 0038 open point 2 closed. | none | M | U0.10 |
| U0.5 | Spike: workspace audience and whether the member is known on every call path. **Gates S5.** | a result document | none | ADR 0038 open point 4 closed; Q2 answered. | none | S | U0.11 |
| U0.6 | Operator guide outline: OpenMeter and its dependencies, the pinned version, sink settings, dedup window, retention alignment, health checks, network policy, backup, upgrade notes per release, what the instance holds (for the data protection officer). | `docs/architecture/tenant-usage-and-billing.md` section 7 | none | Outline reviewed by the owner. Required before S1 is released, not before code. | `make docs-lint` | S | U0.10 |
| U0.7 | Rounding rule: credits = quantity x numerator / denominator, rounded once per event; which rule (half up, carry of remainders per account) and where it is tested. | design 5.3 | none | Rule written with three worked examples. Q4 answered. | none | S | none |
| U0.8 | Spike: level 2 at scale (design U0.8). **Gates S5.** | a result document | none | ADR 0038 open point 1 closed. | none | M | U0.10 |
| U0.9 *(new)* | Event contract: key scheme (C7), event `type`, `id` = `<source_key>:tenant`, `source` = `robotelos`, the `data` fields (`credits`, `input_tokens`, `output_tokens`, `cached_input_tokens`, `reasoning_tokens`, `provider`, `model`, `traffic_class`, `status`, `user`), meter definitions (sum of `credits`, group by `traffic_class`, `user`). | design 4, 5.3 | none | One table in design 5.3; Q3 answered. | `make docs-lint` | S | none |
| U0.10 *(new)* | Pin OpenMeter (tag and digest) and its dependencies; a Compose file for development and tests; measure cold start, memory and disk on a GitHub runner; decide the CI job (C14, C17). | `deploy/dev/openmeter/` (new: `docker-compose.yaml`, `config.yaml` with `sink.minCommitCount: 500`, `maxCommitWait: 500ms`, dedup on) | none | Versions, start time and peak memory recorded in `tenant-usage-spike-openmeter.md`. | `docker compose -f deploy/dev/openmeter/docker-compose.yaml up -d --wait` | M | none |
| U0.11 *(new)* | Origin map: every way a model call starts on `main` (gateway turn of a released agent, UI chat playground in `ui/app/workspace/[account]/chat`, test runs, evaluation through the platform, engine role runs), with the traffic class, the account and the identity used for `source_key` (C8). | design 5.1, 6.1 | none | A table with file references; each origin has a class or is named "no class, no writer". | `make docs-lint` | S | none |
| U0.12 *(new)* | Record the owner's deletion exception for `usage_events` (13 months, acknowledged rows only) and the inbox sweep (C5). | `db/AGENTS.md`, ADR 0004 retention table | none | The exception is in `db/AGENTS.md` with its date and limits. | `make docs-lint` | S | owner |
| U0.13 *(new)* | Check the OpenMeter behaviour S1 relies on that the spike did not test: an entitlement with no grant, a grant of zero, a meter query grouped by a `data` field filtered by subject, creating a customer whose key exists, the dedup window (length and setting), event retention settings. | `tenant-usage-spike-openmeter.md` | none | Each answer measured on the pinned version, or the dependent task changed. | none | S | U0.10 |

### M1: measure (conversation or data database, per U0.2)

Paths assume the recommended answer to Q1 (engine chain). With the data chain, replace `db/migrations` by `db/data/migrations` and `db/tests/` by `db/tests/data/`, and add role creation for `robotelos_retention` to the data migration (its pgTAP suite runs alone).

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U1.1 | pgTAP for `usage_events`: table and exact column list (no content column), RLS enabled and forced, one policy per command, `robotelos_app` and `robotelos_engine` insert only, `robotelos_usage_reader` select and update of `reported_at` only, `robotelos_retention` delete only, unique `source_key`, no foreign key to the conversation tables. | `db/tests/usage-events.test.sql` (new) | The file itself, against `main` | Fails before U1.2, passes after. | `go test -tags=integration -count=1 -run TestPgTAP ./runtime/internal/pgtap` | M | U0.2 |
| U1.2 | Migration: table, indexes (`reported_at IS NULL`, `occurred_at`), policies, the role `robotelos_usage_reader` in its own `BEGIN ... EXCEPTION` block (`db/AGENTS.md`), grants; a row in the chain table of `db/README.md`. | `db/migrations/<ts>_usage_events.sql` (new), `db/README.md` | U1.1 | pgTAP green; applying twice works; role prefix and race tests green (C11). | U1.1 command; `go test ./runtime/internal/migrate/...`; `go test -tags=integration -count=1 ./runtime/internal/migraterace` | M | U1.1 |
| U1.3 | `usagestore` package: `Row`, `Writer.Insert` (`ON CONFLICT (source_key) DO NOTHING`, sets `robotelos.account_id` per transaction), `Reader.Unreported(limit)`, `Reader.MarkReported(ids)`. | `usagestore/` (new top-level package, beside `releasestore/`) | Integration test: the same row twice stores once; another account's row is invisible to `robotelos_app` | Integration tests green on PostgreSQL. | `go test -tags=integration -count=1 ./usagestore/...` | M | U1.2 |
| U1.4 | Origin in the context: package `protocol/usage` (new: `Origin{AccountID, ConversationID, TurnID, Attempt, AgentID, Subject, TrafficClass}`, `WithOrigin`, a per-attempt call ordinal); set in `runTurn` (`protocol/server/server.go:565`); `AccountID` on `store.Turn` (`protocol/server/store/store.go:75`) filled by `ClaimTurn` in `runtime/internal/conversations/postgres/store.go:767`, `protocol/server/memstore` and `protocol/server/faulttest`; the engine role's origin per U0.11. Traffic classes are code; `authoring` is not defined. | `protocol/usage/`, `protocol/server/`, `protocol/server/store/`, `runtime/internal/conversations/postgres/`, `runtime/internal/dataplane/` | Table test per origin of U0.11; a call with no origin is counted as unattributed and fails the platform-path test | Every origin of U0.11 yields its class; none defaults to `live`. | `go test ./protocol/... ./runtime/internal/dataplane/...`; `go test -tags=integration -count=1 ./runtime/internal/conversations/postgres` | L | U0.11 |
| U1.5 | Writer at the seam: after the call in `callTelemetry.observe` (`runtime/internal/models/telemetry.go:54`, beside `AddModelCall` at `:86`) a consumer-defined `UsageRecorder` gets one row: status `ok`, `failed` (zero tokens) or `unmetered` (no usage stated); cached and reasoning tokens from `ai.GenerationUsage`; `source_key` = turn id, attempt, ordinal. A failed insert is retried briefly, then counted (`robotelos.usage.write_failures`) and logged; the model call's result is not changed. Wired in `gateway/agents.go:32` and `dataplane/engine_role.go:232`; local tools (`robotelos-eval`, `e2ecli`) pass none. | `runtime/internal/models/`, `runtime/internal/gateway/`, `runtime/internal/dataplane/` | Unit test with a fake recorder: three statuses, a repeated write keeps one key, attempt 2 gets a new key | U0.1's test also counts one row per call; a test fails if a platform role opens models without a recorder. | `go test ./runtime/internal/models/... ./runtime/internal/gateway/... ./runtime/internal/dataplane/...`; `go test -tags=integration -count=1 ./runtime/internal/gateway` | M | U1.3, U1.4 |

### M2: report (data plane to control plane)

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U2.1 | Proto: `rpc ReportUsage` in `FleetSync` beside `ReportPools` (`api/proto/robotelos/fleet/v1/fleet.proto:33`), HTTP `post: "/v1/fleet/usage"`; `UsageRow` mirrors `usagestore.Row`; request carries the agent epoch and a batch sequence; response acknowledges the source keys committed. | `api/proto/robotelos/fleet/v1/fleet.proto`, generated `api/robotelos/fleet/v1/` | `buf lint` on the new messages | `make generate` committed; `make generate-check` clean. | `make generate && make generate-check` | S | U0.9 |
| U2.2 | Control side: `Coordinator.ReportUsage` and the gRPC handler (beside `fleetsync/grpc.go:182`); every row's account must be granted to the reporting fleet (`fleet_account_grants`, `20261117100001_control_plane_resources.sql:742`), else the batch is refused and counted; insert into `usage_inbox` `ON CONFLICT (source_key) DO NOTHING`; record the last batch sequence per (fleet, epoch) and count gaps. Control migration: `usage_inbox` (`forwarded_at`, `attempts`, `next_attempt_at`, `last_error`) and `usage_report_state`; grants to `robotelos_fleet` (insert) and `robotelos_control` (select, update, delete); RLS. | `runtime/internal/controlplane/fleetsync/`, `db/control/migrations/<ts>_usage_inbox.sql`, `db/control/tests/usage-inbox.test.sql` | pgTAP; integration test: a row of an account not granted to the fleet is refused | Same batch twice, reordered batches, a gap: nothing lost or doubled; the gap is a metric. | `go test -tags=integration -count=1 ./runtime/internal/controlplane/fleetsync`; `go test -tags=integration -count=1 -run TestPgTAPControlDatabase ./runtime/internal/pgtap` | L | U2.1 |
| U2.3 | Agent side: a usage loop in the fleet agent (`fleet/usage.go`, new) that reads unreported rows, sends them, marks them reported after the ack, with backoff; `ReportUsage` on `fleet/grpcclient.go` (beside `ReportPools`, `:207`), `fleetlink/auto.go` and the HTTP transport `fleetlink/gateway.go`; `ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE` validated in `operator/app/fleetagent/config.go`; Helm `deploy/helm/robotelos-data/templates/fleet-agent.yaml` mounts it. | `fleet/`, `fleetlink/`, `operator/app/fleetagent/`, `deploy/helm/robotelos-data/` | Unit test with a fake control: the control plane stopped and restarted loses nothing; rows committed out of id order are all reported (C3) | Agent restart reports the rest and nothing twice; the backlog (`robotelos.usage.report.backlog`, rows and oldest age) is a metric. | `go test ./fleet/... ./fleetlink/... ./operator/...`; `go test -tags=integration -count=1 ./usagestore/...`; `make helm-check` | L | U1.3, U2.1 |
| U2.4 | Retention: a sweep of `usage_events` with `occurred_at` older than `Config.UsageRetention` (13 months, default in `setDefaults`, `runtime/internal/retention/retention.go:44`) **and** `reported_at IS NOT NULL`, in batches as the existing `sweep`. | `runtime/internal/retention/` | Integration test: an old unreported row stays | Two passes in parallel do not fail and delete each row once; floor of `runtime/internal/retention` (18 in `.testcoverage.yml`) raised to the new value. | `go test -tags=integration -count=1 ./runtime/internal/retention` | M | U1.2, U0.12 |

### M3: forward and provision (control plane)

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U3.0 *(new)* | Real-OpenMeter test helper and CI job: start the U0.10 Compose stack (or use `ROBOTELOS_TEST_OPENMETER_URL`), build tag `openmeter`; a job `openmeter` in `.github/workflows/ci.yml`, filtered to the usage paths and run nightly on `main`. | `runtime/internal/controlplane/usage/openmetertest/` (new), `.github/workflows/ci.yml` | A smoke test that posts one event and reads it back | The job runs green; its time is recorded. | `go test -tags=openmeter -count=1 ./runtime/internal/controlplane/usage/...` | M | U0.10 |
| U3.1 | Credit multiplier catalog: control table (meter, provider or `*`, model or `*`, numerator, denominator, valid from, valid to), overlap refused per key (an exclusion constraint needs `btree_gist`, **[unverified]** on managed PostgreSQL; else a trigger); rows loaded from definitions in code (C13); resolution exact beats wildcard; integer arithmetic and the U0.7 rule. | `db/control/migrations/<ts>_credit_multipliers.sql`, `db/control/tests/credit-multipliers.test.sql`, `runtime/internal/controlplane/usage/rating.go` | pgTAP: an overlapping range is refused; table test of resolution and rounding | Resolution and rounding tests green. | pgTAP command of U2.2; `go test ./runtime/internal/controlplane/usage/...` | M | U0.7 |
| U3.2 | OpenMeter adapter: the only package that knows OpenMeter's API (C14). A small `net/http` client for the calls S1 uses: event batch ingest (`application/cloudevents-batch+json`), meters, features, customers, entitlements per customer (`/api/v2/customers/{customer}/entitlements`), grants, entitlement value, meter query. No OpenMeter Go SDK unless its dependency graph passes the licence check **[unverified]**. Consumer-defined interfaces in `usage`; a fake in `usage/usagetest` driven by recorded fixtures. | `runtime/internal/controlplane/usage/openmeter/` (new), `runtime/internal/controlplane/usage/usagetest/` (new) | Contract tests (`openmeter` tag) that record fixtures; unit tests replaying them | The same fixtures pass against the fake and the real stack. | `go test ./runtime/internal/controlplane/usage/...`; U3.0 command | L | U3.0, U0.9, U0.13 |
| U3.3 | Forwarder: claim inbox rows (`FOR UPDATE SKIP LOCKED`), skip accounts without a ready customer (counted, U3.5 retries), rate, build events, send batches, mark `forwarded_at` on 204, back off on failure, sweep forwarded rows after 35 days (C4). Metrics: `robotelos.usage.inbox.backlog` (rows, oldest age), `robotelos.usage.forward.failures`. Runs in a **new control plane role `usage`** beside the reconciler (Q7; roles are declared in `server/roles.go`, the reconciler's at `:19`), together with the customer reconciler of U3.5 and the definitions of U3.2. | `runtime/internal/controlplane/usage/forwarder.go`, `runtime/internal/controlplane/server/` | Integration test (PostgreSQL, fake): the same inbox row is sent with the same id after a failure | The `openmeter` test: the same event twice counts once; OpenMeter stopped then started loses nothing. | `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...`; U3.0 command | L | U2.2, U3.1, U3.2, U3.5 |
| U3.4 | Meter and feature definitions as code, applied idempotently at control plane start; a drift check reports a difference as a metric and a log line, and changes nothing. Traffic class as a meter group-by (U0.9). | `runtime/internal/controlplane/usage/definitions/` (new) | `openmeter` test: a second start makes no call that changes state | Drift is reported, not overwritten. | U3.0 command | M | U3.2 |
| U3.5 | Customer provisioning: table `usage_customers` (account id, customer key and id, entitlement ids, state, last error, attempts); a level-based reconciler creates the customer and one entitlement per feature (`isSoftLimit` true) for every account without one (C12); a duplicate key is adopted, not doubled. Metric `robotelos.usage.customers.missing`. | `db/control/migrations/<ts>_usage_customers.sql`, `db/control/tests/usage-customers.test.sql`, `runtime/internal/controlplane/usage/customers.go` | Integration test: an account without a customer is created on the next pass; an event for that account is held until then | A failure is visible and retried. | `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...`; U3.0 command | M | U3.2 |
| U3.6 | Sink settings and throughput check: a load test (`openmeter` tag) that states events per second and time to visible on the CI runner with the U0.10 settings. | `runtime/internal/controlplane/usage/openmetertest/load_test.go` | none | Numbers recorded in the spike document, measured not assumed. | `go test -tags=openmeter -run Load -count=1 ./runtime/internal/controlplane/usage/openmetertest` | S | U3.3 |

### M4: allowance and the read service

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U4.1 | Permission `usage.read` for `owner` and `maintainer`. | `db/control/migrations/<ts>_usage_permission.sql` (shape of `20261118180000_audit_permission.sql`), pgTAP in `db/control/tests/usage-inbox.test.sql` | pgTAP: `developer`, `reporter` and `operator` lack it | Green. | pgTAP command of U2.2 | S | none |
| U4.2 | Service `runtime/internal/controlplane/usage`: `GetUsage(actor, account)` checks membership and `usage.read` (`robotelos_has_permission`, `db/control/migrations/20261118320000_models.sql:33`) **before** any adapter call; returns per feature granted, used, remaining (never negative), state (`active`, `exhausted`, `expired`, `suspended`) and the breakdown by traffic class and member. `SetAllowance` (with `expected_version` and `force`) and `ListAllowances` for platform administrators only (`platformadmin.Service.IsAdmin`); table `usage_allowances` holds the grant id, the version and `suspended` with reason and time. An absent grant is unlimited; a grant of zero is zero. | `runtime/internal/controlplane/usage/`, `db/control/migrations/<ts>_usage_allowances.sql`, pgTAP | Unit tests with the fake: another account refused with zero adapter calls; empty and zero grant differ; suspended with remaining stays suspended; exhausted is not suspended; clamp | Green on the fake and, for the grant cases, on the real stack. | `go test ./runtime/internal/controlplane/usage/...`; `go test -tags=integration -count=1 ./runtime/internal/controlplane/usage/...`; U3.0 command | L | U3.5, U4.1 |
| U4.3 | Proto `api/proto/robotelos/controlplane/v1/usage.proto` (service `Usage`), REST annotations, generated Go and OpenAPI, OpenAPI 3 and the TypeScript SDK. | `api/proto/robotelos/controlplane/v1/usage.proto`, `api/robotelos/controlplane/v1/`, `api/openapi/`, `sdk/control-api-ts/` | `buf lint` | Generated files committed and clean. | `make generate && make generate-check && make openapi-check && make sdk-ts-check` | M | U4.2 |
| U4.4 | Wiring: field `Usage` in `platformapi.Services` (`platformapi.go:47`) and `Register`; construction in `buildPlatform` (`server/accounts.go:319`) with `ROBOTELOS_OPENMETER_URL` validated at start; `platformtest/stack/stack.go` and `stack/api.go:70`; `platformapi_test.go:123`; `Usage` added to `authoring.Services()` (`runtime/internal/controlplane/authoring/authoring.go:19`, its package comment widened); the explicit lists of `make test-integration` (`Makefile:46`) and the CI `integration` job (`ci.yml:213`) get the new packages. | `runtime/internal/controlplane/platformapi/`, `server/`, `platformtest/stack/`, `authoring/`, `Makefile`, `.github/workflows/ci.yml` | gRPC and REST test of `GetUsage` over PostgreSQL and the fake | The platform API test that every authoring service is registered (`platformapi/models_test.go:298`) passes. | `go test -tags=integration -count=1 ./runtime/internal/controlplane/platformapi ./runtime/internal/controlplane/server` | M | U4.3 |
| U4.5 | Caller permissions on the account (Q5): the `Account` message carries the permission names the caller holds in that account, read from `role_permissions`; the UI capability hook (`use-workspace-capabilities.ts`) reads them, and no existing control changes behaviour in this task. Own pull request: it touches the account API for all pages. | `api/proto/robotelos/controlplane/v1/accounts.proto` (near `:164`), `runtime/internal/controlplane/accounts/`, generated Go, OpenAPI and `sdk/control-api-ts/`, `ui/.../use-workspace-capabilities.ts` | Service test: an owner and a reporter see different permission lists for the same account; Vitest of the hook | Both green; generated files clean. | `go test ./runtime/internal/controlplane/accounts/...`; `make generate && make generate-check && make openapi-check && make sdk-ts-check`; `pnpm --dir ui test` | M | U4.1 |

### M5: MCP and CLI parity

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U5.1 | MCP tools `get_usage` (read only), `set_allowance`, `list_allowances`; entries in `AuthoringToolForMethod` (`runtime/internal/mcpapi/models.go:22`). | `runtime/internal/mcpapi/usage.go` (new), `models.go` | The parity test (`mcpapi_test.go:230`) fails once U4.4 lists `Usage` | Green. | `go test ./runtime/internal/mcpapi/...` | M | U4.4 |
| U5.2 | CLI `usage get <account>`, `usage allowance set`, `usage allowance list`, in the table of `runtime/app/cli/platformcmds.go:110`; golden output. | `runtime/app/cli/usagecmds.go` (new), `platformcmds.go` | The parity tests (`modelcmds_test.go:175`, `platformcmds_test.go:67`) fail once U4.4 lists `Usage` | Green with golden files. | `go test ./runtime/app/cli/...`; `go test -tags=integration -count=1 ./runtime/app/cli` | M | U4.4 |

### M6: the page

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U6.1 | Copy the prototype `workspace/[account]/usage` (page 67, view model 180 and its test 259, table 113, loader 36 lines): port the meter and traffic-class vocabularies, map the Control API response onto the view model's input, replace `@kit/ui` with `ui/components/ui`, add a progress component, en and de strings, the route in `ui/config/paths.config.ts` (C9). | `ui/app/workspace/[account]/usage/` (new), `ui/components/ui/progress.tsx` (new), `ui/public/locales/{en,de}/common.json`, `ui/config/paths.config.ts`, a `pnpm test` step in the `web-e2e` job of `.github/workflows/ci.yml` | The ported view model test cases (label per meter and class, used of granted, clamp at 100, unlimited for an empty grant, the member rows) | Vitest and typecheck green. | `pnpm --dir ui test && pnpm --dir ui typecheck` | M | U4.3 |
| U6.2 | Navigation entry in `workspace-areas.ts` (beside `channels`, `:117`); hidden for a caller without `usage.read` (Q5), using the permissions of U4.5 (depends on U4.5); a direct visit still renders the refusal. | `ui/app/workspace/[account]/_lib/workspace-areas.ts` | Component test: a refused `GetUsage` renders the refusal text | Green. | `pnpm --dir ui test` | S | U6.1 |
| U6.3 | Playwright: a `stub` spec against the stand-in Control API, and a `live` spec. The live stack of `scripts/ui-e2e.ps1` runs the control plane `accounts` role and a mock agent that calls no model, so the spec seeds inbox rows through the database and the script also starts OpenMeter (U0.10) and the `reconciler` role. A `reporter` sees the refusal. | `ui/e2e/usage/usage.stub.spec.ts`, `ui/e2e/usage/usage.live.spec.ts` (new), `ui/e2e/support/control-api-server.mjs`, `scripts/ui-e2e.ps1` | The stub spec | Both green; the live run cited in the pull request. | `pnpm --dir ui exec playwright test e2e/usage --project=stub`; `scripts/ui-e2e.ps1 e2e/usage --project=live` | L | U6.1, U3.3 |

### M7: deployment, observability, licences, close out

| Id | Task | Files and packages | Red first | Acceptance | Verify | Size | Depends |
|---|---|---|---|---|---|---|---|
| U7.1 | Whole-path test, no mocks between the call and the figure: a fake provider in the gateway, `usagestore`, the agent loop, `fleetsync`, the inbox, the forwarder, OpenMeter, `GetUsage`. | `runtime/internal/controlplane/e2e/usage_openmeter_test.go` (tags `integration,openmeter`) | The test | Green in the `openmeter` job. | `go test -tags=integration,openmeter -count=1 -run Usage ./runtime/internal/controlplane/e2e` | L | U2.3, U4.4 |
| U7.2 | Deployment: the new `usage` role (Q7) as its own deployment unit and Helm value in the control chart, control chart values `usage.openmeter.url` and the secret reference; a development chart `deploy/helm/robotelos-openmeter-dev` for the kind install with a NetworkPolicy that admits only control plane pods; production installs OpenMeter themselves (ADR 0038 point 10). Whether OpenMeter publishes a Helm chart is **[unverified]**. | `deploy/helm/robotelos-control/`, `deploy/helm/robotelos-openmeter-dev/` (new), `scripts/helm-check.sh` | `helm-check` with the new chart | A pod outside the control plane cannot reach OpenMeter in the kind install. | `make helm-check`; `make test-k8s-install` | M | U0.10 |
| U7.3 | Alarms on the backlogs (report, inbox, oldest age against the dedup window), forward failures, missing customers, write failures, unattributed calls. | `deploy/dev/grafana/provisioning/alert-rules.yaml`, `deploy/helm/robotelos-observability-dev/files/alert-rules.yaml`, `docs/architecture/observability.md` | Unit tests of each metric's value (in the tasks that add them) | Rules present in both files. | `make helm-check` | S | U2.3, U3.3 |
| U7.4 | Licences: a recorded decision per container image (OpenMeter, Kafka, ClickHouse, PostgreSQL, Redis, Svix). `scripts/dependency-licenses.ps1` does not cover images (its header). Redis since 7.4 is not under a permissive licence **[unverified]**; check Valkey or an older Redis, or OpenMeter without Redis dedup **[unverified]**. Any new Go module passes the script. | a section in the operator guide; `scripts/dependency-licenses.ps1` only if a Go licence is added (with a reason) | none | Every image has a licence and a decision. | `pwsh scripts/dependency-licenses.ps1`; `reuse lint`; `pwsh scripts/license-headers.ps1` | S | U0.10 |
| U7.5 | Docs: design and ADR 0038 status lines, `docs/architecture/README.md` current work, the ADR 0004 retention table, `db/README.md`, `docs/architecture/observability.md`, the operator guide, this plan's status. | `docs/` | none | Lint green. | `make docs-lint` | S | all |
| U7.6 | `make check`; independent review by the `reviewer` agent on the full diff; fix valid findings. | none | none | `make check` green; findings and their disposition reported. | `make check` | S | all |

## 4. Test architecture

### Layers

| Layer | Runs | Counts in `make check` | Where | Cost |
|---|---|---|---|---|
| Unit | `go test ./...`: rating, rounding, states, view of grants, seam writer with a fake recorder, agent loop with a fake control, adapter against recorded fixtures, MCP and CLI parity | yes | every package | seconds |
| PostgreSQL integration | `-tags=integration`, Testcontainers or `ROBOTELOS_TEST_DATABASE_URL`: `usagestore`, `fleetsync`, inbox, forwarder with the fake adapter, retention, platform API over gRPC and REST | yes (`Makefile:302`) | `usagestore`, `runtime/internal/controlplane/{usage,fleetsync,platformapi}`, `runtime/internal/retention` | minutes; existing CI jobs |
| pgTAP | `TestPgTAP` (engine chain) and `TestPgTAPControlDatabase` in `runtime/internal/pgtap` | yes | `db/tests/`, `db/control/tests/` | existing image |
| Real OpenMeter | `-tags=openmeter` (and `integration,openmeter` for the whole path): contract tests, dedup, outage, grants, throughput | **no** | `runtime/internal/controlplane/usage/...`, `runtime/internal/controlplane/e2e` | measured in U0.10; own CI job `openmeter`, path-filtered and nightly |
| UI unit | Vitest | no (not part of `make check`) | `ui/app/workspace/[account]/usage` | seconds; the `web-e2e` job on `main` runs typecheck, build and Playwright but not `pnpm test` (`ci.yml:80`), so U6.1 adds that step |
| Playwright | `stub` project in CI; `live` project with `scripts/ui-e2e.ps1` | no | `ui/e2e/usage/` | `live` is run and cited per pull request |

Rules that follow:

- **Coverage.** The `openmeter` tests do not count. The adapter, forwarder and customer packages reach the default floor (50, `.testcoverage.yml`) with unit and PostgreSQL tests against the fake; the fake replays fixtures recorded by the contract tests, so the fake cannot drift from the pinned OpenMeter without the `openmeter` job failing. No exclusion is added and no floor lowered; floors of new packages are raised to their measured value after M7.
- **Locally:** `docker compose -f deploy/dev/openmeter/docker-compose.yaml up -d --wait`, then `ROBOTELOS_TEST_OPENMETER_URL=http://localhost:<port> go test -tags=openmeter ./runtime/internal/controlplane/usage/...` (port from U0.10).
- **CI:** the job `openmeter` starts the same Compose file. Whether it fits a standard runner is decided by U0.10's measurement.

### Behavioural tests that must exist

| Behaviour | Layer | Task |
|---|---|---|
| Every model call path writes exactly one row (three entry points) | unit | U0.1, U1.5 |
| A repeated write of one call stores once; a re-executed turn (attempt 2) is a new key | unit, PostgreSQL | U1.3, U1.5 |
| Failed call stored with status `failed` and zero tokens; no usage stated gives `unmetered` | unit | U1.5 |
| A call with no origin is never `live`; the platform paths always set an origin | unit | U1.4 |
| Rows committed out of id order are all reported (C3) | PostgreSQL | U2.3 |
| Same batch twice, reordered batches: nothing doubled; a skipped batch sequence is a gap metric | PostgreSQL | U2.2 |
| A fleet cannot report usage for an account not granted to it | PostgreSQL | U2.2 |
| Control plane stopped then started: nothing lost; agent restart keeps its place (state is `reported_at`) | unit, PostgreSQL | U2.3 |
| Retention deletes only reported rows older than the period; two passes in parallel | PostgreSQL | U2.4 |
| Idempotent forwarding: the same inbox row sent twice counts once in OpenMeter | real OpenMeter | U3.3 |
| A retry reuses the event id (`source_key`) | PostgreSQL with fake | U3.3 |
| OpenMeter down then up loses nothing; the backlog metric rises and falls | real OpenMeter | U3.3 |
| Backlog age reaches the alarm threshold set against the dedup window | unit | U3.3, U7.3 |
| An event for an account with no customer is held, not sent | PostgreSQL with fake | U3.3, U3.5 |
| Customer reconciliation creates a missing customer and adopts an existing key | real OpenMeter | U3.5 |
| Definitions applied twice change nothing; drift is reported | real OpenMeter | U3.4 |
| Overlapping multiplier ranges are refused; exact beats wildcard; rounding rule | pgTAP, unit | U3.1 |
| Another account's usage is refused before any OpenMeter call | unit | U4.2 |
| Empty grant is unlimited, zero grant is zero; remaining never negative; clamp at 100 | unit, real OpenMeter | U4.2, U6.1 |
| Suspended differs from exhausted | unit | U4.2 |
| `developer`, `reporter`, `operator` lack `usage.read`; non-administrators cannot set allowances | pgTAP, unit | U4.1, U4.2 |
| Every `Usage` RPC has an MCP tool and a CLI command | unit | U5.1, U5.2 |
| The whole path, call to page figure | real OpenMeter | U7.1 |

## 5. Dependency graph and parallel tracks

### Tracks

Tracks touch different files and can run in parallel after M0. The two proto tasks (U2.1, U4.3) both regenerate code under `api/`; merge them one after the other and regenerate on rebase.

| Track | Tasks | Files |
|---|---|---|
| A. Data plane writer | U1.1 to U1.5 | `db/migrations` (or data chain), `db/tests`, `usagestore/`, `protocol/usage`, `protocol/server`, `runtime/internal/models`, `gateway`, `dataplane`, `conversations/postgres` |
| B. Report path | U2.1 to U2.4 | `api/proto/robotelos/fleet`, `fleet/`, `fleetlink/`, `operator/app/fleetagent`, `controlplane/fleetsync`, control migrations for the inbox, `retention` |
| C. OpenMeter adapter and forwarder | U0.10, U3.0 to U3.6, U7.2 | `deploy/dev/openmeter`, `controlplane/usage/{openmeter,openmetertest,usagetest,definitions}`, `forwarder.go`, `customers.go`, `rating.go`, control migrations for catalog and customers |
| D. Control API and surfaces | U4.1 to U4.4, U5.1, U5.2 | `controlplane/usage` (service files), `api/proto/robotelos/controlplane`, `platformapi`, `server`, `authoring`, `mcpapi`, `app/cli` |
| E. UI | U6.1 to U6.3 | `ui/` |

Within track C and D, `runtime/internal/controlplane/usage` is shared: track C owns `openmeter/`, `forwarder.go`, `customers.go`, `rating.go`; track D owns `service.go` and the consumer interfaces, which are fixed first (one small pull request in M3).

### Critical path

U0.2 → U1.1 → U1.2 → U1.3 → U2.3 → U2.2 (with U2.1) → U3.3 (needs U3.0, U3.1, U3.2, U3.5) → U4.2 → U4.4 → U6.3 → U7.1 → U7.6.

Track A's U1.4 (L) and track C's U3.2 (L) are the largest items off the critical path; start them first. Track E starts on the stub as soon as U4.3 fixes the response.

### Pull requests

| PR | Title | Files | Review focus |
|---|---|---|---|
| P0 | `docs: usage plan decisions (U0.2, U0.7, U0.9, U0.11, U0.12, U0.13)` | design, ADR 0038, `db/AGENTS.md`, spike documents | Owner decisions recorded; nothing unverified stated as fact |
| P0b | `Pin OpenMeter for development and tests (U0.10)` | `deploy/dev/openmeter/` | Pinned digests, licences of the images, sink settings |
| P1 | `Record one usage row per model call (M1)` | track A | RLS and grants, no content columns, key stability, the call result unchanged by a failed write |
| P2 | `Report usage rows from the fleet agent (M2)` | track B | Fleet authorization of accounts, out-of-order commits, idempotency, retention conditions |
| P3a | `OpenMeter adapter, definitions and customers (M3, part 1)` | U3.0 to U3.2, U3.4, U3.5 | OpenMeter types confined to one package; fixtures; drift |
| P3b | `Forward the usage inbox to OpenMeter (M3, part 2)` | U3.1, U3.3, U3.6 | At least once, backoff, held events, backlog metrics, integer arithmetic |
| P4 | `Usage service in the Control API (M4)` | track D without MCP and CLI | Account check before every read, administrator-only writes, optimistic locking, generated code |
| P5 | `Usage in MCP and the CLI (M5)` | U5.1, U5.2 | Parity, golden output |
| P6 | `Usage page (M6)` | track E | View model cases, refusal state, live spec evidence |
| P7 | `Usage: deployment, alarms, licences, docs (M7)` | U7.1 to U7.5 | Network policy, alarms, licence decisions, docs status |

### Where a spike result changes the plan

| Spike | If | Then |
|---|---|---|
| U0.2 | The data chain is chosen | Track A paths move to `db/data/migrations`; the gateway's data pool becomes required and the engine role gets one; the retention command opens a second pool; the data migration creates `robotelos_retention`. |
| U0.4 | Stripe does not work self-hosted | S4 adds a provider port and the external invoicing app; S4 grows by a milestone. S1 to S3 do not change. |
| U0.5 | The member is not known on some call path | S5's member budgets cover only the paths that know it; the rest are attributed to the account only, and the page says so. S1's per-member view shows "not attributed" for them. |
| U0.8 | Customers of the tenant do not scale | S5 meters customers in OpenMeter and leaves their plans and invoices to the tenant's system (ADR 0038 consequence 3); the customer plan pages drop out of S5. |
| U0.10 | The OpenMeter stack does not fit a CI runner | The `openmeter` job runs nightly only, and every pull request of track C cites a local run. |
| U0.13 | Grouping by a `data` field cannot be filtered by subject | The per-member view of S1 is dropped and returns with member customers in S5. |

## 6. Risks and how the plan contains them

| Risk | Containment (task or test) |
|---|---|
| OpenMeter's beta line breaks its API | Pinned tag and digest (U0.10); contract tests on the pinned version in the `openmeter` job (U3.2); OpenMeter types only in `usage/openmeter`; an upgrade is a pull request that changes the pin and re-records fixtures. |
| Operational weight (Kafka, ClickHouse, PostgreSQL, Redis, Svix) | Measured footprint (U0.10); operator guide (U0.6) with health checks and upgrade notes; release blocked until the owner accepts it (DoD S1). |
| Events are immutable; a wrong multiplier cannot be undone | Multipliers are code, reviewed (U3.1); a multiplier change needs a test of its effect; compensating events in S2 before any editor exists. |
| A failed forward silently drops usage | The inbox row is kept until 204 and 35 days after (C4, U3.3); backlog and failure metrics with alarms (U7.3); outage test (U3.3); whole-path test (U7.1). |
| A failed write at the seam drops usage | Retry, then `robotelos.usage.write_failures` with an alarm (U1.5, U7.3); the call path test (U0.1) counts rows. |
| Customer drift (account without customer, customer without account) | Level-based reconciler and `robotelos.usage.customers.missing` (U3.5); held events (U3.3); test with a deleted customer (U3.5). |
| Shared namespace: no tenant isolation in OpenMeter | Network policy test in the kind install (U7.2); account check before every adapter call, tested with zero adapter calls on refusal (U4.2); keys carry the account (U0.9). |
| Coverage floors for packages that need PostgreSQL and OpenMeter | PostgreSQL tests count; OpenMeter behaviour covered by a fixture-driven fake (section 4); floors raised after M7 (U7.6). |
| Migration rules (applied files immutable, run twice, roles cluster-wide) | pgTAP applies twice; role prefix and race tests (U1.2, C11); no edit of an applied file in any task. |
| Regeneration drift between the two proto pull requests | P2 and P4 merged in order; `make generate-check`, `openapi-check`, `sdk-ts-check` in each (U2.1, U4.3). |
| Throughput settings left at the quickstart's `minCommitCount: 1` | Settings in the Compose file (U0.10) and the operator guide (U0.6); load test (U3.6). |
| Retention deletes rows not yet reported | Retention condition `reported_at IS NOT NULL` (C3, U2.4) and its test; deletion exception recorded first (U0.12). |
| Out-of-order commits skip rows | Per-row acknowledgement (C3); out-of-order test (U2.3). |
| A compromised fleet reports usage for other accounts | Account grant check per batch (U2.2) and its test. |
| Dedup window shorter than an outage | Window measured (U0.13); inbox keeps forwarded rows (C4); oldest-age alarm against the window (U7.3). |
| Customers at consumer scale | Spike U0.8 before S5; fallback named (section 5). |
| Licences of third-party images | Decision per image (U7.4) before S1 ships. |

## 7. Definition of done

### Every slice

- Every task's acceptance holds and its command was run; results are pasted into the pull request.
- `make check` green (U7.6 for S1); the `openmeter` job green on the pull request that touches track C or the whole path; `make docs-lint` reports no problems.
- The `reviewer` agent reviewed the full diff; every finding is fixed or answered with a reason.
- The design, ADR 0038 and this plan carry the new status; nothing unverified is stated as fact.

### Per slice

| Slice | Done when |
|---|---|
| S1 | A live run shows the Usage page with a figure that U7.1 produced end to end; CLI and MCP return the same figure; the operator guide is accepted by the owner; image licences are decided; the data protection officer is informed (U0.6). |
| S2 | Plans are defined as code and visible to administrators; a multiplier correction produces compensating events and an audit row. |
| S3 | An account subscribes and changes plan; its grants follow the plan; the plan page live spec is green. |
| S4 | An invoice is issued through the app chosen by U0.4 and shown on the Billing page; the bill preview matches the gathering invoice. |
| S5 | A workspace has an audience set at creation and enforced; member budgets (members) or customer subscriptions (customers) are visible; the tenant never sees the platform's cost (test). |
| S6 | A call over a hard limit is refused before the model is called; overshoot is bounded and documented. |
| S7 | The export passes `focus-validator` in CI. |
| S8 | Voice minutes appear on the Usage page from a real voice call in the voice chain test. |

### Report format (AGENTS.md, "Close out")

Each pull request description and each hand-off states:

1. **Plan outcome:** the tasks done, the tasks moved, and why.
2. **Files changed:** grouped by track.
3. **Review findings and disposition:** each finding with severity, file and line, and "fixed in <commit>" or "not fixed because ...".
4. **Validation:** each command exactly as run and its result (pass, fail, skipped and why). A command not run is listed as not run.

## 8. Decisions of the owner and the questions behind them

**Answered by the owner on 2026-12-04:** Q1 the engine chain (it holds the conversation and engine tables and `robotelos_retention`; the data chain holds only the release store; a data database applies both). Q2 yes, record the member. Q3 `acct:<account_id>`. Q4 half up once per event. Q5 **hide** the entry (against the recommendation; adds task U4.5). Q6 yes, limited as stated. Q7 a **new control plane role** (against the recommendation; U3.3 and U7.2 changed). The table keeps each question and its recommended answer as asked.

Questions that blocked a task:

| # | Question | Blocks | Recommended answer |
|---|---|---|---|
| Q1 | Which chain holds `usage_events`: the engine chain (conversation database) or the data chain (`robotelos_data`)? | U0.2, U1.1 and all of track A and B | **Engine chain.** Every model caller already holds its pool, `robotelos_retention` and the retention command already work there, and turns and their accounts are there. The fleet agent gets a second login with `robotelos_usage_reader`, limited by grants and proven by pgTAP. |
| Q2 | May S1 record the member (`Turn.Subject`) on each usage row and show usage per member to owners and maintainers? | U1.4, U4.2, U6.1 | **Yes.** It is an identifier and a count, no content; it is what the members audience needs, and it lets S5 add budgets without new data. Inform the data protection officer with U0.6. |
| Q3 | Key scheme for OpenMeter customers and subjects. | U0.9, U3.5 | **`acct:<account_id>`** for both the customer key and the subject key; `member:<account>:<user>` and `customer:<account>:<customer>` later. |
| Q4 | Rounding rule for credits. | U0.7, U3.1 | **Round half up once per event, in integer arithmetic**, with no carry between events; the rule and its examples are tested. A carry per account is more exact but makes events depend on each other's order. |
| Q5 | Hide the Usage entry from members without `usage.read`, or show it and let the page refuse? | U6.2 | **Show it and refuse**, as every other page does (`use-workspace-capabilities.ts`). Hiding needs `Account.permissions`, a separate change for all pages. |
| Q6 | Record the deletion exception for `usage_events` (13 months, reported rows only) and the inbox sweep (35 days) in `db/AGENTS.md`? | U0.12, U2.4, U3.3 | **Yes**, with the limits stated: no other table, no row that is not acknowledged. |
| Q7 | Does the forwarder run in the existing `reconciler` role, or in a new control plane role? | U3.3, U7.2 | **The `reconciler` role.** It is already the level-based worker that runs in several replicas; a new role adds a deployment unit and a Helm value for one loop. |
| Q8 | Invoicing path (U0.4). | S4 go-live, S7 | **Use OpenMeter's billing-app abstraction, build no provider port of our own.** Stay on the Sandbox app until go-live; then pick per billing profile the External Invoicing app (our system or a provider syncs through invoice notifications; documented as installable on self-hosted) or Stripe (self-hosted support is **[unverified]**: the Stripe pages describe the cloud only). A time-boxed spike decides. Source: openmeter.io/docs/integrations/apps (page dated 2026-08-21). |
| Q9 | Tax and draft invoices. | S4 go-live | Decided with Q8: tax by the chosen app (Stripe Tax, or the external system); a tenant sees a draft as `draft`, not final. |
| Q10 | Workspace audience (U0.5). | S5 | One field, `members` or `customers`, set at creation, immutable. |
| Q11 | Scale of level 2 (U0.8). | S5 customers | Members only first; customers wait for ADR 0036 and a load spike with a stated target. |
| Q12 | Unknown member on a call path. | S5 budgets | Counted as unattributed, as now; no budget applies to it. |
| Q13 | Hard stop (S6). | S6 | Fail open with a bounded overshoot and an alert; the limit reaches the data plane as a snapshot, never by reading OpenMeter. |
| Q14 | Currency. | S4, S5, S7 | One currency per tenant, set in the plan. |
| Q15 | Test traffic (U0.11). | S5, S6 | **Revised by the owner, 2026-12-06:** test runs and evaluations cost money, so they are metered under their own traffic class (`test`), **count against budgets and are billed**. A class can have its own limit and price: an OpenMeter feature may filter the one meter by a group-by value (`meterGroupByFilters`, verified on the dev stack 2026-12-06: a feature on `ai_credits` with `traffic_class = test` is accepted), so a plan can grant and price a class on its own entitlement. Per-class entitlements in a plan are not yet built; a member budget counts every class. |
| Q16 | Voice minutes (S8). | S8 | The voice gateway writes the row when the call ends. |
| Q17 | FOCUS (S7). | S7 | FOCUS 1.4, `focus-validator` in CI. |
