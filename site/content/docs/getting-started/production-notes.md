---
title: "Production notes"
description: "A checklist to work through before you expose a gateway or a control plane to other people, with what is not ready yet."
weight: 4
---

The Quickstart gets an instance running on your machine. Before other people depend on one, work through this list. Each item says why it matters and where the details are.

> **Pre-release software.** Robotelos is not yet a finished product. This page lists what to configure and what is still experimental. It is not a promise that an installation is ready for critical workloads.

## Database

- **Use PostgreSQL 17**, the version the integration tests run against. The `robotelos dev` container uses 16 and is meant for development.
- **Migrate as the database owner**, not as the gateway's roles. See [Database migrations](/docs/deploy/database-migrations/).
- **Give the two roles real passwords.** The migrations create `robotelos_app` and `robotelos_worker` without one.
- **Leave `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` at `false`.** The gateway refuses to start if its application role can bypass row level security, and that check is what keeps accounts apart.
- **Never edit an applied migration.** The tool reports it as changed and refuses to continue.

## Access

- **Put TLS in front of every binding.** The protocol does not encrypt, and the bearer token is otherwise visible on the wire. Use `https://` and `wss://` in discovery documents. See [Security](/docs/operate/security/).
- **Use long random tokens**, mounted read-only, outside version control. The static token file suits development and small installations.
- **Set `ROBOTELOS_GATEWAY_ALLOWED_ORIGINS`** to the origins of your web apps. Left empty, browsers' WebSocket connections from other origins are not allowed.
- **Keep the limits on.** Connections, subscriptions and commands per principal have defaults. Change them with the [gateway configuration](/docs/reference/gateway-configuration/) rather than removing them.

## Running it

- **Run more than one replica.** Replicas share the database and claim agent turns under a lease (`ROBOTELOS_GATEWAY_TURN_LEASE`, 30 seconds by default). A turn that fails three times ends as failed.
- **Check `/healthz` and `/readyz`** from your load balancer or orchestrator.
- **Send telemetry to a collector** with the standard `OTEL_*` variables. Nothing is sent unless you set them. See [Observability](/docs/operate/observability/).

## Releases

- **Keep production gated.** Production only changes through an approved promotion, and a person cannot approve their own request. Raise `minApprovals` to 2 when one reviewer is not enough. See [Permissions](/docs/reference/permissions/).
- **Turn on staging** with an `Environment` file so production only accepts a version that passed there.
- **Roll out gradually** with a canary or blue/green rollout. See [Release a version gradually](/docs/operate/release-gradually/).

## Fleets and the edge

- **Install the control plane and a fleet's data plane as two releases in two namespaces.** A fleet's cluster does not need the control plane. See the [installation chart notes](https://github.com/robotelos/robotelos/blob/main/deploy/helm/README.md).
- **Treat the fleet credential as a secret.** It lives only in the fleet's cluster. The control plane stores its SHA-256 and nothing else.
- **Turn on mutual TLS** when the link crosses a network you do not control. See [How fleet sync works](/docs/concepts/fleets/how-it-works/).
- **Fleets run on Kubernetes only.**

## What is not ready

| Area | State |
|---|---|
| Sign-in through your OIDC provider | Experimental. The static token file is the stable way in |
| Goal orchestration, model access, fleet synchronisation, voice | Experimental |
| Agent Substrate hosting | Not verified on a live cluster |
| Serving released versions from the gateway | Planned |

The full list is in [What you can do today](/docs/overview/status/) and the [Roadmap](/docs/project/roadmap/).

## Next steps

- [Security](/docs/operate/security/)
- [Troubleshooting](/docs/troubleshooting/common-problems/)
- [Support](/docs/troubleshooting/support/)
