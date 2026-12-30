# ADR 0042: An allowance is per feature, exhaustion is a behaviour of the plan, and a turn is admitted against a lease with a buffer

- **Status:** Proposed, 2026-12-07 (owner direction of the same day). It becomes Accepted when the open points at the end are answered.
- **Implemented:** no. Nothing in this ADR is built. The hard stop of slice S6 exists and covers only suspensions and member budgets (see Context).
- **Date:** 2026-12-07
- **Scope:** What an exhausted allowance does; at which points a model call, a tool call or a voice call is checked against it; how a whole turn is covered before it starts; the buffer. Not the plan catalog, the invoice or the FOCUS export (ADR 0041), and not tenant-to-customer quotas (slice S5).
- **Depends on:** ADR 0041 (OpenMeter's data model; the data plane never calls OpenMeter), ADR 0013 (two databases).
- **Prior art:** the prototype, ADRs 0045 to 0050 (allowance per unit, exhaustion per billing product, one shape at both levels, buckets) and its lease (`allowance-lease.ts`, the CCS authorization loop). This ADR takes the concepts and states them in OpenMeter's words, as ADR 0041 requires. It does not take the prototype's TM Forum vocabulary.

## In short

**Problem.** A used-up allowance stopped nothing. The check ran before each model call only, so a turn could be refused halfway, and turns that started together all saw the same balance.

**Decision.** Each feature, such as AI credits or voice minutes, has an allowance of its own. The plan says what happens when it is used up: block, or bill the overage (the default). A turn starts only if the balance, less what other running turns hold, covers the most it can cost plus a buffer. A turn that was admitted finishes; only a suspension or a member's used-up budget interrupts it.

## Terminology

OpenMeter's words, as in ADR 0041: **feature** (a metered quantity: `ai_credits`, `voice_minutes`), **entitlement** (an account's right to a feature), **grant** (an amount of an entitlement with a priority, a start, an expiry and a reset). The prototype calls a grant a **bucket**; the two are the same idea here. A **lease** is new and is Robotelos's own: a quantity of an allowance that the control plane lends to a data plane for turns that are about to run.

## Context

The hard stop of S6 refuses a model call when the account is suspended or a member used up the budget an owner set. It reads a table in the data plane's memory, which the control plane fills from the meter every few seconds. Three gaps follow.

1. An allowance that is used up does not stop anything. `ReasonAllowance` exists in `protocol/usage` and nothing sets it. The default of ADR 0041 is to bill overage, and "block on exhaustion" needs a setting that does not exist.
2. The check runs before each model call only. A turn that has started can be refused halfway, and a tool call or a voice call is not checked at all.
3. The state is a snapshot. Ten turns that start together all see the same balance. The gate fails open when the state is old.

The prototype met the same problem and answered it in two layers. A breaker reads the ledger before a turn, a paid tool call and a voice preface. A quota gate reads a rollup, and a lease (designed on the credit-control loop of the CCS reference architecture) was built to lend units to the runtime for the length of a turn or a call. In the prototype the lease is written and tested but not yet switched on, because its reservation key needed values only the server knows.

## Decision

1. **An allowance is per feature.** `ai_credits` and `voice_minutes` have separate entitlements and are enforced separately. There is no single pot that voice and text both draw from (prototype ADR 0045: "Free gets 100 voice minutes" cannot be said with one pot). The physical quantity a rate prices (a second) and the feature an allowance is counted in (minutes) stay two things.

2. **An allowance is an entitlement with grants.** A plan's monthly allowance, an administrator's allowance and a top-up are grants: each has an amount, a priority, a start, an expiry and, for the plan's, a monthly reset. Grants burn down in priority order. Robotelos adds no status vocabulary of its own for them. Four "off" states stay apart because they recover differently and are said differently to the customer:

   | What happened | Where it lives | Recovers |
   |---|---|---|
   | the account is suspended | `usage_suspensions` | when an administrator lifts it |
   | a member used up the budget an owner set | member budget | when the owner changes it or the period ends |
   | the allowance is used up | the entitlement, with the plan's behaviour (point 3) | at the reset, or with a top-up grant |
   | spending too fast right now | the breaker (a later slice) | after a cooldown |

