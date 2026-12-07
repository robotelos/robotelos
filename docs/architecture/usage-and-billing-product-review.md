<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Usage and billing: product review

> Status: PLAN | 2026-12-07 | A product owner's review of [tenant-usage-and-billing-plan.md](tenant-usage-and-billing-plan.md) (slices S1 to S9), [allowance-admission-plan.md](allowance-admission-plan.md), [allowance-admission-issues.md](allowance-admission-issues.md), [ADR 0041](../adr/0041-metering-and-billing-on-the-openmeter-data-model.md), [ADR 0042](../adr/0042-allowance-exhaustion-and-turn-admission-against-a-lease.md) and [ADR 0036](../adr/0036-customer-access-to-agents.md), against the code of this worktree (branch `feat/tenant-usage-and-billing`, commit `bacd29cb`) and the pinned OpenMeter (revision `f1bb3f1a23304851d8f9ef28ec802f8c971e6e3a`, image digest `sha256:e36621b0…`, `deploy/dev/openmeter/docker-compose.yaml`). Nothing was run except the document checks. It decides nothing: every product choice below is an open decision with a recommendation for the owner. The edits it caused are listed at the end.

Labels for OpenMeter claims: **VERIFIED** (source at the pinned revision or the documentation, cited), **UNVERIFIED** (not read or not measured), **NOT PROVIDED** (looked for and not found; Robotelos or another system must provide it).

## Product review of 2026-12-07: main gaps

In order of the harm they can do to a customer or to revenue.

