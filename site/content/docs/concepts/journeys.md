---
title: "Journeys Robotelos is designed for"
linkTitle: "Journeys"
description: "Four everyday journeys, and how Robotelos handles cancelling, shared conversations, interruptions and delegation in each."
maturity: goal-orchestration
weight: 12
---

These pages describe how Robotelos is designed to behave in situations people actually meet. Some of this is design intent. The conversation, approval and durability parts work today, and goals, planning and delegation are experimental or planned. [What you can do today](/docs/overview/status/) says which is which.

## Four journeys

**Dinner and a taxi.** A person asks for an evening out. Robotelos plans two tasks under one goal: book a restaurant, then book a taxi once the restaurant is confirmed. Each booking leaves a confirmation the person can open later.

**Several people, one call.** Two people and their assistants share a conversation. The assistants can suggest options, but only the person who owns the money approves a purchase, from any device.

**Resume after a failure.** The system crashes after a provider accepted a reservation but before it saved the result. On restart it asks the provider what happened, rather than booking a second time.

**Switch channels mid-task.** After a phone call, the person opens the app and sees the same task and the same pending approval, with live updates from that point on.

## Cancelling honestly

"Cancel everything for this evening" is handled as a coordinated operation, not as a switch that marks everything cancelled:

1. The assistant names what is still running and what is already booked, and asks what should end. Nothing is stopped or cancelled before the person says yes to it.
2. Work the person ends stops. What is already booked stays booked.
3. Anything still in progress is checked, so no booking is missed.
4. Cancelling a booking needs its own yes. The question says what the cancellation costs, or that the cost is unknown.
5. Bookings the person wants cancelled are cancelled in a safe order, such as the taxi before the restaurant.
6. The person gets a precise report.

If the taxi is cancelled but the restaurant refuses, the goal is shown as **partly cancelled**: the taxi is gone, the restaurant booking is still active, and the person can decide what to do next. The system does not claim success it cannot prove.

## Several people, one conversation

A shared conversation can include two people and their assistants. Each participant is clearly separated:

- **Who is speaking** is evidence, not proof. A shared phone or a recognised voice does not show who approved a purchase.
- **Who may approve** is decided by the owner of the money, from their own device, for the exact action.
- **An assistant's suggestion** is never an order. Bob's assistant can recommend a venue without gaining any power over Alice's bookings.

## Quiet when it should be, clear when it must be

Not every message needs work. Thanks, a social remark or a simple answer does not start a task. When several tasks need the person's attention, the assistant combines the questions into one clear request instead of many separate interruptions. Each conversation has one focus at a time, so an answer goes to the right task.

## Delegating to specialist agents

A large goal can be handed to specialist agents, for example a restaurant agent and a hotel agent. The central goal manager keeps track of how the goals relate, such as the shared budget and the timing. Each specialist plans its own steps. Delegation has clear limits on depth, budget, authority and time, and a cancellation reaches every specialist.

## Next steps

- [Goals, tasks and planning](/docs/concepts/goals-and-planning/)
- [Execution model](/docs/concepts/execution-model/)
- [Groups and participants](/docs/concepts/groups/)
