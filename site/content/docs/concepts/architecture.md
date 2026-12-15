---
title: "Architecture"
description: "Who owns what in Robotelos, how the pieces fit together, and where the code lives."
weight: 1
---

Robotelos is built on one rule: each piece of state has exactly one owner. Most design questions reduce to "who owns this?" This page is the whole platform. For the roles inside one conversation (client, server, agent, store, principal), see the [protocol roles](/docs/specification/architecture/).

The platform separates the Control Plane (agent definitions, versions, deployment policy and fleet management) from distributed Data Planes (durable execution, authorized effects and shared interaction state). A logical agent and its goals do not depend on a particular process, host or client. Kubernetes is the current fleet integration; the target permits standalone, cloud, on-premises and edge deployments through replaceable infrastructure adapters. The [vision](/docs/project/vision/) distinguishes these target outcomes from current implementation.

## Ownership

| Owner | Owns | Does not own |
|---|---|---|
| **Robotelos** (Runtime) | Goals, tasks, logical agent executions, attempts and fencing, authorization, interaction state, effects, durable progress, customer-visible results | Where code runs |
| **Execution host** (e.g. Agent Substrate) | Actor hosting, placement and host lifecycle | Robotelos's identities or results. A Substrate actor is not a Robotelos execution or effect |
| **Harness** | One agent run: the per-run evaluator and execution mechanics | Durable progress across runs |
| **Agent** | Proposals: text, tool requests, approval requests | Authorization and the record of what happened |

An agent's output is a proposal. Robotelos decides whether it is authorized, records what happened, and commits the result that customers see.

{{< diagram name="ownership" caption="Each box owns its own state. Robotelos records; the host runs; the harness executes one step." >}}

## The pieces

{{< diagram name="exploded-platform" caption="Exploded stack for the Kubernetes deployment option: hosts, control plane definitions, data plane runtime and agent surfaces." >}}

{{< diagram name="platform-overview" caption="Clients, Control API, gateway, engine, PostgreSQL and execution hosts inside one platform boundary." >}}

{{< diagram name="architecture" caption="The gateway is the only entry point. It stores events in one transaction, and agents see only the turns they are given." >}}

- The **protocol** is the contract between clients and the server. It is transport independent: the same end-to-end suite runs over every binding.
- The **store** holds the conversation journal, receipts and pending agent work. Every conversation is changed in one transaction.
- The **gateway** is the protocol server on PostgreSQL. Several replicas share the database and wake each other.
- The **agent port** is the seam where a real agent plugs in. The built-in agent is a deterministic mock, useful for trying things out.

## Next steps

- [Conversations](/docs/concepts/conversations/)
- [Protocol roles and ownership](/docs/specification/architecture/)
