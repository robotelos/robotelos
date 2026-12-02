---
title: "Vision"
description: "Where Robotelos is going: agents that carry a customer's goal across channels, keep approvals precise, and never hide what is still uncertain."
weight: 1
---


## The problem

Agents increasingly act for people: they book, buy, change and answer on their behalf. Three things break down when that happens in ordinary chat tools:

- **Work is lost with the chat.** A booking started on the phone disappears when the conversation moves to the laptop, or when the connection drops.
- **Approval is vague.** "Okay, go ahead" is not a reliable yes for a payment or a booking that has changed since it was shown.
- **Outcomes are guessed.** When an external system does not answer, a retry can book twice, and nobody knows what really happened.

Robotelos is meant to fix those three problems, so that a person can trust an agent with real actions. The story is told in [Why Robotelos](/docs/overview/why-robotelos/).

## What Robotelos should guarantee

1. **The goal belongs to the person, not the channel.** Start in voice, continue on the phone, finish in a web app. The goal, its tasks and its approvals stay the same.
2. **An approval covers exactly what was shown.** If the details change, the old approval no longer applies.
3. **Work survives interruptions.** A crash, a restart or a closed app does not cancel a booking that is already in progress. It resumes, and it never repeats an external action without checking first.
4. **Uncertainty is visible.** If the outcome of an action is unknown, the person sees "uncertain, checking" with the next step. It is never hidden in a log.
5. **Cancelling means a defined scope.** "Cancel everything for this evening" stops what has not started, checks what is in progress, and reverses what can be reversed, in the right order. The person sees what was cancelled, what is still active, and what carries a fee.
6. **Authority is explicit.** An assistant that recommends a restaurant does not get permission to spend the person's money. Who may act, and for whom, is always recorded.

## How the pieces fit

| Layer | What it does |
|---|---|
| Conversations and the gateway | Carry messages, commands and updates to every device, in order |
| Approvals | Ask for and record an exact yes or no |
| Goals and tasks | Turn a goal into tasks, plan them and track progress |
| Durable execution | Keep each action running through failures, and check uncertain results |
| Customer-facing agents | Use tools and other agents within limits the person has set |
| Production hosting | Run agents in different places, such as a company's own cloud |

## Phases

The work is organized into phases. Each phase must prove its guarantees before the next one builds on it.

| Phase | Goal | What it proves |
|---|---|---|
| 0 | Evidence and decisions | What the existing system already does, and which choices are settled |
| 1 | Stable foundations | The main building blocks work together, and older data still reads correctly |
| 2 | A durable first version | A task survives a crash and needs approval before its external action |
| 3 | Cancellation and synced channels | Several tasks can be cancelled together, and all devices stay in step. This is the first version we would call usable. |
| 4 | Production hosting and integrations | Agents run in the places customers need, and connect to outside systems |

## What we are not promising

- **No unlimited autonomous purchasing.** A person always sets the limits, and approvals stay in place for consequential actions.
- **No unrestricted offline changes.** A device that is offline can read and prepare, but cannot commit changes on its own.
- **No rollback across third parties.** Robotelos can reverse what it controls and what the other side offers as a cancellation. It cannot promise to undo everything elsewhere.
- **No universal feature parity with other protocols.** Robotelos connects to them where it helps, but its own contract is the reference.

## Next steps

- [What is Robotelos?](/docs/overview/what-is-robotelos/) for what exists today.
- [Journeys Robotelos is designed for](/docs/concepts/journeys/) for four everyday scenarios.
- [Goals, tasks and planning](/docs/concepts/goals-and-planning/), [Accounts and memory](/docs/concepts/accounts-and-memory/), [Agents, versions and environments](/docs/concepts/agents-and-environments/) and [Execution model](/docs/concepts/execution-model/) for the ideas that used to be on this page.
- [Roadmap](/docs/project/roadmap/) for what is planned next.