1. **Included credits may be invoiced (billing correctness).** A plan's credits are one usage-based rate card with a unit price (`CreditPrice`) and an entitlement template whose `issueAfterReset` is the included credits (`metering/openmeter/plans.go:80-86`). OpenMeter models "the first N units are free" on the invoice through a **usage discount** or a zero-priced first tier, not through the entitlement's grant (openmeter.io/docs/product-catalog/pricing-models, read 2026-12-07). No source or page read says that a grant reduces the invoiced quantity. If it does not, an account on a plan with 1,000 included credits and a price per credit pays for all 1,200 credits it used, not for 200. ADR 0042 point 3 (`bill_overage`: "the usage beyond the grant is invoiced") and the S2 status row both assume the opposite; the S2 row already marks it unverified. Nothing must be invoiced for real before this is measured (new U11, Q18).
2. **There are three exhaustion behaviours in effect and only two are named.** A plan without a credit price bills nothing beyond its allowance (`metering/billing.go:35-37`): with `bill_overage` as the default (ADR 0042 point 3) that is free, unlimited use, not "billed overage". Separately, `preserveOverageAtReset` defaults to false in OpenMeter, so usage beyond the grant is forgiven at the reset (VERIFIED: `openmeter/entitlement/metered/entitlement.go:45-46`; documentation of entitlements), which decides whether a `block` plan's overshoot (buffer plus lag) is ever charged or carried (Q19).
3. **B2B2C rules conflict between two ADRs and no slice owns end-customer limits.** ADR 0036 decision 10 (agreed 2026-11-30) says "No billing of end customers", limits per customer per day (model cost, voice minutes), and "work waits and does not fail silently". ADR 0041 point 9 (Proposed 2026-12-04) has the tenant bill its customers with Robotelos tracking their plans, subscriptions and costs in OpenMeter; ADR 0042 refuses instead of waiting and leaves customer quotas to S5; S5 in the plan carries customer plans and subscriptions but not the per-customer limits of ADR 0036. Customers themselves are not built (ADR 0036: "Nothing of it is built"). The owner must say whether level 2 is "meter and limit only" or "meter, limit and bill", and which slice enforces per-customer limits (C18, Q20, Q21).
4. **What an end customer is told when the tenant runs out is undefined.** ADR 0042's refusal carries the feature and the reset time of the **account**. In a `customers` workspace the person who is refused is the tenant's customer; telling that person when the tenant's platform allowance resets discloses the tenant's commercial state and invites support calls to the wrong party. Nothing distinguishes "your own quota" from "the service provider's allowance" (O10, Q22).
5. **No one is told before the stop.** There is no threshold notice (for example at 80 % and 100 % of an allowance or a member budget) to an owner, a member or the platform operator; the only signals are the Usage page and operator alerts. OpenMeter has balance-threshold and reset notification events (VERIFIED in source: `openmeter/notification/event.go:16-21`), delivered through webhooks; the webhook service (Svix, ADR 0041 context) is not in the pinned stack (VERIFIED: the compose file runs OpenMeter, Kafka, ClickHouse and PostgreSQL only). A `block` plan without a warning is the most likely cause of customer complaints (Q23).
6. **Lifecycle holes around money.** Not covered in any slice: a trial (a plan phase or a time-limited grant); an invoice that is not paid (OpenMeter has `overdue` and `uncollectible` invoice states, VERIFIED in `openmeter/billing/stdinvoice.go:35-38`, and nothing in Robotelos reacts to them: who suspends, after how long); an account that is closed (its subscription, entitlement and customer; C16 covers only usage rows); moving existing subscribers to a new plan version (S3 lists "migrate version" as a first task and its status row does not say it is built); a bought top-up (on a plan-managed entitlement a manual grant is refused, S3 finding; OpenMeter has add-ons in source, VERIFIED `openmeter/productcatalog/addon.go`, `openmeter/subscription/addon/`, use on the self-hosted API UNVERIFIED), and a top-up's invoice line (a grant is not billed: whoever sells it must invoice it); refunds and credit notes (NOT PROVIDED by anything read) (Q24 to Q26, O6).
7. **No single statement of who owns what.** Responsibilities are scattered over ADR 0041 point 5, the plan's corrections and the S3 findings. The sharpest case: for an account on a plan, the behaviour at zero is stored twice, as `isSoftLimit` on the plan's rate card in OpenMeter and as the account override in Robotelos (ADR 0042 point 3), and OpenMeter's `hasAccess` (balance above zero unless soft, VERIFIED `openmeter/entitlement/metered/connector.go:60-66`) can therefore disagree with what Robotelos enforces. The plan says Robotelos decides (allowance-admission-plan section 2.3) but no document says that OpenMeter's `hasAccess` is never used for admission. Added as a boundary table (plan section 9.1).
8. **Member budgets are not what the ADR says they are.** ADR 0041 point 8 and design section 4 call a member's budget "an entitlement". What is built is a Robotelos table (`usage_member_budgets`) compared with a meter query grouped by the `user` field, always blocking, over the account entitlement's period (`runtime/internal/controlplane/usage/members.go:25-35`, `:205-220`). Consequences that no document states: a member budget has no grant, priority or reset of its own; it ends when the account's period ends; and an account without an entitlement reads as "no usage", so its member budgets cannot block (C19).
9. **Feature access (boolean and static entitlements) is out of every slice.** The platform sells only metered quantities (`ai_credits`, `voice_minutes`). "Voice only on paid plans", "premium models", "at most N agents" or "MCP servers on Business" have no home, although OpenMeter offers boolean and static entitlements on a rate card (VERIFIED: entitlement documentation; `openmeter/productcatalog/entitlement.go`). This is a scope decision, not a defect (Q27).
10. **Stale and contradictory statements in the documents.** ADR 0041 point 3 still says "per-fleet cursor" and "the inbox row is deleted after OpenMeter accepts it" (superseded by C3 and C4); the S9 plan (sections 1.2 and 1.4) and issue 3 still describe voice segment rows as missing although commit `66a3110b` built them; the S1 status row M3 says the meter "does not yet filter test traffic out of the allowance", which Q15 (revised) makes the intended behaviour; the plan's index line says S1 to S8; no S9 row in the definition of done or the first-tasks table; the documentation index links ADR 0036 under a file name that does not exist (`0036-party-access-to-agents.md`) (C20, C21).
11. **Issue drafts lack positive and actor-specific acceptance.** Issue 10 has only refusals and no "enough balance is admitted" case; issue 7 does not assert the cancelled-account decision (O7); no issue asserts what a member, an end customer or a voice caller sees; issue 16 renders `allowance_exhausted` only, while the S6 gap "showing the blocked state to the member who is refused" (`suspended`, `member_budget`) is owned by no issue; the `shadow` mode has no exit criterion (what numbers allow `enforce`).

## Capabilities checked against OpenMeter

