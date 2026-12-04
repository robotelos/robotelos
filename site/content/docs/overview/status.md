---
title: "What you can do today"
description: "The features you can use right now, and practical notes for getting the most out of them."
weight: 4
aliases:
  - /docs/project/status/
---

Robotelos gives you a working platform today. Here is what you can do with it.

## Conversations with people and agents

- Start a **direct conversation** with an agent, or a **group conversation** with several people and agents.
- Give people the right role in a group: owner, member, guest or observer.
- Mention an agent in a group, and it answers your message.

## Any client, any device

- Connect over HTTP with Server-Sent Events, WebSocket or gRPC. The same messages work on each.
- Follow one conversation from a laptop, a phone and a terminal at the same time. Each device picks up where it stopped.

## Approvals you can trust

- An agent can ask for permission before it acts.
- Your answer applies to exactly the details you were shown, and only the first valid answer counts.

## Work that survives restarts

- The gateway stores conversations in PostgreSQL.
- Several gateway replicas share the same database and the same work.
- Agent turns continue after a restart.

## Building with Robotelos

- A Go library for clients, with examples.
- A Go library for serving your own agents, next to the built-in one.
- A command-line tool to check your machine, run a complete local instance, and manage the database.

## Practical notes

- The built-in agent is a deterministic mock. It is ideal for trying things out, and it shows approvals in action. [Create your own agent](/docs/getting-started/create-your-first-agent/) in the console, with the command line or through Claude when you need real behaviour.
- Access tokens are kept in a file you control. Use long, random values.
- To invite someone to a group, share the conversation's ID with them. They accept the invitation from their own device.

For what is planned next, see the [Roadmap](/docs/project/roadmap/).

Start with the [Quickstart](/docs/getting-started/quickstart/), or read the [Specification](/docs/specification/) for the exact behaviour of every feature.

## Next steps

- [Roadmap](/docs/project/roadmap/)
- [Quickstart](/docs/getting-started/quickstart/)
