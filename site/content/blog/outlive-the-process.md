---
title: "Your AI agent should outlive its process"
description: "What robots, game characters and a dinner booking taught me about building agents people can trust."
date: 2026-11-30
author: "Robert Winkler"
params:
  kicker: "Why Robotelos exists"
  mascot: "restart"
  read_next:
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Run the quickstart", url: "docs/getting-started/quickstart/" }
    - { label: "See what you can use today", url: "platform/#maturity" }
---

It is a little before six. You are on the phone with a friend, and an AI concierge is on the call.

"Concierge, can you get us a table for two at seven?"

"I'll take care of that."

The call sounds the same as before, but something important has changed. The concierge has agreed to bring about an outcome in the world. From now on it owes you either a table or an honest account of why there isn't one.

I started building Robotelos because of that moment. I have spent more than seventeen years designing distributed systems and cloud services. When I began working on voice and customer-service agents, I kept running into the same problem. The hard part was not getting a good answer from a model. It was everything that happens after the agent has acted.

An agent that books a table for someone deserves the same care as any other system that handles real work. More, in my view, because a person is waiting on the other end of the call.

## A good answer is not enough once the agent has acted

The concierge sends your approved table request to the restaurant. The reply never arrives. You hang up, put your coat on and call back: "Are we all set for seven?"

The conversation shows that you approved the table and that the concierge tried to book it. It cannot show whether the restaurant created a reservation. A better prompt does not help, because no wording of the question supplies a fact the agent does not have. The obvious fix, sending the request again, might leave you with two tables.

The right answer sounds like this: "Your taxi is booked, and I have the operator's confirmation. I sent the table request you approved, but the restaurant hasn't confirmed it yet. I'm checking before I book anywhere else, and I haven't told Maria."

Giving that answer reliably is a distributed systems problem, not a language problem.

## What robots and game characters already know

Robotics and game AI have long built systems that pursue an outcome while the world around them changes. A warehouse robot carrying your parcel finds its aisle blocked and takes another one. A game character escorting you through a gate that suddenly shuts leads you through a side passage, or waits nearby until the gate opens.

Both keep three things apart: the outcome you want, the route to it, and what has already happened. The route can change. The outcome and the history stay.

The techniques behind this are mature. Robot executives select a goal, commit to a plan and monitor it while it runs. Behavior Trees re-check the situation on every tick and fall back to the next option when one fails. Planners such as goal-oriented action planning and hierarchical task networks choose or reuse procedures instead of improvising every step.

These ideas map well onto agents. A Goal Manager can track the table, the taxi and the message to Maria as three separate goals. A planner can reuse a known procedure for replacing a booking. A Behavior Tree can hold Maria's message until the table is confirmed, while the taxi goes ahead because it only needs an address.

## Where the analogy stops

A robot that sets a cup on a table can look through its own camera. A game character can read the game's state. A concierge has no camera inside the restaurant. Only the restaurant's reply tells it that the table exists, and only after the agent has checked where the reply came from, which request it refers to and whether the details match.

The agent also has to wait for a person's consent, sometimes for hours. And it has to keep going after the process running it restarts.

That is what an agent platform has to supply around the clever parts.

## Five rules I carried into Robotelos

**Record before acting.** Every external action is recorded, together with its approval, before it is sent, under a key that stays the same across attempts. A replacement worker rebuilds from that record instead of asking the model again and hoping for the same plan.

**An unanswered request is unknown, not failed.** When a reply is lost, the outcome is unknown until evidence settles it. Recovery asks the provider what happened to the original request. Sending it again is safe only when the provider recognizes the key.

**Fence off the old worker.** A worker whose turn has ended must not commit anything. Each claim carries an epoch, and a decision commits only if nothing changed underneath it.

**Waiting is work.** An approval that arrives tomorrow is part of the job. Every wait is recorded with a way to end, and none of them holds a process.

**Undo is a new action.** Cancelling the taxi does not restore the past. It needs its own permission, its own key and its own evidence, which is why irreversible steps belong at the end of a plan.

## Durability is not correctness

Durable execution has a limit worth stating plainly. If the concierge heard "eleven" when you said "seven", every mechanism above will faithfully protect a table for eleven. Durability keeps accepted work alive. It cannot make a wrong plan right.

That is why Robotelos separates proposing from acting. A model interprets the request and proposes a plan. Code checks that the dates, times and values come from what you actually said, compiles the plan, and checks permission at the moment of each action.

Use AI where intelligence is needed. Use software where it already knows what to do.

## A hypothesis, not a verdict

I don't assume the structured approach always wins. In a ReAct loop the model chooses each step. It is flexible and needs little up front, and given the same protections (the same approvals, the same records, the same recovery) it may be all a service needs. For a simple domain, a fixed workflow may be enough.

So Robotelos is designed to run both strategies on the same foundation and compare them on the same work: how often each finishes with a verified result, what unintended effects it causes, how it recovers, how fast it is and how much repair it needs. The goal-oriented strategy runs today as an experimental feature. The ReAct strategy comes next.

## Where this leads

Robotelos is the platform I wanted when I started: durable execution, goal-oriented orchestration, real-time interaction on every device and declarative operations, in one open foundation you can run yourself.

*This article draws on my book* Building Reliable and Durable AI Agents: Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems.