| Capability | Label | Evidence |
|---|---|---|
| Metered, static and boolean entitlements | VERIFIED | openmeter.io/docs/billing/entitlements/entitlement (read 2026-12-07) |
| Hard limit: `hasAccess` is `balance > 0` unless `isSoftLimit` | VERIFIED | `openmeter/entitlement/metered/connector.go:60-66`, `entitlement.go:31-33` at the pinned revision |
| Ingest does not consult entitlements (events at a hard limit are still accepted) | VERIFIED in source, UNVERIFIED on the wire | `openmeter/ingest/service.go` has no reference to entitlements; A0.1 measures the HTTP answer |
| OpenMeter refuses or blocks anything at a hard limit | NOT PROVIDED | the limit is a value to read; enforcement is the caller's (ADR 0041 point 5) |
| Grant burn-down order: lower priority number first, then nearest expiry, then oldest | VERIFIED | openmeter.io/docs/billing/entitlements/grant (read 2026-12-07) |
| Grant rollover (`minRolloverAmount`, `maxRolloverAmount`), recurrence, void | VERIFIED | same page |
| Grant effective before the current period is refused | VERIFIED (measured) | spike document section 5 |
| Overage carried at reset only with `preserveOverageAtReset` (default false) | VERIFIED | `entitlement.go:45-46`; entitlement documentation |
| Usage aggregated at one-minute granularity; current value "real time" | VERIFIED (documentation) | entitlement documentation; lag on our stack measured only for one event (about 3 s) and bursts (minutes); A0.1 |
| Rate card carries `metadata` and an `entitlementTemplate` with `isSoftLimit`, `issueAfterReset`, `preserveOverageAtReset`, `usagePeriod` | VERIFIED in source | `openmeter/productcatalog/ratecard.go:81-93`, `entitlement.go:257-272`; round trip through the API is A0.1 (U6) |
| Included usage on the invoice through a usage discount or a free tier | VERIFIED (documentation) | openmeter.io/docs/product-catalog/pricing-models |
| An entitlement grant reduces the invoiced quantity | UNVERIFIED | not stated anywhere read; U11 |
| Add-ons on plans and subscriptions | VERIFIED in source, UNVERIFIED on the self-hosted API | `openmeter/productcatalog/addon.go`, `openmeter/subscription/addon/` |
| One customer holds several subject keys | VERIFIED in source | `openmeter/customer/customer.go:45`, `UsageAttribution.SubjectKeys` |
| Tenant isolation inside one installation | NOT PROVIDED | one default namespace (ADR 0041 point 9, read in source) |
| Invoice states gathering, draft (with manual approval), issuing, issued, payment processing, overdue, paid, uncollectible, voided | VERIFIED in source | `openmeter/billing/stdinvoice.go:29-73`; billing profile `autoAdvance`, `draftPeriod`, `dueAfter` in `openmeter/billing/profile.go:79-82` |
| Sandbox, Stripe and custom invoicing apps | VERIFIED in source | `openmeter/app/{sandbox,stripe,custominvoicing}`; Stripe on self-hosted UNVERIFIED (U0.4, Q8) |
| Balance-threshold, reset and invoice notification events | VERIFIED in source | `openmeter/notification/event.go:16-21`; delivery needs the webhook service, not in the pinned stack |
| Dunning, collection, refunds, credit notes, tax calculation | NOT PROVIDED by anything read | the billing app (Stripe) or the operator's own system; Q9, Q25 |
| Trials | UNVERIFIED | a first plan phase with a zero price is the likely model; not read |
| A billing profile and payment app per tenant (level 2) | UNVERIFIED | ADR 0041 open point 1 |

## Changes of this review

| # | File | Section | Change |
|---|---|---|---|
| 1 | `docs/architecture/usage-and-billing-product-review.md` | new | this review |
| 2 | `docs/README.md` | architecture table; ADR table; concept table | row for this review; the plan line says S1 to S9; ADR 0036 linked under its real file name (two rows) |
| 3 | `docs/architecture/tenant-usage-and-billing-plan.md` | 1. Corrections | C18 to C21 |
| 4 | same | status row M3 | test traffic counting is the intended behaviour (Q15) |
| 5 | same | 2. Scope and slices, first-tasks table | S9 row pointing to the S9 plan; S5 gating names Q20 and Q21 |
| 6 | same | 7. Definition of done | S4 acceptance on included credits (U11); S5 acceptance on customer behaviour; S9 row |
| 7 | same | 8. Decisions | Q18 to Q27 with recommendations |
| 8 | same | new 9 | responsibility boundary (platform, OpenMeter, billing app, tenant's system); lifecycle; behaviour per actor (operator, B2B tenant, member, B2B2C tenant, end customer); glossary |
| 9 | `docs/architecture/allowance-admission-plan.md` | 1.2, 1.4 | voice segment rows marked built (66a3110b) |
| 10 | same | 2.1 Words | the authority for the behaviour; `hasAccess` is not used |
| 11 | same | new 2.19 | who is refused and what each actor sees |
| 12 | same | 5. Matrix | rows for the end customer, the member, the overshoot at reset, the positive admission and the `shadow` exit |
| 13 | same | 6.2 | U1, U5, U6 updated with the source and documentation read; U11 and U12 added |
| 14 | same | 6.3 | exit criterion of `shadow` |
| 15 | same | 6.5 | O10 to O13 |
| 16 | `docs/architecture/allowance-admission-issues.md` | intro | product notes: actors and cross-cutting acceptance |
| 17 | same | issues 1, 2, 3, 4, 7, 10, 16 | U11 and U12 in issue 1; O10 to O13 in issue 2; issue 3's stale "today"; issue 4 refuses `bill_overage` without a price pending Q19; issue 7 asserts O7; issue 10 positive case and B2B2C detail; issue 16 scope flag and end-customer case |
