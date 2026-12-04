---
title: "Your AI agent should outlive its process"
description: "A dinner booking shows what breaks when an agent acts for you, and the five rules Robotelos follows so that it can still tell you the truth."
date: 2026-11-30
author: "Robert Winkler"
params:
  kicker: "Why Robotelos exists"
  mascot: "restart"
  read_next:
    - { label: "A lost reply is not a failed request", url: "blog/unknown-is-not-failed/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Run the quickstart", url: "docs/getting-started/quickstart/" }
---

It is a little before six. You are on the phone with a friend, and an AI concierge is on the call.

"Concierge, can you get us a table for two at seven?"

"I'll take care of that."

The call sounds the same as before, but something important has changed. The concierge has agreed to bring about an outcome in the world. From now on it owes you either a table or an honest account of why there isn't one.

If you build agents that book, buy, switch or cancel things, this is the problem that decides whether people can trust them. It is not about getting a good answer from a model. It is about what happens after the agent has acted: the restart, the lost reply, the approval that arrives tomorrow. This article is the overview of how Robotelos handles it. Each rule below links to a deeper article, and each of those stands alone.

## What goes wrong after the agent has acted

The concierge sends your approved table request to the restaurant. At 6:05 a new release goes live and the worker that sent the request stops. At 6:06 the restaurant's reply arrives at an address nobody is listening on. You hang up, put your coat on and call back: "Are we all set for seven?"

{{< diagram name="lost-reply" caption="The restaurant booked the table. The reply was lost, and so was the worker that was waiting for it." >}}

The conversation shows that you approved the table and that the concierge tried to book it. It cannot show whether the restaurant created a reservation. A better prompt does not help, because no wording of the question supplies a fact the agent does not have. The obvious fix, sending the request again, might leave you with two tables.

The right answer sounds like this: "Your taxi is booked, and I have the operator's confirmation. I sent the table request you approved, but the restaurant hasn't confirmed it yet. I'm checking before I book anywhere else, and I haven't told Maria, who is waiting to hear."

Giving that answer reliably is a distributed systems problem, not a language problem.

## Keep three things apart

Robotics and game AI have long built systems that pursue an outcome while the world changes. A warehouse robot finds its aisle blocked and takes another one. Both fields keep three things apart: the outcome you want, the route to it, and what has already happened. The route can change. The outcome and the history stay.

{{< diagram name="robotics-analogy" caption="A mission, a route and a control loop. The same split works for an agent." >}}

Robotelos uses the same split. A Goal Manager keeps what you want and when it counts as done. A Task Planner turns the goal into steps. A Behavior Tree runs the steps and reacts when one fails. Today the plans are short, up to three steps, and the tree runs them one at a time. Planners and trees are mature techniques, so the interesting part is what an agent platform must add around them.

A robot can look through its own camera to see whether the cup is on the table. A concierge has no camera inside the restaurant. Only the restaurant's reply says that the table exists, and only after the agent has checked which request the reply refers to and whether the details match. The agent also has to wait for a person's yes, sometimes for hours, and keep going after the process running it restarts.

## What a replacement worker needs

At 6:05 the replacement worker starts with nothing in memory. It rebuilds from three kinds of saved information, which change for different reasons.

{{< diagram name="three-records" caption="What you agreed, what was sent and where the work is. One database can hold all three." >}}

What you agreed changes when you change your mind, and only then. Where the machinery is changes constantly. Between them sits a record of every request sent to the outside world: what was asked, under which key, with what outcome. In Robotelos these are goals and their facts, the *run* (the engine's record of one piece of accepted work), and the *operation ledger* (one row per call to the model or to the outside world), all in PostgreSQL. The worker reads them. It never asks the model to make the plan again, because a model may answer differently the second time.

## What Robotelos is

Robotelos is Apache-2.0 software that you run yourself, on PostgreSQL. It has a server side that holds conversations, runs and the ledger. You create and run agents through a web console, a command line or an MCP server that your coding agent can use. Your agent's tools are *capabilities*: each one declares its input format, what counts as success, whether a repeat is safe and whether it needs a person's yes. Today the built-in catalog declares them in code, and managing them as resources is planned. The engine and the goal strategy are experimental, so treat this as something to evaluate, not something to rely on yet.

You could build these ideas yourself on a general durable-workflow engine such as Temporal, with idempotency keys and your own approval table. Robotelos packages the agent-specific parts: the unknown state, the approval bound to an exact action, and the split between a model's proposal and code's decision. I have not measured the two against each other.

### Where it is going

The vision is an agent platform where the hard parts of acting in the world are the platform's job, so that you describe tools and outcomes and not recovery code. On the public roadmap are capabilities and MCP tools as managed resources, a ReAct strategy on the same ledger so that strategies can be compared on the same work, per-account execution policy, adapters for the A2A and AG-UI agent protocols, and long-term memory. Further out, capabilities that declare how they are offset, so that plans are checked for undoable ordering. What exists and what is planned is marked on [What you can use today](/platform/#maturity).

## Five rules

**1. Record before acting.** Every external call is written to the ledger, under a key that never changes between attempts, before it is sent. The intent survives a crash, so a replacement worker knows a request may be in flight.

**2. An unanswered request is unknown, not failed.** The ledger has a state for "sent, outcome not known". Recovery asks the provider what happened to the original request, and resends only when the capability is declared safe to repeat. See [A lost reply is not a failed request](/blog/unknown-is-not-failed/).

**3. Fence off the old worker.** Each claim on a run takes a higher number, the epoch, and a write that carries an older number is refused. See [How to stop a stalled worker from acting on old news](/blog/fence-the-old-worker/).

**4. Waiting is work.** An approval that arrives hours later is a recorded wait with an expiry and an exact subject, and no process sleeps for it. See [Approvals that cannot go stale](/blog/approvals-that-cannot-go-stale/).

**5. Put the step nobody can undo last.** Cancelling a taxi does not restore the past, so plans should put steps that cannot be taken back after steps that might still fail, and the engine holds each step until the recorded outcome of the one before. See [Do the step nobody can undo last](/blog/undo-is-a-new-action/).

## Durability is not correctness

Durable execution keeps accepted work alive. It cannot make a wrong plan right. If the concierge heard "eleven" when you said "seven", every mechanism above will faithfully protect a table for eleven. So Robotelos separates proposing from acting: a model proposes a plan, and code validates it, checks permission and compiles it. See [Let the model propose and let code decide](/blog/models-propose-code-decides/).

## A hypothesis, not a verdict

I don't assume the structured approach always wins. In a ReAct loop the model chooses each step. It is flexible and needs little up front, and with the same approvals, records and recovery it may be all a service needs. Robotelos is built so that both strategies can run on one foundation and be compared on the same work. The goal strategy exists today. The ReAct strategy is planned. How to choose is in [Choose the smallest strategy that works](/blog/smallest-strategy-that-works/).

The goal-oriented strategy and the engine are experimental today. [What you can use today](/platform/#maturity) says which parts are ready. This article draws on my book *Building Reliable and Durable AI Agents*.
