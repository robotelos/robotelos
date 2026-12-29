# ADR 0041: Metering, allowances and billing use OpenMeter's data model, and OpenMeter runs beside the control plane

- **Status:** Proposed, 2026-12-04 (owner direction of the same day). It becomes Accepted when the blocking open points at the end are answered.
- **Implemented:** partly, on branch `spike/usage-seam` (not merged). Slice S1 is built against an in-memory fake of the meter and a client written from OpenMeter's OpenAPI file: the outbox and its writer, the report through the fleet agent, the control plane inbox, the usage role (customers, rating, forwarding), the Usage API, the CLI, MCP and the Usage page. **Not verified against a real OpenMeter**: its request shapes, its dedup window and its throughput on our deployment (plan tasks U0.10, U0.13 and U3.0). Known gaps of the slice: a grant whose outcome is unknown (timeout after the meter created it) is granted again on a retry; a call under 500 tokens rates as zero credits (rounding half up once per event, decision Q4); a refused row is dropped by the agent after ten refusals and counted. The plan catalog (slice S2) is built: administrators create, edit, publish and archive plans and their versions through the Control API, CLI, MCP and an admin page, against the real meter. Subscriptions, invoices, user and customers of the tenant, and the hard stop are not built. See the status section of the [plan](../architecture/tenant-usage-and-billing-plan.md).
- **Date:** 2026-12-04
- **Scope:** Where tenant usage is measured, stored, rated and billed; which data model the usage, allowance and billing features follow; how usage reaches OpenMeter. Not the checkout page, the payment provider, tenant-to-customer billing (B2B2C) or the FOCUS export, which are later slices.
- **Depends on:** ADR 0004 (retention), 0013 (two databases), 0036 (party access to agents; its parties are the customers of the tenant here).
- **Detail:** [architecture/tenant-usage-and-billing.md](../architecture/tenant-usage-and-billing.md) (PLAN: slices, tasks, tests).

## In short

**Problem.** Robotelos had no usage, allowance, plan, subscription or invoice, and the owner does not want to build metering, rating and invoicing inside Robotelos.

**Options.**

- Build metering and billing in Robotelos
- Let the data plane write to OpenMeter directly
- Use OpenMeter for billing only
- Use OpenMeter's data model, with OpenMeter beside the control plane (chosen)

**Decision.** Robotelos uses the names and entities of OpenMeter. The data plane writes one durable usage row for each model call and never talks to OpenMeter; only the control plane does, and it checks the caller's account on every read. Robotelos keeps what OpenMeter does not offer, such as the check before use and the credit multipliers.

## Terminology

This ADR uses OpenMeter's words. A **customer** is an OpenMeter Customer: who is billed. The platform's customer is the **account** (level 1, key `acct:<id>`); the tenant's own customers are **customers of the tenant** (level 2, key `customer:<account>:<id>`), which the prototype and the first drafts of ADR 0036 called "parties". A **subject** is the identity a usage event is attributed to. The kinds of workspace are **members** (B2B) and **customers** (B2B2C). Both business models stay supported; only the names change. ADR 0035, ADR 0036 and the authorization documents use the same words (owner decision 2026-12-05).

## Context

Robotelos has no usage, allowance, plan, subscription or invoice. The tenant Usage and Billing pages of the prototype must be migrated, and the owner does not want to build metering, rating, balances and invoicing inside Robotelos.

The prototype has a TM Forum shaped model of its own: a usage ledger with a unique `source_key` (ADR-0068 there), per-meter allowances (ADR-0045), allowance buckets with priority, validity and status (ADR-0050), exhaustion behaviour per product and meter (ADR-0046), and two levels (platform to tenant, tenant to customer). Its tables map onto OpenMeter's entities nearly one to one (mapping in section 4 of the detail document).

