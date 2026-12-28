# ADR 0061: A booking that the provider confirms later

- **Status:** Proposed, 2026-12-28. The owner chose decision 1 on 2026-12-28; decisions 2 to 5 are recommendations.
- **Implemented:** no.
- **Date:** 2026-12-28
- **Scope:** How the `goal_task` strategy represents an action whose provider takes a request now and answers it minutes or hours later.
  - Out of scope: a provider adapter; stopping a goal offering to cancel (robotelos/robotelos#1007, robotelos/robotelos#300).
- **Depends on:**
  - [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the ledger and the `UNKNOWN` outcome);
  - [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (an observation only wakes; watches);
  - [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md) (the booking as a thing, and the capability that ends it).
- **Evidence:** the code on `main` at e16f410, read on 2026-12-28, not run.

## Context

A booking is confirmed or it failed. `validResultFor` (`capabilities/reservation/provider.go`) accepts only `confirmed` (or `cancelled` for a cancel). `restaurant.reserve` promises `status = confirmed`, and a result that does not show the promise keeps no thing and no lasting effect (`engine/things.go`, `engine/effects.go`). Many restaurants answer later, so such an answer counts as an error, the outcome becomes unknown and the work stops.

## Decisions

### 1. "Requested" is a result of the step

The request is one Operation. It ends `SUCCEEDED` with `status = requested` and the provider's identifier. A capability declares which value of which output means requested, as it declares its promise today. For that value the engine keeps the thing and the lasting effect as it does for a confirmed one. The goal criteria that ask for a booking stay open: requested is not confirmed.

Steps that depend on the booking wait until it is confirmed.

- *Alternative:* a state of the Operation (`REQUESTED`), with the step open until the answer. Dependencies would need nothing new. Rejected: an open Operation holds a cancel back (`engine/resolve.go`, `engine/supersede.go`), which is right for seconds and wrong for hours, and the ledger would get a state that is neither known nor unknown.
- *Alternative:* a watch that the planner's model writes. Rejected: whether a booking is confirmed must not depend on the model remembering to ask.
- *Consequence:* the engine needs a wait it derives itself (decision 5).

### 2. A requested booking is a thing that can be cancelled

It has an identifier, so it is recorded and can be ended like a confirmed one. The cancel is a normal step and waits for a yes (robotelos/robotelos#874).

- *Alternative:* cancellable only once confirmed. Rejected: the person would watch a request they no longer want and could do nothing.
- *Consequence:* a provider that takes requests must accept a cancel of one. A refused cancel is told to the person and the wait goes on.

### 3. The cancel is sent at once and wins

A cancel that succeeded ends the thing and its wait. A confirmation that arrives after it starts nothing: no step, no successor. The provider contract requires that a successful cancel is final. A provider that reports the booking as confirmed afterwards breaks the contract; the engine records the report and tells the person once that the two disagree.

- *Alternative:* hold the cancel until the answer is there. Rejected: it can take hours, and the restaurant keeps a table for nobody.
- *Alternative:* ignore a late confirmation without a word. Rejected: the person would not learn that a table may still be held.

### 4. The wait has an end, and the person hears twice

The capability declares how long an answer may take. The wait ends at that time or at the time of the booking, whichever comes first. The person is told once that the booking was requested and is not confirmed yet, and once how it ended:

| Answer | What happens |
|---|---|
| confirmed | the step is done, its dependents run, the person is told as today |
| declined | as a refusal today: the next alternative may be tried, and it asks for its own yes |
| none in time | the goal is not achieved; the person is told that the request is still open and is offered to cancel it |

Nothing is cancelled and nothing is booked elsewhere without a yes.

- *Alternative:* cancel automatically when the time is up. Rejected: a cancel is an action and needs the person's yes.
- *Alternative:* wait until the time of the booking, without a limit of its own. Rejected: a person would learn too late that nobody answered.

### 5. A reading answers the request, not the observation

The provider's event names the booking's key, the key of the lasting effect. As ADR 0052 decision 2 says, it only wakes the run. The run then calls a capability that reads one booking (`restaurant.status`), and the reading decides. Without events the same capability is called once per period. The engine derives this wait from the capability's declaration, with the machinery of a watch: each reading is its own Operation, and the state comes from the ledger.

- *Alternative:* the event settles the request by its value. Rejected: a forged or replayed event would confirm a booking, and one fact would have two sources.
- *Alternative:* a callback that completes the original Operation by its idempotency key. Rejected: it needs the state rejected in decision 1.
- *Consequence:* a provider must offer the reading to declare `requested`. The same reading can later confirm a reported cancellation, which ADR 0052 decision 2 names as missing.

## What does not change

A request whose answer is lost is `UNKNOWN`. It is not sent again without evidence (ADR 0002). `requested` is a known answer of the provider, not a way to settle an unknown one.

## Slices, after acceptance

1. The provider contract and the declaration: `requested`, the reading of one booking, the maximum wait. Thing and effect are kept for a requested booking.
2. The derived wait: dependents wait, confirmed, declined, expired, with the two messages.
3. Cancel while requested, and a confirmation after a cancel.

Each gets an issue with a deterministic scenario (scripted model, real PostgreSQL, provider stub) and is built test first.
