# ADR 0061: A booking that the provider confirms later

- **Status:** Accepted, 2026-12-28. The owner chose decision 1, asked that a cancel is not assumed to succeed or to be free, and accepted decisions 1 to 5 as written.
- **Implemented:** slice 1 (robotelos/robotelos#1033): the declaration (`CapabilityDef.AnsweredLater`), the provider contract (`TakingRequests`, the statuses of `restaurant.status`), and a requested booking that is kept while what depends on it is not sent. Slice 2 (robotelos/robotelos#1034): the derived wait (`engine/later.go`; `AnsweredLater` also says how often the booking is read), confirmed, declined and no answer, and the two messages. No capability of the product catalog declares it yet: that needs a provider that takes requests and a reading that the planner is not shown. Slice 3, first part (robotelos/robotelos#1035): the three answers to a cancel (`cancel_requested` while the provider has not answered, a refusal as before), a booking that ends only when the cancel is accepted, the terms in the question (`Thing.CancelTerms`), and the offer to cancel when no answer came. A declined booking is kept as a thing that is undone, so nothing offers it. Second part: a booking that is cancelled while its answer is awaited is still read; a confirmation after the accepted cancel is told as possibly still standing, and nothing that depends on it is sent. A report about a booking whose goal was already reached and cancelled is not read back yet. Third part: a cancel refused while the booking was only requested is sent again once it is confirmed, under the same yes and only when the terms are equal to the ones asked with; otherwise nothing is sent and the person is told the terms (`engine/again.go`). Equal is stricter than "no worse": terms that became better ask again too, because a fee is text that code does not compare.
- **Date:** 2026-12-28
- **Scope:** How the `goal_task` strategy represents an action whose provider takes a request now and answers it minutes or hours later.
  - Out of scope: a provider adapter; stopping a goal offering to cancel (robotelos/robotelos#1007, robotelos/robotelos#300).
- **Depends on:**
  - [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the ledger and the `UNKNOWN` outcome);
  - [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (an observation only wakes; watches);
  - [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md) (the booking as a thing, and the capability that ends it).
- **Evidence:** the code on `main` at e16f410, read on 2026-12-28, not run.

## In short

**Problem.** Many restaurants take a request now and confirm it hours later. The engine knew only confirmed or failed, so such an answer counted as an error.

**Options.**

- A new state of the Operation
- A watch written by the model
- "Requested" as a result of the step (chosen)

**Decision.** A requested booking is kept, and what depends on it waits until it is confirmed. A cancel is a request too: the provider may accept it, answer later or refuse it, and it may cost money. The person's yes covers the terms they were told; if these become worse, they are asked again. A confirmation that arrives after a cancel is never ignored.

## Context

A booking is confirmed or it failed. `validResultFor` (`capabilities/reservation/provider.go`) accepts only `confirmed` (or `cancelled` for a cancel). `restaurant.reserve` promises `status = confirmed`, and a result that does not show the promise keeps no thing and no lasting effect (`engine/things.go`, `engine/effects.go`). Many restaurants answer later, so such an answer counts as an error, the outcome becomes unknown and the work stops.

## Decisions

### 1. "Requested" is a result of the step

The request is one Operation. It ends `SUCCEEDED` with `status = requested` and the provider's identifier. A capability declares which value of which output means requested, as it declares its promise today. For that value the engine keeps the thing and the lasting effect as it does for a confirmed one. The goal criteria that ask for a booking stay open: requested is not confirmed.

Steps that depend on the booking wait until it is confirmed.

- *Alternative:* a state of the Operation (`REQUESTED`), with the step open until the answer. Dependencies would need nothing new. Rejected: an open Operation holds a cancel back (`engine/resolve.go`, `engine/supersede.go`), which is right for seconds and wrong for hours, and the ledger would get a state that is neither known nor unknown.
- *Alternative:* a watch that the planner's model writes. Rejected: whether a booking is confirmed must not depend on the model remembering to ask.
- *Consequence:* the engine needs a wait it derives itself (decision 5).

### 2. A requested booking can be cancelled, and a cancel is a request too

It has an identifier, so it is recorded and can be ended like a confirmed one. There is no general rule that a cancel takes effect: the provider decides. A cancel answers like a booking, with one of three known results.

| Answer to the cancel | What it means | What the person hears |
|---|---|---|
| `cancelled` | the booking is gone | that it is cancelled, and what it cost if it cost anything |
| `requested` | the provider answers later (decision 5) | that the cancel is sent and not accepted yet, so the booking may still stand |
| `refused` | the booking stands, or the provider does not know it yet | that it was not cancelled, and the provider's reason |

The booking ends only on `cancelled`. Until then it is kept, watched, and counted as something the person may still have to attend or pay.

- *Alternative:* treat a sent cancel as done. Rejected: the restaurant may refuse it, and the person would be charged for a table they believe is gone.
- *Consequence:* a provider that declares `requested` for a booking must say which of the three answers its cancel can give.

### 3. The terms of a cancel belong to the booking, and the yes covers them

What a cancel costs, and until when it is free, differs between providers and between bookings. The provider returns these terms with the booking and with each reading of it; no rule in code assumes them. The question for the yes states them. A provider that cannot say what a cancel costs is said to the person as "cost unknown", never as free.

A yes covers the cancel at the terms it was asked with. A cancel is sent again only when both hold:

1. there is evidence that the first one had no effect, for example `refused` because the request was not processed yet, followed by a reading that says `confirmed`;
2. the terms are no worse than the ones the person said yes to.

It is then a new Operation, not a retry. If the terms became worse, the person is asked again. A cancel whose answer is lost is `UNKNOWN` and is not sent again without evidence (ADR 0002).

A confirmation that arrives after a cancel is never ignored. If the cancel is still open, or was refused as not known yet, the booking exists and the rule above applies. If the provider had answered `cancelled`, the two disagree; the person is told, and the booking is shown as possibly still standing. In both cases nothing new is booked.

- *Alternative:* "the cancel wins", with the late confirmation starting nothing. Rejected by the owner on 2026-12-28: the restaurant has to accept a cancel, and it may cost money.
- *Alternative:* ask again before every follow-up cancel. Rejected: the person has already decided, and waiting for a second yes can turn a free cancel into a paid one. Asking again is kept for worse terms.

### 4. The wait has an end, and the person hears twice

The capability declares how long an answer may take. The wait ends at that time or at the time of the booking, whichever comes first. The person is told once that the booking was requested and is not confirmed yet, and once how it ended:

| Answer | What happens |
|---|---|
| confirmed | the step is done, its dependents run, the person is told as today |
| declined | as a refusal today: the next alternative may be tried, and it asks for its own yes |
| none in time | the goal is not achieved; the person is told that the request is still open and is offered to cancel it, with the terms |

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

## Slices

1. The provider contract and the declaration: `requested`, the reading of one booking, the maximum wait. Thing and effect are kept for a requested booking.
2. The derived wait: dependents wait, confirmed, declined, expired, with the two messages.
3. Cancel: the three answers, the terms in the question, the follow-up cancel, and a confirmation after a cancel. The product has no cancel capability yet (`restaurant.cancel` exists for tests only).

Each gets an issue with a deterministic scenario (scripted model, real PostgreSQL, provider stub) and is built test first.
