---
title: "What is Robotelos?"
description: "Robotelos in one page: agents that keep working, conversations that follow you across devices, and a platform you operate from files."
weight: 1
---

Robotelos is open-source infrastructure for agents that people rely on. You describe an agent once, and Robotelos keeps it running, lets people and other agents talk to it from any device, and moves it from a draft to production in steps you can review.

## What sets it apart

**Durable.** A conversation and the work behind it live in PostgreSQL, not in a process. If a gateway restarts, an agent turn is picked up again. Several gateway replicas share one database and one queue of work.

**Connected.** One ordered stream per conversation, delivered over HTTP with Server-Sent Events, WebSocket or gRPC. A laptop, a phone and a terminal follow the same conversation and each resumes from where it stopped.

**Accountable.** An agent asks before it acts, and the answer applies to exactly the details a person was shown. Every change to a release is recorded in an audit trail.

**Operable.** Agents, versions, rollouts and promotions are files you apply with `robotelos apply -f`. Production changes only through a promotion that someone other than the requester approves. Fleets carry the runtime to other Kubernetes clusters, including clusters at the edge, and those clusters connect outbound only.

## What each part is

| Part | What it does | Where to read more |
|---|---|---|
| **Conversation protocol** | The messages, rules and guarantees between clients, a server and agents | [Specification](/docs/specification/) |
| **Gateway** | Serves the protocol on top of PostgreSQL | [Run the gateway](/docs/deploy/run-the-gateway/) |
| **Control plane** | Accounts, agents, releases, rollouts, promotions and the audit trail | [Ship an agent](/docs/operate/ship-an-agent/) |
| **Fleets** | A fleet agent and a runtime operator in each cluster that runs your agents | [Fleets](/docs/concepts/fleets/) |
| **Ways to use it** | The web console, the `robotelos` command and the MCP server for your coding agent | [Create your first agent](/docs/getting-started/create-your-first-agent/) |

{{< diagram name="platform-overview" caption="Clients, Control API, gateway, engine, PostgreSQL and execution hosts inside one platform boundary." >}}

## How mature is it?

Robotelos is not yet a finished product. The conversation protocol, durable conversations, the command line and declarative releases work today. Goal orchestration, model access, fleet synchronisation and voice exist but are experimental, and some features are only planned. [What you can do today](/docs/overview/status/) lists each one honestly.

## Next steps

- Run it on your machine: [Quickstart](/docs/getting-started/quickstart/).
- Check your machine first: [Requirements and support](/docs/getting-started/requirements/).
- Understand the reasoning: [Why Robotelos](/docs/overview/why-robotelos/).
- Choose how you will use it: [Products and surfaces](/docs/overview/surfaces/).