OpenMeter (Apache-2.0, release line 1.0.0-beta) meters usage from CloudEvents, keeps customers, plans, subscriptions, entitlements with grants, and invoices, and can hand invoices to a billing app. It needs Kafka, ClickHouse and PostgreSQL (Redis optional, Svix for webhooks). The spike showed: dedup on source and event id works; one customer per subject; a balance per tenant and one per user need two customers and two events per call; a single node sustained about 700 events per second once the sink batches (`minCommitCount` 500, `maxCommitWait` 500 ms) and showed one event after 0.53 s.

## Decision

1. **One data model.** Robotelos adopts OpenMeter's entities and their names for usage and billing: Subject, Meter, Feature, Customer, Entitlement, Grant, Plan (with Phase and Rate card), Subscription and Invoice. Robotelos has its own Go types in its own packages (`controlplane/usage` first, a billing package later). OpenMeter's API types appear only in one adapter package, as Substrate's do (AGENTS.md).
2. **OpenMeter runs beside the control plane, and only the control plane talks to it.** The data plane never calls OpenMeter. ADR 0013 holds: usage reaches the control plane as data through the fleet agent. The control plane checks the caller's account on every read, because the OpenMeter API has no tenant isolation of its own.
3. **The data database keeps the durable record.** The data plane writes one `usage_events` row per model call at the telemetry seam, unique on a `source_key` of (turn, attempt, ordinal of the call in the attempt). The fleet agent reports rows with a per-fleet cursor. The control plane stores them in a small inbox, acknowledges, and a forwarder sends them to OpenMeter at least once, with event id equal to `source_key` and source `robotelos`. OpenMeter's dedup makes the replay safe. The inbox row is deleted after OpenMeter accepts it.
4. **Two events per call.** One for the tenant (subject `acct:<account id>`, the key scheme the owner chose on 2026-12-04), one for the user of the agent (subject `member:<account id>:<user id>` or `customer:<account id>:<customer id>`, by the kind of point 8), because one subject belongs to one customer. **The first slice sends the tenant event only** and carries the member as a data field of it: an event for a subject with no customer is accepted and attributed to nobody, and member and customers of the tenant come with the kind slice. Customers are not built (ADR 0036: nothing of it is built), so what the data plane knows about a customer is **[unverified]** until they are; whether it knows the member for every member-driven call (playground, evaluation) is also **[unverified]** (plan task U0.11). See [the implementation plan](../architecture/tenant-usage-and-billing-plan.md), correction C6.
5. **What stays Robotelos's.**
   - The credit multiplier catalog, applied by the forwarder before sending (`credits` is a field of the event).
   - The traffic class from the run's origin, as an event property (and whether it is a meter filter or a feature per class is decided in task U3.3).
   - A bucket status `suspended`, which is not exhausted (prototype ADR-0050); OpenMeter has none.
   - The check before use (hard stop). OpenMeter offers none; a balance reflects processed events. A hard stop needs a hold or breaker in Robotelos and accepts overshoot. The first slices display only.
   - Customer provisioning and its reconciliation: an account without its customer is a visible, retried failure, not a silent gap.
   - The retention of the outbox (13 months, ADR 0004 pass).
6. **Invoices and payment go through an OpenMeter billing app, chosen after a check.** Stripe is used only if it is verified to work in the self-hosted build. Otherwise the external invoicing app is used with a provider port of our own (the earlier decision: provider-neutral port, Stripe first). Until the check, no slice depends on a payment provider.
7. **Order of slices.** Usage page with tenant allowances (grants set by a platform administrator); plan catalog; subscriptions and the tenant plan page; invoices; user balances; hard stop; FOCUS export. Each slice is its own pull request.
8. **A workspace has a kind, chosen when it is created** (owner decision 2026-12-04: both uses must be possible). It says who uses the workspace's agents, and so who is billed and metered below the account:
   - **Members** (B2B, the prototype mode `workplace`): the account is a department or a company and its members use agents built by their colleagues. The account is the customer of the platform. A member can get a budget (an entitlement) inside the account; members are never invoiced.
   - **Customers** (B2B2C, the prototype mode `publisher`): the members build agents that the tenant's own customers use, as with a consumer assistant. Customers (ADR 0036) are the customers of the tenant, with the tenant's own plans and subscriptions.
   - A workspace has one kind. A company that needs both creates two workspaces, as the prototype does (it names a hybrid workspace a non-goal). The field is `accounts.kind` (`members` or `customers`, default `members`, immutable by a trigger). It was first called `audience` and renamed on 2026-12-07, because audience already means the OAuth2 claim in this codebase. It is a parameter of account creation in the REST API (`CreateAccountRequest.kind`), the CLI (`account create --kind`), the MCP tool `create_account` and the console's create-project dialog, and every `Account` answer carries it. Not built: the enforcement (a customer cannot be admitted to a members workspace) and the kind in the platform administrator's account creation.
