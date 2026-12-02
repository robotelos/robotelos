---
title: "Why Robotelos"
description: "Why agents that act for people need more than a chat window: the problem, the five-step story and how Robotelos answers it."
weight: 2
aliases:
  - /docs/get-started/overview/
---


Imagine you ask an agent: "Book a table for two tomorrow at an Italian restaurant, and a taxi for afterwards." It sounds simple. In practice, the agent has to search, compare, check availability, ask you to choose, wait for a yes, book, and then book the taxi to the right address. Something will go wrong along the way. The restaurant is full. You change your mind on the phone. The connection drops while the booking is being confirmed.

Robotelos is built for that situation. It is a platform for agents that act on your behalf, and it keeps the work organised, asks before anything consequential happens, and keeps a record that you can trust.

## The problem

Chat tools handle a request well, but a real task is not one answer. Three things go wrong:

- **Work is lost when the conversation moves.** You start on the phone, continue on the laptop, and the booking you began is nowhere to be found.
- **"Okay, go ahead" is vague.** You approved a table for two. If the restaurant changed the time or the price since you saw it, the agent should not treat your yes as covering the new details.
- **Retries cause mistakes.** A connection drops, the agent tries again, and now there are two bookings. Nobody knows which attempt went through.

Robotelos answers each of these directly.

{{< diagram name="problem-answer" caption="The three problems of chat-based agents, and what Robotelos does about each one." >}}

## The story, step by step

Every task follows the same five steps. Here is how the dinner-and-taxi example plays out.

1. **Ask.** You say what you want, in any channel: a message, a voice request, or a button in an app.
2. **Plan.** The goal is broken into steps: find restaurants, pick one, book it, then book a taxi from the restaurant's address. Steps that depend on each other run in order.
3. **Approve.** Before the booking, you see the exact details and say yes. The yes applies to those details only, on any of your devices.
4. **Act.** Each step runs once. If the first restaurant is full, the agent switches to the second option and tells you. If a connection drops, nothing is booked twice.
5. **Record.** The confirmation is kept with the task. You can open it later, on any device, and see what was booked and when.

{{< diagram name="story-arc" caption="From a request to a record, in five steps." >}}

## How Robotelos plans

Robotelos does not let a language model decide every step. A **goal manager** tracks what you want, a **task planner** turns it into steps, and a **behavior tree** runs the steps and switches to a planned fallback when one is blocked. Models help understand the request and propose plans. The rules for what runs, and when, stay explicit. [Goals, tasks and planning](/docs/concepts/goals-and-planning/) explains it with a worked example.

## Your yes means one thing

When an agent wants to act, your answer is tied to the exact details you were shown, the person allowed to answer, and a time limit. If the details change, the old yes no longer applies. Only the first valid answer counts, so a second device cannot approve the same thing twice.

{{< diagram name="approval-anatomy" caption="An approval is bound to the action, its details, who may answer, and an expiry time." >}}

## Next steps

1. [What is Robotelos?](/docs/overview/what-is-robotelos/): the one-page summary and what works today.
2. [Quickstart](/docs/getting-started/quickstart/): run an instance and chat with it.
3. [Concepts](/docs/concepts/): the model, in the order it is explained. The words used here are in the [glossary](/docs/reference/glossary/).
4. [Vision](/docs/project/vision/): where Robotelos is heading.
