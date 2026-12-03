<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Tenant usage: OpenMeter spike, results

> Status: PLAN | 2026-12-03 | Run on a laptop with the OpenMeter quickstart (Docker Compose, `ghcr.io/openmeterio/openmeter:latest` of 2026-12-03, Kafka, ClickHouse, PostgreSQL, Redis, Svix, a single node each). It shows what the API does, not how it performs in production. The stack was removed afterwards.

The owner wants to integrate OpenMeter instead of building the usage ledger, rating, allowances and balances in Robotelos, and wants a balance and a bill **per tenant and per user**. This spike tested the questions that decide that.

## 1. Results

| Question | Result |
|---|---|
| Is it open source? | Apache-2.0 (README and LICENSE). |
| Does it need ClickHouse and Kafka? | Yes. The quickstart config has `ingest.kafka` and `aggregation.clickhouse`; no alternative store is configurable. |
| Dedup by source and event id | **Works.** The same event sent twice counted once (sum 120, count 1). The quickstart enables it with Redis. |
| Two meters on one event type | **Both receive the event.** A SUM and a COUNT meter on `llm.tenant` both counted it. |
| A balance per tenant and per user | **Works with two customers.** `tenant-acme` and `user-alice` each hold an entitlement, a grant and their own balance. Bob's balance did not move when Alice used tokens. |
| One subject on two customers | **Refused** (409, "usage attribution keys are already in use"). So one event cannot count against a tenant and a user. |
| One event against two balances | **Not possible.** The model call emits **two events** (type `llm.tenant` with the tenant as subject, type `llm.user` with the user as subject), each with its own id. |
| Second entitlement of a feature for one customer | Refused (409). |
| Exhausted allowance | `balance` 0, `overage` 100, `usage` 400 for a grant of 300. A hard limit is `isSoftLimit: false`; this spike only read the numbers and did not test what happens to a later call. |
| Event for a subject with no customer | Accepted (204), no error. It is not attributed to anyone. |
| Batch ingest | `POST /api/v1/events` with `application/cloudevents-batch+json` answered 204; the sink counted the five events. |
| Latency, idle system | Balance changed **0.26 s** (tenant) and **0.71 s** (user) after the post. |
| Throughput, quickstart settings | The quickstart sets `sink.minCommitCount: 1`, so the sink commits every event on its own: **2 to 3 events per second** (100 events took 37 to 50 s; 300 events took 45 s). No event was lost or counted twice (final usage 425 = 120 + 5 + 300). |
| Throughput, batched sink | With `minCommitCount: 500` and `maxCommitWait: 2s` (the code defaults): 1,000 single posts visible in 1.5 s; 5,000 events in batches of 100 visible in 5.1 s (**about 975 per second**). A burst of 100 became visible after 1.2 to 2.2 s, the commit wait. |
| Throughput, `maxCommitWait: 500ms` | One event became visible after **0.53 s**, five times in a row. 20,000 events in batches of 100 were accepted in 0.85 s and all visible after 29 s (**about 690 per second sustained**). |
| Balance under load | 5,000 events (value 2 each) against an entitlement: usage 10,000 and balance 990,000 exact, 4.7 s after the first post (2 s commit wait). The balance worker kept up. |
| Subject-level entitlements | The v1 routes (`/api/v1/subjects/{subject}/entitlements`) exist and are deprecated. Entitlements are per customer (`/api/v2/customers/{customer}/entitlements`). |
| Billing in the open-source build | `credits.enabled` is on in the quickstart; billing profiles, apps and plans exist as APIs. Only a **sandbox** app is installed (it can invoice, calculate tax and "collect payment" without a real provider). Whether the Stripe app is in this build was not tested. |

## 2. What this means

- **Per-tenant and per-user balances and bills are possible**, as two customers per call. A tenant customer is created with the account; a user customer per user. Both are objects Robotelos must create and keep in step with its own accounts and users (a failure to create one must be visible and retried).
- **There is no check-before-use.** A balance reflects processed events. A caller who must stop at the limit has to read `value` before the call and accept that in-flight calls overshoot. For a display and a soft limit this is fine.
- **The slow drain was the quickstart's setting, not OpenMeter.** `sink.minCommitCount: 1` commits each event separately. With batching (`minCommitCount: 500`, `maxCommitWait: 500ms`) the same single-node laptop stack sustained about 700 events per second and showed one event after 0.53 s. The price of batching is that a quiet period shows an event only after the commit wait, so `maxCommitWait` is the latency a user sees on the Usage page. At two events per model call this is about 350 model calls per second on one node, far above what one fleet's models can do; the production numbers must still be measured on a real deployment (several nodes, real Kafka, ClickHouse with its own disk).
- **A test trap that is also a property:** two events with the same source and id inside the dedup window count once, even when sent minutes apart. The `source_key` must therefore be unique per call, and a retry of the same call must reuse it.
- **Credits per model are not solved by OpenMeter alone.** A meter sums an event field. A weighting by model (our credit multipliers) must be applied before sending (the forwarder puts `credits` in the event) or modelled as one meter or feature per model group. The first keeps a small catalog in Robotelos.
- **Tenant isolation is ours.** The self-hosted API needs no key and has no per-tenant authorization. Only the control plane may call it, and every read through the `Usage` service checks the caller's account before it asks for that customer.

## 3. The integration this suggests

```
model call  ->  usage_events (data database, outbox, unique source_key)
            ->  fleet agent reports (cursor, idempotent)
            ->  control plane forwarder  ->  OpenMeter  (event id = source_key, source = "robotelos",
                                                         two events: tenant:<account_id>, user:<user_id>)
Usage page / MCP / CLI  ->  Usage service (checks the account)  ->  OpenMeter value and meter query
```

- The data plane never talks to OpenMeter (ADR 0013 holds: it is a control-plane side service fed by reports).
- The outbox stays: it is the durable record, it survives an OpenMeter outage, and the forwarder replays it. OpenMeter's dedup on source and id makes the replay safe.
- What we do not build: rollups, allowance buckets, balance computation, plans, invoices, and (if the Stripe app is open source) the payment provider port.
- What we still build: the seam writer, the origin in the context, the report path, the forwarder with retry and a visible backlog, customer provisioning, the `Usage` service and its surfaces, retention of the outbox.

## 4. Open questions

1. **Which user?** "User" can be the workspace member who uses the playground, or the end user who talks to an agent (a conversation participant). The data plane knows the participant, not the member. The answer decides what a user customer is.
2. **Where does OpenMeter run?** One central instance for the control plane, or one per region. A central instance holds usage of all tenants; this needs an ADR about data protection (it holds account and user identifiers, no content).
3. **Throughput.** Answered for one node: set `sink.minCommitCount` to 500 and `maxCommitWait` to 500 ms or less. Still to measure on a production-shaped deployment (several Kafka partitions, replicated ClickHouse) and with the forwarder's real event mix.
4. **Stripe.** Check whether the Stripe app, Stripe invoicing and checkout are in the open-source build or only in Konnect.
5. **Hard stop.** Decide whether a call must be refused at the limit (needs a pre-check and accepts overshoot) or only displayed.
6. **Operations.** Kafka, ClickHouse and PostgreSQL per install, a beta release line with breaking changes, and an upgrade path must be accepted by whoever runs the platform.
7. **Licence of the images.** Apache-2.0 for OpenMeter itself; the third-party images (Kafka, ClickHouse, Redis, PostgreSQL, Svix) need the dependency licence check of `scripts/dependency-licenses.ps1` before they ship.