9. **Two billing levels, one OpenMeter.** Level 1: the platform bills the account (plan, subscription, invoice), in both kinds. Level 2: in a workspace of the kind customers the tenant bills its customers; Robotelos meters and tracks their plans, subscriptions and costs, and the tenant sees its own prices and its customers' consumption, never the platform's cost (prototype ADR-0047). The self-hosted OpenMeter API resolves every request into one default namespace (read in the source, `StaticNamespaceDecoder`), so both levels share one catalog and one customer list. Keys are therefore prefixed by owner (`acct:<id>`, `customer:<account>:<id>`, `member:<account>:<id>`, plans of a tenant `t:<account>:<key>`) and isolation is the control plane's. Who masters the level 2 catalog follows prototype ADR-0047: a tenant without its own business support system masters its plans in Robotelos; a tenant with one stays authoritative and Robotelos holds a bounded-lifetime reference and meters against it. The first is designed in the slices of point 7; the second is only named here.
10. **The operator of OpenMeter is the company that installs Robotelos** (owner decision 2026-12-04). It runs OpenMeter and its dependencies (Kafka, ClickHouse, PostgreSQL, and Redis and Svix as configured), decides central or per region, and owns the upgrades of a beta line. Robotelos delivers the requirements, the sink settings, the health checks and the upgrade notes. There is one OpenMeter per installation.

### Go SDK `metering` (2026-12-05)

Robotelos's own code reaches the meter through one Go package, `github.com/robotelos/robotelos/metering`, and not through OpenMeter's types. It holds the types (`Event`, `Plan`, `Subscription`, `Invoice`), the ports (`Meter`, `Catalog`, `SubscriptionStore`, `InvoiceStore`), the error kinds (`ErrNotFound`, `ErrInvalid`, `ErrConflict`, `ErrFailedPrecondition`, `ErrUnavailable`, `ErrRejected`, `ErrManagedByPlan`) and the keys of an account. It uses the standard library only, so the control plane, the data plane and an operator module can import it.

- **Adapter and fakes.** `metering/openmeter` implements every port over OpenMeter's HTTP API and is the only place that knows the wire format (decision 1). `metering/meteringtest` holds in-memory fakes that follow the rules the real service enforces (a managed entitlement refuses grants, a subscription cannot start next to a standalone entitlement), so the services are tested without a meter.
- **No generated client.** OpenMeter's own Go client is about 1.2 MB and follows the beta line. The adapter speaks the few endpoints it needs over `net/http`. A contract test (`-tags openmeter`) runs the adapter against the pinned meter in `deploy/dev/openmeter`, so a breaking release shows there and not in production.
- **Consequence.** A change of the meter's API touches the adapter. A different meter would implement the ports and leave the services unchanged. The services still use type aliases (`usage.`, `billing.`) that can be replaced by `metering.` references.

See `metering/README.md` for use and testing.

### Subscriptions (slice S3, verified on the pinned OpenMeter)

