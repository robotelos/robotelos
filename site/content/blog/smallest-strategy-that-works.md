---
title: "Choose the smallest strategy that works"
description: "A fixed workflow, ReAct, a goal with a flat plan, or a full planner: how to pick by the failure you can see, under the same protections."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Choosing a design · part 6"
  mascot: "guide"
  read_next:
    - { label: "Run the quickstart", url: "docs/getting-started/quickstart/" }
    - { label: "See what you can use today", url: "platform/#maturity" }
    - { label: "Start from the first article", url: "blog/outlive-the-process/" }
---

My book is about Goal Managers, Task Planners and Behavior Trees. It does not conclude that you need all three. The question on top of the whole book is whether those ideas make an agent more reliable than a simpler agent with the same protections. That "same protections" clause carries most of the weight.

This article is how I would decide, in the order I would decide it.

## First: how much durability does the request need?

Some requests need none of what this series describes. "How long is the walk from the station to Piazza Verde?" is a lookup. It changes nothing in the world, and if the worker crashes, you ask again.

In my judgment, a request needs durable execution when two conditions hold together. The work can outlive the call or the process, and it either changes something outside the agent or waits on someone. A taxi booking meets both. A walking-time lookup meets neither.

Even then, durability comes in rungs, and each covers a failure the one below leaves open.

{{< diagram name="durability-rungs" caption="Durability comes in rungs. Each one covers a failure the one below leaves open, and each one costs more to run." >}}

A single booking with one effect and no waits fits the first rung. A dinner with three goals, approvals, a call-back timer and a change of cuisine in flight needs at least the second. The third is a fair alternative if you would rather buy tested machinery than build it, at the price of its programming rules, versioning of running work and another system to operate.

Durability has costs that a design review should name: someone runs the database, every saved record becomes a contract that later releases must read, history grows, and on a voice call every synchronous write adds to a pause the person notices. Record the decisions someone may need to recover, not every small thought.

## Second: protect the effects the same way for every strategy

Before comparing strategies, give each one the same facts, the same capabilities, the same permission rules and the same recovery. If a lost reply can lead to a second reservation, fix dispatch and reconciliation first. No planner settles what a restaurant did.

Without this step, a comparison measures the protections and not the strategy. A "smarter" planner that happens to add admission checks to a weak baseline looks like a win for planning.

## Third: pick the smallest strategy, and let a failure move you up

The book compares five options under equal protections. I read them as a ladder you climb only when you can name the failure.

| What you see | Try first | What it adds | What you must maintain |
|---|---|---|---|
| The booking always follows the same steps | A fixed procedure | An explicit order with predictable waits | A branch for each supported variation |
| Each result suggests a different next action | Protected ReAct | Flexible choices from current evidence | Bounded model calls and reliable context |
| A dependency, such as the quote after the table, disappears across calls | A goal with a flat, model-written plan | Visible steps and dependencies | Validation, revisions and retained work |
| The same replacement procedure is improvised again and again | A hierarchical method (HTN) | A tested method you can reuse | Coverage and current conditions |
| Several actions could meet the same constraints | GOAP or a planner with a domain model | Search over modeled alternatives and costs | Accurate action models and a search budget |
| The steps are known, but interruptions are handled poorly | A Behavior Tree or statechart | Explicit modes and reusable reactive control | Wait, wake, cancellation and concurrency rules |
| Changing goals, reusable procedures and several waits all matter | A selective hybrid | Goal-aware repair with separate execution control | All of the above, and the mapping between them |

An example from the book. Your first version handles "Book the table at Piazza Verde, then get me a taxi quote from the south entrance." A fixed sequence is enough: ask for approval, wait for confirmation, request the quote.

Then the reply goes missing and you say, "German instead. I still want a taxi quote once the new table is confirmed." Suppose a ReAct agent picks a replacement restaurant and drops the quote when it changes destination. That visible failure, the missing quote, is your reason to try an explicit plan. It is not the lost reply, which the runtime already handles. So you keep the goal and the quote as separate outcomes, let the model propose the steps, and have the runtime check that the plan covers both and puts the quote after confirmation.

You add a reusable method only if the same replacement procedure keeps being improvised. You compare a Behavior Tree only if the controller keeps repeating the same wait, guard and fallback across procedures.

## Where I stand

The book's reference architecture is the structured design, and it treats protected ReAct as the baseline that design has to beat. ReAct may be all a service needs. The book does not pick a winner in advance.

I do have one untested judgment. For a known, recurring evening, where replacement procedures such as a cuisine switch already recur, a planner in code is worth trying. Every switch needs the same lookup, the same block on a second table and the same choice between cancelling and proceeding. For requests no procedure covers, I would keep a model-proposed plan with validators. Two results would change my mind: validators matching the planner on repeated-trial success and verified completion at a lower total cost, or the planner misrouting unforeseen requests often enough to cancel its gains.

## Count the whole cost

Model tokens are the smallest part. Total cost includes latency, engineering effort, methods to write and maintain, migration, inspection and recovery work. Waiting needs careful accounting too. A conservative `UNKNOWN` can keep the effect contract intact and still leave the person blocked, so it should not count as completed work. A quick, confident reply with an unsupported result should not look efficient because a timer stopped.

So measure, on the same requests, provider failures and authorization rules:

- how often each strategy finishes with a verified result, including across repeated trials,
- what unintended effects it causes,
- how it recovers after a lost reply,
- time to the first useful update, and time and cost to a verified outcome,
- how much repair it needs.

## And test the promises first

For the dinner, restart the worker after the first booking is sent and before its reply is saved. The concierge should find the accepted work, report the unresolved table, leave the quote waiting and send no conflicting booking. When valid evidence does arrive, it should update the right operation.

That test costs far less than any planner, and every strategy has to pass it.

This is how I intend to use Robotelos: run the strategies on the same foundation and compare them on the same work. The goal-oriented strategy runs today as an experimental feature, and ReAct is next. Check [what you can use today](/platform/#maturity), or [run the quickstart](/docs/getting-started/quickstart/).
