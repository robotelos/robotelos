---
title: "What is Robotelos?"
description: "An open-source platform for the agent lifecycle, durable goal-driven work, proactive autonomy and multimodal interaction."
weight: 1
---

Robotelos is an open-source AI agent platform for organizations that want to develop, deploy, manage and operate intelligent agents. It combines a Control Plane for the agent lifecycle with Data Planes for durable work and interaction.

The vision goes beyond chatbots: agents pursue goals, adapt to change and proactively respond to authorized events and ongoing responsibilities. The conversation is one way to interact with an agent, not the boundary of its existence.

## What sets it apart

**Purposeful.** Inspired by autonomous robotics, the goal-oriented strategy combines semantic capabilities, AI-assisted planning, deterministic execution and evidence of outcomes. Persistent proactive concerns are a target, not a shipped feature.

**Durable.** Accepted work and interaction state outlive a process or client connection. External effects use stable identities and uncertain outcomes are reconciled rather than guessed.

**Multimodal and connected.** One shared interaction state across clients; the target includes text, real-time voice, files and generative UI. Text synchronization and interactive approval cards are already part of the platform.

**Accountable.** The platform, not the model, owns authorization. Approvals bind to exact details, and users and operators can inspect the resulting work.

**Operable and portable.** Define and version agents, manage rollouts, evaluate changes and operate fleets through consistent APIs, CLI, UI and MCP surfaces. Kubernetes is a supported deployment option, not a mandatory domain model; broader standalone managed deployment is a target.

## What each part is

| Part | What it does | Where to read more |
|---|---|---|
| **Conversation protocol** | The messages, rules and guarantees between clients, a server and agents | [Specification](/docs/specification/) |
| **Gateway** | Serves the protocol on top of PostgreSQL | [Run the gateway](/docs/deploy/run-the-gateway/) |
| **Control plane** | Accounts, agents, releases, rollouts, promotions and the audit trail | [Ship an agent](/docs/operate/ship-an-agent/) |
| **Data plane / engine** | Executes authorized work durably and records goals, progress and effects | [Execution model](/docs/concepts/execution-model/) |
| **Fleets** | Fleet agents reconcile desired state; a runtime operator supports current Kubernetes fleets | [Fleets](/docs/concepts/fleets/) |
| **Ways to use it** | The web console, the `robotelos` command and the MCP server for your coding agent | [Create your first agent](/docs/getting-started/create-your-first-agent/) |

{{< diagram name="platform-overview" caption="Clients, Control API, gateway, engine, PostgreSQL and execution hosts inside one platform boundary." >}}

## How mature is it?

Robotelos is not yet a finished product. The conversation protocol, durable conversations, the command line and declarative releases work today. Goal orchestration, model access, fleet synchronisation and voice have their own maturity levels. Standing concerns, richer multimodality and non-Kubernetes managed fleets are target directions. [What you can do today](/docs/overview/status/) lists each one honestly.

## Next steps

- Run it on your machine: [Quickstart](/docs/getting-started/quickstart/).
- Check your machine first: [Requirements and support](/docs/getting-started/requirements/).
- Understand the reasoning: [Why Robotelos](/docs/overview/why-robotelos/).
- Choose how you will use it: [Products and surfaces](/docs/overview/surfaces/).