3. **Exhaustion is a behaviour of the plan, per feature.** Two values now: `block` (the entitlement is a hard limit) and `bill_overage` (a soft limit, the usage beyond the grant is invoiced at the plan's price). The default is `bill_overage`, so nothing changes until a plan says `block`; a free plan will say it. The setting lives on the plan's rate card for the feature, which is where OpenMeter keeps it. It resolves as account override, then plan, then default. The prototype's `degrade` (a cheaper model) and `alert` are not adopted: `degrade` needs a substitution policy and a way to tell the caller, which is a feature of its own.

   A refusal carries a machine code (`allowance_exhausted`), the feature, the time the allowance resets, and no wording; the channel decides the sentence.

4. **A turn is admitted before it starts, against a lease.**
   - The control plane publishes, per account and feature, the balance and the behaviour, next to the suspensions and the blocked members it publishes now.
   - Before a turn the data plane computes a **bound** for it: the most steps the agent's profile allows, each with its largest output and the context budget, priced by the credit multiplier catalog. It admits the turn when `balance - open leases of this account >= bound + buffer`. It then holds a lease of `bound` for the turn.
   - Leases are released when the turn's usage rows are written (the row carries the turn's identity), and a lease that is never released expires with the turn. Concurrent turns of one account see each other's leases, so they cannot all pass on one balance.
   - An admitted turn finishes. It may spend into the buffer. Only a stop that cannot wait, a suspension or a member's exhausted budget, interrupts it, at its next model call, as today.
   - `bill_overage` never refuses. It records, so the invoice and the Usage page stay right.

5. **Every paid path asks the same question.** The model call keeps its per-call check as a backstop (a stop that arrives during a turn). A paid tool call and a voice call use the same lease:
   - A voice call needs a lease in minutes before it starts and takes a new one for each segment row of ADR 0041's voice minutes. When the next lease cannot be taken, the call ends after a spoken notice, not in the middle of a sentence.
   - The voice gateway reads the same limit state; it does not ask the meter.

6. **The buffer is a setting of the plan, in the feature's own unit,** with a floor of the bound of one turn. Its purpose is stated here so it is not mistaken for a safety margin of the meter: it pays for what the estimate gets wrong and for the time between the meter and the data plane.

7. **What the check promises.** A refusal at admission is exact against the published balance. After admission, overshoot is bounded by the buffer plus the usage that reached the meter after the state was published. A state older than its bound is not trusted in either direction: the call runs and an operator is alerted (the posture of S6). `block` is therefore "the allowance plus the buffer plus the lag", and the Usage page and the docs say so.

## What is not adopted from the prototype

- Its TM Forum vocabulary and wire (bucket states `pending | active | spent | suspended | expired`, `usage_targets[]`, TMF677). A traffic class as a target of a grant stays the open question U3.3 of the plan (a meter filter or a feature per class).
- Quotas of the tenant's own customers (its ADR 0047 and 0048), which belong to slice S5 and to the account's `customers` kind.
- A second catalog. The plan catalog stays OpenMeter's.

## Consequences

- The limit state grows from "who is stopped" to "what is left and what happens at zero", for every account. It stays one small table, and the data plane still never asks the meter.
- A turn near the limit may be refused although it would have fitted: the bound is an upper estimate. Narrowing it with an agent's own history is a later refinement.
- With several data planes (fleets) serving one account, leases are local to a plane. The overshoot bound then grows by one bound per plane. See the open points.
- The voice gateway gains a read of the limit state and a lease. The segment rows of S8 (ADR 0041) are the cadence of its renewals.

## Open points

1. **The form of the buffer:** a number of the feature's unit, a share of the allowance, or the bound of one more turn. Owner decision.
2. **A lease across fleets:** local to a plane with a larger overshoot, or split by the control plane per fleet. The second is exact and needs the control plane to know the planes' load.
3. **OpenMeter's hard limit on the pinned version:** whether a hard-limit entitlement refuses or only reports, and how long after an event the balance moves. To be measured in the live check of U0.13 before the setting of point 3 is built.
4. **The source of the bound:** the profile's maxima only, or the agent's observed p95 of a turn.
5. **What a customer is told at a call that ends for lack of allowance**, and in which language; the channel decides.

## Verification

Each point is a slice with a failing test first: the published balance and behaviour with a fake meter; admission with concurrent turns of one account (they cannot all pass); the release of a lease by the usage row and by expiry; a refusal that names the feature and the reset; a voice call that ends gracefully when the lease cannot be renewed; a stale state that fails open and is counted. The live check of open point 3 runs against the pinned OpenMeter before slice S9 starts.