An account holds at most one subscription, to one version of a plan. The plan creates and manages the credit entitlement and its monthly grant. Three consequences follow from the meter and are not choices of Robotelos: an account cannot subscribe while it has a standalone entitlement (an administrator's allowance), so subscribing replaces that allowance with the plan's credits; an administrator cannot set or change an allowance for an account on a plan, and changes the plan instead; a subscription that was changed or cancelled at the end of the period stays usable until then. Only owners (`billing.manage`) change the plan; owners and maintainers (`billing.read`) see it.

## Consequences

- No rollups, allowance counters, balance arithmetic, plan versioning or invoice state machine to build or test in Robotelos. The Usage page figure is OpenMeter's entitlement value.
- Every install carries Kafka, ClickHouse and PostgreSQL for OpenMeter (and Redis and Svix as configured). The installing company operates them (point 10); the release line is beta with breaking changes, so the upgrade notes are part of each Robotelos release. This is the main cost.
- **Level 2 can be large.** A consumer-scale tenant has millions of customers. One OpenMeter customer per end customer, and a subscription and invoices for each, is **[unverified]** at that scale. If it does not hold, a customers workspace meters its customers in OpenMeter (meters and entitlements scale with events, not customers) and leaves their plans and invoices to the tenant's own system, as in the external business support system case of point 9.
- The reported shape of the prototype's design changes: **raw rows, not hourly sums**. OpenMeter is append-only with dedup on event id, so a late event cannot replace an hour. The earlier decision for hourly sums with a replace rule (design section 6, decision 6) does not carry over.
- **Re-rating is not free.** An event is immutable once accepted. A corrected multiplier applies to new events; correcting a past period needs compensating events, designed in its own task.
- The data protection position changes: a central OpenMeter holds account and user identifiers and counts of all tenants (no content). A per-region deployment is possible and costs more.
- The Usage page reads through the control plane, not from the control database; a control plane that cannot reach OpenMeter shows an error, not a stale figure.
- Credits are the unit for now (owner decision). Money enters with plans and invoices; the currency is decided with the plan catalog, and a customer bills in one currency.

## Alternatives considered

- **Build the ledger, rollups and allowances in Robotelos** (the first version of the detail document). Smaller footprint, no beta dependency, and the Usage page needs one table and an idempotent sum. Rejected by the owner for the billing half: plans, subscriptions and invoices would be built by us. Remains the fallback for the Usage page alone, and the outbox is common to both.
- **The data plane writes to OpenMeter directly.** Fewer moving parts, but it breaks ADR 0013 (the engine would depend on a service outside its fleet) and loses the outage safety of the outbox.
- **OpenMeter for billing only, a custom ledger for usage.** Two sources of truth for the same quantity; the allowance and the invoice would disagree. Rejected.

## Open points

Blocking Accepted:

1. **Level 2 scale and shape.** One customer, subscription and invoice per customer at consumer scale; and the tenant's payment provider (a customer pays the tenant, not the platform: a billing app and profile per tenant, **[unverified]**). The answer decides whether level 2 plans and invoices live in OpenMeter or in the tenant's own system.
2. **Stripe in the self-hosted build.** The code of the Stripe, sandbox and external invoicing apps is in the open-source repository (`openmeter/app/`, read 2026-12-04); the docs describe installing them through the cloud marketplace, and only external invoicing names a self-hosted route (the marketplace API). Install and test on a self-hosted instance (task U0.4).
3. **Throughput and latency on a production-shaped deployment** (several partitions, replicated ClickHouse, the real event mix); the spike was one node.
4. **The kind field:** name and place are decided (`accounts.kind`, point 8); the enforcement rule is open until customers are admitted (ADR 0036).

Closed by the owner on 2026-12-04: who operates OpenMeter (point 10) and, with it, central or per region (the operator's choice, one OpenMeter per installation); which user (both, by the kind of the workspace, point 8). The data protection officer still reviews what a central instance of an installation holds (account and user identifiers and counts, no content).

Not blocking, decided in tasks: hard stop or display only; the traffic class as meter filter or as features; compensating events for re-rating; what OpenMeter retention is configured for the 13-month rule; whether a tenant's plans are mastered in Robotelos or in its own system (point 9).
