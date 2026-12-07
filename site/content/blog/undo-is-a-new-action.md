---
title: "Do the step nobody can undo last"
description: "An agent cannot roll back a booking or a sent message. Put the step nobody can undo last, and hold each step until the recorded outcome of the one before. What Robotelos enforces, and what stays a planning rule."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Planning"
  mascot: "boxes"
  read_next:
    - { label: "Approvals that cannot go stale", url: "blog/approvals-that-cannot-go-stale/" }
    - { label: "Read about goals and planning", url: "docs/concepts/goals-and-planning/" }
    - { label: "Start from the overview", url: "blog/outlive-the-process/" }
---

An agent books a table and a taxi, and then tells your friend Maria that dinner is on. Then the restaurant refuses the booking. You can cancel the taxi, perhaps for a fee. You cannot cancel the message.

In a database you would roll back. Here there is nothing to roll back: the restaurant made the reservation in its own system, and the message has left. The best an agent can do afterwards is ask for a new action that offsets the old one. This article is about the cheaper move, which is to order the plan so that the step nobody can take back runs only after the steps that might still fail. It shows what Robotelos enforces with plain data and a sequence, and which part stays a planning rule that the plan's author has to follow.

## Undo is a new action

The idea of compensation is old. In 1987 Hector Garcia-Molina and Kenneth Salem proposed writing a long-lived transaction as a saga: smaller steps, each paired with a compensating step that undoes it from a semantic point of view. The word that matters is *semantic*. A compensation does not restore the world. It produces a new state that the parties accept as close enough, and it can fail, cost money or be impossible.

{{< diagram name="compensation-order" caption="Steps that nobody can take back go after the steps that might still fail." >}}

A cancellation is therefore an action in its own right. It needs its own permission, because a fee you have not seen is a decision you have not made. It needs its own key, because it can end unknown like any booking. And it needs evidence that it worked. The most useful single lesson from the saga idea is to need compensation less.

## How Robotelos orders the work

Two things, so you know what is built and what is the direction. Today a capability says whether it only reads or has an effect, and whether a repeat is safe. It does not yet say whether it can be undone, so "irreversible steps last" is guidance for whoever writes or proposes the plan, and the engine enforces the order a plan declares, as the next three mechanisms show. The direction is that a capability also states what can offset it, such as a cancellation capability with its own approval, key and evidence, so that a plan can be checked for it: an irreversible step placed before a step that might still fail would be refused at admission, not just discouraged.

A plan in Robotelos is data that code validates. Each step names a capability, its input, the steps it depends on, and the facts it produces. This is a trimmed example:

```json
{
  "goal": {
    "statement": "A table for two at seven, then a taxi to it",
    "criteria": [
      { "key": "table_booked", "fact": "table.status", "op": "equals", "value": "confirmed" },
      { "key": "taxi_booked",  "fact": "taxi.status",  "op": "equals", "value": "confirmed" }
    ]
  },
  "steps": [
    { "key": "book_table", "capability": "restaurant.reserve", "input": { "...": "..." },
      "dependsOn": [], "produces": { "table.status": "status" } },
    { "key": "book_taxi", "capability": "taxi.book", "input": { "...": "..." },
      "dependsOn": ["book_table"], "produces": { "taxi.status": "status" } }
  ]
}
```

Read the example from the top. The goal states what "done" means as two checks on recorded facts: the table's status is "confirmed" and the taxi's status is "confirmed". Each step names the capability it calls and what it produces. The second step lists the first in `dependsOn`, so the taxi cannot start before the table step has finished.

Three mechanisms make the order real instead of advisory.

**Steps are sorted by dependency and run as a sequence.** The compiler orders steps by what they depend on and rejects cycles and unknown dependencies. The behavior tree is a sequence with one region per step. Read it as three rules:

1. Go through the steps in order.
2. If a step is still running or has failed, stop there and report that. Later steps do not start.
3. Only when every step has succeeded does the sequence succeed.

The tree remembers its position from the recorded operation outcomes alone, so after a crash it needs no memory of its own.

**Success means the promised outcome, not a reply.** A step counts as succeeded when its operation is `SUCCEEDED`, and a capability declares what that means. For `restaurant.reserve`, the result must have a status of "confirmed". A well-formed but unconfirmed reply does not release the next step, and a [lost reply](/blog/unknown-is-not-failed/) leaves the operation `UNKNOWN`, which holds everything behind it.

**The goal reads facts, not the model's words.** Goal criteria are evaluated against recorded facts with three values: true, false and unknown. Unknown never becomes false, and a fact that has not been observed is not a fact that failed. The goal is achieved only when every criterion is true, and there is at least one criterion. One false or unknown criterion is enough to keep the goal open.

After a restart with the taxi confirmed and the table unresolved, the taxi criterion is true and the table criterion is unknown, whatever a model might say. A plan that finishes while a criterion is not true is stopped with `criteria_unsatisfied` instead of being reported as done.

Effects that carry consequences also wait for a person. A capability can declare that it requires approval, and the compiler puts a wait in front of every step that uses it. See [Approvals that cannot go stale](/blog/approvals-that-cannot-go-stale/).

## Stopping is recorded work

When you say "forget dinner", the application records an `ABANDON` command and the engine decides what it means. It stops starting new steps. A result that arrives afterwards still goes into the ledger, because the effect did happen, but it changes no fact of the goal. Killing the worker is not cancellation. It is a crash, and a durable engine will faithfully resume the work you wanted stopped.

## What Robotelos does not do yet

- **No automatic compensation.** The built-in capabilities have no cancellation. When one exists, it will be a capability like the others, with its own approval, its own key and its own recorded outcome. The design rule is that undo is more work, not a special case.
- **One step at a time.** The tree is a sequence. A plan in which the taxi proceeds while the table waits is not what runs today. That costs time and buys simplicity.
- **Small plans.** The goal strategy handles plans of up to three steps today and is experimental. [What you can use today](/platform/#maturity) tracks it.

## Takeaways

- List what each step can undo, and sort the plan so irreversible steps come last.
- Gate a step on the recorded outcome of the one before, and define success as the promised result.
- Evaluate goals on facts with an explicit "unknown", so a missing fact is never read as a failure or a success.
- Treat stop and cancel as recorded work with their own evidence.
