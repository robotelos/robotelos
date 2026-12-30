---
title: "FAQ"
description: "Short answers to the questions people ask first: readiness, requirements, models, retries, isolation and licence."
weight: 2
---

## Is Robotelos ready for production?

Parts of it work today, and parts are experimental. The conversation protocol, durable conversations, the command line and declarative releases are available. Goal orchestration, model access, fleet synchronisation and voice are experimental. See [What you can do today](/docs/overview/status/) and [Production notes](/docs/getting-started/production-notes/).

## What do I need to try it?

Docker, and the Robotelos programs. The Quickstart downloads them from a signed pre-release. Building from source needs Go 1.27. Run `robotelos dev doctor` to check. See [Requirements and support](/docs/getting-started/requirements/).

## Do I need Kubernetes?

Not to try it, and not to run a gateway. A gateway is a process on top of PostgreSQL. Fleets, which carry the runtime into other clusters, run on Kubernetes only.

## Which database does it use?

PostgreSQL only. The integration tests use 17.6 and the `robotelos dev` container uses 16. Account isolation depends on its row level security.

## Can I use my own agent or model?

Yes. The built-in agent is a deterministic mock, good for trying approvals and transports. [Create your own agent](/docs/getting-started/create-your-first-agent/) in the console, on the command line or through Claude. Model access through Genkit (Ollama and Azure) is experimental, and today allows one provider and one key per process.

## Which transports and languages are supported?

Server-Sent Events over HTTP, WebSocket and gRPC, with the same messages on each. There are Go libraries for clients and servers. A generated TypeScript client for the Control API is experimental.

## What happens when a request is retried?

Every command carries a `command_id`, so a retry returns the original receipt and does not apply the command twice. The client library retries transient failures this way and never retries an answer to an approval. For effects outside Robotelos, a lost reply is recorded as `UNKNOWN` and settled from the provider's evidence. Robotelos does not claim exactly-once effects without evidence.

## How are accounts kept apart?

By PostgreSQL row level security, which the gateway checks at startup. See [Security](/docs/operate/security/).

## How does an agent get from a draft to production?

You describe it in files and apply them with `robotelos apply -f`. Production changes only through an approved promotion. See [Ship an agent](/docs/operate/ship-an-agent/).

## What does a fleet do when its link to the control plane drops?

It keeps serving the release it has, and catches up with the latest desired state when the link returns. The fleet agent only connects outward. Network partitions, lossy links and killed pods are tested on `kind` clusters. See [Fleets](/docs/concepts/fleets/).

## Where do my tokens live?

In a file you control, read at startup. Keep it out of version control and use long random values. Signing in through an OpenID Connect provider is experimental.

## What is the licence?

Apache-2.0. Dependencies must use a permissive licence.

## Where do I report a problem?

See [Get help](/docs/troubleshooting/support/).

## Next steps

- [Common problems](/docs/troubleshooting/common-problems/)
- [Get help](/docs/troubleshooting/support/)
