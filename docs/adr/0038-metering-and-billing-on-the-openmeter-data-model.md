# ADR 0038: Metering, allowances and billing use OpenMeter's data model, and OpenMeter runs beside the control plane

- **Status:** Proposed, 2026-12-04 (owner direction of the same day). It becomes Accepted when the blocking open points at the end are answered.
- **Implemented:** no. Nothing of it is built. A spike on a laptop checked the API and the throughput of OpenMeter ([tenant-usage-spike-openmeter.md](../architecture/tenant-usage-spike-openmeter.md)); no Robotelos code uses it.
- **Date:** 2026-12-04
- **Scope:** Where tenant usage is measured, stored, rated and billed; which data model the usage, allowance and billing features follow; how usage reaches OpenMeter. Not the checkout page, the payment provider, tenant-to-party billing (B2B2C) or the FOCUS export, which are later slices.
- **Depends on:** ADR 0004 (retention), 0013 (two databases), 0036 (parties).
- **Detail:** [architecture/tenant-usage-and-billing.md](../architecture/tenant-usage-and-billing.md) (PLAN: slices, tasks, tests).

## Context

Robotelos has no usage, allowance, plan, subscription or invoice. The tenant Usage and Billing pages of masaic-saas must be migrated, and the owner does not want to build metering, rating, balances and invoicing inside Robotelos.

masaic-saas has a TM Forum shaped model of its own: a usage ledger with a unique `source_key` (ADR-0068 there), per-meter allowances (ADR-0045), allowance buckets with priority, validity and status (ADR-0050), exhaustion behaviour per product and meter (ADR-0046), and two levels (Masaic to tenant, tenant to party). Its tables map onto OpenMeter's entities nearly one to one (mapping in section 4 of the detail document).

OpenMeter (Apache-2.0, release line 1.0.0-beta) meters usage from CloudEvents, keeps customers, plans, subscriptions, entitlements with grants, and invoices, and can hand invoices to a billing app. It needs Kafka, ClickHouse and PostgreSQL (Redis optional, Svix for webhooks). The spike showed: dedup on source and event id works; one customer per subject; a balance per tenant and one per user need two customers and two events per call; a single node sustained about 700 events per second once the sink batches (`minCommitCount` 500, `maxCommitWait` 500 ms) and showed one event after 0.53 s.

## Decision

1. **One data model.** Robotelos adopts OpenMeter's entities and their names for usage and billing: Subject, Meter, Feature, Customer, Entitlement, Grant, Plan (with Phase and Rate card), Subscription and Invoice. Robotelos has its own Go types in its own packages (`controlplane/usage` first, a billing package later). OpenMeter's API types appear only in one adapter package, as Substrate's do (AGENTS.md).
2. **OpenMeter runs beside the control plane, and only the control plane talks to it.** The data plane never calls OpenMeter. ADR 0013 holds: usage reaches the control plane as data through the fleet agent. The control plane checks the caller's account on every read, because the OpenMeter API has no tenant isolation of its own.
3. **The data database keeps the durable record.** The data plane writes one `usage_events` row per model call at the telemetry seam, unique on a `source_key` of (turn, attempt, ordinal of the call in the attempt). The fleet agent reports rows with a per-fleet cursor. The control plane stores them in a small inbox, acknowledges, and a forwarder sends them to OpenMeter at least once, with event id equal to `source_key` and source `robotelos`. OpenMeter's dedup makes the replay safe. The inbox row is deleted after OpenMeter accepts it.
4. **Two events per call.** One for the tenant (subject `tenant:<account id>`), one for the user (subject `user:<id>`), because one subject belongs to one customer. The user event is added when the meaning of "user" is decided (open point 1); until then only the tenant event is sent.
5. **What stays Robotelos's.**
   - The credit multiplier catalog, applied by the forwarder before sending (`credits` is a field of the event).
   - The traffic class from the run's origin, as an event property (and whether it is a meter filter or a feature per class is decided in task U3.3).
   - A bucket status `suspended`, which is not exhausted (masaic-saas ADR-0050); OpenMeter has none.
   - The check before use (hard stop). OpenMeter offers none; a balance reflects processed events. A hard stop needs a hold or breaker in Robotelos and accepts overshoot. The first slices display only.
   - Customer provisioning and its reconciliation: an account without its customer is a visible, retried failure, not a silent gap.
   - The retention of the outbox (13 months, ADR 0004 pass).
6. **Invoices and payment go through an OpenMeter billing app, chosen after a check.** Stripe is used only if it is verified to work in the self-hosted build. Otherwise the external invoicing app is used with a provider port of our own (the earlier decision: provider-neutral port, Stripe first). Until the check, no slice depends on a payment provider.
7. **Order of slices.** Usage page with tenant allowances (grants set by a platform administrator); plan catalog; subscriptions and the tenant plan page; invoices; user balances; hard stop; FOCUS export. Each slice is its own pull request.

## Consequences

- No rollups, allowance counters, balance arithmetic, plan versioning or invoice state machine to build or test in Robotelos. The Usage page figure is OpenMeter's entitlement value.
- Every install carries Kafka, ClickHouse and PostgreSQL for OpenMeter (and Redis and Svix as configured). A person must own their operation and upgrades; the release line is beta with breaking changes. This is the main cost and is an open point.
- The reported shape of masaic-saas's design changes: **raw rows, not hourly sums**. OpenMeter is append-only with dedup on event id, so a late event cannot replace an hour. The earlier decision for hourly sums with a replace rule (design section 6, decision 6) does not carry over.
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

1. **Which user.** The workspace member who uses the playground, or the party who talks to an agent (ADR 0036)? The data plane knows the party, not the member. It decides what a user customer is.
2. **Stripe in the self-hosted build.** The docs describe the Stripe app and the installation through the cloud app marketplace; only external invoicing names a self-hosted route (the marketplace API). Install and test on a self-hosted instance.
3. **Operations.** Who runs Kafka, ClickHouse and PostgreSQL per install, and the upgrade path of a beta line.
4. **Central or per region,** and the data protection officer's view of a central instance.
5. **Throughput and latency on a production-shaped deployment** (several partitions, replicated ClickHouse, the real event mix); the spike was one node.

Not blocking, decided in tasks: hard stop or display only; the traffic class as meter filter or as features; compensating events for re-rating; what OpenMeter retention is configured for the 13-month rule; whether the tenant-to-party level (B2B2C) runs in a second OpenMeter namespace or later.
