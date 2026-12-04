---
title: "Products and surfaces"
linkTitle: "Products"
description: "Choose how you interact with Robotelos: console, CLI, MCP, TypeScript SDK, protocol clients, and self-hosted gateway."
weight: 3
aliases:
  - /docs/get-started/products/
---

Robotelos is one control plane that you can reach in several ways. It is built around **durable goals**, **tenant isolation** and **effects backed by evidence**, and it is not tied to a single chat interface.

## Choose a surface

| Surface | Use it when | Where it runs | Start here |
| --- | --- | --- | --- |
| **Console** | You manage accounts, agents, catalogs, and settings in a browser | Your machine or cluster; talks to the control plane | [Create your first agent](/docs/getting-started/create-your-first-agent/) |
| **CLI** | You script or automate Control API operations from a terminal | Your CI or laptop | [Create your first agent](/docs/getting-started/create-your-first-agent/#way-2-the-command-line) |
| **MCP** | An IDE or tool host needs account-scoped MCP tools | MCP host → MCP server | [Ask Claude](/docs/getting-started/create-your-first-agent/#way-3-ask-claude) |
| **Control API SDK** | You embed admin/catalog calls in TypeScript | Your app → REST gateway | [Control API](/docs/reference/control-plane-api/) |
| **Gateway & MCoP** | You build clients or agents on the conversation protocol | Gateway + execution hosts | [Client SDK example](/docs/build/examples/client-sdk/) |
| **Fleet & operations** | You operate rollouts, telemetry, and execution placement | Kubernetes + substrate adapters | [Run the gateway](/docs/deploy/run-the-gateway/) |

## How the pieces fit together

```text
  Console / CLI / MCP / SDK          Protocol clients (chat, voice, apps)
              \                            /
               \                          /
                v                        v
            REST Control API       MCoP gateway
                        \            /
                         v          v
                    PostgreSQL (RLS) + durable engine + execution providers
```

- **Control API** owns accounts, agents, models, skills, releases, and policies.
- **Gateway** owns conversations, deliveries, approvals, and multi-client state.
- **Engine** owns run progression, operations ledger, and effect certainty.

Read [Architecture](/docs/concepts/architecture/) for the full boundary map.

## What is not a separate product

- **Harness:** the contract for execution runtimes. Its adapters live in the repository and are not sold separately.
- **Agent SDK:** libraries for agent authors, shown in examples and guides as they stabilize.

## OpenHands comparison (intent only)

OpenHands separates Canvas, Cloud, Enterprise, and a software agent SDK. Robotelos separates **who operates the control plane** (you, self-hosted today) from **how you connect** (console, CLI, MCP, SDK, protocol). A managed cloud console may come later; the open source path is self-host first.

## Next steps

- [What is Robotelos?](/docs/overview/what-is-robotelos/)
- [Quickstart](/docs/getting-started/quickstart/)
