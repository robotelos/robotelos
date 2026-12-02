---
title: "Undo is a new action"
description: "An agent cannot roll back a reservation. It can only ask for a new action that offsets the old one, so the order of the plan matters."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Durable execution · part 3"
  mascot: "boxes"
  read_next:
    - { label: "The old worker is still running", url: "blog/fence-the-old-worker/" }
    - { label: "Read about approvals", url: "docs/concepts/approvals/" }
    - { label: "Start from the first article", url: "blog/outlive-the-process/" }
---

You switch to German food after the Piazza Verde table is confirmed. Or you decide to walk the fourteen minutes and ask the concierge to cancel the taxi.

In a database, you would roll back. Here there is nothing to roll back. The restaurant made the reservation in its own system, and the taxi operator holds its own booking. The concierge can only ask for a new action that offsets the old one.

## Sagas, and the word that matters

The idea is old. In 1987 Hector Garcia-Molina and Kenneth Salem proposed writing a long-lived database transaction as a saga: a sequence of smaller transactions, each paired with a compensating transaction that undoes it from a semantic point of view.

The important word is *semantic*. A compensation does not restore the world to how it was. It produces a new state that the parties accept as close enough. Cancelling the table does not make it as if you never booked. It leaves a cancelled booking, and sometimes a fee.

## Not everything can be offset

For the evening, the differences are stark.

| Effect | Can it be offset? | What offsetting costs or leaves behind |
|---|---|---|
| Quote or availability lookup | Nothing to offset | Nothing |
| Taxi booked for 6:40 | Usually, by cancelling | A cancellation fee, or a refusal after the operator's cut-off |
| Table at Piazza Verde | Usually, by cancelling | A late-cancellation fee at some restaurants, and a record that you booked and cancelled |
| Voice message to Maria | No | Only a second message correcting the first, and Maria may already be on her way |

A compensating action is itself an action. It can fail, as when the taxi operator refuses a cancellation after its cut-off. It can cost money, and a fee you have not seen is a decision you have not made. It can be impossible, as with Maria. And other people may act on the intermediate state: if Maria has set off for the restaurant, cancelling the table does not bring her home.

## Two ways to live with this

The first way is to compensate well. A cancellation is a request of its own, so it follows every rule from the previous article. It gets its own operation key, it can end unknown just as the booking did, and the concierge must look for evidence of the outcome before it says the taxi is cancelled. If a fee is involved, the cancellation may need its own Approve button.

The second way is to need compensation less.

{{< diagram name="compensation-order" caption="Steps that nobody can take back go after the steps that might still fail." >}}

Put the steps nobody can take back after the steps that might still fail. Ask for approval before effects that carry fees. Prefer providers that offer a tentative hold. This is why the concierge in the first article held Maria's message until the table was confirmed. The taxi does not wait, because a taxi can be cancelled. The message does wait, because a message cannot.

If I had to keep one lesson from the saga idea for people designing agents, it would be this ordering rule.

## Stopping is not cancelling

Suppose you say, "Forget dinner, we'll get takeaway." The concierge records the cancellation and stops starting new steps. It drops the timers that served only the cancelled goals, and it asks for compensation where effects already exist. It cannot cancel the past. The table request already sent to the restaurant still has an outcome to settle, and if you have a reservation, cancelling it is a new action.

Killing the worker process is not cancellation either. It is a crash, and a durable engine will faithfully resume the work you wanted stopped. Cancellation has to be recorded as work.

## What to check in your own agent

- Does every irreversible step come after the steps that can still fail?
- Does a cancellation have its own key, its own permission and its own evidence?
- Can a cancellation end in "unknown", and does your status say so?
- When a fee appears, does the person see it before they have agreed to it?

That is the design rule I follow in Robotelos: undo is not a feature, it is more work. It needs the same [approvals](/docs/concepts/approvals/), the same records and the same care as the original action.

Next: what happens when the old worker is not dead, only slow. [The old worker is still running](/blog/fence-the-old-worker/).
